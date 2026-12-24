package writegate

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// A native job is minted only by the enqueue trigger, for a confirmed CREATE
// without a local or scanned match. Older jobs must pass the ordinary gate.
func BindDraft(ctx context.Context, job string) (context.Context, error) {
	b, ok := ctx.Value(contextKey{}).(binding)
	if !ok || b.blocked || job == "" || b.target.ProductID == "" || b.target.ChannelID == "" {
		return ctx, ErrBlocked
	}
	var native bool
	err := b.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM onboarding_native_draft_jobs
 WHERE job_id=$1::uuid AND channel_id=$2::uuid AND product_id=$3::uuid AND verified_at IS NULL)`, job, b.target.ChannelID, b.target.ProductID).Scan(&native)
	if err != nil || !native {
		return ctx, err
	}
	b.draft = job
	return context.WithValue(ctx, contextKey{}, b), nil
}

func FirstDraft(ctx context.Context) bool {
	b, _ := ctx.Value(contextKey{}).(binding)
	return b.draft != ""
}

// Only for the Lazada image-upload endpoint. Does not confer a listing grant.
func BindImageUpload(ctx context.Context, db Queryer, channel, product string) context.Context {
	ctx = Bind(ctx, db, Target{ChannelID: channel, ProductID: product})
	b := ctx.Value(contextKey{}).(binding)
	b.images = true
	return context.WithValue(ctx, contextKey{}, b)
}

func checkDraft(ctx context.Context, b binding) error {
	t := b.target
	if t.ListingID != "" || t.VariantID != "" {
		return ErrBlocked
	}
	var allowed bool
	var err error
	if b.images {
		err = b.db.QueryRow(ctx, `SELECT onboarding_product_write_allowed($1,$2) OR onboarding_first_draft($1,$2)`, t.ChannelID, t.ProductID).Scan(&allowed)
	} else {
		err = b.db.QueryRow(ctx, `SELECT onboarding_draft_job_valid($1,$2,$3)`, t.ChannelID, t.ProductID, b.draft).Scan(&allowed)
	}
	if err != nil {
		return err
	}
	if !allowed {
		return ErrBlocked
	}
	return nil
}

// BeginVerification must run in the same transaction as the exact listing
// inserts and FinishVerification. Lock the product and reject a stale readback.
func BeginVerification(ctx context.Context, tx pgx.Tx) error {
	if !FirstDraft(ctx) {
		return nil
	}
	b := ctx.Value(contextKey{}).(binding)
	b.db = tx
	if _, err := tx.Exec(ctx, `SELECT id FROM products WHERE id=$1::uuid FOR UPDATE`, b.target.ProductID); err != nil {
		return err
	}
	// Do not let a concurrently imported mapping slip in between the check and insert.
	if _, err := tx.Exec(ctx, `SELECT id FROM product_variants WHERE product_id=$1::uuid ORDER BY id FOR UPDATE`, b.target.ProductID); err != nil {
		return err
	}
	return checkDraft(ctx, b)
}

// Bind the receipt to the exact remote identities, not to SKU text alone.
// Explicit AI03 states and cutover fences always take precedence.
func FinishVerification(ctx context.Context, tx pgx.Tx) error {
	if !FirstDraft(ctx) {
		return nil
	}
	b := ctx.Value(contextKey{}).(binding)
	t := b.target
	tag, err := tx.Exec(ctx, `INSERT INTO onboarding_native_listings(listing_id,job_id,variant_id,external_sku,external_product_id,external_variant_id)
 SELECT l.id,$3::uuid,v.id,l.external_sku,l.external_product_id,l.external_variant_id
 FROM product_variants v JOIN channel_listings l ON l.variant_id=v.id
 WHERE v.product_id=$2::uuid AND l.channel_id=$1::uuid AND publication_selected($1,v.product_id,v.id) AND l.external_sku=v.sku AND l.external_verified_at IS NOT NULL
 AND NOT l.listed AND l.allocation_state='excluded' AND l.target_quantity IS NULL
 AND l.external_product_id<>'' AND l.external_variant_id<>''`, t.ChannelID, t.ProductID, b.draft)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrBlocked
	}
	tag, err = tx.Exec(ctx, `UPDATE onboarding_native_draft_jobs SET verified_at=clock_timestamp()
 WHERE job_id=$1::uuid AND verified_at IS NULL AND generation=onboarding_current_generation(channel_id)
 AND account_key=onboarding_current_account(channel_id)
 AND $2::bigint=(SELECT count(*) FROM product_variants WHERE product_id=$3::uuid AND publication_selected($4,product_id,id))`, b.draft, tag.RowsAffected(), t.ProductID, t.ChannelID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrBlocked
	}
	return Check(ctx, tx, t)
}
