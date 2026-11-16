//go:build integration

package pricing

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	priceShopID    = "50000000-0000-4000-8000-000000000201"
	priceChannelID = "50000000-0000-4000-8000-000000000202"
	priceActorID   = "50000000-0000-4000-8000-000000000203"
	priceProductID = "10000000-0000-4000-8000-000000000001"
	priceVariantID = "20000000-0000-4000-8000-000000000001"
)

func channelPriceFixture(t *testing.T) (*testdb.Database, context.Context) {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	if err := seed.Apply(ctx, db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Channel Pricing Test','VND')`, []any{priceShopID}},
		{`INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'shopify','Price Test','website','sandbox','connected')`, []any{priceChannelID, priceShopID}},
		{`INSERT INTO shopify_connections(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,partner_development,shop_plan_name) VALUES('price-test.myshopify.com','gid://shopify/Shop/987654',$1::uuid,$2::uuid,'Price Test','VND','2026-10',true,'Development')`, []any{priceShopID, priceChannelID}},
		{`INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,'pricing-admin@example.test',repeat('x',32),'ADMIN')`, []any{priceActorID}},
	} {
		if _, err := db.Pool.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	principal := auth.Principal{User: auth.User{ID: priceActorID, Email: "pricing-admin@example.test", Role: auth.RoleAdmin}}
	return db, auth.WithPrincipal(ctx, principal)
}

func TestSetChannelPriceWaitsForFirstShopifyDraftWithoutMovingInventory(t *testing.T) {
	db, ctx := channelPriceFixture(t)
	service := NewService(db.Pool).WithWriteAvailability(true, true, true)
	var beforeVersion, balanceVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT p.shopify_sync_version,b.version FROM products p JOIN product_variants v ON v.product_id=p.id JOIN inventory_balances b ON b.variant_id=v.id WHERE p.id=$1::uuid AND v.id=$2::uuid`, priceProductID, priceVariantID).Scan(&beforeVersion, &balanceVersion); err != nil {
		t.Fatal(err)
	}
	result, err := service.Set(ctx, priceProductID, priceChannelID, priceVariantID, "price-request-1", SetPriceRequest{Currency: "VND", Amount: "125000", ExpectedRevision: 0, Reason: "seasonal channel price"})
	if err != nil {
		t.Fatal(err)
	}
	if result.SyncState != "pending" || result.Revision != 1 {
		t.Fatalf("result = %+v; want revision 1 pending until the draft is created", result)
	}
	var afterVersion, afterBalanceVersion int64
	var jobs, audits int
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, priceProductID).Scan(&afterVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, priceVariantID).Scan(&afterBalanceVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_product_sync_jobs WHERE channel_id=$1::uuid AND product_id=$2::uuid AND product_version=$3`, priceChannelID, priceProductID, afterVersion).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_variant_price_audit WHERE request_key='price-request-1'`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if afterVersion != beforeVersion+1 || jobs != 0 || audits != 1 {
		t.Fatalf("version %d→%d, queued jobs=%d, audit rows=%d", beforeVersion, afterVersion, jobs, audits)
	}
	if afterBalanceVersion != balanceVersion {
		t.Fatalf("inventory version changed from %d to %d after price-only update", balanceVersion, afterBalanceVersion)
	}
	replayed, err := service.Set(ctx, priceProductID, priceChannelID, priceVariantID, "price-request-1", SetPriceRequest{Currency: "VND", Amount: "125000.00", ExpectedRevision: 0, Reason: "seasonal channel price"})
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	if replayed.Revision != 1 || replayed.DesiredAmount != "125000" {
		t.Fatalf("replayed response = %+v", replayed)
	}
}

func TestListChannelPricesIncludesShopNames(t *testing.T) {
	db, ctx := channelPriceFixture(t)
	const first = "50000000-0000-4000-8000-000000000211"
	const second = "50000000-0000-4000-8000-000000000212"
	_, err := db.Pool.Exec(ctx, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES
		($1::uuid,$3::uuid,'lazada','Lazada VN','marketplace','production','connected'),
		($2::uuid,$3::uuid,'lazada','Lazada VN · seller test','marketplace','production','connected')`, first, second, priceShopID)
	if err != nil {
		t.Fatal(err)
	}
	prices, err := NewService(db.Pool).List(ctx, priceProductID)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, price := range prices.Prices {
		if price.VariantID == priceVariantID {
			names[price.ChannelID] = price.ChannelName
		}
	}
	if names[first] != "Lazada VN" || names[second] != "Lazada VN · seller test" {
		t.Fatalf("Lazada names = %v", names)
	}
}

func TestSetChannelPriceRejectsStaleRevisionAndCurrencyMismatch(t *testing.T) {
	db, ctx := channelPriceFixture(t)
	service := NewService(db.Pool).WithWriteAvailability(true, true, true)
	if _, err := service.Set(ctx, priceProductID, priceChannelID, priceVariantID, "price-request-1", SetPriceRequest{Currency: "VND", Amount: "125000", ExpectedRevision: 0, Reason: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Set(ctx, priceProductID, priceChannelID, priceVariantID, "price-request-2", SetPriceRequest{Currency: "VND", Amount: "130000", ExpectedRevision: 0, Reason: "stale"}); err != ErrConflict {
		t.Fatalf("stale revision err=%v, want ErrConflict", err)
	}
	if _, err := service.Set(ctx, priceProductID, priceChannelID, priceVariantID, "price-request-3", SetPriceRequest{Currency: "USD", Amount: "12.50", ExpectedRevision: 1, Reason: "wrong currency"}); err != ErrInvalid {
		t.Fatalf("currency mismatch err=%v, want ErrInvalid", err)
	}
}
