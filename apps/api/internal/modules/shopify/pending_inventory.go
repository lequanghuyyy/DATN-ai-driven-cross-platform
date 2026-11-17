package shopify

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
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
	rows, err := tx.Query(ctx, `
		SELECT 'inbound',external_order_id,payload::text::bytea,false FROM inbound_order_events
		WHERE channel_id=$1::uuid AND status IN ('received','quarantined')
		UNION ALL
		SELECT 'webhook',COALESCE(external_order_id,''),payload,false FROM shopify_webhook_receipts
		WHERE channel_id=$1::uuid AND topic IN ('orders/create','orders/cancelled','orders/updated') AND state<>'processed'
		UNION ALL
		SELECT 'poll',external_order_id,COALESCE(line_scope::text::bytea,''::bytea),
		       ingestion_status='dead' AND COALESCE(safe_error_code,'')='REMOTE_ORDER_INVALID' AND cancelled_at IS NULL
		FROM shopify_order_poll_receipts
		WHERE channel_id=$1::uuid AND ingestion_status<>'imported'`, channelID)
	if err != nil {
		return PendingOrderGuard{}, err
	}
	defer rows.Close()
	type receipt struct {
		kind, orderID  string
		raw            []byte
		checkAccounted bool
	}
	var receipts []receipt
	for rows.Next() {
		var item receipt
		if err := rows.Scan(&item.kind, &item.orderID, &item.raw, &item.checkAccounted); err != nil {
			return PendingOrderGuard{}, err
		}
		receipts = append(receipts, item)
	}
	if err := rows.Err(); err != nil {
		return PendingOrderGuard{}, err
	}
	for _, item := range receipts {
		ref := safeOrderReference(item.orderID)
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
