package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

func visibilityOperation(op string) bool { return op == "deactivate" || op == "reactivate" }

func checkVisibility(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, job PublishJob) error {
	var valid bool
	err := db.QueryRow(ctx, `SELECT EXISTS (
 SELECT 1 FROM lazada_product_publications p
 JOIN products core ON core.id=p.product_id
 JOIN lazada_connections lc ON lc.channel_id=p.channel_id
 WHERE p.channel_id=$1 AND p.product_id=$2 AND p.remote_item_id=$3
 AND lc.status='connected' AND lc.capabilities @> '{"products_write":true,"inventory_write":true}'
 AND core.shopify_sync_version=$4 AND core.is_active AND core.status='active'
 AND onboarding_product_write_allowed(p.channel_id,p.product_id)
 AND p.mapping_state='mapped' AND p.expected_sku_count>0 AND p.expected_sku_count=p.verified_sku_count
 AND p.expected_sku_count=(SELECT count(*) FROM product_variants WHERE product_id=p.product_id AND publication_selected(p.channel_id,p.product_id,id))
 AND (($5='deactivate' AND p.state='live') OR ($5='reactivate' AND p.state='inactive'
 AND p.price_state='verified' AND p.product_version=$4
 AND EXISTS(SELECT 1 FROM lazada_product_publish_jobs j WHERE j.channel_id=p.channel_id AND j.product_id=p.product_id
 AND j.remote_item_id=p.remote_item_id AND j.operation='deactivate' AND j.state='inactive' AND j.verified_at IS NOT NULL)))
 AND NOT EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id=p.product_id AND publication_selected(p.channel_id,p.product_id,v.id) AND NOT EXISTS (
 SELECT 1 FROM channel_listings l WHERE l.variant_id=v.id AND l.channel_id=p.channel_id AND v.is_active
 AND l.external_product_id=p.remote_item_id AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
 AND l.external_sku=v.sku AND l.quantity_basis='ats' AND l.listed=($5='deactivate')
 AND EXISTS(SELECT 1 FROM jsonb_array_elements(p.remote_skus) s WHERE s->>'seller_sku'=l.external_sku AND s->>'remote_sku_id'=l.external_variant_id)))
 )`, job.ChannelID, job.ProductID, job.RemoteItemID, job.ProductVersion, job.Operation).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return ErrListingConflict
	}
	return nil
}

func matchesVisibilityTarget(pub publicationRecord, remote remoteProductDetail) bool {
	ids := pub.skuIDs()
	if !validRemoteItemID(pub.RemoteItemID) || remote.itemID() != pub.RemoteItemID || len(ids) != pub.ExpectedSKUs || len(ids) == 0 || len(remote.SKUs) != len(ids) {
		return false
	}
	for _, sku := range remote.SKUs {
		if !validRemoteItemID(sku.id()) || ids[sku.sellerSKU()] != sku.id() {
			return false
		}
		delete(ids, sku.sellerSKU())
	}
	return len(ids) == 0
}

func (c *Client) changeVisibility(ctx context.Context, token, op string, product remoteProductDetail) error {
	id := product.itemID()
	if !validRemoteItemID(id) {
		return ErrListingConflict
	}
	var response struct{}
	if op == "deactivate" {
		body := "<Request><Product><ItemId>" + id + "</ItemId></Product></Request>"
		return c.call(ctx, c.apiBase, http.MethodPost, "/product/deactivate", token, url.Values{"apiRequestBody": {body}}, &response)
	}
	if op != "reactivate" || len(product.SKUs) == 0 {
		return ErrPublishPayload
	}
	skus := make([]map[string]string, 0, len(product.SKUs))
	for _, sku := range product.SKUs {
		if !validRemoteItemID(sku.id()) {
			return ErrListingConflict
		}
		skus = append(skus, map[string]string{"SkuId": sku.id(), "Status": "active"})
	}
	payload := map[string]any{"Request": map[string]any{"Product": map[string]any{"ItemId": id, "Skus": map[string]any{"Sku": skus}}}}
	return c.productWrite(ctx, "/product/update", token, payload, &response)
}

