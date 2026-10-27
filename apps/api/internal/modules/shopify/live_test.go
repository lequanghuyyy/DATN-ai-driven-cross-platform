//go:build live

package shopify

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

// TestShopifyLiveConnectionReadOnly makes real Shopify Admin API reads only. It is excluded
// from normal test runs and refuses to run when inventory writes are enabled.
func TestShopifyLiveConnectionReadOnly(t *testing.T) {
	if os.Getenv("SHOPIFY_LIVE_TESTS") != "true" {
		t.Skip("set SHOPIFY_LIVE_TESTS=true to opt in to read-only Shopify API checks")
	}
	if strings.EqualFold(os.Getenv("SHOPIFY_WRITE_ENABLED"), "true") {
		t.Fatal("read-only live test refuses to run while SHOPIFY_WRITE_ENABLED=true")
	}

	cfg := config.ShopifyConfig{
		Enabled:      true,
		ShopDomain:   strings.TrimSpace(os.Getenv("SHOPIFY_SHOP_DOMAIN")),
		ClientID:     strings.TrimSpace(os.Getenv("SHOPIFY_CLIENT_ID")),
		ClientSecret: os.Getenv("SHOPIFY_CLIENT_SECRET"),
		APIVersion:   strings.TrimSpace(os.Getenv("SHOPIFY_API_VERSION")),
	}
	if cfg.APIVersion == "" {
		cfg.APIVersion = "2026-10"
	}
	if cfg.ShopDomain == "" || cfg.ClientID == "" || cfg.ClientSecret == "" {
		t.Fatal("live Shopify test requires SHOPIFY_SHOP_DOMAIN, SHOPIFY_CLIENT_ID, and SHOPIFY_CLIENT_SECRET")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := NewAPIClient(cfg)
	shop, err := client.Shop(ctx)
	if err != nil {
		t.Fatalf("Shopify credential exchange or shop read failed: %v", err)
	}
	if !strings.EqualFold(shop.MyshopifyDomain, cfg.ShopDomain) {
		t.Fatalf("authenticated shop domain did not match configured domain")
	}
	page, err := client.ListProductVariants(ctx, "", 5)
	if err != nil {
		t.Fatalf("Shopify product variant read failed: %v", err)
	}
	if err := client.requireScopes(ctx, "read_locations"); err != nil {
		t.Fatalf("Shopify location scope check failed: %v", err)
	}
	var locations struct {
		Locations struct {
			Nodes []Location `json:"nodes"`
		} `json:"locations"`
	}
	if err := client.query(ctx, `query OctoFlowLiveLocations { locations(first: 10) { nodes { id name } } }`, map[string]any{}, &locations); err != nil {
		t.Fatalf("Shopify location read failed: %v", err)
	}
	if len(locations.Locations.Nodes) == 0 {
		t.Fatal("Shopify returned no locations")
	}

	t.Logf("read-only Shopify connection passed: shop=%s currency=%s variants_on_first_page=%d locations=%d",
		shop.MyshopifyDomain, shop.CurrencyCode, len(page.Variants), len(locations.Locations.Nodes))
}
