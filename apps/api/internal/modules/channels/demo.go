package channels

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Demo shop, two simulated channels and their SKU mappings.
//
// It lives here rather than in a Node script because it has to run in CI and in the dbtools
// image, where there is no npm. It writes NO stock, on purpose: the catalogue seed owns
// balances and refuses to restore a quantity a previous run already sold. Creating listings
// without touching stock is what lets a reviewer set up the Sync Center without quietly
// un-selling somebody's demo sale.
var ErrDemoRefused = errors.New("demo channels are disabled outside development/test")

const demoShopID = "10000000-0000-4000-8000-0000000000f1"

type demoChannel struct {
	id          string
	code        string
	name        string
	kind        string
	environment string
	status      string
}

var demoChannels = []demoChannel{
	{"30000000-0000-4000-8000-000000000001", "shop-a", "Simulator A", "marketplace", "simulated", "connected"},
	{"30000000-0000-4000-8000-000000000002", "shop-b", "Simulator B", "marketplace", "simulated", "connected"},
}

var demoListings = []struct {
	channelID string
	variantID string
}{
	{"30000000-0000-4000-8000-000000000001", "20000000-0000-4000-8000-000000000001"},
	{"30000000-0000-4000-8000-000000000001", "20000000-0000-4000-8000-000000000002"},
	{"30000000-0000-4000-8000-000000000002", "20000000-0000-4000-8000-000000000001"},
	{"30000000-0000-4000-8000-000000000002", "20000000-0000-4000-8000-000000000003"},
}

// SeedDemo adds missing simulator listings without taking over existing mappings.
//
// Idempotent by (shop, code) and (channel, variant), so it is safe to re-run against a
// database that already has real mappings. It deliberately does NOT touch pushed_version,
// pushed_on_hand or reported_on_hand: those are what the reconciliation compares, and
// re-seeding them to a tidy value would destroy the drift a reviewer came to look at.
func SeedDemo(ctx context.Context, pool *pgxpool.Pool, environment string) (string, error) {
	if environment != "development" && environment != "test" {
		return "", ErrDemoRefused
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(ctx,
		`INSERT INTO shops (id, name, currency) VALUES ($1, $2, 'VND')
		 ON CONFLICT (id) DO NOTHING`, demoShopID, "Demo Shop"); err != nil {
		return "", err
	}
	for _, channel := range demoChannels {
		if _, err := tx.Exec(ctx,
			`INSERT INTO channels (id, shop_id, code, name, type, environment, status)
			 VALUES ($1,$2::uuid,$3,$4,$5,$6,$7)
			 ON CONFLICT (shop_id, code) WHERE code NOT IN ('ebay', 'lazada') DO NOTHING`,
			channel.id, demoShopID, channel.code, channel.name, channel.kind,
			channel.environment, channel.status); err != nil {
			return "", err
		}
	}
	written := 0
	for _, listing := range demoListings {
		tag, err := tx.Exec(ctx,
			`INSERT INTO channel_listings (channel_id, variant_id, external_sku, external_product_id, external_variant_id,
			 external_verified_at, quantity_basis, listed, allocation_state, reported_quantity, reported_at)
			 SELECT c.id,v.id,v.sku,v.product_id::text,v.id::text,clock_timestamp(),'ats',true,'participating',0,clock_timestamp()
			 FROM channels c CROSS JOIN product_variants v
			 WHERE c.id=$1::uuid AND v.id=$2::uuid AND c.shop_id=$3::uuid AND c.environment='simulated'
			 ON CONFLICT (channel_id, variant_id) DO NOTHING`,
			listing.channelID, listing.variantID, demoShopID)
		if err != nil {
			return "", err
		}
		written += int(tag.RowsAffected())
		var matches bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN channels c ON l.channel_id=c.id
        JOIN product_variants v ON v.id=l.variant_id WHERE c.id=$1::uuid AND v.id=$2::uuid
        AND c.shop_id=$3::uuid AND c.environment='simulated' AND l.listed AND l.external_sku=v.sku)`, listing.channelID, listing.variantID, demoShopID).Scan(&matches); err != nil {
			return "", err
		}
		if !matches {
			return "", errors.New("demo mapping missing or different; run seed on a dedicated test database")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO simulated_channel_inventory(listing_id,channel_id,external_sku,actual_quantity,remote_version,remote_revision,allocation_revision)
          SELECT id,channel_id,external_sku,0,0,1,0 FROM channel_listings WHERE channel_id=$1 AND variant_id=$2
          ON CONFLICT (listing_id) DO NOTHING`, listing.channelID, listing.variantID); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return fmt.Sprintf("Demo channels ready: %d channels, %d mappings (%d written). No stock was touched and no delivery state was reset.", len(demoChannels), len(demoListings), written), nil
}
