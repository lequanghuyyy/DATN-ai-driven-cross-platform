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

	cfg.LocationGID = strings.TrimSpace(os.Getenv("SHOPIFY_LOCATION_GID"))
	if cfg.LocationGID == "" {
		t.Fatal("live Shopify acceptance requires SHOPIFY_LOCATION_GID; no default location is guessed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := NewAPIClient(cfg)
	shop, err := client.Shop(ctx)
	if err != nil {
		t.Fatalf("Shopify credential exchange or shop read failed: %v", err)
	}
	if !strings.EqualFold(shop.MyshopifyDomain, cfg.ShopDomain) {
		t.Fatalf("authenticated shop domain did not match configured domain")
	}
	if shop.Plan.PartnerDevelopment == nil || !*shop.Plan.PartnerDevelopment {
		t.Fatal("authenticated Shopify shop is not verified as a Development Store; product and inventory reads were not attempted")
	}
	verifiedAt := time.Now().UTC()
	t.Logf("verified live shop identity: domain=%s shop_gid=%s environment=sandbox currency=%s plan=%s verified_at=%s",
		shop.MyshopifyDomain, shop.ID, shop.CurrencyCode, shop.Plan.PublicDisplayName, verifiedAt.Format(time.RFC3339Nano))
	if err := client.requireScopes(ctx, "read_products", "read_inventory", "read_locations"); err != nil {
		t.Fatalf("Shopify required read scopes failed verification: %v", err)
	}
	location, err := client.InventoryLocation(ctx, cfg.LocationGID)
	if err != nil {
		t.Fatalf("configured Shopify inventory location read failed: %v", err)
	}
	t.Logf("verified configured location: location_gid=%s active=%t", location.ID, location.IsActive)
	variants, err := client.AllProductVariants(ctx)
	if err != nil {
		t.Fatalf("complete Shopify product snapshot failed: %v", err)
	}
	var issues []string
	for _, canonicalSKU := range SandboxCanonicalSKUs {
		matches := make([]ProductVariant, 0, 1)
		for _, variant := range variants {
			if variant.SKU == canonicalSKU {
				matches = append(matches, variant)
			}
		}
		switch len(matches) {
		case 0:
			issues = append(issues, canonicalSKU+": missing")
		case 1:
			variant := matches[0]
			inventoryID := ""
			tracked, locationLevel := false, false
			if variant.InventoryItem != nil {
				inventoryID = variant.InventoryItem.ID
				tracked = variant.InventoryItem.Tracked
				_, locationLevel = quantityAtLocation(variant.InventoryItem, location.ID)
			}
			t.Logf("observed live listing: sku=%s status=%s product=%s variant=%s inventory_item=%s tracking=%t active_location_level=%t",
				canonicalSKU, variant.Product.Status, variant.Product.ID, variant.ID, inventoryID, tracked, locationLevel)
			if !productGIDPattern.MatchString(variant.Product.ID) || !variantGIDPattern.MatchString(variant.ID) {
				issues = append(issues, canonicalSKU+": invalid product/variant GID")
				continue
			}
			if variant.Product.Status != "ACTIVE" {
				issues = append(issues, canonicalSKU+": product is not Active")
				continue
			}
			if variant.InventoryItem == nil || !inventoryGIDPattern.MatchString(variant.InventoryItem.ID) || !variant.InventoryItem.Tracked {
				issues = append(issues, canonicalSKU+": inventory item is missing or not tracked")
				continue
			}
			if _, ok := quantityAtLocation(variant.InventoryItem, location.ID); !ok {
				issues = append(issues, canonicalSKU+": configured active location has no inventory level")
				continue
			}
			t.Logf("verified live listing: sku=%s product=%s variant=%s inventory_item=%s location=%s",
				canonicalSKU, variant.Product.ID, variant.ID, variant.InventoryItem.ID, location.ID)
		default:
			issues = append(issues, canonicalSKU+": duplicate Shopify variants")
		}
	}
	if len(issues) > 0 {
		t.Fatalf("LIVE_VERIFICATION_BLOCKED: %s", strings.Join(issues, "; "))
	}

	t.Logf("read-only Shopify acceptance passed: shop=%s shop_gid=%s currency=%s development_store=true remote_variants=%d location=%s",
		shop.MyshopifyDomain, shop.ID, shop.CurrencyCode, len(variants), location.ID)
}
