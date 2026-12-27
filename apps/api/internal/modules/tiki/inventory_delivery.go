package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"hash/fnv"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

func (a *InventoryAdapter) RepairEnabled(ctx context.Context, id string) bool {
	if a == nil || a.repo == nil || a.client == nil || !a.repo.cfg.Enabled || !a.repo.cfg.WriteEnabled || !a.repo.cfg.InventoryWriteEnabled {
		return false
	}
	_, err := a.Channel(ctx, id)
	return err == nil
}

// available includes reserved. Only a complete single warehouse with no holds has an
// unambiguous available == sellable basis for the first supported absolute-write contract.
func sellerStock(p Product, warehouse string) (int64, map[string]int64, error) {
	var inv inventoryObservation
	if json.Unmarshal(p.Inventory, &inv) != nil || !SupportedSellerModel(inv.InventoryType) || len(inv.WarehouseStocks) != 1 {
		return 0, nil, ErrInvalid
	}
	stock := inv.WarehouseStocks[0]
	if string(stock.WarehouseID) != warehouse || stock.Available == nil || stock.Sellable == nil || stock.Reserved == nil ||
		*stock.Reserved != 0 || *stock.Available < 0 || *stock.Sellable != *stock.Available {
		return 0, nil, ErrConflict
	}
	return *stock.Sellable, map[string]int64{"available": *stock.Available, "sellable": *stock.Sellable, "reserved": *stock.Reserved}, nil
}
func mappedSellerStock(p Product, warehouse, kind string) (int64, map[string]int64, error) {
	var inv inventoryObservation
	if json.Unmarshal(p.Inventory, &inv) != nil || inv.InventoryType != kind {
		return 0, nil, ErrIdentity
	}
	return sellerStock(p, warehouse)
}
func stockRevision(p Product, warehouse string, qty int64) int64 {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%s:%s:%s:%d", p.ProductID, p.SKU, warehouse, qty)
	return int64(h.Sum64() & 0x7fffffffffffffff)
}
func inventoryBlocked(code string) (syncing.PushResult, error) {
	return syncing.PushResult{EvidenceAvailable: true, VerificationStatus: "BLOCKED", EvidenceErrorCode: code, Message: code}, &syncing.RefusedError{Channel: "tiki", Reason: code}
}

type inventoryMapping struct {
	Revision                                                            string
	Channel, Product, SKU, CoreSKU, RemoteSKU, Warehouse, InventoryType string
	Generation                                                          int64
}

