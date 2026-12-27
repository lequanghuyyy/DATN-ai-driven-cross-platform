//go:build integration

package products

import (
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// A new price goes to WooCommerce only for a product that is listed there. Any other product is saved in Core alone,
// also while the channel accepts writes for approved links only.
func TestPriceEditReachesWooCommerceOnlyForAListedProduct(t *testing.T) {
	d := testdb.New(t)
	ctx := t.Context()
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	const product = "10000000-0000-4000-8000-000000000001"
	var actor, channel string
	if err := d.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('price@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `WITH shop AS (INSERT INTO shops(name) VALUES('Test') RETURNING id),
		channel AS (INSERT INTO channels(shop_id,code,name,type,environment,status)
			SELECT id,'woocommerce','Woo','website','development','connected' FROM shop RETURNING id,shop_id),
		link AS (INSERT INTO woocommerce_connections(shop_id,channel_id,store_origin,store_name,home_url,site_url,currency,wc_version,connection_status)
			SELECT shop_id,id,'http://price.invalid','Price','http://price.invalid','http://price.invalid','VND','9.0','connected' FROM channel)
		SELECT id::text FROM channel`).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	service := NewService(d.Pool)
	detail, err := NewRepository(d.Pool).Get(ctx, product)
	if err != nil || len(detail.Variants) == 0 {
		t.Fatalf("read product: %v", err)
	}
	variant := detail.Variants[0].ID
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: "ADMIN"}})
	edit := func(key string, price int64) {
		t.Helper()
		current, err := NewRepository(d.Pool).Get(ctx, product)
		if err != nil {
			t.Fatal(err)
		}
		got, err := service.UpdateVariant(ctx, product, variant, key, UpdateVariantRequest{
			PriceMinor: OptionalPrice{Set: true, Value: &price}, ExpectedProductVersion: &current.ProductVersion, Reason: "test"})
		if err != nil || got.PriceMinor == nil || *got.PriceMinor != price {
			t.Fatalf("%s: %+v %v", key, got, err)
		}
	}
	jobs := func() (n int) {
		t.Helper()
		if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM woocommerce_product_sync_jobs WHERE product_id=$1::uuid AND operation='sync'`, product).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	edit("price-edit-unlisted", 251000)
	if n := jobs(); n != 0 {
		t.Fatalf("%d jobs for a product WooCommerce does not have", n)
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO woocommerce_product_publications(channel_id,product_id,remote_product_id,publication_state,mapping_state)
		VALUES($1::uuid,$2::uuid,77,'published','mapped')`, channel, product); err != nil {
		t.Fatal(err)
	}
	edit("price-edit-listed", 252000)
	if n := jobs(); n != 1 {
		t.Fatalf("%d jobs for a listed product, want 1", n)
	}
	current, err := NewRepository(d.Pool).Get(ctx, product)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.UpdateCatalog(ctx, product, "catalog-without-measures", UpdateProductCatalogRequest{
		Name: "Changed title", Category: "Apparel", ExpectedProductVersion: current.ProductVersion,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := jobs(); n != 2 {
		t.Fatalf("jobs after editing without package = %d, want 2", n)
	}
}
