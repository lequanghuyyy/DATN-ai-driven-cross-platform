package onboarding

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func handoffOwnershipInstalled(ctx context.Context, tx pgx.Tx) (bool, error) {
	var yes bool
	e := tx.QueryRow(ctx, `SELECT to_regclass('onboarding_order_scope_ownership') IS NOT NULL`).Scan(&yes)
	return yes, e
}
func (s *OrderIntake) ApprovedListingTx(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	installed, e := handoffOwnershipInstalled(ctx, tx)
	if e != nil || !installed {
		return false, e
	}
	var okay bool
	e = tx.QueryRow(ctx, `SELECT onboarding_order_effect_allowed(l.channel_id,l.variant_id) FROM channel_listings l WHERE l.id=$1::uuid`, id).Scan(&okay)
	return okay, e
}
func handoffOwnedEvent(ctx context.Context, tx pgx.Tx, event orders.CanonicalOrderEvent, core string) (bool, error) {
	installed, e := handoffOwnershipInstalled(ctx, tx)
	if e != nil || !installed {
		return false, e
	}
	if event.Source != "polling" && event.Source != "webhook" || len(event.Lines) == 0 {
		return false, nil
	}
	for _, line := range event.Lines {
		if line.ExternalLineID == "" || line.ExternalVariantID == "" {
			return false, nil
		}
		var since time.Time
		var allowed bool
		e = tx.QueryRow(ctx, `SELECT o.created_at,onboarding_order_effect_allowed(l.channel_id,l.variant_id) FROM onboarding_order_scope_ownership o JOIN channel_listings l ON l.id=o.listing_id JOIN channels c ON c.id=l.channel_id
 WHERE c.shop_id=$1::uuid AND c.id=$2::uuid AND l.external_variant_id=$3 AND ($4='' OR l.external_product_id=$4) AND listing_identity_verified(l.id)`, event.ShopID, event.ChannelID, line.ExternalVariantID, line.ExternalProductID).Scan(&since, &allowed)
		if e == pgx.ErrNoRows {
			return false, nil
		}
		if e != nil {
			return false, e
		}
		if !allowed {
			return false, nil
		}
		if core == "" {
			if event.EventType != orders.InboundCreated || event.ExternalCreatedAt == nil || event.ExternalCreatedAt.Before(since) || !contains([]string{"pending", "processing", "on-hold", "ready_to_ship", "pending_payment", "unfulfilled"}, event.ExternalStatus) {
				return false, nil
			}
		}
	}
	return true, nil
}
