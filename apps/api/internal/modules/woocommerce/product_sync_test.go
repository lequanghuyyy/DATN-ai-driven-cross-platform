package woocommerce

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWooProductPayloadStartsAsDraftWithoutCoreStock(t *testing.T) {
	product := wooCoreProduct{ID: "10000000-0000-4000-8000-000000000001", Name: "Core Tee", Description: "Cotton", Currency: "VND",
		Variants: []wooCoreVariant{{ID: "20000000-0000-4000-8000-000000000001", SKU: "TEE-001", Color: "BLACK", Size: "M", Price: 125000}}}
	input := wooParentPayload(product, "simple", nil)
	if input["status"] != "draft" || hasWooInventoryWriteField(input) || input["regular_price"] != "125000" {
		t.Fatalf("simple create payload does not meet draft/stock/price contract: %+v", input)
	}
	if wooMetaValue([]WooMetaData{{Key: wooCoreProductMarker, Value: product.ID}}, wooCoreProductMarker) != product.ID {
		t.Fatal("Core ownership marker was not retained")
	}
}

func TestWooVariableProductPayloadMapsAttributesAndNeverSendsCoreQuantity(t *testing.T) {
	product := wooCoreProduct{ID: "10000000-0000-4000-8000-000000000002", Name: "Core Tee", Description: "Cotton", Currency: "VND",
		Attributes: map[string]string{"Material": "Cotton"}, Variants: []wooCoreVariant{
			{ID: "20000000-0000-4000-8000-000000000002", SKU: "TEE-BLK-M", Color: "BLACK", Size: "M", Price: 125000},
			{ID: "20000000-0000-4000-8000-000000000003", SKU: "TEE-WHT-M", Color: "WHITE", Size: "M", Price: 130000},
		}}
	input := wooParentPayload(product, "variable", nil)
	if input["status"] != "draft" || hasWooInventoryWriteField(input) {
		t.Fatalf("variable parent create payload included an unsafe field: %+v", input)
	}
	coreAttrs, variantAttrs := wooVariationAttributes(product.Variants)
	if !wooHasAttributeOptions(coreAttrs, []WooProductAttribute{{Name: "Color", Options: []string{"BLACK", "WHITE"}}, {Name: "Size", Options: []string{"M"}}}) {
		t.Fatalf("Core color/size options are missing: %+v", coreAttrs)
	}
	for i, variant := range product.Variants {
		payload := wooVariationPayload(variant, variantAttrs[i])
		if hasWooInventoryWriteField(payload) || payload["regular_price"] != strconv.FormatInt(variant.Price, 10) {
			t.Fatalf("variation payload carries stock or misses price: %+v", payload)
		}
		if !wooMetaEquals([]WooMetaData{{Key: wooCoreVariantMarker, Value: variant.ID}}, wooCoreVariantMarker, variant.ID) {
			t.Fatal("variation identity marker was not recorded")
		}
	}
}

func hasWooInventoryWriteField(payload map[string]any) bool {
	_, hasManageStock := payload["manage_stock"]
	_, hasQuantity := payload["stock_quantity"]
	return hasManageStock || hasQuantity
}

func TestWooVariationAttributeFallbackKeepsDuplicateCoreCombinationsDistinct(t *testing.T) {
	variants := []wooCoreVariant{
		{ID: "20000000-0000-4000-8000-000000000010", SKU: "ITEM-A", Color: "BLACK", Size: "M"},
		{ID: "20000000-0000-4000-8000-000000000011", SKU: "ITEM-B", Color: "BLACK", Size: "M"},
	}
	parent, children := wooVariationAttributes(variants)
	if len(parent) != 3 || parent[2].Name != "Variant SKU" || children[0]["Variant SKU"] != "ITEM-A" || children[1]["Variant SKU"] != "ITEM-B" {
		t.Fatalf("duplicate Core combinations must get a SKU option: parent=%+v children=%+v", parent, children)
	}
}

func TestWooSignedMediaURLIsScopedToCoreMediaAndExpires(t *testing.T) {
	productID, mediaID := "10000000-0000-4000-8000-000000000021", "30000000-0000-4000-8000-000000000022"
	urlValue, err := wooSignedMediaURL("https://api.example.test/prefix/api/v1/webhooks/woocommerce", "test-webhook-secret", productID, mediaID, "image/jpeg",
		time.Unix(1_800_000_000, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(urlValue)
	if err != nil || parsed.Path != "/prefix/api/v1/integrations/woocommerce/product-media/"+productID+"/"+mediaID+".jpg" {
		t.Fatalf("unexpected signed image path: %s, %v", urlValue, err)
	}
	if parsed.Query().Get("signature") != wooMediaSignature("test-webhook-secret", productID, mediaID, parsed.Query().Get("expires")) {
		t.Fatal("signed image URL did not authenticate its exact media identity and expiry")
	}
	if strings.Contains(urlValue, "test-webhook-secret") || !validWooIdempotencyKey("request-1:woo") || validWooIdempotencyKey("bad?key") {
		t.Fatal("secret leaked into the signed URL or idempotency validation failed")
	}
}

func TestWooPriceReadbackUsesExactDecimalArithmetic(t *testing.T) {
	if !wooPriceEquals("125000.00", 125000) || !wooPriceEquals("00125000", 125000) || wooPriceEquals("125000.01", 125000) {
		t.Fatal("Woo price read-back comparison must be exact and decimal-safe")
	}
}

func TestWooPublicationStatePreservesManualPrivateAndPendingStatuses(t *testing.T) {
	for status, want := range map[string]string{"draft": "draft", "publish": "published", "private": "private", "pending": "pending", "trash": "conflict"} {
		if got := wooPublicationState(status); got != want {
			t.Errorf("wooPublicationState(%q)=%q, want %q", status, got, want)
		}
	}
}
