package lazada

import (
	"encoding/json"
	"testing"
)

const preflightProductID = "12345678-1234-4234-8234-123456789abc"
const preflightVariantID = "12345678-1234-4234-8234-123456789abd"
const preflightSecondVariantID = "12345678-1234-4234-8234-123456789abe"

func testProductSpec() (corePublicationProduct, ProductSpec) {
	price := int64(100000)
	core := corePublicationProduct{Name: "Test product", Status: "active", Currency: "VND", Active: true, Version: 3,
		Variants: []corePublicationVariant{{ID: preflightVariantID, SKU: "TEST-SKU", Active: true, Price: &price}}}
	spec := ProductSpec{CategoryID: "12345", BrandID: "1", BrandName: "Test brand", Images: []string{}, ExpectedCoreVersion: 3,
		Attributes: map[string]string{},
		SKUs:       []SKUSpec{{VariantID: preflightVariantID, PackageLength: "10.5", PackageWidth: "4", PackageHeight: "2", PackageWeight: "0.5", PackageSource: "manual", Attributes: map[string]string{}}}}
	return core, spec
}

func testImageState() ProductImageState {
	state := ProductImageState{Ready: true, Accepted: 1, ProductImages: 1, PrimaryReady: true,
		Items: []ImageAsset{{CoreMediaID: "12345678-1234-4234-8234-123456789abf", Scope: "product", IsPrimary: true, Status: "ready"}}}
	return state
}

func testCategory(attrs ...categoryAttribute) categoryVerification {
	return categoryVerification{TreeChecked: true, Found: true, Leaf: true, AttributesChecked: true, Attributes: attrs}
}

func testPreflightInput() preflightInput {
	core, spec := testProductSpec()
	return preflightInput{
		ProductID:           preflightProductID,
		Core:                core,
		Spec:                spec,
		Category:            testCategory(),
		Images:              testImageState(),
		Prices:              map[string]channelPrice{preflightVariantID: {Currency: "VND", Amount: "100000"}},
		ConnectionReady:     true,
		ProductWriteEnabled: false,
	}
}

func hasPreflightIssue(result ProductPreflight, code, field, variantID string) bool {
	for _, issue := range result.Issues {
		if issue.Code == code && issue.Field == field && issue.VariantID == variantID {
			return true
		}
	}
	return false
}

func TestPreflightSeparatesReadinessDimensions(t *testing.T) {
	input := testPreflightInput()
	result := evaluatePreflight(input)
	if !result.DataReady || !result.MediaReady || !result.ConnectionReady {
		t.Fatalf("complete local data and media must be ready: %+v", result)
	}
	if result.ProductWriteEnabled || result.PublishReady {
		t.Fatalf("publishing must stay disabled while product writes are disabled: %+v", result)
	}
	input.ProductWriteEnabled = true
	result = evaluatePreflight(input)
	if !result.PublishReady {
		t.Fatalf("all readiness dimensions should publish when writes are enabled: %+v", result)
	}

	input = testPreflightInput()
	input.Images.Ready = false
	input.Images.Issues = []PreflightIssue{{Code: "LAZADA_IMAGE_NOT_PREPARED", Field: "images"}}
	result = evaluatePreflight(input)
	if result.DataReady != true || result.MediaReady || result.PublishReady {
		t.Fatalf("media failure must not be reported as a data failure: %+v", result)
	}
	if !hasPreflightIssue(result, "LAZADA_IMAGE_NOT_PREPARED", "images", "") {
		t.Fatalf("image issue missing: %+v", result.Issues)
	}

	input = testPreflightInput()
	input.ConnectionReady = false
	input.ConnectionIssues = []PreflightIssue{{Code: "CHANNEL_NOT_CONNECTED", Field: "connection"}}
	result = evaluatePreflight(input)
	if !result.DataReady || !result.MediaReady || result.ConnectionReady || result.PublishReady {
		t.Fatalf("connection readiness must be independent: %+v", result)
	}
	if !hasPreflightIssue(result, "CHANNEL_NOT_CONNECTED", "connection", "") {
		t.Fatalf("connection issue missing: %+v", result.Issues)
	}
}

