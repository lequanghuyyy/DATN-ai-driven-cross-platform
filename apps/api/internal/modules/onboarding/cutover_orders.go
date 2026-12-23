package onboarding

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

func cutoverOrders(ctx context.Context, tx pgx.Tx, src cutoverSource) ([]CutoverObligation, []string, error) {
	out := []CutoverObligation{}
	issues := []string{}
	if src.AccountID == "" {
		return out, issues, nil
	}
	rs, e := tx.Query(ctx, `SELECT id::text FROM external_order_registry WHERE account_id=$1::uuid ORDER BY id LIMIT 10001`, src.AccountID)
	if e != nil {
		return nil, nil, e
	}
	ids := []string{}
	for rs.Next() {
		var id string
		if e = rs.Scan(&id); e != nil {
			rs.Close()
			return nil, nil, e
		}
		ids = append(ids, id)
	}
	e = rs.Err()
	rs.Close()
	if e != nil {
		return nil, nil, e
	}
	if len(ids) > 10000 {
		return nil, nil, ErrSessionInvalid
	}
	for _, id := range ids {
		h, e := loadHistoricalOrder(ctx, tx, id)
		if e != nil {
			return nil, nil, e
		}
		if h.Order == nil || !h.Order.LinesComplete || len(h.Order.Lines) == 0 || h.Order.ExpectedLineCount != len(h.Order.Lines) {
			issues = append(issues, "ORDER_LINES_INCOMPLETE")
			continue
		}
		o := h.Order
		original, remaining := map[string]int64{}, map[string]int64{}
		open := map[string]int64{}
		reason := map[string]string{}
		seen := map[string]bool{}
		mixed := false
		hasOpen := false
		hasShipped := false
		for _, line := range o.Lines {
			v := h.VerifiedLines["native:"+line.ID]
			duplicate := seen[line.ID]
			seen[line.ID] = true
			n := int64(0)
			if line.Quantity <= 0 || line.ID == "" || seen["dup:"+line.ID] {
				reason[line.ID] = "ITEM_QUANTITY_EVIDENCE_MISSING"
			} else if line.Fulfilled != nil && line.Cancelled != nil {
				f, c := *line.Fulfilled, *line.Cancelled
				if f < 0 || c < 0 || f > line.Quantity || c > line.Quantity-f {
					reason[line.ID] = "ITEM_QUANTITY_EVIDENCE_MISSING"
				} else {
					n = line.Quantity - f - c
					hasShipped = hasShipped || f > 0
					if f > 0 && n > 0 {
						reason[line.ID] = "PARTIAL_FULFILLMENT_REQUIRES_RECONCILIATION"
					}
				}
			} else if !contains([]string{"delivered", "complete", "cancelled", "canceled", "returned"}, strings.ToLower(line.Status)) {
				reason[line.ID] = "ITEM_QUANTITY_EVIDENCE_MISSING"
			}
			seen["dup:"+line.ID] = true
			if (n > 0 || reason[line.ID] != "") && (line.ID == "" || duplicate || v == "") {
				issues = append(issues, "OPEN_LINE_IDENTITY_UNRESOLVED")
			}
			if n > 0 {
				hasOpen = true
			}
			if n > 0 && (o.State == "closed" || contains([]string{"delivered", "complete", "cancelled", "canceled", "returned"}, strings.ToLower(line.Status))) {
				reason[line.ID] = "HEADER_ITEM_CONFLICT"
			}
			if line.Status == "" || strings.EqualFold(line.Status, "unknown") {
				reason[line.ID] = "ITEM_STATUS_UNVERIFIED"
			}
			m := line.SourceMetadata
			if m["is_fbl"] == "true" || m["is_fbl"] == "unknown" || m["warehouse_code"] != "" || o.SourceMetadata["warehouse_code"] != "" || o.SourceMetadata["fulfillment_type"] != "" && o.SourceMetadata["fulfillment_type"] != "seller" {
				reason[line.ID] = "ORDER_WAREHOUSE_UNVERIFIED"
			}
			if o.Test != nil && *o.Test && n > 0 {
				reason[line.ID] = "TEST_ORDER_NOT_OPERABLE"
			}
			original[v] += line.Quantity
			remaining[v] += n
			open[line.ID] = n
		}
		mixed = hasOpen && hasShipped
		accounting := map[string]string{}
		evidence := map[string][]string{}
		for _, line := range o.Lines {
			v := h.VerifiedLines["native:"+line.ID]
			n := open[line.ID]
			if n == 0 && reason[line.ID] == "" && !mixed {
				continue
			}
			ob := CutoverObligation{RegistryID: id, ObservationID: h.ObservationID, CoreOrderID: h.CoreOrderID, LineID: line.ID, VariantID: v, ChannelID: src.ChannelID, Quantity: n, Accounted: "unreflected", Reason: reason[line.ID], EvidenceIDs: []string{}}
			if mixed && ob.Reason == "" {
				ob.Reason = "MIXED_ORDER_REQUIRES_RECONCILIATION"
			}
			if v == "" {
				continue
			}
			var approved bool
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l LEFT JOIN tiki_listing_metadata tm ON tm.listing_id=l.id WHERE l.channel_id=$1::uuid AND l.variant_id=$2::uuid AND listing_identity_verified(l.id) AND l.external_variant_id=$3 AND ($4='' OR l.external_product_id=$4) AND ($5='' OR CASE WHEN $6='tiki' THEN tm.tiki_sku ELSE l.external_sku END=$5))`, src.ChannelID, v, line.VariantID, line.ProductID, line.SKU, srcPlatform(src)).Scan(&approved)
			if e != nil {
				return nil, nil, e
			}
			if !approved {
				ob.Reason = "OPEN_LISTING_IDENTITY_UNVERIFIED"
			}
			if h.CoreOrderID != "" && ob.Reason == "" {
				if _, ok := accounting[v]; !ok {
					kind, proof, err := cutoverAccounting(ctx, tx, src, h.CoreOrderID, v, original[v], remaining[v])
					if err != nil {
						return nil, nil, err
					}
					accounting[v] = kind
					evidence[v] = proof
				}
				if accounting[v] == "" {
					ob.Reason = "CORE_ACCOUNTING_EVIDENCE_MISSING"
				} else {
					ob.Accounted = accounting[v]
					ob.EvidenceIDs = evidence[v]
				}
			}
			out = append(out, ob)
		}
	}
	return out, issues, nil
}

// Platform is stored in the account. This helper is used only for Tiki's
// distinct marketplace SKU; the caller populates it when loading a source.
func srcPlatform(s cutoverSource) string { return s.Platform }

func cutoverAccounting(ctx context.Context, tx pgx.Tx, s cutoverSource, order, variant string, original, remaining int64) (string, []string, error) {
	var proof bool
	var qty int64
	var reservation, status, coreStatus, coreFulfillment string
	e := tx.QueryRow(ctx, `SELECT oi.quantity,oi.reservation_id::text,COALESCE(r.status,''),o.status,o.fulfillment_status,
 EXISTS(SELECT 1 FROM order_account_evidence a WHERE a.core_order_id=o.id AND a.shop_id=o.shop_id AND a.channel_id=$3::uuid AND a.account_key=$4 AND a.environment=$5 AND a.external_order_id=o.external_id)
 FROM order_items oi JOIN orders o ON o.id=oi.order_id LEFT JOIN reservations r ON r.id=oi.reservation_id AND r.order_id=o.id AND r.variant_id=oi.variant_id AND r.quantity=oi.quantity WHERE oi.order_id=$1::uuid AND oi.variant_id=$2::uuid`, order, variant, s.ChannelID, s.AccountKey, s.Environment).Scan(&qty, &reservation, &status, &coreStatus, &coreFulfillment, &proof)
	if e == pgx.ErrNoRows {
		return "", nil, nil
	}
	if e != nil {
		return "", nil, e
	}
	if !proof || qty != original || contains([]string{"cancelled", "delivered", "shipped"}, coreStatus) || contains([]string{"shipped", "delivered", "returned"}, coreFulfillment) {
		return "", nil, nil
	}
	var net, held int64
	var ids []string
	e = tx.QueryRow(ctx, `SELECT COALESCE(sum(CASE WHEN operation IN ('sold','cancelled','restored') THEN (before->>'on_hand')::bigint-(after->>'on_hand')::bigint ELSE 0 END),0),COALESCE(sum(CASE WHEN operation='reserved' THEN (after->>'reserved')::bigint-(before->>'reserved')::bigint ELSE 0 END),0),COALESCE(array_agg(event_id::text ORDER BY id),'{}') FROM sync_events WHERE variant_id=$1::uuid AND (correlation_id=$2::uuid OR correlation_id=$3::uuid)`, variant, reservation, order).Scan(&net, &held, &ids)
	if e != nil {
		return "", nil, e
	}
	if status == "CONFIRMED" && net == remaining {
		return "sold", append(ids, reservation), nil
	}
	if status == "ACTIVE" && held == remaining && remaining == original {
		return "held", append(ids, reservation), nil
	}
	return "", nil, nil
}
