package lazada

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type priceIntent struct {
	id, channel, variant, item, sku, sellerSKU, amount string
	revision                                           int64
	reconcile                                          bool
}

// A crash after claiming a job must only cause a readback, never a second POST.
func (p *ProductPublisher) stepPrice(ctx context.Context) (bool, error) {
	if !p.RuntimeAvailable() || !p.Config.WriteEnabled {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	var j priceIntent
	err := p.Pool.QueryRow(ctx, `WITH candidate AS (
 SELECT j.id,j.state FROM channel_price_sync_jobs j JOIN channels c ON c.id=j.channel_id
 WHERE c.code='lazada' AND (j.state='queued' OR j.state='sending' AND j.updated_at<clock_timestamp()-interval '2 minutes')
 ORDER BY j.created_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED
 )
 UPDATE channel_price_sync_jobs j SET state='sending',attempt_count=j.attempt_count+1,updated_at=clock_timestamp()
 FROM candidate k,channel_variant_price_audit a
 WHERE j.id=k.id AND a.id=j.audit_id
 RETURNING j.id::text,j.channel_id::text,j.variant_id::text,j.remote_product_id,j.remote_sku,j.seller_sku,
 a.desired_amount::text,j.revision,k.state='sending'`).Scan(&j.id, &j.channel, &j.variant, &j.item, &j.sku, &j.sellerSKU, &j.amount, &j.revision, &j.reconcile)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	j.amount = strings.TrimSuffix(j.amount, ".0000")
	ctx = writegate.Bind(ctx, p.Pool, writegate.Target{ChannelID: j.channel, VariantID: j.variant})
	state, code, observed := p.deliverPrice(ctx, j)
	finish, cancelFinish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelFinish()
	_, err = p.Pool.Exec(finish, `WITH completed AS (
 UPDATE channel_price_sync_jobs SET state=$2,safe_error_code=NULLIF($3,''),observed_amount=NULLIF($4,'')::numeric,updated_at=clock_timestamp()
 WHERE id=$1::uuid AND state='sending' RETURNING channel_id,variant_id,revision
 )
 UPDATE channel_variant_prices p SET sync_state=CASE WHEN $2='verified' THEN 'verified' ELSE 'blocked' END,
 last_error_code=NULLIF($3,''),last_verified_amount=CASE WHEN $2='verified' THEN p.desired_amount ELSE p.last_verified_amount END,
 last_verified_at=CASE WHEN $2='verified' THEN clock_timestamp() ELSE p.last_verified_at END,updated_at=clock_timestamp()
 FROM completed j WHERE p.channel_id=j.channel_id AND p.variant_id=j.variant_id AND p.revision=j.revision`, j.id, state, code, observed)
	return true, err
}

func (p *ProductPublisher) currentPriceIntent(ctx context.Context, j priceIntent) bool {
	var current bool
	err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM channel_price_sync_jobs j
 JOIN channel_variant_prices cp ON cp.channel_id=j.channel_id AND cp.variant_id=j.variant_id AND cp.revision=j.revision
 JOIN channels c ON c.id=j.channel_id AND c.status='connected' AND c.environment='production' AND c.code='lazada'
 JOIN lazada_connections lc ON lc.channel_id=c.id AND lc.shop_id=c.shop_id AND lc.seller_id=j.seller_id
 JOIN channel_listings l ON l.channel_id=c.id AND l.variant_id=j.variant_id
 JOIN product_variants v ON v.id=l.variant_id AND v.is_active
 JOIN products p ON p.id=v.product_id AND p.id=cp.product_id AND p.is_active AND p.currency='VND'
 WHERE j.id=$1::uuid AND j.state='sending' AND lc.status='connected' AND lc.generation=j.connection_generation
 AND lc.seller_model='standard' AND cp.currency='VND' AND cp.desired_amount=$2::numeric
 AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
 AND l.external_product_id=j.remote_product_id AND l.external_variant_id=j.remote_sku AND l.external_sku=j.seller_sku)`, j.id, j.amount).Scan(&current)
	return err == nil && current && writegate.CheckContext(ctx) == nil
}

func (p *ProductPublisher) deliverPrice(ctx context.Context, j priceIntent) (string, string, string) {
	if !validRemoteItemID(j.item) || !validRemoteItemID(j.sku) || !validSellerSKU(j.sellerSKU) || !validChannelPrice(j.amount) || !p.currentPriceIntent(ctx, j) {
		return "superseded", "LAZADA_PRICE_INTENT_STALE", ""
	}
	token, err := p.Repo.AccessToken(ctx, j.channel, p.Client)
	if err != nil {
		return "failed", "LAZADA_PRICE_CONNECTION_REQUIRED", ""
	}
	read := func() (string, error) {
		detail, err := p.Client.GetProduct(ctx, token, j.item)
		if err != nil {
			return "", err
		}
		return observedPrice(detail, j)
	}
	before, err := read()
	if err != nil {
		if j.reconcile {
			return "unknown", "LAZADA_PRICE_OUTCOME_UNKNOWN", ""
		}
		return "failed", "LAZADA_PRICE_READ_FAILED", ""
	}
	if sameMoney(before, j.amount) {
		return "verified", "", before
	}
	if j.reconcile {
		return "failed", "LAZADA_PRICE_DRIFT", before
	}
	if !p.currentPriceIntent(ctx, j) {
		return "superseded", "LAZADA_PRICE_INTENT_STALE", before
	}
	// Only the list price belongs to this command. Omit stock, campaign and package fields.
	sku := map[string]string{"ItemId": j.item, "SkuId": j.sku, "SellerSku": j.sellerSKU, "Price": j.amount}
	payload := map[string]any{"Request": map[string]any{"Product": map[string]any{"Skus": map[string]any{"Sku": []any{sku}}}}}
	var ack struct{}
	sendErr := p.Client.productWrite(ctx, "/product/price_quantity/update", token, payload, &ack)
	after, err := read()
	if err == nil && sameMoney(after, j.amount) {
		return "verified", "", after
	}
	if sendErr != nil && productWriteRejected(sendErr) {
		var apiErr *APIError
		if errors.As(sendErr, &apiErr) {
			switch apiErr.Code {
			case "InsufficientPermission", "PermissionDenied", "IllegalAccessToken", "InvalidAccessToken":
				return "failed", "LAZADA_PRICE_CONNECTION_REQUIRED", after
			}
		}
		return "failed", "LAZADA_PRICE_REJECTED", after
	}
	return "unknown", "LAZADA_PRICE_OUTCOME_UNKNOWN", after
}

func observedPrice(detail remoteProductDetail, j priceIntent) (string, error) {
	if detail.itemID() != j.item {
		return "", ErrRemote
	}
	var value string
	for _, sku := range detail.SKUs {
		if sku.id() != j.sku {
			continue
		}
		if sku.sellerSKU() != j.sellerSKU || value != "" || sku.Price.Value == "" {
			return "", ErrRemote
		}
		value = sku.Price.Value
	}
	if !validChannelPrice(value) {
		return "", ErrRemote
	}
	return value, nil
}
