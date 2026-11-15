//go:build integration

package woocommerce

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestWooCommerceMappingPreviewImportRefreshAndConflictSafety(t *testing.T) {
	db := testdb.NewWithMigrationVersions(t,
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17,
		22, 24, 28, 33, 39, 41, 42, 50, 51, 84, 102,
	)
	ctx := context.Background()
	shopID := "10000000-0000-4000-8000-0000000000f2"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo Catalog Test','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	productRows := []struct {
		name  string
		skus  []string
		color string
		sizes []string
		price int64
	}{
		{"Basic Tee", []string{"TEE-001"}, "BLACK", []string{"M"}, 100000},
		{"Zip Hoodie", []string{"HD-BLK-S", "HD-BLK-M", "HD-GRY-L"}, "BLACK", []string{"S", "M", "L"}, 250000},
	}
	coreSKUs := map[string]string{}
	for _, product := range productRows {
		var productID string
		if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,brand,currency,status,is_active) VALUES($1,'Demo','VND','active',true) RETURNING id::text`, product.name).Scan(&productID); err != nil {
			t.Fatal(err)
		}
		for i, sku := range product.skus {
			var variantID string
			if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,is_active,price_minor) VALUES($1::uuid,$2,$3,$4,true,$5) RETURNING id::text`,
				productID, sku, product.color, product.sizes[i], product.price).Scan(&variantID); err != nil {
				t.Fatal(err)
			}
			coreSKUs[sku] = variantID
			if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand) VALUES($1::uuid,5)`, variantID); err != nil {
				t.Fatal(err)
			}
		}
	}
	repo := NewRepository(db.Pool)
	if _, err := repo.Register(ctx, testEvidence("http://wordpress")); err != nil {
		t.Fatal(err)
	}
	mode := "full"
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/wp-json/wc/v3/products":
			return jsonResponse(http.StatusOK, `[
				{"id":401,"name":"Basic Tee","type":"simple","status":"publish","sku":"TEE-001","price":"100000.00","manage_stock":true,"stock_quantity":5,"backorders":"no"},
				{"id":402,"name":"Zip Hoodie","type":"variable","status":"publish","sku":"","manage_stock":false,"backorders":"no"}
			]`, mapHeader("X-WP-TotalPages", "1")), nil
		case "/wp-json/wc/v3/products/402/variations":
			rows := `[{"id":501,"parent_id":402,"status":"publish","sku":"HD-BLK-S","price":"250000","manage_stock":true,"stock_quantity":2,"backorders":"no","attributes":[{"name":"Color","options":["Black"]},{"name":"Size","options":["S"]}]},
			{"id":502,"parent_id":402,"status":"publish","sku":"HD-BLK-M","price":"250000","manage_stock":true,"stock_quantity":3,"backorders":"no","attributes":[{"name":"Color","options":["Black"]},{"name":"Size","options":["M"]}]}`
			if mode == "full" || mode == "changed" {
				rows += `,{"id":503,"parent_id":402,"status":"publish","sku":"HD-GRY-L","price":"250000","manage_stock":true,"stock_quantity":1,"backorders":"no","attributes":[{"name":"Color","options":["Black"]},{"name":"Size","options":["L"]}]}`
			}
			if mode == "changed" {
				rows = strings.ReplaceAll(rows, "HD-BLK-M", "HD-BLK-M-NEW")
			}
			rows += `]`
			return jsonResponse(http.StatusOK, rows, mapHeader("X-WP-TotalPages", "1")), nil
		default:
			return jsonResponse(http.StatusNotFound, `{}`, nil), nil
		}
	})
	cfg := config.WooCommerceConfig{Enabled: true, AppEnvironment: "development", BaseURL: "http://wordpress", ConsumerKey: "ck_test", ConsumerSecret: "cs_test", WebhookSecret: "webhook_test", CallbackURL: "http://api:8080/api/v1/webhooks/woocommerce", DevelopmentHostAllowlist: []string{"wordpress"}}
	service := NewService(cfg, repo, client)
	preview, err := service.PreviewMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if preview.WouldMap != 4 || preview.Mapped != 0 || len(preview.Issues) != 0 {
		t.Fatalf("mapping preview=%+v", preview)
	}
	var count int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE c.code='woocommerce'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("preview wrote %d channel listings, err=%v", count, err)
	}
	first, err := service.ImportMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.ImportMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.Mapped != 4 || second.Mapped != 4 {
		t.Fatalf("first/second imports mapped %d/%d, want 4/4", first.Mapped, second.Mapped)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE c.code='woocommerce' AND l.listed AND l.quantity_basis='ats' AND l.external_verified_at IS NOT NULL`).Scan(&count); err != nil || count != 4 {
		t.Fatalf("verified WooCommerce mappings=%d, err=%v", count, err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings WHERE allocation_state<>'excluded'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("mapping import joined %d new listings into allocation, err=%v", count, err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE membership_revision IS NOT NULL`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("mapping import without a prior allocation membership wrote %d membership events, err=%v", count, err)
	}

	// A remote SKU rename cannot silently overwrite the stored mapping, even if it now
	// happens to resemble another canonical SKU.
	mode = "changed"
	changed, err := service.RefreshMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var storedSKU string
	err = db.Pool.QueryRow(ctx, `SELECT l.external_sku FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE c.code='woocommerce' AND l.external_variant_id='wc:v:402:502'`).Scan(&storedSKU)
	if err != nil || storedSKU != "HD-BLK-M" {
		t.Fatalf("conflicting mapping was overwritten to %q, err=%v", storedSKU, err)
	}
	if changed.Conflicts == 0 || !strings.Contains(issueReasons(changed.Issues), "external_sku_changed") {
		t.Fatalf("changed SKU did not create an explicit mapping conflict: %+v", changed)
	}

	// A valid remote refresh can reactivate a previously participating listing. Keep the
	// mapping-only import from joining excluded listings, but persist a trigger when it does
	// change allocation membership.
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET allocation_state='participating'
		WHERE external_variant_id='wc:v:402:503'`); err != nil {
		t.Fatal(err)
	}
	mode = "stale"
	stale, err := service.RefreshMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var listed bool
	err = db.Pool.QueryRow(ctx, `SELECT l.listed FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE c.code='woocommerce' AND l.external_variant_id='wc:v:402:503'`).Scan(&listed)
	if err != nil || listed || stale.Stale != 1 {
		t.Fatalf("disappeared variation was not marked stale: listed=%v stale=%d err=%v", listed, stale.Stale, err)
	}
	issues, err := repo.MappingIssues(ctx)
	if err != nil || !strings.Contains(issueReasons(issues), "remote_product_missing") {
		t.Fatalf("stale mapping issue missing: issues=%+v err=%v", issues, err)
	}
	var membershipEvents int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE variant_id=$1::uuid
		AND membership_revision IS NOT NULL AND operation='delisted'`, coreSKUs["HD-GRY-L"]).Scan(&membershipEvents); err != nil {
		t.Fatal(err)
	}
	if membershipEvents != 1 {
		t.Fatalf("mapping disappearance membership events=%d, want one", membershipEvents)
	}

	mode = "full"
	if _, err := service.RefreshMappings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE variant_id=$1::uuid
		AND membership_revision IS NOT NULL`, coreSKUs["HD-GRY-L"]).Scan(&membershipEvents); err != nil {
		t.Fatal(err)
	}
	if membershipEvents != 2 {
		t.Fatalf("mapping reactivation membership events=%d, want delisted+listed", membershipEvents)
	}
	var allocationState string
	if err := db.Pool.QueryRow(ctx, `SELECT allocation_state FROM channel_listings WHERE external_variant_id='wc:v:402:503'`).Scan(&allocationState); err != nil {
		t.Fatal(err)
	}
	if allocationState != "participating" {
		t.Fatalf("mapping refresh changed prior allocation state to %q", allocationState)
	}
}

func mapHeader(key, value string) http.Header {
	header := make(http.Header)
	header.Set(key, value)
	return header
}

func issueReasons(issues []MappingIssue) string {
	var values []string
	for _, issue := range issues {
		values = append(values, issue.Reason)
	}
	return strings.Join(values, ",")
}
