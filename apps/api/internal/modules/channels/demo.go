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

// demoChannels mixes simulated and sandbox rows on purpose.
//
// The sandbox one is not a placeholder for a future integration: it is the row that proves
// the dispatcher REFUSES it. A channel marked sandbox with no verified credential is exactly
// the case where a careless adapter would report a delivery it never made, so it is part of
// the demo rather than something to fill in later.
var demoChannels = []demoChannel{
	{"30000000-0000-4000-8000-000000000001", "shop-a", "Simulator A", "marketplace", "simulated", "connected"},
	{"30000000-0000-4000-8000-000000000002", "shop-b", "Simulator B", "marketplace", "simulated", "connected"},
	{"30000000-0000-4000-8000-000000000003", "web", "Seller Web Storefront", "website", "sandbox", "disconnected"},
}

var demoListings = []struct {
	channelID string
	variantID string
	external  string
}{
	{"30000000-0000-4000-8000-000000000001", "20000000-0000-4000-8000-000000000001", "SKU-A-001"},
	{"30000000-0000-4000-8000-000000000001", "20000000-0000-4000-8000-000000000002", "SKU-A-002"},
	{"30000000-0000-4000-8000-000000000002", "20000000-0000-4000-8000-000000000001", "SKU-B-001"},
	{"30000000-0000-4000-8000-000000000002", "20000000-0000-4000-8000-000000000003", "SKU-B-003"},
}

// SeedDemo creates the demo topology, or repairs it if it is already there.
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
		 ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name`, demoShopID, "Demo Shop"); err != nil {
		return "", err
	}
	for _, channel := range demoChannels {
		if _, err := tx.Exec(ctx,
			`INSERT INTO channels (id, shop_id, code, name, type, environment, status)
			 VALUES ($1,$2::uuid,$3,$4,$5,$6,$7)
			 ON CONFLICT (shop_id, code) WHERE code <> 'ebay' DO UPDATE
			   SET name = EXCLUDED.name, type = EXCLUDED.type,
			       environment = EXCLUDED.environment, status = EXCLUDED.status`,
			channel.id, demoShopID, channel.code, channel.name, channel.kind,
			channel.environment, channel.status); err != nil {
			return "", err
		}
	}
	written := 0
	for _, listing := range demoListings {
		tag, err := tx.Exec(ctx,
			`INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, allocation_state)
			 VALUES ($1,$2::uuid,$3,true,'participating')
			 ON CONFLICT (channel_id, variant_id) DO UPDATE SET external_sku = EXCLUDED.external_sku,
			 allocation_state='participating'`,
			listing.channelID, listing.variantID, listing.external)
		if err != nil {
			return "", err
		}
		written += int(tag.RowsAffected())
	}
	// A mapping whose variant does not exist is a broken mapping, and reporting "4 listings"
	// when only two resolved would be the demo lying about its own state.
	var resolved int64
	if err := tx.QueryRow(ctx, `SELECT count(*)::bigint FROM channel_listings WHERE listed`).Scan(&resolved); err != nil {
		return "", err
	}
	if resolved < 2 {
		return "", errors.New("fewer than two mappings resolved; run dbtool seed first so the catalogue exists")
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return fmt.Sprintf("Demo channels ready: %d channels, %d mappings (%d written). No stock was touched and no delivery state was reset.", len(demoChannels), resolved, written), nil
}
