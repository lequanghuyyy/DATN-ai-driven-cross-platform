//go:build integration

package woocommerce

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestWooProductLifecycleQueuesVersionedIdempotentJobsAndProtectsMigrationHistory(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	const (
		shopID    = "50000000-0000-4000-8000-000000000091"
		actorID   = "50000000-0000-4000-8000-000000000092"
		productID = "50000000-0000-4000-8000-000000000093"
		variantID = "50000000-0000-4000-8000-000000000094"
	)
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo lifecycle test','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,'woo-products@example.test',repeat('x',32),'ADMIN')`, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO products(id,name,currency,status,is_active) VALUES($1::uuid,'Lifecycle product','VND','active',true)`, productID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO product_variants(id,product_id,sku,color,size,is_active,price_minor)
		VALUES($1::uuid,$2::uuid,'LIFECYCLE-001','BLACK','M',true,100000)`, variantID, productID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand) VALUES($1::uuid,5)`, variantID); err != nil {
		t.Fatal(err)
	}
	var version int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	var remoteProduct map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products":
			_, _ = w.Write([]byte("[]"))
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode Woo product create: %v", err)
				http.Error(w, "invalid JSON", http.StatusBadRequest)
				return
			}
			if _, exists := payload["stock_quantity"]; exists {
				t.Error("catalog create sent Core stock quantity")
			}
			if _, exists := payload["manage_stock"]; exists {
				t.Error("catalog create changed WooCommerce stock tracking")
			}
			if payload["status"] != "draft" {
				t.Errorf("new product status = %v, want draft", payload["status"])
			}
			remoteProduct = make(map[string]any, len(payload)+1)
			for key, value := range payload {
				remoteProduct[key] = value
			}
			remoteProduct["id"] = 501
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(remoteProduct)
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products/501":
			if remoteProduct == nil {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(remoteProduct)
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/products/501":
			if remoteProduct == nil {
				http.NotFound(w, r)
				return
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				http.Error(w, "invalid JSON", http.StatusBadRequest)
				return
			}
			if payload["status"] == "publish" &&
				(remoteProduct["manage_stock"] != true || remoteProduct["stock_quantity"] != float64(0) || remoteProduct["backorders"] != "no") {
				t.Error("published before stock management was verified")
				http.Error(w, "stock management required", http.StatusConflict)
				return
			}
			for key, value := range payload {
				remoteProduct[key] = value
			}
			_ = json.NewEncoder(w).Encode(remoteProduct)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	if _, err := NewRepository(db.Pool).Register(ctx, testEvidence(server.URL)); err != nil {
		t.Fatal(err)
	}
	lifecycle := NewWooProductLifecycle(config.WooCommerceConfig{
		Enabled: true, AppEnvironment: "development", BaseURL: server.URL, ProductWriteEnabled: true, InventoryWriteEnabled: true,
	}, db.Pool)
	admin := auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actorID, Role: auth.RoleAdmin}})
	input := WooProductActionInput{Operation: WooProductDraft, ExpectedProductVersion: version, Confirm: true}
	job, err := lifecycle.Queue(admin, productID, "woo-product-create", input)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := lifecycle.Queue(admin, productID, "woo-product-create", input)
	if err != nil || replayed.ID != job.ID {
		t.Fatalf("idempotent replay = %+v, err=%v; original job=%+v", replayed, err, job)
	}
	changed := input
	changed.Operation = WooProductSync
	changed.Confirm = false
	if _, err := lifecycle.Queue(admin, productID, "woo-product-create", changed); !errors.Is(err, ErrProductActionConflict) {
		t.Fatalf("reusing an idempotency key for another operation = %v, want conflict", err)
	}
	wooConfig := config.WooCommerceConfig{Enabled: true, AppEnvironment: "development", BaseURL: server.URL,
		ConsumerKey: "ck-integration", ConsumerSecret: "cs-integration", ProductWriteEnabled: true,
		DevelopmentHostAllowlist: []string{"127.0.0.1"}}
	client, err := NewAPIClient(wooConfig)
	if err != nil {
		t.Fatal(err)
	}
	client.doer = server.Client()
	client.resolve = func(context.Context, *url.URL, []string, string) (net.IP, error) {
		return net.ParseIP("127.0.0.1"), nil
	}
	worker := &WooProductSyncWorker{Config: wooConfig, Pool: db.Pool, Client: client, Batch: 1}
	processed, err := worker.Step(ctx)
	if err != nil || processed != 1 {
		t.Fatalf("worker Step processed=%d err=%v", processed, err)
	}
	job, err = lifecycle.job(ctx, job.ID)
	if err != nil || job.State != "succeeded" || job.RemoteProductID != 501 {
		t.Fatalf("verified product job = %+v, err=%v", job, err)
	}
	var publication, mapping, catalog, activation string
	if err := db.Pool.QueryRow(ctx, `SELECT publication_state,mapping_state,catalog_sync_state,inventory_activation_state
		FROM woocommerce_product_publications WHERE product_id=$1::uuid`, productID).Scan(&publication, &mapping, &catalog, &activation); err != nil {
		t.Fatal(err)
	}
	if publication != "draft" || mapping != "mapped" || catalog != "verified" || activation != "inactive" {
		t.Fatalf("new Core listing state publication=%s mapping=%s catalog=%s inventory=%s", publication, mapping, catalog, activation)
	}
	var listed, stockManaged bool
	if err := db.Pool.QueryRow(ctx, `SELECT listed,woocommerce_stock_managed FROM channel_listings
		WHERE channel_id=(SELECT channel_id FROM woocommerce_product_publications WHERE product_id=$1::uuid) AND variant_id=$2::uuid`, productID, variantID).Scan(&listed, &stockManaged); err != nil {
		t.Fatal(err)
	}
	if listed || stockManaged {
		t.Fatalf("new Draft listing should not enable stock delivery: listed=%t stock managed=%t", listed, stockManaged)
	}
	if _, err := client.UpdateProduct(ctx, 501, map[string]any{"manage_stock": true, "stock_quantity": 10, "backorders": "no"}); err != nil {
		t.Fatalf("simulate stale stock on WooCommerce Draft: %v", err)
	}
	publish, err := lifecycle.Queue(admin, productID, "woo-product-publish", WooProductActionInput{
		Operation: WooProductPublish, ExpectedProductVersion: version, Confirm: true,
	})
	if err != nil {
		t.Fatalf("publish mapped Draft without a separate inventory action: %v", err)
	}
	worker.Config.InventoryWriteEnabled = true
	processed, err = worker.Step(ctx)
	if err != nil || processed != 1 {
		t.Fatalf("publish worker Step processed=%d err=%v", processed, err)
	}
	publish, err = lifecycle.job(ctx, publish.ID)
	if err != nil || publish.State != "succeeded" {
		t.Fatalf("publish job = %+v, err=%v", publish, err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT publication_state,inventory_activation_state FROM woocommerce_product_publications
		WHERE product_id=$1::uuid`, productID).Scan(&publication, &activation); err != nil {
		t.Fatal(err)
	}
	if publication != "published" || activation != "active" {
		t.Fatalf("published product state publication=%s inventory=%s", publication, activation)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT listed,woocommerce_stock_managed FROM channel_listings
		WHERE channel_id=(SELECT channel_id FROM woocommerce_product_publications WHERE product_id=$1::uuid) AND variant_id=$2::uuid`, productID, variantID).Scan(&listed, &stockManaged); err != nil {
		t.Fatal(err)
	}
	if !listed || !stockManaged {
		t.Fatalf("published listing must enable stock delivery: listed=%t stock managed=%t", listed, stockManaged)
	}
	var listingEvents int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE channel_id=(SELECT channel_id FROM woocommerce_product_publications
		WHERE product_id=$1::uuid) AND variant_id=$2::uuid AND operation='listed' AND source='channel'
		AND correlation_id=$3::uuid AND membership_revision IS NOT NULL AND after->>'available_to_sell'='5'`,
		productID, variantID, publish.ID).Scan(&listingEvents); err != nil {
		t.Fatal(err)
	}
	if listingEvents != 1 {
		t.Fatalf("publish should persist one idempotent membership event, got %d", listingEvents)
	}
	state, err := lifecycle.State(ctx, productID)
	if err != nil || !state.ChannelConnected || state.LatestJob == nil || state.LatestJob.ID != publish.ID {
		t.Fatalf("lifecycle state = %+v, err=%v", state, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET listed=false WHERE channel_id=(
		SELECT channel_id FROM woocommerce_product_publications WHERE product_id=$1::uuid) AND variant_id=$2::uuid`, productID, variantID); err != nil {
		t.Fatal(err)
	}
	unlinkedDraft, err := lifecycle.Queue(admin, productID, "woo-unlinked-published-draft", input)
	if err != nil {
		t.Fatal(err)
	}
	processed, err = worker.Step(ctx)
	if err == nil || processed != 1 {
		t.Fatalf("unlinked draft worker Step processed=%d err=%v, want one rejected action", processed, err)
	}
	unlinkedDraft, err = lifecycle.job(ctx, unlinkedDraft.ID)
	if err != nil || unlinkedDraft.State != "conflict" || unlinkedDraft.SafeErrorCode != "PUBLISHED_PRODUCT_REQUIRES_REVIEW" || remoteProduct["status"] != "publish" {
		t.Fatalf("unlinked published product was changed by a draft action: job=%+v remote=%v err=%v", unlinkedDraft, remoteProduct["status"], err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT publication_state,mapping_state FROM woocommerce_product_publications
		WHERE product_id=$1::uuid`, productID).Scan(&publication, &mapping); err != nil || publication != "published" || mapping != "conflict" {
		t.Fatalf("unlinked published state publication=%s mapping=%s err=%v", publication, mapping, err)
	}
	if err := db.MigrateTo(db.MigrationDir, 58); err == nil {
		t.Fatal("migration 00059 rolled back after a durable product job was recorded")
	}
	if err := db.MigrateBackUp(db.MigrationDir); err != nil {
		t.Fatalf("restore migrations after expected rollback refusal: %v", err)
	}
}
