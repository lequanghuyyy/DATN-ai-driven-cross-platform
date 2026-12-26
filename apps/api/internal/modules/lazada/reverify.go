package lazada

import (
	"context"
	"errors"
	"net/url"
	"slices"

	"github.com/jackc/pgx/v5"
)

var errRecheck = errors.New("Lazada native listing evidence changed or incomplete")

// The native receipt grants access to an entire product. Reject partial sets,
// including a sibling SKU outside the configured PA3 scope. Never infer a new
// listing from SKU text or use a stale mapping to switch sellers.
const recheckListingsSQL = `
SELECT j.job_id::text, j.generation, lc.generation, lc.seller_id,
 l.id::text, l.variant_id::text, m.id::text, l.external_product_id, l.external_variant_id, v.sku,
 l.target_quantity, b.version, a.current_revision, a.membership_revision,
 (lc.access_token_expires_at IS NULL AND lc.refresh_token_ciphertext IS NULL AND lc.refresh_token_expires_at IS NULL)
FROM onboarding_native_draft_jobs j
JOIN onboarding_native_listings n ON n.job_id=j.job_id
JOIN channel_listings l ON l.id=n.listing_id AND l.channel_id=j.channel_id AND l.variant_id=n.variant_id
JOIN channels c ON c.id=l.channel_id
JOIN lazada_connections lc ON lc.channel_id=c.id AND lc.shop_id=c.shop_id
JOIN onboarding_channel_controls ctl ON ctl.channel_id=c.id AND ctl.shop_id=c.shop_id
JOIN products p ON p.id=j.product_id
JOIN product_variants v ON v.id=n.variant_id AND v.product_id=p.id
JOIN inventory_balances b ON b.variant_id=v.id
JOIN variant_allocation_state a ON a.variant_id=v.id
JOIN variant_pos_allocations pa ON pa.variant_id=v.id
JOIN LATERAL (SELECT * FROM sales_mapping_versions sm WHERE sm.listing_id=l.id
 ORDER BY sm.recorded_at DESC,sm.id DESC LIMIT 1) m ON true
WHERE c.id=$1::uuid AND j.job_id=$2::uuid AND c.code='lazada' AND c.environment='production'
 AND c.status='connected' AND lc.status='connected' AND lc.country='vn'
 AND ctl.environment=c.environment AND ctl.account_key=j.account_key
 AND j.account_key=lc.seller_id||'|'||lc.country AND j.generation<lc.generation
 AND j.verified_at IS NOT NULL AND p.is_active AND p.status='active' AND v.is_active
 AND v.sku=ANY($3::text[]) AND v.sku<>'' AND n.external_sku=v.sku AND l.external_sku=v.sku
 AND l.external_product_id=n.external_product_id AND l.external_variant_id=n.external_variant_id
 AND l.external_product_id<>'' AND l.external_variant_id<>'' AND l.external_verified_at IS NOT NULL
 AND m.eligible AND m.shop_id=c.shop_id AND m.channel_id=c.id AND m.variant_id=v.id
 AND m.environment=c.environment AND m.generation=j.generation AND m.account_key=j.account_key
 AND m.external_sku=v.sku AND m.external_product_id=l.external_product_id AND m.external_variant_id=l.external_variant_id
 AND listing_identity_verified(l.id) AND l.listed AND l.allocation_state='participating'
 AND l.quantity_basis='ats' AND l.reported_at IS NOT NULL AND l.target_quantity>=0
 AND l.target_quantity=l.reported_quantity AND l.target_quantity=l.pushed_quantity
 AND l.target_version=b.version AND l.pushed_version=b.version AND a.core_version=b.version
 AND l.target_allocation_revision=a.current_revision AND l.pushed_allocation_revision=a.current_revision
 AND pa.transition_state='stable'
 AND EXISTS(SELECT FROM verified_stock_publications WHERE variant_id=v.id)
 AND EXISTS(SELECT FROM lazada_order_poll_checkpoints op WHERE op.channel_id=c.id
  AND op.last_error_code IS NULL AND op.last_success_at>=clock_timestamp()-interval '20 minutes')
 AND NOT EXISTS(SELECT FROM allocation_plans ap WHERE ap.variant_id=v.id AND ap.status IN ('applying','paused','blocked'))
 AND NOT EXISTS(SELECT FROM onboarding_cutover_write_fences f WHERE f.channel_id=c.id AND f.variant_id=v.id)
 AND NOT EXISTS(SELECT FROM onboarding_write_permissions w WHERE w.channel_id=c.id AND w.variant_id=v.id)
ORDER BY l.id`

type nativeEvidence struct {
	Job                                                     string
	Previous, Generation                                    int64
	Seller, Listing, Variant, Mapping, Item, RemoteSKU, SKU string
	Quantity, Core, Revision, Membership                    int64
	AccessOnly                                              bool
}

type rowReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func recheckRows(ctx context.Context, q rowReader, channel, job string, skus []string, lock bool) ([]nativeEvidence, error) {
	sql := recheckListingsSQL
	if lock {
		sql += " FOR UPDATE OF j,n,l,c,lc,ctl,p,v,b,a,pa"
	}
	rows, err := q.Query(ctx, sql, channel, job, skus)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[nativeEvidence])
}