func TestPreflightRejectsStaleCoreAndInvalidCategory(t *testing.T) {
	input := testPreflightInput()
	input.Core.Version = 4
	result := evaluatePreflight(input)
	if result.DataReady || !hasPreflightIssue(result, "CORE_SPEC_STALE", "expected_core_version", "") {
		t.Fatalf("stale Core version was accepted: %+v", result)
	}

	input = testPreflightInput()
	input.SpecStale = true
	result = evaluatePreflight(input)
	if result.DataReady || !hasPreflightIssue(result, "CORE_SPEC_STALE", "core_snapshot", "") {
		t.Fatalf("stale snapshot was accepted: %+v", result)
	}

	input = testPreflightInput()
	input.Category.Leaf = false
	result = evaluatePreflight(input)
	if !hasPreflightIssue(result, "CATEGORY_NOT_LEAF", "category_id", "") {
		t.Fatalf("non-leaf category was accepted: %+v", result.Issues)
	}

	input = testPreflightInput()
	input.Spec.CategoryID = ""
	result = evaluatePreflight(input)
	if !hasPreflightIssue(result, "CATEGORY_REQUIRED", "category_id", "") {
		t.Fatalf("missing category was accepted: %+v", result.Issues)
	}
}

func TestPreflightRequiresVerifiedBrandWhenMandatory(t *testing.T) {
	input := testPreflightInput()
	input.Spec.BrandID, input.Spec.BrandName = "", ""
	input.Category = testCategory(categoryAttribute{Name: "brand_id", Type: "normal", Mandatory: json.RawMessage(`1`)})
	result := evaluatePreflight(input)
	if !hasPreflightIssue(result, "BRAND_REQUIRED", "brand_id", "") {
		t.Fatalf("mandatory brand was skipped: %+v", result.Issues)
	}

	input.Spec.BrandID = "not-a-brand"
	input.Spec.BrandName = "Brand"
	result = evaluatePreflight(input)
	if !hasPreflightIssue(result, "BRAND_INVALID", "brand_id", "") {
		t.Fatalf("invalid brand id was accepted: %+v", result.Issues)
	}
}

func TestPreflightUsesBrandIDAndCorePackageWithoutInventingImageAttributes(t *testing.T) {
	input := testPreflightInput()
	input.ProductWriteEnabled = true
	input.Core.Variants[0].Color, input.Core.Variants[0].Size = "AZ", "24"
	input.Core.PackageLengthMM, input.Core.PackageWidthMM = 120, 120
	input.Core.PackageHeightMM, input.Core.PackageWeightGrams = 119, 120
	input.Spec.SKUs[0] = SKUSpec{VariantID: preflightVariantID, Attributes: map[string]string{}}
	input.Category = testCategory(
		categoryAttribute{Name: "brand", Type: "normal", InputType: "singleSelect", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "Size_Chart_Image", Type: "sku", InputType: "img"},
		categoryAttribute{Name: "color_thumbnail", Type: "sku", InputType: "img"},
		categoryAttribute{Name: "package_weight", Type: "sku", InputType: "numeric", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "package_width", Type: "sku", InputType: "numeric", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "package_length", Type: "sku", InputType: "numeric", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "package_height", Type: "sku", InputType: "numeric", Mandatory: json.RawMessage(`1`)},
	)
	result := evaluatePreflight(input)
	if !result.PublishReady {
		t.Fatalf("selected brand and complete Core package must pass: %+v", result.Issues)
	}
}

func TestPreflightChecksEachSKUAndCategoryAttributes(t *testing.T) {
	input := testPreflightInput()
	input.Category = testCategory(
		categoryAttribute{Name: "color", Type: "sku", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "material", Type: "normal", Mandatory: json.RawMessage(`"true"`)},
	)
	input.Spec.Attributes = map[string]string{}
	result := evaluatePreflight(input)
	if !hasPreflightIssue(result, "CATEGORY_ATTRIBUTE_REQUIRED", "material", "") {
		t.Fatalf("mandatory normal attribute was skipped: %+v", result.Issues)
	}
	input.Spec.Attributes = map[string]string{"material": "Cotton"}
	input.Spec.SKUs[0].Attributes = nil
	result = evaluatePreflight(input)
	if !hasPreflightIssue(result, "SKU_ATTRIBUTE_REQUIRED", "color", preflightVariantID) {
		t.Fatalf("missing per-SKU issue: %+v", result.Issues)
	}
	input.Spec.SKUs[0].Attributes = map[string]string{"color": "Black"}
	result = evaluatePreflight(input)
	if !result.DataReady {
		t.Fatalf("locally complete data should be ready: %+v", result.Issues)
	}
}