func (a *InventoryAdapter) mapping(ctx context.Context, id string) (inventoryMapping, error) {
	var m inventoryMapping
	if a == nil || a.repo == nil || a.client == nil || !uuidPattern.MatchString(id) {
		return m, ErrInvalid
	}
	err := a.repo.pool.QueryRow(ctx, `SELECT l.channel_id::text,l.external_product_id,l.external_sku,v.sku,m.tiki_sku,m.warehouse_id,t.generation,m.inventory_type
 FROM channel_listings l JOIN tiki_listing_metadata m ON m.listing_id=l.id JOIN tiki_connections t ON t.channel_id=l.channel_id
 JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id
 WHERE l.id=$1::uuid AND c.code='tiki' AND c.environment='production' AND c.status='connected' AND t.status='connected'
 AND t.seller_id=$2 AND t.credential_fingerprint=$3 AND m.scope_generation=t.generation AND m.scope_verified_at IS NOT NULL
 AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id) AND m.seller_sku=l.external_sku
 AND l.external_product_id=m.remote_product_id AND (SELECT count(*) FROM shops)=1
 AND NOT EXISTS(SELECT 1 FROM tiki_mapping_issues i WHERE i.channel_id=l.channel_id AND i.remote_product_id=l.external_product_id AND i.resolved_at IS NULL)`, id, a.repo.cfg.ExpectedSellerID, CredentialFingerprint(a.repo.cfg)).Scan(&m.Channel, &m.Product, &m.SKU, &m.CoreSKU, &m.RemoteSKU, &m.Warehouse, &m.Generation, &m.InventoryType)
	if err == nil {
		relation, e := listingidentity.Resolve(ctx, a.repo.pool, listingidentity.Request{ChannelID: m.Channel, ListingID: id, ExternalProductID: m.Product, ExternalVariantID: m.Product, ObservedSKU: m.SKU, Generation: m.Generation, WarehouseID: m.Warehouse})
		if e != nil {
			return m, e
		}
		m.Revision = relation.Revision
	}
	return m, err
}
func (a *InventoryAdapter) ReadStock(ctx context.Context, id string) (syncing.ChannelStockSnapshot, error) {
	m, err := a.mapping(ctx, id)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "tiki", Reason: inventoryReadBlockReason}
	}
	var snapshot syncing.ChannelStockSnapshot
	err = a.repo.withToken(ctx, m.Channel, a.client, func(tx pgx.Tx, token, _ string) error {
		var generation int64
		if err := tx.QueryRow(ctx, `SELECT generation FROM tiki_connections WHERE channel_id=$1::uuid`, m.Channel).Scan(&generation); err != nil || generation != m.Generation {
			return ErrConflict
		}
		p, err := a.client.product(ctx, token, m.Product, a.repo.cfg.ExpectedSellerID)
		if err != nil {
			return err
		}
		if p.OriginalSKU != m.SKU || p.SKU != m.RemoteSKU {
			return ErrIdentity
		}
		quantity, states, err := mappedSellerStock(p, m.Warehouse, m.InventoryType)
		if err != nil {
			return err
		}
		snapshot = syncing.ChannelStockSnapshot{ListingID: id, Quantity: quantity, ObservedAt: time.Now(), RemoteRevision: stockRevision(p, m.Warehouse, quantity), QuantityStates: states}
		return nil
	})
	return snapshot, err
}

