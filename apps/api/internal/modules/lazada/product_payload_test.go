package lazada

import (
	"encoding/json"
	"strings"
	"testing"
)

func payloadImageState(variantID string) ProductImageState {
	state := readyImageState()
	state.Items = append(state.Items, ImageAsset{CoreMediaID: "12345678-1234-4234-8234-123456789ac0",
		VariantID: variantID, Scope: "variant", Status: "ready", LazadaURL: "https://img.lazada.vn/sku.jpg"})
	return state
}

func readyImageState() ProductImageState {
	state := testImageState()
	state.Items[0].LazadaURL = "https://img.lazada.vn/product.jpg"
	return state
}

func salePropAttribute(name string) categoryAttribute {
	return categoryAttribute{Name: name, Type: "sku", InputType: "enuminput",
		Mandatory: json.RawMessage("true"), SaleProp: json.RawMessage("1")}
}

func payloadInput(t *testing.T) publishBuildInput {
	t.Helper()
	core, spec := testProductSpec()
	return publishBuildInput{
		Core: core, Spec: spec, Images: readyImageState(),
		Prices:      map[string]channelPrice{preflightVariantID: {Currency: "VND", Amount: "125000"}},
		SellerModel: "standard", Operation: publishOperationCreate,
	}
}

func payloadJSON(t *testing.T, input publishBuildInput) map[string]any {
	t.Helper()
	payload, err := buildProductPayload(input)
	if err != nil {
		t.Fatalf("buildProductPayload: %v", err)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	product, ok := decoded["Request"].(map[string]any)["Product"].(map[string]any)
	if !ok {
		t.Fatalf("payload has no Request.Product: %s", encoded)
	}
	return product
}

func payloadSKUs(t *testing.T, product map[string]any) []map[string]any {
	t.Helper()
	skus, ok := product["Skus"].(map[string]any)["Sku"].([]any)
	if !ok || len(skus) == 0 {
		t.Fatalf("payload has no Skus.Sku: %+v", product)
	}
	out := make([]map[string]any, 0, len(skus))
	for _, item := range skus {
		out = append(out, item.(map[string]any))
	}
	return out
}

func TestLazadaOptionLabelsUseStableKeysInPreflightAndPayload(t *testing.T) {
	var attribute categoryAttribute
	if err := json.Unmarshal([]byte(`{"name":"material","attribute_type":"normal","input_type":"singleselect","is_mandatory":1,"options":[{"name":"Vải cotton","en_name":"Cotton"}]}`), &attribute); err != nil {
		t.Fatal(err)
	}
	input := testPreflightInput()
	input.Core.Attributes = map[string]string{}
	input.Core.Attributes["material"] = "Vải cotton"
	input.Category = testCategory(attribute)
	if result := evaluatePreflight(input); hasPreflightIssue(result, "CATEGORY_ATTRIBUTE_INVALID", "material", "") || !result.DataReady {
		t.Fatalf("localized Core option should validate against Lazada metadata: %+v", result.Issues)
	}
	publish := payloadInput(t)
	publish.Core.Attributes = map[string]string{}
	publish.Core.Attributes["material"] = "Vải cotton"
	publish.CategoryAttributes = []categoryAttribute{attribute}
	attributes := payloadJSON(t, publish)["Attributes"].(map[string]any)
	if attributes["material"] != "Cotton" {
		t.Fatalf("Lazada must receive en_name rather than localized label: %+v", attributes)
	}
}

func TestBuildProductPayloadSingleSKUUsesSavedStateAndZeroQuantity(t *testing.T) {
	input := payloadInput(t)
	product := payloadJSON(t, input)
	if product["PrimaryCategory"] != "12345" {
		t.Fatalf("category not sent: %+v", product)
	}
	attributes := product["Attributes"].(map[string]any)
	if attributes["name"] != "Test product" || attributes["brand_id"] != "1" {
		t.Fatalf("Core name or brand missing: %+v", attributes)
	}
	images := product["Images"].(map[string]any)["Image"].([]any)
	if len(images) != 1 || images[0] != "https://img.lazada.vn/product.jpg" {
		t.Fatalf("product image not taken from the private mapping: %+v", images)
	}
	skus := payloadSKUs(t, product)
	sku := skus[0]
	if sku["SellerSku"] != "TEST-SKU" || sku["quantity"] != "0" || sku["price"] != "125000" {
		t.Fatalf("unexpected SKU payload: %+v", sku)
	}
	if _, exists := sku["supply_price"]; exists {
		t.Fatalf("standard seller must not receive Market Ease supply_price: %+v", sku)
	}
	if sku["package_length"] != "10.5" || sku["package_weight"] != "0.5" {
		t.Fatalf("seller-confirmed package missing: %+v", sku)
	}
	if _, exists := sku["SkuId"]; exists {
		t.Fatalf("create must not send a remote SkuId: %+v", sku)
	}
}

func TestBuildProductPayloadOmitsSalePropsForSingleSKU(t *testing.T) {
	input := payloadInput(t)
	input.Core.Variants[0].Color, input.Core.Variants[0].Size = "AZ", "24"
	input.CategoryAttributes = []categoryAttribute{salePropAttribute("color"), salePropAttribute("size")}
	sku := payloadSKUs(t, payloadJSON(t, input))[0]
	if _, exists := sku["saleProp"]; exists {
		t.Fatalf("single-SKU product must not define Lazada variation axes: %+v", sku)
	}
	if _, exists := sku["color"]; exists {
		t.Fatalf("single-SKU sale property must not be sent as a SKU attribute: %+v", sku)
	}
	if _, exists := sku["size"]; exists {
		t.Fatalf("single-SKU sale property must not be sent as a SKU attribute: %+v", sku)
	}
}

func TestBuildProductPayloadUsesBrandIDAndSkipsOptionalImageAttributes(t *testing.T) {
	input := payloadInput(t)
	input.Core.Variants[0].Color, input.Core.Variants[0].Size = "AZ", "24"
	input.Core.PackageLengthMM, input.Core.PackageWidthMM = 120, 120
	input.Core.PackageHeightMM, input.Core.PackageWeightGrams = 119, 120
	input.Spec.SKUs[0] = SKUSpec{VariantID: preflightVariantID, Attributes: map[string]string{}}
	input.CategoryAttributes = []categoryAttribute{
		{Name: "brand", Type: "normal", InputType: "singleSelect", Mandatory: json.RawMessage(`1`)},
		{Name: "Size_Chart_Image", Type: "sku", InputType: "img"},
		{Name: "color_thumbnail", Type: "sku", InputType: "img"},
	}
	product := payloadJSON(t, input)
	attributes := product["Attributes"].(map[string]any)
	if attributes["brand_id"] != "1" {
		t.Fatalf("selected brand_id missing: %+v", attributes)
	}
	if _, exists := attributes["brand"]; exists {
		t.Fatalf("deprecated brand name must not be sent with brand_id: %+v", attributes)
	}
	sku := payloadSKUs(t, product)[0]
	if sku["package_length"] != "12" || sku["package_height"] != "11.9" || sku["package_weight"] != "0.12" {
		t.Fatalf("Core package measurements missing: %+v", sku)
	}
	if _, exists := sku["Size_Chart_Image"]; exists {
		t.Fatalf("size must not be used as a size chart image: %+v", sku)
	}
	if _, exists := sku["color_thumbnail"]; exists {
		t.Fatalf("color must not be used as a thumbnail image: %+v", sku)
	}
}

func TestBuildProductPayloadMarketEaseUsesSupplyPrice(t *testing.T) {
	input := payloadInput(t)
	input.SellerModel = "market_ease"
	sku := payloadSKUs(t, payloadJSON(t, input))[0]
	if sku["supply_price"] != "125000" {
		t.Fatalf("Market Ease price not sent as supply_price: %+v", sku)
	}
	if _, exists := sku["price"]; exists {
		t.Fatalf("Market Ease must not send a standard price: %+v", sku)
	}
}

func TestBuildProductPayloadUsesCorePriceWhenNoOverride(t *testing.T) {
	input := payloadInput(t)
	input.Prices = map[string]channelPrice{}
	sku := payloadSKUs(t, payloadJSON(t, input))[0]
	if sku["price"] != "100000" {
		t.Fatalf("Core price fallback missing: %+v", sku)
	}
}

func TestBuildProductPayloadMultiSKUCarriesSalePropsAndImages(t *testing.T) {
	input := payloadInput(t)
	second := corePublicationVariant{ID: preflightSecondVariantID, SKU: "TEST-SKU-BLUE-L", Color: "Blue",
		Size: "L", Active: true, Price: input.Core.Variants[0].Price}
	input.Core.Variants[0].Color, input.Core.Variants[0].Size = "Red", "M"
	input.Core.Variants = append(input.Core.Variants, second)
	input.Spec.SKUs = append(input.Spec.SKUs, SKUSpec{VariantID: preflightSecondVariantID,
		PackageLength: "10.5", PackageWidth: "4", PackageHeight: "2", PackageWeight: "0.5",
		PackageSource: "manual", Attributes: map[string]string{}})
	input.CategoryAttributes = []categoryAttribute{salePropAttribute("color"), salePropAttribute("size")}
	input.Images = payloadImageState(preflightVariantID)
	skus := payloadSKUs(t, payloadJSON(t, input))
	if len(skus) != 2 {
		t.Fatalf("expected two remote SKUs: %+v", skus)
	}
	if _, exists := skus[0]["color"]; exists {
		t.Fatalf("sale property must not also appear at SKU root: %+v", skus[0])
	}
	if _, exists := skus[0]["size"]; exists {
		t.Fatalf("sale property must not also appear at SKU root: %+v", skus[0])
	}
	sale, ok := skus[0]["saleProp"].(map[string]any)
	if !ok {
		t.Fatalf("saleProp must be a JSON object: %+v", skus[0])
	}
	if sale["color"] != "Red" || sale["size"] != "M" {
		t.Fatalf("saleProp missing variant values: %+v", sale)
	}
	if _, exists := skus[0]["Images"]; !exists {
		t.Fatalf("SKU image was dropped: %+v", skus[0])
	}

	input.Core.Variants[1].Color, input.Core.Variants[1].Size = "Red", "M"
	if _, err := buildProductPayload(input); err == nil || !strings.Contains(err.Error(), "SALE_PROP_DUPLICATE") {
		t.Fatalf("duplicate sale properties were accepted: %v", err)
	}
}

func TestBuildProductPayloadRejectsMissingRequiredFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*publishBuildInput)
		code   string
	}{
		{"brand", func(in *publishBuildInput) { in.Spec.BrandID = "" }, "BRAND_REQUIRED"},
		{"category", func(in *publishBuildInput) { in.Spec.CategoryID = "" }, "CATEGORY_REQUIRED"},
		{"image", func(in *publishBuildInput) {
			in.Images.Items[0].Status = "failed"
		}, "PRODUCT_IMAGE_REQUIRED"},
		{"package", func(in *publishBuildInput) {
			in.Spec.SKUs[0].PackageSource = ""
			in.Core.PackageLengthMM = 0
		}, "PACKAGE_MEASURE_REQUIRED"},
		{"price", func(in *publishBuildInput) {
			in.Prices = map[string]channelPrice{}
			in.Core.Variants[0].Price = nil
		}, "CHANNEL_PRICE_REQUIRED"},
	}
	for _, testCase := range cases {
		input := payloadInput(t)
		testCase.mutate(&input)
		if _, err := buildProductPayload(input); err == nil || !strings.Contains(err.Error(), testCase.code) {
			t.Errorf("%s: expected %s, got %v", testCase.name, testCase.code, err)
		}
	}
}

