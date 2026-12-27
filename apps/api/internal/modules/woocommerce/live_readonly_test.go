package woocommerce

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

// TestLiveReadOnlyDevelopmentStore is an explicit, opt-in smoke test for a running local
// WooCommerce store. It only calls the read-only system, products, and orders endpoints.
// Run it inside the Docker Compose network with the credentials supplied through .env:
// WOOCOMMERCE_LIVE_READ_ONLY_TEST=1 go test ./internal/modules/woocommerce -run TestLiveReadOnlyDevelopmentStore -v
func TestLiveReadOnlyDevelopmentStore(t *testing.T) {
	if os.Getenv("WOOCOMMERCE_LIVE_READ_ONLY_TEST") != "1" {
		t.Skip("set WOOCOMMERCE_LIVE_READ_ONLY_TEST=1 to contact the configured development store")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("WOOCOMMERCE_BASE_URL")), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8090"
	}
	internalURL := strings.TrimRight(strings.TrimSpace(os.Getenv("WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL")), "/")
	if internalURL == "" {
		internalURL = "http://wordpress"
	}
	consumerKey := strings.TrimSpace(os.Getenv("WOOCOMMERCE_CONSUMER_KEY"))
	consumerSecret := strings.TrimSpace(os.Getenv("WOOCOMMERCE_CONSUMER_SECRET"))
	if consumerKey == "" || consumerSecret == "" {
		t.Fatal("live read-only test requires WooCommerce REST credentials in the environment")
	}
	allowlist := strings.Split(strings.TrimSpace(os.Getenv("WOOCOMMERCE_DEVELOPMENT_HOST_ALLOWLIST")), ",")
	if len(allowlist) == 0 || strings.TrimSpace(allowlist[0]) == "" {
		allowlist = []string{"wordpress"}
	}
	client, err := NewAPIClient(config.WooCommerceConfig{
		Enabled: true, AppEnvironment: "development", BaseURL: baseURL, DevelopmentInternalURL: internalURL,
		ConsumerKey: consumerKey, ConsumerSecret: consumerSecret,
		DevelopmentHostAllowlist: allowlist,
	})
	if err != nil {
		t.Fatalf("construct read-only WooCommerce client: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	evidence, err := client.VerifyStore(ctx)
	if err != nil {
		t.Fatalf("read-only WooCommerce store verification failed: %v", err)
	}
	catalog, productCount, err := client.ReadCatalog(ctx)
	if err != nil {
		t.Fatalf("read-only WooCommerce catalog/variation import failed: %v", err)
	}
	skuRows, variationRows := 0, 0
	for _, row := range catalog {
		if strings.TrimSpace(row.SKU) != "" {
			skuRows++
		}
		if row.VariantID > 0 {
			variationRows++
		}
	}
	if productCount < 4 || skuRows < 4 || variationRows == 0 {
		t.Fatalf("live store catalog did not contain the expected development products: products=%d sku_rows=%d variations=%d", productCount, skuRows, variationRows)
	}
	filtered, err := client.ListOrderRecords(ctx, time.Now().UTC().Add(-30*24*time.Hour), 1, 1)
	if err != nil {
		t.Fatalf("live modified_after GMT order polling filter failed: %v", err)
	}
	t.Logf("live read-only verification passed: currency=%s products=%d sku_rows=%d variations=%d orders=%d filtered_order_page=%d WooCommerce=%s WordPress=%s", evidence.Currency, productCount, skuRows, variationRows, evidence.Orders.TotalItems, len(filtered.Items), evidence.WCVersion, evidence.WPVersion)
}
