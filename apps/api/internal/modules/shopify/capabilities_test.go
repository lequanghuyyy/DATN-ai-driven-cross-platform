package shopify

import (
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestCapabilityScopeStatesSeparateRequestedFromGranted(t *testing.T) {
	cfg := config.ShopifyConfig{Enabled: true, ClientID: "client", ClientSecret: "secret"}
	for _, tc := range []struct {
		name      string
		required  []string
		requested []string
		granted   map[string]struct{}
		want      string
	}{
		{name: "missing from declaration", required: []string{"read_products"}, requested: []string{"read_inventory"}, granted: map[string]struct{}{}, want: CapabilityNotRequested},
		{name: "requested but not granted", required: []string{"read_products"}, requested: []string{"read_products", "read_inventory"}, granted: map[string]struct{}{"read_inventory": {}}, want: CapabilityNotGranted},
		{name: "write implies matching read", required: []string{"read_products"}, requested: []string{"write_products"}, granted: map[string]struct{}{"write_products": {}}, want: CapabilityGrantedUntested},
		{name: "unrelated write is insufficient", required: []string{"write_inventory"}, requested: []string{"write_products"}, granted: map[string]struct{}{"write_products": {}}, want: CapabilityNotRequested},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := statusForScopes(cfg, tc.requested, tc.granted, tc.required, nil)
			if got != tc.want {
				t.Fatalf("statusForScopes() = %s, want %s", got, tc.want)
			}
		})
	}
	status, _ := statusForScopes(cfg, nil, nil, []string{"read_products"}, errors.New("secret-fixture"))
	if status != CapabilityFailed {
		t.Fatalf("token error status = %s, want FAILED", status)
	}
}

func TestClassifySandboxSKURejectsDuplicateAndMismatchedData(t *testing.T) {
	core := coreSKURecord{ID: "core-variant", ProductTitle: "Minimalist Leather Tote", Currency: "VND", Color: "Black", Size: "41", Price: 125000}
	variant := ProductVariant{ID: "gid://shopify/ProductVariant/11", SKU: "SHOE-001-BLK-41", Price: "125000",
		Product:         Product{ID: "gid://shopify/Product/22", Title: core.ProductTitle, Status: "DRAFT"},
		SelectedOptions: []selectedOption{{Name: "Color", Value: core.Color}, {Name: "Size", Value: core.Size}}}
	verified := classifySandboxSKU(core, []ProductVariant{variant})
	if verified.VerificationStatus != CapabilityVerified || verified.ExternalVariantID != variant.ID || verified.ExternalInventoryItemID != "" {
		t.Fatalf("product read should verify product/variant without inventory scope: %+v", verified)
	}
	duplicate := classifySandboxSKU(core, []ProductVariant{variant, variant})
	if duplicate.VerificationStatus != "DUPLICATE" || duplicate.ExternalVariantID != "" {
		t.Fatalf("duplicate SKU was not blocked: %+v", duplicate)
	}
	variant.Price = "125001"
	conflict := classifySandboxSKU(core, []ProductVariant{variant})
	if conflict.VerificationStatus != "CONFLICT" || conflict.ExternalProductID != "" || conflict.ExternalVariantID != "" {
		t.Fatalf("mismatched remote data was mapped: %+v", conflict)
	}
}

func TestClassifySandboxSKURequiresExactCoreMarkerForDraftProduct(t *testing.T) {
	core := coreSKURecord{ID: "core-variant", ProductID: "core-product", ProductTitle: "Running Shoe 001",
		Currency: "VND", Color: "BLACK", Size: "43", Price: 990000}
	variants := []coreVariantExport{{ID: core.ID, SKU: "SHOE-001-BLK-41", Color: core.Color, Size: core.Size, Price: core.Price}}
	identity := sandboxProductIdentity{ID: sandboxIdentifier("sample.myshopify.com", core.ProductID, variants),
		Title: "OctoFlow sandbox SKU test - Running Shoe 001"}
	product := Product{ID: "gid://shopify/Product/22", Title: identity.Title, Status: "DRAFT",
		OctoflowCoreID: &productIdentityMetafield{Value: identity.ID}}
	variant := ProductVariant{ID: "gid://shopify/ProductVariant/11", SKU: "SHOE-001-BLK-41", Price: "990000",
		Product: product, SelectedOptions: []selectedOption{{Name: "Color", Value: core.Color}, {Name: "Size", Value: core.Size}}}
	if got := classifySandboxSKUForProduct(core, []ProductVariant{variant}, &identity); got.VerificationStatus != CapabilityVerified {
		t.Fatalf("exact sandbox product was not verified: %+v", got)
	}
	variant.Product.OctoflowCoreID.Value = "00000000-0000-4000-8000-000000000000"
	if got := classifySandboxSKUForProduct(core, []ProductVariant{variant}, &identity); got.VerificationStatus != "CONFLICT" {
		t.Fatalf("draft product with another Core identity was accepted: %+v", got)
	}
}

func TestSandboxIdentifierIsStableUUIDAndDraftReadbackIsExact(t *testing.T) {
	variants := []coreVariantExport{{SKU: "SHOE-001-BLK-41"}, {SKU: "SHOE-001-BLK-42"}}
	first := sandboxIdentifier("sample.myshopify.com", "core-product", variants)
	second := sandboxIdentifier("sample.myshopify.com", "core-product", []coreVariantExport{variants[1], variants[0]})
	if first != second || !productUUIDPattern.MatchString(first) {
		t.Fatalf("sandbox identifier is not a stable UUID: %q != %q", first, second)
	}
	expected := coreProductExport{Title: "sandbox", Variants: variants}
	actual := sandboxShopProduct{ID: "gid://shopify/Product/1", Title: "sandbox", Status: "DRAFT"}
	actual.Variants.Nodes = []sandboxProductVariant{
		{ID: "gid://shopify/ProductVariant/1", SKU: "SHOE-001-BLK-41", Price: "125000", SelectedOptions: []selectedOption{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "41"}}},
		{ID: "gid://shopify/ProductVariant/2", SKU: "SHOE-001-BLK-42", Price: "125000", SelectedOptions: []selectedOption{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "42"}}},
	}
	expected.Variants[0].Price, expected.Variants[0].Color, expected.Variants[0].Size = 125000, "Black", "41"
	expected.Variants[1].Price, expected.Variants[1].Color, expected.Variants[1].Size = 125000, "Black", "42"
	if !sameSandboxProduct(expected, actual) {
		t.Fatal("exact DRAFT product readback was rejected")
	}
	actual.Status = "ACTIVE"
	if sameSandboxProduct(expected, actual) {
		t.Fatal("active sandbox product was accepted as a safe DRAFT readback")
	}
}