func TestBuildProductPayloadFallsBackToCorePackage(t *testing.T) {
	input := payloadInput(t)
	input.Spec.SKUs[0] = SKUSpec{VariantID: preflightVariantID, Attributes: map[string]string{}}
	input.Core.PackageLengthMM, input.Core.PackageWidthMM = 150, 40
	input.Core.PackageHeightMM, input.Core.PackageWeightGrams = 20, 500
	sku := payloadSKUs(t, payloadJSON(t, input))[0]
	if sku["package_length"] != "15" || sku["package_width"] != "4" ||
		sku["package_height"] != "2" || sku["package_weight"] != "0.5" {
		t.Fatalf("Core package conversion is wrong: %+v", sku)
	}
}

func TestBuildProductPayloadUpdateOmitsQuantityAndSendsSKUIdentity(t *testing.T) {
	input := payloadInput(t)
	input.Operation = publishOperationUpdate
	input.ItemID = "123456789"
	input.RemoteSKUIDs = map[string]string{"TEST-SKU": "987654321"}
	product := payloadJSON(t, input)
	if product["ItemId"] != "123456789" {
		t.Fatalf("update payload lost ItemId: %+v", product)
	}
	if _, exists := product["PrimaryCategory"]; exists {
		t.Fatalf("update payload must not resend PrimaryCategory: %+v", product)
	}
	sku := payloadSKUs(t, product)[0]
	if _, exists := sku["quantity"]; exists {
		t.Fatalf("update payload must not touch quantity: %+v", sku)
	}
	if sku["SkuId"] != "987654321" {
		t.Fatalf("update payload lost remote SkuId: %+v", sku)
	}
}

