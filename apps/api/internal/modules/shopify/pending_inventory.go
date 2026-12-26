package shopify

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

// PendingOrderGuard is deliberately limited to an order identity. Raw receipts can
// contain protected customer data and must never enter sync evidence or the UI.
type PendingOrderGuard struct {
	Blocked   bool
	Unknown   bool
	Reference string
}

type pendingOrderLine struct {
	ExternalVariantID string `json:"external_variant_id"`
	SKU               string `json:"sku"`
	Quantity          int64  `json:"quantity"`
}

// Locking the channel serializes the preflight/write window with receipt creation.
// Locking the balance serializes this write with sales on every other channel that
// shares the Core variant. The caller holds this transaction through read-back.
func (r *Repository) LockInventoryWrite(ctx context.Context, channelID, listingID string) (pgx.Tx, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('shopify-inventory:' || $1::text, 0))`, channelID); err == nil {
		var id string
		err = tx.QueryRow(ctx, `SELECT b.variant_id::text FROM inventory_balances b
			JOIN channel_listings l ON l.variant_id=b.variant_id
			WHERE l.id=$1::uuid AND l.channel_id=$2::uuid FOR UPDATE OF b`, listingID, channelID).Scan(&id)
	}
	if err != nil {
		_ = tx.Rollback(context.Background())
		return nil, err
	}
	return tx, nil
}

func (r *Repository) PendingInventoryGuard(ctx context.Context, tx pgx.Tx, channelID, variantID string) (PendingOrderGuard, error) {
	return r.pendingInventoryGuard(ctx, tx, channelID, variantID, nil)
}

type orderLookup func(context.Context, string) (ShopifyOrderRecord, error)

// A retry temporarily clears line_scope. Older completed retries can still have
// NULL scope. Re-read only a confirmed cancellation of the exact same revision.
// The reconstructed lines go through the normal mapping and quantity checks.
func verifiedCancellationScope(ctx context.Context, read orderLookup, id string, updated, cancelled *time.Time) []byte {
	if read == nil || updated == nil || cancelled == nil || !shopifyOrderGIDPattern.MatchString(id) {
		return nil
	}
	order, err := read(ctx, id)
	if err != nil || order.ID != id || order.CancelledAt == nil ||
		!order.CancelledAt.Equal(*cancelled) || !order.UpdatedAt.Equal(*updated) {
		return nil
	}
	return pollOrderScope(order)
}

func (r *Repository) pendingInventoryGuard(ctx context.Context, tx pgx.Tx, channelID, variantID string, read orderLookup) (PendingOrderGuard, error) {
	rows, err := tx.Query(ctx, `
		SELECT 'inbound',external_order_id,payload::text::bytea,false,NULL::timestamptz,NULL::timestamptz FROM inbound_order_events e
		WHERE channel_id=$1::uuid AND status IN ('received','quarantined') `+orders.ExcludeSettledStockFailure+`
		-- Legacy contact-only polling updates carried no lines. A later,
		-- fully imported cancellation of that same order is terminal. Keep
		-- the quarantine record and block on any missing or newer evidence.
		AND NOT EXISTS (
			SELECT 1 FROM shopify_order_poll_receipts p JOIN orders o ON o.id=p.core_order_id
			WHERE e.status='quarantined' AND e.event_type='updated' AND e.reason_code='LINES_UNVERIFIED'
			  AND e.payload->>'source'='polling' AND e.external_event_id ~ '^shopify_poll_[a-f0-9]{48}$'
			  AND NOT (e.payload ? 'lines') AND COALESCE(e.payload->>'lifecycle_target','')=''
			  AND p.channel_id=e.channel_id AND p.external_order_id=e.external_order_id
			  AND p.ingestion_status='imported' AND p.cancelled_at IS NOT NULL AND p.line_scope IS NOT NULL
			  AND p.last_modified_at>=e.event_timestamp AND o.channel_id=p.channel_id
			  AND o.external_id=p.external_order_id AND o.status='cancelled'
		)
		UNION ALL
		SELECT 'webhook',COALESCE(external_order_id,''),payload,false,NULL,NULL FROM shopify_webhook_receipts w
		WHERE channel_id=$1::uuid AND topic IN ('orders/create','orders/cancelled','orders/updated') AND state<>'processed'
		AND NOT EXISTS (
			SELECT 1 FROM inbound_order_events e WHERE w.topic='orders/cancelled' AND w.state='quarantined'
			  AND e.channel_id=w.channel_id AND e.shop_id=w.shop_id AND e.external_order_id=w.external_order_id
			  AND e.external_event_id=w.event_id AND `+orders.SettledShopifyCancellation+`
		)
		UNION ALL
		SELECT 'poll',external_order_id,COALESCE(line_scope::text::bytea,''::bytea),
		       ingestion_status='dead' AND COALESCE(safe_error_code,'')='REMOTE_ORDER_INVALID' AND cancelled_at IS NULL,
		       last_modified_at,CASE WHEN ingestion_status='dead' AND line_scope IS NULL THEN cancelled_at END
		FROM shopify_order_poll_receipts
		WHERE channel_id=$1::uuid AND ingestion_status<>'imported'`, channelID)
	if err != nil {
		return PendingOrderGuard{}, err
	}
	defer rows.Close()
	type receipt struct {
		kind, orderID      string
		raw                []byte
		checkAccounted     bool
		updated, cancelled *time.Time
	}
	var receipts []receipt
	for rows.Next() {
		var item receipt
		if err := rows.Scan(&item.kind, &item.orderID, &item.raw, &item.checkAccounted, &item.updated, &item.cancelled); err != nil {
			return PendingOrderGuard{}, err
		}
		receipts = append(receipts, item)
	}
	if err := rows.Err(); err != nil {
		return PendingOrderGuard{}, err
	}
	lookups := 0
	for _, item := range receipts {
		ref := safeOrderReference(item.orderID)
		if item.kind == "poll" && len(item.raw) == 0 && item.cancelled != nil && lookups < 4 {
			lookups++
			item.raw = verifiedCancellationScope(ctx, read, item.orderID, item.updated, item.cancelled)
		}
		lines, complete := pendingReceiptLines(item.kind, item.raw)
		if !complete {
			return PendingOrderGuard{Blocked: true, Unknown: true, Reference: ref}, nil
		}
		quantities := make(map[string]int64)
		for _, line := range lines {
			var mappedID, mappedSKU string
			var count int
			err := tx.QueryRow(ctx, `SELECT count(*),COALESCE(min(l.variant_id::text),''),COALESCE(min(l.external_sku),'')
				FROM channel_listings l WHERE l.channel_id=$1::uuid AND l.external_variant_id=$2`,
				channelID, line.ExternalVariantID).Scan(&count, &mappedID, &mappedSKU)
			if err != nil {
				return PendingOrderGuard{}, err
			}
			if count != 1 || mappedSKU != line.SKU {
				return PendingOrderGuard{Blocked: true, Unknown: true, Reference: ref}, nil
			}
			quantities[mappedID] += line.Quantity
		}
		if _, affectsVariant := quantities[variantID]; !affectsVariant {
			continue
		}
		if item.checkAccounted {
			accounted, err := pendingOrderAlreadyAccounted(ctx, tx, channelID, item.orderID, quantities)
			if err != nil {
				return PendingOrderGuard{}, err
			}
			if accounted {
				continue
			}
		}
		return PendingOrderGuard{Blocked: true, Reference: ref}, nil
	}
	return PendingOrderGuard{}, nil
}

func pendingOrderAlreadyAccounted(ctx context.Context, tx pgx.Tx, channelID, orderID string, quantities map[string]int64) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT oi.variant_id::text,oi.quantity,r.quantity,r.status
		FROM orders o JOIN order_items oi ON oi.order_id=o.id JOIN reservations r ON r.id=oi.reservation_id
		WHERE o.channel_id=$1::uuid AND o.external_id=$2 AND o.status<>'cancelled'`, channelID, orderID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	matched := 0
	for rows.Next() {
		var variant, status string
		var quantity, reserved int64
		if err := rows.Scan(&variant, &quantity, &reserved, &status); err != nil {
			return false, err
		}
		if status != "CONFIRMED" || quantities[variant] != quantity || reserved != quantity {
			return false, nil
		}
		matched++
	}
	return matched > 0 && matched == len(quantities), rows.Err()
}

