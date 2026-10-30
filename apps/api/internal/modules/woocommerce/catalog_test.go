package woocommerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestWooCommerceGMTTimestampsAcceptTimezoneLessWooFormat(t *testing.T) {
	var product WooProduct
	if err := json.Unmarshal([]byte(`{"id":301,"date_modified_gmt":"2026-10-30T09:23:39"}`), &product); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.October, 30, 9, 23, 39, 0, time.UTC)
	if !product.DateModified.Equal(want) {
		t.Fatalf("Woo product GMT time = %s, want %s", product.DateModified, want)
	}
	var order WooOrder
	if err := json.Unmarshal([]byte(`{"id":91,"date_created_gmt":"2026-10-30T09:22:00","date_modified_gmt":"2026-10-30T09:23:39Z","line_items":[]}`), &order); err != nil {
		t.Fatal(err)
	}
	if !order.DateCreatedGMT.Equal(time.Date(2026, time.October, 30, 9, 22, 0, 0, time.UTC)) || !order.DateModifiedGMT.Equal(want) {
		t.Fatalf("Woo order GMT timestamps parsed incorrectly: created=%s modified=%s", order.DateCreatedGMT, order.DateModifiedGMT)
	}
}

func TestReadCatalogIncludesSimpleProductsAndEveryVariation(t *testing.T) {
	seen := make([]string, 0)
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		seen = append(seen, request.URL.Path+"?"+request.URL.RawQuery)
		onePage := make(http.Header)
		onePage.Set("X-WP-TotalPages", "1")
		switch request.URL.Path {
		case "/wp-json/wc/v3/products":
			return jsonResponse(http.StatusOK, `[
				{"id":301,"name":"Tee","type":"simple","status":"publish","sku":"TEE-001","price":"100000.00","manage_stock":true,"stock_quantity":5,"backorders":"no"},
				{"id":302,"name":"Hoodie","type":"variable","status":"publish","sku":"","manage_stock":false,"backorders":"no"}
			]`, onePage), nil
		case "/wp-json/wc/v3/products/302/variations":
			return jsonResponse(http.StatusOK, `[
				{"id":501,"parent_id":302,"status":"publish","sku":"HD-BLK-S","price":"250000","manage_stock":true,"stock_quantity":2,"backorders":"no","attributes":[{"name":"Color","option":"Black"},{"name":"Size","option":"S"}]},
				{"id":502,"parent_id":302,"status":"publish","sku":"HD-BLK-M","price":"250000","manage_stock":true,"stock_quantity":3,"backorders":"no","attributes":[{"name":"Color","option":"Black"},{"name":"Size","option":"M"}]}
			]`, onePage), nil
		default:
			return jsonResponse(http.StatusNotFound, `{}`, nil), nil
		}
	})
	rows, products, err := client.ReadCatalog(context.Background())
	if err != nil {
		t.Fatalf("read catalog request paths=%v: %v", seen, err)
	}
	if products != 2 || len(rows) != 3 {
		t.Fatalf("read products=%d listings=%d, want 2 products and 3 SKU rows", products, len(rows))
	}
	want := []string{"wc:p:301", "wc:v:302:501", "wc:v:302:502"}
	got := []string{rows[0].Identity, rows[1].Identity, rows[2].Identity}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stable WooCommerce identities = %v, want %v", got, want)
	}
	if rows[1].Attributes["color"] != "Black" || rows[1].Attributes["size"] != "S" || rows[2].SKU != "HD-BLK-M" {
		t.Fatalf("variation attributes or SKU were not read: %+v", rows)
	}
	if len(seen) != 2 || seen[0] != "/wp-json/wc/v3/products?page=1&per_page=100&status=any" || seen[1] != "/wp-json/wc/v3/products/302/variations?page=1&per_page=100&status=any" {
		t.Fatalf("catalog did not request the variation endpoint: %v", seen)
	}
}

func TestVariationUsesParentStatusAndWooVariationOption(t *testing.T) {
	var variation WooProduct
	if err := json.Unmarshal([]byte(`{"id":501,"parent_id":302,"status":"publish","attributes":[{"name":"Color","option":"Black"}]}`), &variation); err != nil {
		t.Fatal(err)
	}
	parent := WooProduct{ID: 302, Type: "variable", Status: "draft", Name: "Hoodie"}
	listing := makeCatalogListing(parent, variation, parent, variation.ID)
	if listing.Status != "draft" || listing.Attributes["color"] != "Black" {
		t.Fatalf("variation effective status/options=%q/%v", listing.Status, listing.Attributes)
	}
}