func TestPreflightDoesNotRequireSalePropsForSingleSKU(t *testing.T) {
	input := testPreflightInput()
	input.ProductWriteEnabled = true
	input.Category = testCategory(
		categoryAttribute{Name: "color", Type: "sku", Mandatory: json.RawMessage(`1`), SaleProp: json.RawMessage(`1`)},
		categoryAttribute{Name: "size", Type: "sku", Mandatory: json.RawMessage(`1`), SaleProp: json.RawMessage(`1`)},
	)
	result := evaluatePreflight(input)
	if !result.PublishReady || hasPreflightIssue(result, "SKU_ATTRIBUTE_REQUIRED", "color", preflightVariantID) ||
		hasPreflightIssue(result, "SKU_ATTRIBUTE_REQUIRED", "size", preflightVariantID) {
		t.Fatalf("sale properties should be optional for a single SKU: %+v", result.Issues)
	}
}

func TestPreflightUsesCoreInheritedValues(t *testing.T) {
	input := testPreflightInput()
	input.Core.Description = "Core description"
	input.Core.ShortDescription = "Core short description"
	input.Core.Attributes = map[string]string{"material": "Cotton"}
	input.Core.Variants[0].Color = "Black"
	input.Spec.Attributes = map[string]string{}
	input.Spec.SKUs[0].Attributes = map[string]string{}
	input.Category = testCategory(
		categoryAttribute{Name: "description", Type: "normal", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "short_description", Type: "normal", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "material", Type: "normal", Mandatory: json.RawMessage(`1`)},
		categoryAttribute{Name: "color", Type: "sku", Mandatory: json.RawMessage(`1`)},
	)
	result := evaluatePreflight(input)
	if !result.DataReady {
		t.Fatalf("Core inherited values were not applied: %+v", result.Issues)
	}
}

func TestPreflightRejectsMissingOrDuplicateSKU(t *testing.T) {
	input := testPreflightInput()
	input.Spec.SKUs = nil
	result := evaluatePreflight(input)
	if !hasPreflightIssue(result, "SKU_SPEC_REQUIRED", "skus", preflightVariantID) {
		t.Fatalf("missing SKU was accepted: %+v", result.Issues)
	}
	input.Spec.SKUs = []SKUSpec{testSKU(), testSKU()}
	result = evaluatePreflight(input)
	if !hasPreflightIssue(result, "SKU_SPEC_DUPLICATE_OR_INVALID", "skus", preflightVariantID) {
		t.Fatalf("duplicate SKU was accepted: %+v", result.Issues)
	}
}

func TestPreflightRequiresDistinctSalePropertiesForMultipleSKUs(t *testing.T) {
	input := testPreflightInput()
	price := int64(100000)
	input.Core.Variants = append(input.Core.Variants, corePublicationVariant{ID: preflightSecondVariantID, SKU: "TEST-SKU-2", Active: true, Price: &price})
	second := testSKU()
	second.VariantID = preflightSecondVariantID
	input.Spec.SKUs = append(input.Spec.SKUs, second)
	input.Spec.SKUs[0].Attributes = map[string]string{}
	input.Spec.SKUs[1].Attributes = map[string]string{}
	input.Prices[preflightSecondVariantID] = channelPrice{Currency: "VND", Amount: "100000"}
	input.Category = testCategory(categoryAttribute{Name: "color_family", Type: "sku", SaleProp: json.RawMessage(`1`)})
	result := evaluatePreflight(input)
	if !hasPreflightIssue(result, "SALE_PROP_REQUIRED", "sale_prop", preflightSecondVariantID) {
		t.Fatalf("missing sale property was accepted: %+v", result.Issues)
	}
	input.Spec.SKUs[0].Attributes["color_family"] = "Black"
	input.Spec.SKUs[1].Attributes["color_family"] = "Black"
	result = evaluatePreflight(input)
	if !hasPreflightIssue(result, "SALE_PROP_DUPLICATE", "sale_prop", preflightSecondVariantID) {
		t.Fatalf("duplicate sale property was accepted: %+v", result.Issues)
	}
	input.Spec.SKUs[1].Attributes = map[string]string{"color_family": "White"}
	result = evaluatePreflight(input)
	if !result.DataReady {
		t.Fatalf("distinct sale properties should pass local checks: %+v", result.Issues)
	}
}

func testSKU() SKUSpec {
	_, spec := testProductSpec()
	return spec.SKUs[0]
}

