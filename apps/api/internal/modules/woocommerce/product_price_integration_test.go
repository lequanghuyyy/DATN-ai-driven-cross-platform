//go:build integration

package woocommerce

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestWooProductUsesChannelPriceWithoutCorePrice(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	const actorID = "50000000-0000-4000-8000-0000000000a2"
	const productID = "50000000-0000-4000-8000-0000000000a3"
	const variantID = "50000000-0000-4000-8000-0000000000a4"
	const origin = "http://127.0.0.1:8099"
	for _, statement := range []string{
		`INSERT INTO shops(id,name,currency) VALUES('50000000-0000-4000-8000-0000000000a1','Woo price test','VND')`,
		`INSERT INTO users(id,email,password_hash,role) VALUES('50000000-0000-4000-8000-0000000000a2','woo-price@example.test',repeat('x',32),'ADMIN')`,
		`INSERT INTO products(id,name,currency,status,is_active) VALUES('50000000-0000-4000-8000-0000000000a3','Channel price only','VND','active',true)`,
		`INSERT INTO product_variants(id,product_id,sku,color,size,is_active,price_minor)
			VALUES('50000000-0000-4000-8000-0000000000a4','50000000-0000-4000-8000-0000000000a3','PRICE-ONLY','BLACK','M',true,NULL)`,
	} {
		if _, err := db.Pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	connection, err := NewRepository(db.Pool).Register(ctx, testEvidence(origin))
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := NewWooProductLifecycle(config.WooCommerceConfig{
		Enabled: true, AppEnvironment: "development", BaseURL: origin, ProductWriteEnabled: true,
	}, db.Pool)
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	admin := auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actorID, Role: auth.RoleAdmin}})
	input := WooProductActionInput{Operation: WooProductSync, ExpectedProductVersion: version}
	if _, err := lifecycle.Queue(admin, productID, "woo-price-missing", input); !errors.Is(err, ErrProductActionNotReady) {
		t.Fatalf("missing Core and channel price queued: %v", err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO woocommerce_product_publications
		(channel_id,product_id,publication_state,mapping_state,catalog_sync_state,inventory_activation_state,inventory_sync_state,last_error_code)
		VALUES($1::uuid,$2::uuid,'conflict','conflict','conflict','inactive','not_synced','CORE_PRICE_MISSING')`, connection.ChannelID, productID); err != nil {
		t.Fatal(err)
	}
	legacy, err := lifecycle.State(ctx, productID)
	if err != nil || legacy.PublicationState != "blocked" || legacy.MappingState != "unmapped" || legacy.CatalogSyncState != "blocked" {
		t.Fatalf("old price failure shown as ID conflict: state=%+v err=%v", legacy, err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_variant_prices(channel_id,product_id,variant_id,currency,override_amount,desired_amount,revision,sync_state)
		VALUES($1::uuid,$2::uuid,$3::uuid,'VND',100000,100000,1,'pending')`, connection.ChannelID, productID, variantID); err != nil {
		t.Fatal(err)
	}
	job, err := lifecycle.Queue(admin, productID, "woo-price-override", input)
	if err != nil {
		t.Fatalf("valid channel price did not pass preflight: %v", err)
	}
	worker := &WooProductSyncWorker{Pool: db.Pool}
	product, err := worker.loadProduct(ctx, connection.ChannelID, productID)
	if err != nil || len(product.Variants) != 1 || product.Variants[0].Price != 100000 {
		t.Fatalf("worker did not resolve channel price: product=%+v err=%v", product, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE woocommerce_product_sync_jobs SET state='processing',attempt_count=1,
		lease_until=clock_timestamp()+interval '1 minute' WHERE id=$1::uuid`, job.ID); err != nil {
		t.Fatal(err)
	}
	_ = worker.finishError(ctx, wooProductJob{ID: job.ID, ChannelID: connection.ChannelID, ProductID: productID,
		Operation: string(WooProductSync), Version: version, Attempt: 1}, &ClientError{Code: "CORE_PRICE_MISSING"}, "")
	var publication, mapping, catalog string
	if err := db.Pool.QueryRow(ctx, `SELECT publication_state,mapping_state,catalog_sync_state
		FROM woocommerce_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, connection.ChannelID, productID).
		Scan(&publication, &mapping, &catalog); err != nil {
		t.Fatal(err)
	}
	if publication != "blocked" || mapping != "unmapped" || catalog != "blocked" {
		t.Fatalf("price error misclassified as ID conflict: publication=%s mapping=%s catalog=%s", publication, mapping, catalog)
	}
}