func TestPublishIntentFingerprintTracksPriceVersionAndSpec(t *testing.T) {
	input := payloadInput(t)
	core, spec, prices, images := input.Core, input.Spec, input.Prices, input.Images
	base := publishIntentFingerprint("channel", "product", publishOperationCreate, "standard", core, spec, prices, images)
	if again := publishIntentFingerprint("channel", "product", publishOperationCreate, "standard", core, spec, prices, images); again != base {
		t.Fatalf("fingerprint is not deterministic")
	}
	changed := publishIntentFingerprint("channel", "product", publishOperationUpdate, "standard", core, spec, prices, images)
	if changed == base {
		t.Fatalf("operation must change the fingerprint")
	}
	core.Version++
	if versioned := publishIntentFingerprint("channel", "product", publishOperationCreate, "standard", core, spec, prices, images); versioned == base {
		t.Fatalf("Core version change must change the fingerprint")
	}
	core.Version--
	spec.SKUs[0].PackageWeight = "0.6"
	if packaged := publishIntentFingerprint("channel", "product", publishOperationCreate, "standard", core, spec, prices, images); packaged == base {
		t.Fatalf("saved package change must change the fingerprint")
	}
}

func TestQCAndRemoteProductParsing(t *testing.T) {
	var envelope qcEnvelope
	if err := json.Unmarshal([]byte(`{"data":[{"seller_sku":"A","status":"approved","reason_code":"","reason":""},
		{"SellerSKU":"B","Status":"liveRejected","reason_code":"IMAGE","reason":"Anh mo"}]}`), &envelope); err != nil {
		t.Fatal(err)
	}
	entries, err := envelope.entries()
	if err != nil || len(entries) != 2 {
		t.Fatalf("QC entries not parsed: %v %+v", err, entries)
	}
	if classifyQCStatus(entries[0].status()) != "approved" || classifyQCStatus(entries[1].status()) != "rejected" {
		t.Fatalf("QC statuses misclassified: %+v", entries)
	}
	var create createProductResult
	if err := json.Unmarshal([]byte(`{"item_id":"12345","sku_list":[{"SkuId":"99","SellerSku":"SKU","ShopSku":"SHOP"}]}`), &create); err != nil {
		t.Fatal(err)
	}
	skus := create.allSKUs()
	if len(skus) != 1 || skus[0].id() != "99" || skus[0].sellerSKU() != "SKU" || skus[0].shopSKU() != "SHOP" {
		t.Fatalf("remote create result not parsed: %+v", skus)
	}
	var detail remoteProductDetail
	if err := json.Unmarshal([]byte(`{"item_id":12345,"status":"active","skus":[{"SkuId":99,"SellerSku":"SKU","ShopSku":"SHOP","price":"100000.0000"}]}`), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.itemID() != "12345" || len(detail.SKUs) != 1 || detail.SKUs[0].Price.Value != "100000.0000" {
		t.Fatalf("remote product not parsed: %+v", detail)
	}
	if !validRemoteItemID("12345") || validRemoteItemID("012") || validRemoteItemID("abc") {
		t.Fatalf("remote item id validation is wrong")
	}
}