func TestPreflightRequiresChannelPricePerVariant(t *testing.T) {
	input := testPreflightInput()
	input.Core.Variants[0].Price = nil
	input.Prices = map[string]channelPrice{}
	result := evaluatePreflight(input)
	if !hasPreflightIssue(result, "CHANNEL_PRICE_REQUIRED", "price", preflightVariantID) {
		t.Fatalf("missing channel and Core price was accepted: %+v", result.Issues)
	}
	input.Prices[preflightVariantID] = channelPrice{Currency: "USD", Amount: "100000"}
	result = evaluatePreflight(input)
	if !hasPreflightIssue(result, "CHANNEL_PRICE_CURRENCY", "price", preflightVariantID) {
		t.Fatalf("non-VND channel price was accepted: %+v", result.Issues)
	}
	input.Prices = map[string]channelPrice{}
	input.Core.Variants[0].Price = testPrice(100000)
	result = evaluatePreflight(input)
	if !result.DataReady {
		t.Fatalf("Core price fallback was not accepted: %+v", result.Issues)
	}
	if len(result.Prices) != 1 || result.Prices[0].Source != "core" {
		t.Fatalf("Core price source was not reported: %+v", result.Prices)
	}
	for _, value := range []string{"0", "0.0000", "01", "1e3", "-1", "100000000000000"} {
		if validChannelPrice(value) {
			t.Errorf("invalid channel price %q accepted", value)
		}
	}
	for _, value := range []string{"1", "0.01", "100000.1234"} {
		if !validChannelPrice(value) {
			t.Errorf("valid channel price %q rejected", value)
		}
	}
}

func testPrice(value int64) *int64 { return &value }

func TestPreflightReportsListingOwnershipConflicts(t *testing.T) {
	input := testPreflightInput()
	input.ListingIssues = []PreflightIssue{{Code: "LISTING_OWNERSHIP_CONFLICT", Field: "listing", VariantID: preflightVariantID}, {Code: "LAZADA_LISTING_EXISTS", Field: "listing"}}
	result := evaluatePreflight(input)
	if !hasPreflightIssue(result, "LISTING_OWNERSHIP_CONFLICT", "listing", preflightVariantID) || !hasPreflightIssue(result, "LAZADA_LISTING_EXISTS", "listing", "") {
		t.Fatalf("listing conflicts were dropped: %+v", result.Issues)
	}
	if result.PublishReady {
		t.Fatal("listing conflict must block publish readiness")
	}
	rows := []listingRow{
		{VariantID: preflightVariantID, ProductID: preflightProductID, ExternalSKU: "TEST-SKU"},
		{VariantID: preflightSecondVariantID, ProductID: "other-product", ExternalSKU: "TEST-SKU"},
	}
	issues := listingConflictIssues(rows, preflightProductID, map[string]string{"TEST-SKU": preflightVariantID})
	if len(issues) != 1 || issues[0].VariantID != preflightVariantID {
		t.Fatalf("unexpected conflict rows: %+v", issues)
	}
}

func TestProductPreflightValidatesMeasuresAndImages(t *testing.T) {
	for _, value := range []string{"0", "-1", "1e3", "2.123", "", "100001"} {
		if validPositiveMeasure(value) {
			t.Errorf("invalid measure %q accepted", value)
		}
	}
	for _, value := range []string{"1", "10.25", "0.01"} {
		if !validPositiveMeasure(value) {
			t.Errorf("valid measure %q rejected", value)
		}
	}
	for _, value := range []string{"http://my.slatic.net/a", "https://slatic.net.evil.example/a", "https://user@my.slatic.net/a"} {
		if validLazadaImage(value) {
			t.Errorf("unsafe image %q accepted", value)
		}
	}
}

func TestProductPreflightValidatesCategoryOptions(t *testing.T) {
	input := testPreflightInput()
	input.Spec.Attributes = map[string]string{"material": "Unknown"}
	input.Spec.SKUs[0].Attributes = nil
	var attribute categoryAttribute
	if err := json.Unmarshal([]byte(`{"name":"material","attribute_type":"normal","input_type":"singleselect","is_mandatory":1,"options":[{"en_name":"Cotton"}]}`), &attribute); err != nil {
		t.Fatal(err)
	}
	input.Category = testCategory(attribute)
	result := evaluatePreflight(input)
	if !hasPreflightIssue(result, "CATEGORY_ATTRIBUTE_INVALID", "material", "") {
		t.Fatalf("invalid option was accepted: %+v", result.Issues)
	}
	input.Spec.Attributes["material"] = "Cotton"
	result = evaluatePreflight(input)
	if !result.DataReady {
		t.Fatalf("valid option rejected: %+v", result.Issues)
	}
}
