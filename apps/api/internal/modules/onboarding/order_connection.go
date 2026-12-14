package onboarding

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Live ingress accepts the same connected/syncing channel states as Core. This
// helper is deliberately separate from the strict connected-only scan fence.
func captureOrderIngressConnection(ctx context.Context, tx pgx.Tx, shop, channel string) (connectionSnapshot, error) {
	c := connectionSnapshot{ChannelID: channel}
	var actual, status string
	e := tx.QueryRow(ctx, `SELECT shop_id::text,code,environment,status FROM channels WHERE id=$1::uuid`, channel).Scan(&actual, &c.Platform, &c.Environment, &status)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrSessionForbidden
	}
	if e != nil {
		return c, e
	}
	if actual != shop {
		return c, ErrSessionForbidden
	}
	if status != "connected" && status != "syncing" {
		return c, ErrConnectionChanged
	}
	switch c.Platform {
	case "shopify":
		e = tx.QueryRow(ctx, `SELECT generation,shop_gid FROM shopify_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND uninstalled_at IS NULL FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	case "woocommerce":
		e = tx.QueryRow(ctx, `SELECT generation,store_origin FROM woocommerce_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND connection_status='connected' FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	case "lazada":
		e = tx.QueryRow(ctx, `SELECT generation,seller_id||'|'||country FROM lazada_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND status='connected' FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	case "tiki":
		e = tx.QueryRow(ctx, `SELECT generation,seller_id FROM tiki_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND status='connected' FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	default:
		return c, ErrSessionInvalid
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrConnectionChanged
	}
	if e != nil {
		return c, connectionLockError(e)
	}
	var platform, environment string
	e = tx.QueryRow(ctx, `SELECT shop_id::text,code,environment,status FROM channels WHERE id=$1::uuid FOR SHARE NOWAIT`, channel).Scan(&actual, &platform, &environment, &status)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrConnectionChanged
	}
	if e != nil {
		return c, connectionLockError(e)
	}
	if actual != shop {
		return c, ErrSessionForbidden
	}
	if platform != c.Platform || environment != c.Environment || status != "connected" && status != "syncing" {
		return c, ErrConnectionChanged
	}
	return c, nil
}

func stableOrderKey(ctx context.Context, tx pgx.Tx, c connectionSnapshot) (string, error) {
	var key string
	var e error
	switch c.Platform {
	case "shopify":
		e = tx.QueryRow(ctx, `SELECT shop_gid FROM shopify_connections WHERE channel_id=$1::uuid`, c.ChannelID).Scan(&key)
	case "woocommerce":
		e = tx.QueryRow(ctx, `SELECT store_origin FROM woocommerce_connections WHERE channel_id=$1::uuid`, c.ChannelID).Scan(&key)
	case "lazada":
		e = tx.QueryRow(ctx, `SELECT seller_id||'|'||country FROM lazada_connections WHERE channel_id=$1::uuid`, c.ChannelID).Scan(&key)
	case "tiki":
		e = tx.QueryRow(ctx, `SELECT seller_id FROM tiki_connections WHERE channel_id=$1::uuid`, c.ChannelID).Scan(&key)
	default:
		e = ErrSessionInvalid
	}
	return key, e
}

func coreAccountReason(ctx context.Context, tx pgx.Tx, account, core string, d OrderDelivery) (string, error) {
	var present, matched bool
	e := tx.QueryRow(ctx, `SELECT e.core_order_id IS NOT NULL,COALESCE(e.shop_id=a.shop_id AND e.channel_id=a.channel_id
 AND e.platform=a.platform AND e.environment=a.environment AND e.account_key=a.account_key
 AND e.external_order_id=$3 AND e.connection_generation<=$4,false)
 FROM external_order_accounts a LEFT JOIN order_account_evidence e ON e.core_order_id=$2::uuid WHERE a.id=$1::uuid`, account, core, d.Order.ExternalOrderID, d.Generation).Scan(&present, &matched)
	if e != nil {
		return "", e
	}
	if !present {
		return "CORE_ACCOUNT_UNVERIFIED", nil
	}
	if !matched {
		return "CORE_ACCOUNT_MISMATCH", nil
	}
	return "", nil
}