func (a *InventoryAdapter) Push(ctx context.Context, req syncing.PushRequest) (syncing.PushResult, error) {
	if a != nil && a.repo != nil {
		ctx = writegate.Bind(ctx, a.repo.pool, writegate.Target{ChannelID: req.ChannelID, ListingID: req.ListingID, VariantID: req.VariantID})
	}
	if a == nil || a.repo == nil || !a.RepairEnabled(ctx, req.ChannelID) {
		return inventoryBlocked(inventoryWriteBlockReason)
	}
	if !uuidPattern.MatchString(req.ListingID) || !uuidPattern.MatchString(req.VariantID) || req.Quantity < 0 || req.Version < 1 || req.AllocationRevision < 1 || req.EventID == "" && req.JobID == "" {
		return inventoryBlocked("TIKI_ALLOCATION_COMMAND_REQUIRED")
	}
	m, err := a.mapping(ctx, req.ListingID)
	if err != nil || m.Channel != req.ChannelID || m.CoreSKU != req.SKU || m.SKU != req.ExternalSKU {
		return inventoryBlocked("TIKI_SCOPE_NOT_VERIFIED")
	}
	conn, err := a.repo.pool.Acquire(ctx)
	if err != nil {
		return syncing.PushResult{}, err
	}
	defer conn.Release()
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,118))`, "tiki-stock:"+req.ListingID).Scan(&locked); err != nil {
		return syncing.PushResult{}, err
	}
	if !locked {
		return syncing.PushResult{}, &syncing.DeferredError{Reason: "TIKI_STOCK_DELIVERY_BUSY", RetryAfter: 3 * time.Second}
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,118))`, "tiki-stock:"+req.ListingID); err != nil {
			_ = conn.Conn().Close(cleanup)
		}
	}()
	key := fmt.Sprintf("%s:%s:%d:%d:%d", req.EventID, req.JobID, req.Version, req.AllocationRevision, req.Quantity)
	var id, state string
	err = conn.QueryRow(ctx, `INSERT INTO tiki_inventory_write_intents(listing_id,command_key,generation,remote_product_id,seller_sku,remote_sku,warehouse_id,target)
 VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(listing_id,command_key) DO UPDATE SET command_key=excluded.command_key RETURNING id::text,state`, req.ListingID, key, m.Generation, m.Product, m.SKU, m.RemoteSKU, m.Warehouse, req.Quantity).Scan(&id, &state)
	if err != nil {
		return syncing.PushResult{}, err
	}
	result := syncing.PushResult{EvidenceAvailable: true, VerificationStatus: "BLOCKED", IdempotencyReference: strings.ReplaceAll(id, "-", "")}
	sent := state == "sending" || state == "unknown"
	err = a.repo.withToken(ctx, m.Channel, a.client, func(tx pgx.Tx, token, _ string) error {
		if _, e := listingidentity.Resolve(ctx, tx, listingidentity.Request{ChannelID: m.Channel, ListingID: req.ListingID, ExternalProductID: m.Product, ExternalVariantID: m.Product, ObservedSKU: m.SKU, Generation: m.Generation, WarehouseID: m.Warehouse, Revision: m.Revision}); e != nil {
			return e
		}
		// Lock the exact current Core allocation through write/readback; stale jobs cannot overwrite a new target.
		var eligible bool
		if err := tx.QueryRow(ctx, `SELECT l.listed AND l.allocation_state IN ('participating','joining','leaving') AND l.quantity_basis='ats'
   AND l.target_quantity=$4 AND l.target_version=$5 AND l.target_allocation_revision=$6 AND b.version=$5
   AND ((s.core_version=$5 AND s.current_revision=$6 AND NOT EXISTS(SELECT 1 FROM allocation_plans ap WHERE ap.variant_id=l.variant_id AND ap.status='applying'))
    OR EXISTS(SELECT 1 FROM allocation_plans ap JOIN allocation_execution_steps step ON step.plan_id=ap.id
     WHERE ap.variant_id=l.variant_id AND ap.status='applying' AND ap.core_version=$5 AND ap.base_allocation_revision=s.current_revision AND ap.allocation_revision=$6
     AND step.id::text=$13 AND step.listing_id=l.id AND step.target_quantity=$4 AND step.status='in_progress' AND step.lease_until>clock_timestamp()))
   AND $4<=greatest(b.on_hand-b.reserved-b.safety_buffer,0) AND b.on_hand=$7 AND v.is_active AND p.is_active AND p.status='active'
   AND l.external_product_id=$8 AND l.external_sku=$9 AND m.tiki_sku=$10 AND m.warehouse_id=$11 AND m.scope_generation=t.generation AND t.generation=$12
   FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id
   JOIN inventory_balances b ON b.variant_id=v.id JOIN variant_allocation_state s ON s.variant_id=v.id
   JOIN tiki_listing_metadata m ON m.listing_id=l.id JOIN tiki_connections t ON t.channel_id=l.channel_id
   WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND l.variant_id=$3::uuid FOR UPDATE OF l,b,s FOR SHARE OF v,p,m`, req.ListingID, req.ChannelID, req.VariantID, req.Quantity, req.Version, req.AllocationRevision, req.OnHand, m.Product, m.SKU, m.RemoteSKU, m.Warehouse, m.Generation, req.EventID).Scan(&eligible); err != nil {
			return err
		}
		if !eligible {
			return &syncing.SupersededError{Channel: "tiki", Reason: "TIKI_ALLOCATION_SUPERSEDED"}
		}
		if err := a.client.verifyWarehouse(ctx, token, m.Warehouse); err != nil {
			return err
		}
		p, err := a.client.product(ctx, token, m.Product, a.repo.cfg.ExpectedSellerID)
		if err != nil {
			return err
		}
		if p.OriginalSKU != m.SKU || p.SKU != m.RemoteSKU || p.Active == nil || *p.Active != 1 {
			return ErrIdentity
		}
		before, states, err := mappedSellerStock(p, m.Warehouse, m.InventoryType)
		if err != nil {
			return &syncing.DeferredError{Reason: "TIKI_REMOTE_HOLDS_OR_SCOPE_CHANGED", RetryAfter: 30 * time.Second}
		}
		result.RemoteBefore, result.RemoteBeforeKnown, result.RemoteStatesBefore = before, true, states
		if req.Repair && (req.ExpectedRemoteRevision == 0 || req.ExpectedRemoteRevision != stockRevision(p, m.Warehouse, before)) {
			return ErrConflict
		}
		rows, err := tx.Query(ctx, `SELECT id::text,generation,remote_product_id,remote_sku,warehouse_id,target FROM tiki_inventory_write_intents WHERE listing_id=$1::uuid AND state IN ('sending','unknown')`, req.ListingID)
		if err != nil {
			return err
		}
		type pending struct {
			id                      string
			generation              int64
			product, sku, warehouse string
			target                  int64
		}
		pendingWrites := []pending{}
		for rows.Next() {
			var item pending
			if err := rows.Scan(&item.id, &item.generation, &item.product, &item.sku, &item.warehouse, &item.target); err != nil {
				rows.Close()
				return err
			}
			pendingWrites = append(pendingWrites, item)
		}
		rows.Close()
		if rows.Err() != nil {
			return rows.Err()
		}
		for _, item := range pendingWrites {
			if item.generation != m.Generation || item.product != m.Product || item.sku != m.RemoteSKU || item.warehouse != m.Warehouse || item.target != before {
				return &syncing.DeferredError{Reason: "TIKI_STOCK_OUTCOME_UNKNOWN", RetryAfter: time.Minute}
			}
			if _, err = conn.Exec(ctx, `UPDATE tiki_inventory_write_intents SET state='verified',observed_quantity=$2,safe_error_code=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, item.id, before); err != nil {
				return err
			}
		}
		if sent || state == "verified" {
			if before != req.Quantity {
				return &syncing.DeferredError{Reason: "TIKI_STOCK_OUTCOME_UNKNOWN", RetryAfter: time.Minute}
			}
		} else if before != req.Quantity {
			if before < req.Quantity {
				if err = a.safeIncrease(ctx, tx, m, req.ListingID, before); err != nil {
					return err
				}
			}
			if _, err = conn.Exec(ctx, `UPDATE tiki_inventory_write_intents SET state='sending',updated_at=clock_timestamp() WHERE id=$1::uuid`, id); err != nil {
				return err
			}
			sent = true
			body, _ := json.Marshal(map[string]any{"product_id": p.ProductID, "warehouse_quantities": []any{map[string]any{"warehouse_id": json.Number(m.Warehouse), "qty_available": req.Quantity}}})
			var ack struct {
				State string `json:"state"`
			}
			writeErr := a.client.request(ctx, http.MethodPut, "/integration/v2.1/products/updateSku", token, body, &ack)
			result.MutationAcknowledged = writeErr == nil && ack.State == "approved"
			after, readErr := a.client.product(ctx, token, m.Product, a.repo.cfg.ExpectedSellerID)
			if readErr != nil || after.OriginalSKU != p.OriginalSKU || after.SKU != p.SKU {
				return ErrIdentity
			}
			observed, afterStates, readErr := mappedSellerStock(after, m.Warehouse, m.InventoryType)
			if readErr != nil {
				return ErrConflict
			}
			result.Reported, result.RemoteAfterKnown, result.RemoteStatesAfter = observed, true, afterStates
			if observed != req.Quantity {
				return ErrConflict
			}
		} else {
			result.Reported, result.RemoteAfterKnown, result.RemoteStatesAfter = before, true, states
		}
		if !result.RemoteAfterKnown {
			result.Reported, result.RemoteAfterKnown, result.RemoteStatesAfter = before, true, states
		}
		result.Accepted, result.VerificationStatus, result.VerifiedAt = true, "VERIFIED", time.Now()
		if _, err = tx.Exec(ctx, `UPDATE tiki_listing_metadata SET stock_baseline=$2,stock_baseline_at=clock_timestamp(),observed_at=clock_timestamp() WHERE listing_id=$1::uuid`, req.ListingID, result.Reported); err != nil {
			return err
		}
		return nil
	})
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err == nil {
		_, err = conn.Exec(finish, `UPDATE tiki_inventory_write_intents SET state='verified',observed_quantity=$2,safe_error_code=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, id, result.Reported)
		return result, err
	}
	code := "TIKI_STOCK_PRECONDITION_FAILED"
	var deferred *syncing.DeferredError
	var superseded *syncing.SupersededError
	if errors.As(err, &deferred) {
		code = deferred.Reason
	}
	if errors.As(err, &superseded) {
		code = "TIKI_ALLOCATION_SUPERSEDED"
	}
	if sent {
		code = "TIKI_STOCK_OUTCOME_UNKNOWN"
		_, _ = conn.Exec(finish, `UPDATE tiki_inventory_write_intents SET state='unknown',safe_error_code=$2,updated_at=clock_timestamp() WHERE id=$1::uuid AND state<>'verified'`, id, code)
	}
	result.Accepted = false
	result.VerificationStatus = "BLOCKED"
	result.EvidenceErrorCode = code
	result.VerifiedAt = time.Time{}
	if deferred != nil || superseded != nil {
		return result, err
	}
	return result, &syncing.RefusedError{Channel: "tiki", Reason: code}
}

func (a *InventoryAdapter) safeIncrease(ctx context.Context, tx pgx.Tx, m inventoryMapping, listing string, before int64) error {
	if !a.repo.cfg.OrderImportEnabled || !a.repo.cfg.QueueConsumeEnabled {
		return &syncing.DeferredError{Reason: "TIKI_FRESH_ORDER_INTAKE_REQUIRED", RetryAfter: time.Minute}
	}
	var ready bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tiki_order_queues q JOIN tiki_connections t ON t.channel_id=q.channel_id
 WHERE q.channel_id=$1::uuid AND q.generation=$2 AND q.generation=t.generation AND q.credential_fingerprint=t.credential_fingerprint AND q.seller_sid=t.sid
 AND q.enabled AND q.consume_events AND q.safe_error_code IS NULL AND q.last_pull_at>clock_timestamp()-interval '2 minutes' AND q.orders_read_verified_at IS NOT NULL)
 AND NOT EXISTS(SELECT 1 FROM tiki_order_receipts WHERE channel_id=$1::uuid AND state<>'processed')
 AND NOT EXISTS(SELECT 1 FROM tiki_order_batches WHERE channel_id=$1::uuid AND event_count>0 AND ack_state<>'acknowledged')
 AND NOT EXISTS(SELECT 1 FROM tiki_order_backfills WHERE channel_id=$1::uuid AND state<>'completed')
 AND EXISTS(SELECT 1 FROM tiki_listing_metadata m WHERE m.listing_id=$3::uuid AND m.stock_baseline IS NOT NULL
 AND (m.stock_baseline<=$4 OR (SELECT COALESCE(sum((line->>'quantity')::bigint),0) FROM inbound_order_events e
 CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.payload->'lines','[]'::jsonb)) line
 WHERE e.channel_id=$1::uuid AND e.event_type='created' AND e.status='processed' AND e.created_at>=m.stock_baseline_at AND line->>'external_variant_id'=m.remote_product_id)>=m.stock_baseline-$4))`, m.Channel, m.Generation, listing, before).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return &syncing.DeferredError{Reason: "TIKI_ORDER_BACKLOG_OR_UNACCOUNTED_DECREASE", RetryAfter: 30 * time.Second}
	}
	return nil
}

var _ syncing.Deliverer = (*InventoryAdapter)(nil)
var _ syncing.StockReader = (*InventoryAdapter)(nil)
var _ syncing.RepairCapability = (*InventoryAdapter)(nil)