func (p *ProductPublisher) processVisibility(ctx context.Context, job PublishJob) error {
	block := func(code string) error { return p.failJob(ctx, job, "blocked", code, code) }
	wait := func(code string) error { return p.retryJob(ctx, job, "queued", code, 10*time.Second, code) }
	if !p.Config.WriteEnabled || !p.Config.InventoryWriteEnabled {
		return block("LAZADA_PRODUCT_WRITES_DISABLED")
	}
	if time.Since(job.CreatedAt) > 30*time.Minute {
		return block("VISIBILITY_TIMEOUT")
	}
	if err := checkVisibility(ctx, p.Pool, job); err != nil {
		if errors.Is(err, ErrListingConflict) {
			return block("LAZADA_LISTING_CONFLICT")
		}
		return err
	}
	pub, err := p.publicationRow(ctx, job.ChannelID, job.ProductID)
	if err != nil {
		return err
	}
	hide := job.Operation == "deactivate"
	if hide && job.LastErrorCode == "ALLOCATION_REBALANCING" {
		ready, err := syncing.ProductAllocationWithdrawalReady(ctx, p.Pool, job.ChannelID, job.ProductID)
		if err != nil {
			return err
		}
		if !ready && job.AttemptCount%6 != 0 {
			return wait("ALLOCATION_REBALANCING")
		}
	}
	token, _, err := p.accessToken(ctx, job.ChannelID)
	if err != nil {
		return block("LAZADA_NOT_CONNECTED")
	}
	var raw json.RawMessage
	err = p.Client.Get(ctx, "/product/item/get", token, url.Values{"item_id": {job.RemoteItemID}}, &raw)
	if err != nil {
		return wait(publishAPIErrorCode(err))
	}
	var result struct{ Data remoteProductDetail }
	var inventory stockResponse
	if json.Unmarshal(raw, &result) != nil || json.Unmarshal(raw, &inventory) != nil {
		return block("STOCK_MODEL_OR_QUANTITY_UNVERIFIED")
	}
	remote := result.Data
	if !matchesVisibilityTarget(pub, remote) {
		return block("SKU_MAPPING_CONFLICT")
	}
	state, _ := remoteProductState(remote.Status, remote.subStatus(), pub.QCStatus)
	if state == "qc_rejected" {
		return block("QC_REJECTED")
	}
	if state == "qc_pending" || state == "" {
		return wait("QC_PENDING")
	}
	connection, err := p.Repo.StatusForChannel(ctx, job.ChannelID)
	if err != nil {
		return err
	}
	if connection == nil || connection.Status != "connected" {
		return block("LAZADA_NOT_CONNECTED")
	}
	managed := managesDropshipping(p.Config, job.ChannelID, connection.AccessOnly)
	var baseline map[string]int64
	multi, zero := visibilityStock(inventory.Data.SKUs)
	if managed && !hide {
		baseline = make(map[string]int64, len(inventory.Data.SKUs))
		for _, sku := range inventory.Data.SKUs {
			q, ok := sku.dropshippingQuantity()
			if !ok || !validRemoteItemID(string(sku.ID)) {
				return block("LAZADA_WAREHOUSE_UNVERIFIED")
			}
			baseline[string(sku.ID)] = q
		}
		if len(baseline) != pub.ExpectedSKUs {
			return block("SKU_MAPPING_CONFLICT")
		}
		if state != "live" {
			safe, err := p.canResumeWarehouse(ctx, job, baseline)
			if err != nil {
				return err
			}
			if !safe {
				return block("LAZADA_WAREHOUSE_OVER_ALLOCATED")
			}
		}
	} else if !hide && !zero {
		return block("LAZADA_STOCK_RECONCILIATION_REQUIRED")
	}
	if !managed && !hide && multi {
		return block("LAZADA_MULTI_WAREHOUSE_UNSUPPORTED")
	}
	// Never adjust individual warehouses through the single-warehouse stock adapter.
	if hide && !managed && !multi && state != "inactive" {
		ready, err := syncing.RequestProductAllocationWithdrawal(ctx, p.Pool, job.ChannelID, job.ProductID, job.ID)
		if err != nil {
			return err
		}
		if ready {
			ready, err = syncing.ProductAllocationWithdrawalReady(ctx, p.Pool, job.ChannelID, job.ProductID)
		}
		if err != nil {
			return err
		}
		if !ready {
			return wait("ALLOCATION_REBALANCING")
		}
	}
	if hide && !managed && !multi && state == "live" && !zero {
		return block("LAZADA_STOCK_RECONCILIATION_REQUIRED")
	}
	if (hide && state == "inactive") || (!hide && state == "live") {
		if !hide {
			for _, sku := range remote.SKUs {
				if sku.status() != "" {
					if actual, _ := remoteProductState(sku.status(), "", ""); actual != "live" {
						return wait("VISIBILITY_VERIFYING")
					}
				}
			}
		}
		return p.processLive(ctx, job, pub, remote, baseline)
	}
	// A previous POST may have succeeded even if its response was lost.
	if job.SubmittedAt != nil {
		return wait("VISIBILITY_VERIFYING")
	}
	tag, err := p.Pool.Exec(ctx, `UPDATE lazada_product_publish_jobs SET submitted_at=clock_timestamp()
 WHERE id=$1 AND attempt_count=$2 AND lease_until>clock_timestamp() AND submitted_at IS NULL AND state='creating'`, job.ID, job.AttemptCount)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrPublishBusy
	}
	if err = p.Client.changeVisibility(ctx, token, job.Operation, remote); err != nil {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || (!apiErr.Retryable && apiErr.Code != "E0004") {
			return block(publishAPIErrorCode(err))
		}
	}
	return wait("VISIBILITY_VERIFYING")
}

