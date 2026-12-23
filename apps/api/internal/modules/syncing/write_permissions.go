package syncing

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

func pushWithPermission(ctx context.Context, pool *pgxpool.Pool, deliverer Deliverer, request PushRequest) (PushResult, error) {
	ctx = writegate.Bind(ctx, pool, writegate.Target{ChannelID: request.ChannelID, VariantID: request.VariantID, ListingID: request.ListingID})
	if err := writegate.CheckContext(ctx); err != nil {
		return PushResult{}, &RefusedError{Channel: request.ChannelCode, Reason: err.Error()}
	}
	return deliverer.Push(ctx, request)
}

func planWriteAllowed(ctx context.Context, pool *pgxpool.Pool, planID string) (bool, error) {
	var allowed bool
	e := pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM allocation_plans p JOIN onboarding_cutover_variant_claims c ON c.variant_id=p.variant_id WHERE p.id=$1::uuid) AND NOT EXISTS(SELECT 1 FROM allocation_plan_items i JOIN channel_listings l ON l.id=i.listing_id
 WHERE i.plan_id=$1::uuid AND NOT onboarding_variant_write_allowed(l.channel_id,l.variant_id))`, planID).Scan(&allowed)
	return allowed, e
}
