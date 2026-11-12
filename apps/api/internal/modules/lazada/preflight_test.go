package lazada

import (
	"encoding/json"
	"testing"
)

const preflightProductID = "12345678-1234-4234-8234-123456789abc"
const preflightVariantID = "12345678-1234-4234-8234-123456789abd"

func testProductSpec() (corePublicationProduct, ProductSpec) {
	price := int64(100000)
	core := corePublicationProduct{Name: "Test product", Status: "active", Currency: "VND", Active: true, Version: 3,
		Variants: []corePublicationVariant{{ID: preflightVariantID, SKU: "TEST-SKU", Active: true, Price: &price}}}
	spec := ProductSpec{CategoryID: "12345", BrandID: "1", Images: []string{"https://my.slatic.net/p/test.jpg"},
		SKUs: []SKUSpec{{VariantID: preflightVariantID, PackageLength: "10.5", PackageWidth: "4", PackageHeight: "2", PackageWeight: "0.5", Attributes: map[string]string{"color": "Black"}}}}
	return core, spec
}

func hasPreflightIssue(result ProductPreflight, code, field, variantID string) bool {
	for _, issue := range result.Issues {
		if issue.Code == code && issue.Field == field && issue.VariantID == variantID {
			return true
		}
	}
	return false
}

func TestProductPreflightChecksEachSKUAndCategory(t *testing.T) {
	core, spec := testProductSpec()
	attrs := []categoryAttribute{{Name: "color", Type: "sku", Mandatory: json.RawMessage(`1`)}, {Name: "material", Type: "normal", Mandatory: json.RawMessage(`"true"`)}}
	result := evaluateProductSpec(preflightProductID, core, spec, attrs, false)
	if !hasPreflightIssue(result, "CATEGORY_NOT_LEAF", "category_id", "") || !hasPreflightIssue(result, "CATEGORY_ATTRIBUTE_REQUIRED", "material", "") {
		t.Fatalf("missing category issues: %+v", result.Issues)
	}
	if result.DataReady || result.CanPublish {
		t.Fatalf("incomplete product must be blocked: %+v", result)
	}
	spec.Attributes = map[string]string{"material": "Cotton"}
	spec.SKUs[0].Attributes = nil
	result = evaluateProductSpec(preflightProductID, core, spec, attrs, true)
	if !hasPreflightIssue(result, "SKU_ATTRIBUTE_REQUIRED", "color", preflightVariantID) {
		t.Fatalf("missing per-SKU issue: %+v", result.Issues)
	}
	spec.SKUs[0].Attributes = map[string]string{"color": "Black"}
	result = evaluateProductSpec(preflightProductID, core, spec, attrs, true)
	if !result.DataReady || result.CanPublish {
		t.Fatalf("locally complete data is not yet publishable: %+v", result)
	}
}

func TestProductPreflightRejectsMissingOrDuplicateSKU(t *testing.T) {
	core, spec := testProductSpec()
	spec.SKUs = nil
	result := evaluateProductSpec(preflightProductID, core, spec, nil, true)
	if !hasPreflightIssue(result, "SKU_SPEC_REQUIRED", "skus", preflightVariantID) {
		t.Fatalf("missing SKU was accepted: %+v", result.Issues)
	}
	spec.SKUs = []SKUSpec{testSKU(), testSKU()}
	result = evaluateProductSpec(preflightProductID, core, spec, nil, true)
	if !hasPreflightIssue(result, "SKU_SPEC_DUPLICATE_OR_INVALID", "skus", preflightVariantID) {
		t.Fatalf("duplicate SKU was accepted: %+v", result.Issues)
	}
}

func TestProductPreflightRequiresDistinctSalePropertiesForMultipleSKUs(t *testing.T) {
	core, spec := testProductSpec()
	secondID := "12345678-1234-4234-8234-123456789abe"
	price := int64(100000)
	core.Variants = append(core.Variants, corePublicationVariant{ID: secondID, SKU: "TEST-SKU-2", Active: true, Price: &price})
	second := testSKU()
	second.VariantID = secondID
	spec.SKUs = append(spec.SKUs, second)
	spec.SKUs[0].Attributes = map[string]string{}
	spec.SKUs[1].Attributes = map[string]string{}
	attrs := []categoryAttribute{{Name: "color_family", Type: "sku", SaleProp: json.RawMessage(`1`)}}
	result := evaluateProductSpec(preflightProductID, core, spec, attrs, true)
	if !hasPreflightIssue(result, "SALE_PROP_REQUIRED", "sale_prop", secondID) {
		t.Fatalf("missing sale property was accepted: %+v", result.Issues)
	}
	spec.SKUs[0].Attributes["color_family"] = "Black"
	spec.SKUs[1].Attributes["color_family"] = "Black"
	result = evaluateProductSpec(preflightProductID, core, spec, attrs, true)
	if !hasPreflightIssue(result, "SALE_PROP_DUPLICATE", "sale_prop", secondID) {
		t.Fatalf("duplicate sale property was accepted: %+v", result.Issues)
	}
	spec.SKUs[1].Attributes = map[string]string{"color_family": "White"}
	result = evaluateProductSpec(preflightProductID, core, spec, attrs, true)
	if !result.DataReady {
		t.Fatalf("distinct sale properties should pass local checks: %+v", result.Issues)
	}
}

func testSKU() SKUSpec {
	_, spec := testProductSpec()
	return spec.SKUs[0]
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
	core, spec := testProductSpec()
	spec.Attributes = map[string]string{"material": "Unknown"}
	spec.SKUs[0].Attributes = nil
	var attribute categoryAttribute
	if err := json.Unmarshal([]byte(`{"name":"material","attribute_type":"normal","input_type":"singleselect","is_mandatory":1,"options":[{"en_name":"Cotton"}]}`), &attribute); err != nil {
		t.Fatal(err)
	}
	result := evaluateProductSpec(preflightProductID, core, spec, []categoryAttribute{attribute}, true)
	if !hasPreflightIssue(result, "CATEGORY_ATTRIBUTE_INVALID", "material", "") {
		t.Fatalf("invalid option was accepted: %+v", result.Issues)
	}
	spec.Attributes["material"] = "Cotton"
	result = evaluateProductSpec(preflightProductID, core, spec, []categoryAttribute{attribute}, true)
	if !result.DataReady {
		t.Fatalf("valid option rejected: %+v", result.Issues)
	}
}