// An inactive SKU may still have sellable stock. Reopening exposes it
// immediately, before the next allocation can run. Reserve room for other channels.
func (p *ProductPublisher) canResumeWarehouse(ctx context.Context, job PublishJob, baseline map[string]int64) (bool, error) {
	var safe bool
	err := p.Pool.QueryRow(ctx, `SELECT count(*)=$4 AND bool_and(
		($3::jsonb->>l.external_variant_id)::bigint BETWEEN 0 AND GREATEST(0,
		 b.on_hand::bigint-b.reserved-b.safety_buffer-COALESCE(pos.remaining_quota,0)-COALESCE(s.held_online,0)
		 -COALESCE((SELECT sum(GREATEST(o.target_quantity,o.reported_quantity,0))
		   FROM channel_listings o WHERE o.variant_id=l.variant_id AND o.channel_id<>l.channel_id AND o.listed),0)))
		FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		JOIN inventory_balances b ON b.variant_id=v.id
		LEFT JOIN variant_pos_allocations pos ON pos.variant_id=v.id
		LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
		WHERE l.channel_id=$1 AND v.product_id=$2 AND NOT l.listed AND $3::jsonb ? l.external_variant_id`,
		job.ChannelID, job.ProductID, baseline, len(baseline)).Scan(&safe)
	return safe, err
}

func visibilityStock(skus []stockSKU) (multi, zero bool) {
	zero = len(skus) > 0
	for _, sku := range skus {
		if len(sku.Warehouses) > 1 {
			multi = true
			for _, wh := range sku.Warehouses {
				if wh.Sellable == nil || *wh.Sellable != 0 {
					zero = false
				}
			}
			if len(sku.FBL) > 0 || len(sku.Campaigns) > 0 || sku.Sellable != nil && *sku.Sellable != 0 || sku.SellableAlt != nil && *sku.SellableAlt != 0 {
				zero = false
			}
			continue
		}
		// Inactive items still need a verified stock baseline before reactivation.
		q, ok := sku.sellableQuantity()
		if !ok || q != 0 {
			zero = false
		}
	}
	return multi, zero
}

// Only release local quotas after reading Inactive. No warehouse counts are added to Core.
func releaseHiddenListings(ctx context.Context, tx pgx.Tx, job PublishJob) error {
	rows, err := tx.Query(ctx, `SELECT v.id::text,v.sku FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
 WHERE l.channel_id=$1 AND v.product_id=$2 AND l.listed AND l.allocation_state IN ('participating','joining')
 ORDER BY v.id FOR UPDATE OF l`, job.ChannelID, job.ProductID)
	if err != nil {
		return err
	}
	type variant struct{ ID, SKU string }
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[variant])
	if err != nil {
		return err
	}
	for _, v := range items {
		// A confirmed hide retires an obsolete, Lazada-only plan that finished
		// all its writes but failed its final read. Keep unresolved writes paused.
		if _, err := tx.Exec(ctx, `UPDATE allocation_plans a SET status='superseded',execution_phase='blocked',
			finished_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE a.variant_id=$1 AND a.status='paused' AND a.plan_kind='reallocation'
			AND a.last_error LIKE 'FINAL_REMOTE_READ_UNVERIFIED:%'
			AND a.core_version < (SELECT version FROM inventory_balances WHERE variant_id=$1)
			AND EXISTS (SELECT 1 FROM allocation_plan_items i WHERE i.plan_id=a.id AND i.channel_id=$2)
			AND NOT EXISTS (SELECT 1 FROM allocation_plan_items i WHERE i.plan_id=a.id AND i.channel_id IS DISTINCT FROM $2)
			AND NOT EXISTS (SELECT 1 FROM allocation_execution_steps e WHERE e.plan_id=a.id AND e.status<>'verified')`, v.ID, job.ChannelID); err != nil {
			return err
		}
		if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{ChannelID: job.ChannelID, VariantID: v.ID, SKU: v.SKU, Operation: outbox.OpDelisted, Source: outbox.SourceChannel, CorrelationID: job.ID}); err != nil {
			return err
		}
	}
	return syncing.CompleteProductWithdrawal(ctx, tx, job.ChannelID, job.ProductID)
}