// ReverifyNativeListings runs only after a successful order poll. No remote
// calls for current receipts. A credential rotation must not revive a draft,
// adopt another seller's catalog, or change a channel quantity.
func (r *Repository) ReverifyNativeListings(ctx context.Context, c *Client, channel string, skus []string) (int, error) {
	if len(skus) == 0 {
		return 0, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT j.job_id::text FROM onboarding_native_draft_jobs j
 JOIN lazada_connections lc ON lc.channel_id=j.channel_id
 WHERE j.channel_id=$1::uuid AND lc.status='connected' AND j.verified_at IS NOT NULL
 AND j.generation<lc.generation AND j.account_key=lc.seller_id||'|'||lc.country
 AND EXISTS(SELECT FROM onboarding_native_listings n WHERE n.job_id=j.job_id AND n.external_sku=ANY($2::text[]))
 ORDER BY j.job_id`, channel, skus)
	if err != nil {
		return 0, err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(jobs) == 0 {
		return 0, err
	}
	var count int
	var failures error
	for _, job := range jobs {
		n, err := r.reverifyProduct(ctx, c, channel, job, skus)
		count += n
		failures = errors.Join(failures, err)
	}
	return count, failures
}

func (r *Repository) reverifyProduct(ctx context.Context, c *Client, channel, job string, skus []string) (int, error) {
	before, err := recheckRows(ctx, r.pool, channel, job, skus, false)
	if err != nil {
		return 0, err
	}
	if len(before) == 0 {
		return 0, errRecheck
	}
	first := before[0]
	token, err := r.AccessToken(ctx, channel, c)
	if err != nil {
		return 0, err
	}
	var seller struct {
		Data struct {
			ID     remoteID `json:"seller_id"`
			Status string   `json:"status"`
		} `json:"data"`
	}
	if err = c.OnboardingGet(ctx, "/seller/get", token, nil, &seller); err != nil {
		return 0, err
	}
	if string(seller.Data.ID) != first.Seller || seller.Data.Status != "ACTIVE" {
		return 0, errRecheck
	}
	var item stockResponse
	if err = c.OnboardingGet(ctx, "/product/item/get", token, url.Values{"item_id": {first.Item}}, &item); err != nil {
		return 0, err
	}
	if !matchesReceipt(before, item, managesDropshipping(c.cfg, channel, first.AccessOnly)) {
		return 0, errRecheck
	}
	return r.commitRecheck(ctx, channel, job, skus, before)
}

func matchesReceipt(rows []nativeEvidence, item stockResponse, managed bool) bool {
	if len(rows) == 0 || len(rows) != len(item.Data.SKUs) {
		return false
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.RemoteSKU] || row.RemoteSKU == "" || row.SKU == "" || row.Item == "" {
			return false
		}
		seen[row.RemoteSKU] = true
		s, err := stockSnapshot(inventoryListing{ListingID: row.Listing, ItemID: row.Item, SKUID: row.RemoteSKU, ExternalSKU: row.SKU, ManagedDropshipping: managed}, item)
		if err != nil || s.Quantity != row.Quantity {
			return false
		}
	}
	return true
}

// Do not hold locks during HTTP. Recheck the exact snapshot under lock and
// advance the existing verified receipt and append-only sales history together.
func (r *Repository) commitRecheck(ctx context.Context, channel, job string, skus []string, before []nativeEvidence) (int, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.Background())
	now, err := recheckRows(ctx, tx, channel, job, skus, true)
	if err != nil {
		return 0, err
	}
	if len(now) == 0 || !slices.Equal(before, now) {
		return 0, errRecheck
	}
	tag, err := tx.Exec(ctx, `UPDATE onboarding_native_draft_jobs SET generation=$2,verified_at=clock_timestamp()
 WHERE job_id=$1::uuid AND verified_at IS NOT NULL AND generation=$3
 AND $4::bigint=(SELECT count(*) FROM onboarding_native_listings WHERE job_id=$1::uuid)
 AND $4::bigint=(SELECT count(*) FROM product_variants WHERE product_id=onboarding_native_draft_jobs.product_id AND publication_selected(onboarding_native_draft_jobs.channel_id,product_id,id))`,
		job, now[0].Generation, now[0].Previous, len(now))
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() != 1 {
		return 0, errRecheck
	}
	for _, row := range now {
		tag, err = tx.Exec(ctx, `INSERT INTO sales_mapping_versions
 (listing_id,shop_id,channel_id,variant_id,account_key,environment,generation,external_product_id,external_variant_id,external_sku,eligible)
 SELECT listing_id,shop_id,channel_id,variant_id,account_key,environment,$2,external_product_id,external_variant_id,external_sku,true
 FROM sales_mapping_versions WHERE id=$1::uuid AND onboarding_variant_write_allowed(channel_id,variant_id)
 AND onboarding_current_generation(channel_id)=$2 AND account_key=onboarding_current_account(channel_id)`, row.Mapping, row.Generation)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() != 1 {
			return 0, errRecheck
		}
	}
	return len(now), tx.Commit(ctx)
}