func pendingReceiptLines(kind string, raw []byte) ([]pendingOrderLine, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var lines []pendingOrderLine
	if kind == "webhook" {
		var payload struct {
			LineItems json.RawMessage `json:"line_items"`
		}
		if json.Unmarshal(raw, &payload) != nil || len(payload.LineItems) == 0 ||
			json.Unmarshal(payload.LineItems, &[]json.RawMessage{}) != nil {
			return nil, false
		}
		var entries []struct {
			VariantID json.RawMessage `json:"variant_id"`
			SKU       string          `json:"sku"`
			Quantity  int64           `json:"quantity"`
		}
		if json.Unmarshal(payload.LineItems, &entries) != nil {
			return nil, false
		}
		for _, entry := range entries {
			id, err := shopifyGID(entry.VariantID, "ProductVariant")
			if err != nil {
				return nil, false
			}
			lines = append(lines, pendingOrderLine{ExternalVariantID: id, SKU: entry.SKU, Quantity: entry.Quantity})
		}
	} else {
		var payload struct {
			Lines []pendingOrderLine `json:"lines"`
		}
		if kind == "poll" {
			if json.Unmarshal(raw, &lines) != nil {
				return nil, false
			}
		} else if kind == "inbound" {
			if json.Unmarshal(raw, &payload) != nil {
				return nil, false
			}
			lines = payload.Lines
		} else {
			return nil, false
		}
	}
	if len(lines) == 0 || len(lines) > 100 {
		return nil, false
	}
	for _, line := range lines {
		if !variantGIDPattern.MatchString(line.ExternalVariantID) || strings.TrimSpace(line.SKU) == "" || line.Quantity < 1 {
			return nil, false
		}
	}
	return lines, true
}

func safeOrderReference(id string) string {
	if !shopifyOrderGIDPattern.MatchString(id) {
		return ""
	}
	return fmt.Sprintf("Shopify #%s", strings.TrimPrefix(id, "gid://shopify/Order/"))
}

func pollOrderScope(order ShopifyOrderRecord) []byte {
	if order.HasMoreLineItems || len(order.LineItems) == 0 || len(order.LineItems) > 100 {
		return nil
	}
	lines := make([]pendingOrderLine, 0, len(order.LineItems))
	for _, item := range order.LineItems {
		lines = append(lines, pendingOrderLine{ExternalVariantID: item.VariantID, SKU: item.SKU, Quantity: item.Quantity})
	}
	raw, err := json.Marshal(lines)
	if err != nil {
		return nil
	}
	if _, valid := pendingReceiptLines("poll", raw); !valid {
		return nil
	}
	return raw
}
