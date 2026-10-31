package ebay

import (
	"encoding/json"
	"testing"
)

func TestInventoryItemUpdatePreservesQuantityAndNewItemStartsAtZero(t *testing.T) {
	product := ebayCoreProduct{Name: "Core product", Description: "Core description"}
	variant := ebayCoreVariant{SKU: "CORE-001", Color: "Black", Size: "M"}
	spec := EbayProductSpec{Condition: "NEW", ImageURLs: []string{"https://images.example.test/item.jpg"}, VariationAspects: map[string]string{"Color": "color"}}
	patch := inventoryItemPatch(product, variant, spec)
	availability, ok := patch["availability"].(map[string]any)
	if !ok {
		t.Fatal("new Inventory Item patch must establish a safe availability quantity")
	}
	shipTo, ok := availability["shipToLocationAvailability"].(map[string]any)
	if !ok || shipTo["quantity"] != 0 {
		t.Fatalf("new Inventory Item quantity = %#v, want 0", availability)
	}

	remote := []byte(`{"sku":"CORE-001","condition":"NEW","availability":{"shipToLocationAvailability":{"quantity":7,"fulfillmentTime":{"value":2,"unit":"DAY"}}},"product":{"title":"Old title","description":"Old description","imageUrls":["https://old.example.test/item.jpg"],"aspects":{"Color":["Black"]}}}`)
	delete(patch, "availability")
	merged := mergePreservingUnknown(remote, patch, []string{"product.aspects", "product.imageUrls"})
	encoded, err := json.Marshal(merged)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Availability struct {
			ShipTo struct {
				Quantity        int            `json:"quantity"`
				FulfillmentTime map[string]any `json:"fulfillmentTime"`
			} `json:"shipToLocationAvailability"`
		} `json:"availability"`
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if got.Availability.ShipTo.Quantity != 7 || got.Availability.ShipTo.FulfillmentTime["unit"] != "DAY" {
		t.Fatalf("catalogue replacement changed remote quantity or fulfillment time: %s", encoded)
	}
}

func TestEbayOfferPatchUsesMarketplaceAndDoesNotZeroQuantityOnUpdate(t *testing.T) {
	product := ebayCoreProduct{Name: "Core product", Description: "Description"}
	variant := ebayCoreVariant{SKU: "CORE-002"}
	spec := EbayProductSpec{MarketplaceID: "EBAY_US", CategoryID: "123", MerchantLocationKey: "LOC", PriceCurrency: "USD", Prices: map[string]string{"CORE-002": "19.95"}, PaymentPolicyID: "PAY", FulfillmentPolicyID: "SHIP", ReturnPolicyID: "RET"}
	create := offerPatch(product, variant, spec, true)
	if create["marketplaceId"] != "EBAY_US" || create["availableQuantity"] != 0 {
		t.Fatalf("new Offer patch = %#v; expected marketplace and safe zero quantity", create)
	}
	update := offerPatch(product, variant, spec, false)
	if update["marketplaceId"] != "EBAY_US" {
		t.Fatalf("updated Offer lost marketplace ID: %#v", update)
	}
	if _, exists := update["availableQuantity"]; exists {
		t.Fatal("offer replacement update must preserve remote available quantity")
	}
	remote, _ := json.Marshal(map[string]any{"offerId": "offer", "sku": "CORE-002", "marketplaceId": "EBAY_US", "categoryId": "123", "merchantLocationKey": "LOC", "pricingSummary": map[string]any{"price": map[string]string{"value": "19.95", "currency": "USD"}}, "listingPolicies": map[string]string{"paymentPolicyId": "PAY", "fulfillmentPolicyId": "SHIP", "returnPolicyId": "RET"}})
	if !offerMatchesDesired(remote, variant, spec) {
		t.Fatal("desired Offer readback should compare against the configured marketplace")
	}
	spec.MarketplaceID = "EBAY_CA"
	if offerMatchesDesired(remote, variant, spec) {
		t.Fatal("Offer readback from a different marketplace must not be accepted")
	}
}

func TestInventoryGroupReadbackRequiresExactVariationDefinition(t *testing.T) {
	product := ebayCoreProduct{Name: "Core product", Description: "Description", Variants: []ebayCoreVariant{{SKU: "CORE-RED-S", Color: "Red", Size: "S"}, {SKU: "CORE-RED-M", Color: "Red", Size: "M"}}}
	spec := EbayProductSpec{ImageURLs: []string{"https://images.example.test/item.jpg"}, Aspects: map[string][]string{"Brand": {"OctoFlow"}}, VariationAspects: map[string]string{"Color": "color", "Size": "size"}}
	group := map[string]any{"variantSKUs": []string{"CORE-RED-S", "CORE-RED-M"}, "title": product.Name, "description": product.Description, "imageUrls": spec.ImageURLs, "aspects": spec.Aspects, "variesBy": map[string]any{"specifications": ebayVariationSpecs(product, spec)}}
	raw, err := json.Marshal(group)
	if err != nil {
		t.Fatal(err)
	}
	if !inventoryGroupMatches(raw, product, spec) {
		t.Fatal("exact variation group readback should pass")
	}
	group["variesBy"] = map[string]any{"specifications": []ebayVariationSpec{{Name: "Color", Values: []string{"Red"}}}}
	raw, _ = json.Marshal(group)
	if inventoryGroupMatches(raw, product, spec) {
		t.Fatal("readback with a missing variation axis must fail")
	}
}
