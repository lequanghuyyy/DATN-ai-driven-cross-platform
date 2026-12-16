package onboarding

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"time"
)

// RecordWindow is an internal collector boundary, not a Seller attestation API.
// The caller must have native order-page and inventory readback evidence for
// this exact interval; neither catalog success nor a zero order count suffices.
func (s *SalesFeedService) RecordWindow(ctx context.Context, actor, shop string, w SalesWindow, digest string) error {
	if !sessionUUID.MatchString(w.MappingKey) || !sessionDigest.MatchString(digest) || !w.To.After(w.From) || w.To.Sub(w.From) > 2*time.Hour || (w.Quota != "available" && w.Quota != "exhausted" && w.Quota != "unknown") {
		return ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, shop, true); e != nil {
		return e
	}
	if e = s.recordWindowTx(ctx, tx, actor, shop, w, digest); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *SalesFeedService) recordWindowTx(ctx context.Context, tx pgx.Tx, actor, shop string, w SalesWindow, digest string) error {
	var channel, account, environment string
	var generation int64
	e := tx.QueryRow(ctx, `SELECT m.channel_id::text,m.account_key,m.environment,m.generation FROM sales_mapping_versions m WHERE m.id=$1::uuid AND m.shop_id=$2::uuid AND m.recorded_at<=$3 AND m.eligible AND NOT EXISTS(SELECT 1 FROM sales_mapping_versions n WHERE n.listing_id=m.listing_id AND (n.recorded_at,n.id)>(m.recorded_at,m.id))`, w.MappingKey, shop, w.From).Scan(&channel, &account, &environment, &generation)
	if e != nil {
		return ErrConnectionChanged
	}
	c, e := captureConnection(ctx, tx, shop, channel)
	if e != nil {
		return e
	}
	key, e := stableOrderKey(ctx, tx, c)
	if e != nil {
		return e
	}
	if key != account || c.Generation != generation || c.Environment != environment {
		return ErrConnectionChanged
	}
	_, e = tx.Exec(ctx, `INSERT INTO sales_observation_windows(mapping_key,covered_from,covered_to,quota_state,orders_complete,source_separated,evidence_digest) VALUES($1::uuid,$2,$3,$4,$5,$6,$7)`, w.MappingKey, w.From, w.To, w.Quota, w.OrdersComplete, w.Separated, digest)
	if e != nil {
		return e
	}
	return nil
}

func (s *SalesFeedService) Seal(ctx context.Context, actor string, q SalesQuery) (SalesFeed, error) {
	f, e := s.Export(ctx, actor, q)
	if e != nil {
		return f, e
	}
	if f.Phase != "final" {
		return SalesFeed{}, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return f, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, q.ShopID, true); e != nil {
		return f, e
	}
	body, e := json.Marshal(f)
	if e != nil {
		return f, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO sales_frozen_labels(shop_id,period_start,scope_digest,payload,digest) VALUES($1::uuid,$2,$3,$4::jsonb,$5) ON CONFLICT DO NOTHING`, q.ShopID, q.T, f.ScopeDigest, body, f.Digest)
	if e != nil {
		return f, e
	}
	if e = tx.QueryRow(ctx, `SELECT payload FROM sales_frozen_labels WHERE shop_id=$1::uuid AND period_start=$2 AND scope_digest=$3`, q.ShopID, q.T, f.ScopeDigest).Scan(&body); e != nil {
		return f, e
	}
	stored := SalesFeed{}
	if e = json.Unmarshal(body, &stored); e != nil {
		return f, e
	}
	if stored.Digest != f.Digest {
		return SalesFeed{}, ErrSessionConflict
	}
	return stored, tx.Commit(ctx)
}