func TestMappingValidationRequiresExactSKUStatusStockAndCoreAttributes(t *testing.T) {
	stock := int64(4)
	row := CatalogListing{ProductID: 302, VariantID: 501, Identity: "wc:v:302:501", SKU: "HD-BLK-S", Name: "Hoodie", Status: "publish", Type: "variable", StockMode: StockManaged, Stock: &stock, Backorders: "no", Price: "250000.00", Attributes: map[string]string{"color": "Black", "size": "S"}}
	core := []coreSKU{{variantID: "core-1", productName: "Hoodie", color: "black", size: "S", currency: "VND", productStatus: "active", variantActive: true, price: int64Value(250000)}}
	if issue := validateRemoteMapping(row, 1, 1, core); issue != nil {
		t.Fatalf("valid variation mapping rejected: %+v", *issue)
	}
	cases := []struct {
		name string
		edit func(*CatalogListing, []coreSKU)
		want string
	}{
		{"duplicate remote SKU", func(*CatalogListing, []coreSKU) {}, "duplicate_woocommerce_sku"},
		{"missing SKU", func(row *CatalogListing, _ []coreSKU) { row.SKU = "" }, "missing_sku"},
		{"inactive variation", func(row *CatalogListing, _ []coreSKU) { row.Status = "private" }, "variation_not_active"},
		{"parent managed stock", func(row *CatalogListing, _ []coreSKU) { row.StockMode = StockParent }, "variation_uses_parent_stock"},
		{"stock disabled", func(row *CatalogListing, _ []coreSKU) { row.StockMode = StockDisabled }, "stock_not_managed"},
		{"backorders enabled", func(row *CatalogListing, _ []coreSKU) { row.Backorders = "notify" }, "backorders_enabled"},
		{"color mismatch", func(row *CatalogListing, _ []coreSKU) { row.Attributes["color"] = "Red" }, "attributes_mismatch"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			item := row
			item.Attributes = map[string]string{"color": "Black", "size": "S"}
			coresCopy := append([]coreSKU(nil), core...)
			test.edit(&item, coresCopy)
			duplicate := 1
			if test.name == "duplicate remote SKU" {
				duplicate = 2
			}
			issue := validateRemoteMapping(item, duplicate, 1, coresCopy)
			if test.want == "" {
				if issue == nil {
					t.Fatal("expected an unsafe/incomplete mapping to be refused")
				}
				return
			}
			if issue == nil || issue.Reason != test.want {
				t.Fatalf("issue=%+v, want reason %q", issue, test.want)
			}
		})
	}
	if issue := validateRemoteMapping(row, 1, 1, nil); issue == nil || issue.Reason != "core_sku_missing" {
		t.Fatalf("missing Core SKU issue=%+v, want core_sku_missing", issue)
	}
}

func TestWooCommerceWebhookSignatureAndStableIdentity(t *testing.T) {
	body := []byte(`{"id":123}`)
	mac := hmac.New(sha256.New, []byte("webhook-secret"))
	_, _ = mac.Write(body)
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !verifyWebhookSignature("webhook-secret", signature, body) {
		t.Fatal("valid WooCommerce HMAC signature was rejected")
	}
	if verifyWebhookSignature("webhook-secret", signature, []byte(`{"id":124}`)) || verifyWebhookSignature("different-secret", signature, body) {
		t.Fatal("invalid WooCommerce HMAC signature was accepted")
	}
	if _, _, err := parseWooIdentity("wc:p:123"); err != nil {
		t.Fatal(err)
	}
	productID, variationID, err := parseWooIdentity("wc:v:123:456")
	if err != nil || productID != 123 || variationID != 456 {
		t.Fatalf("variation identity parsed product=%d variation=%d err=%v", productID, variationID, err)
	}
	for _, identity := range []string{"wc:p:0", "wc:v:123:0", "wc:v:123:456:789", "http://169.254.169.254"} {
		if _, _, err := parseWooIdentity(identity); err == nil {
			t.Errorf("unsafe WooCommerce identity accepted: %q", identity)
		}
	}
}

func int64Value(value int64) pgtype.Int8 { return pgtype.Int8{Int64: value, Valid: true} }
