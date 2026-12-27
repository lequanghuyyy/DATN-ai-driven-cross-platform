package lazada

import "testing"

func TestUpdateRetainsVerifiedLazadaPackage(t *testing.T) {
	price := int64(171000)
	input := publishBuildInput{
		Operation: publishOperationUpdate, ItemID: "123456789", RemoteSKUIDs: map[string]string{"HM-1": "123456780"},
		Core: corePublicationProduct{Name: "Jeans", Status: "active", Active: true, Currency: "VND",
			Variants: []corePublicationVariant{{ID: "v", SKU: "HM-1", Active: true, Price: &price, VerifiedListing: true}}},
		Spec:   ProductSpec{CategoryID: "7968", BrandID: "123", BrandName: "Test", SKUs: []SKUSpec{{VariantID: "v"}}},
		Images: ProductImageState{Items: []ImageAsset{{Status: "ready", LazadaURL: "https://example.com/image.jpg"}}},
	}
	payload, err := buildProductPayload(input)
	if err != nil {
		t.Fatal(err)
	}
	sku := payload.Request.Product.Skus.Sku[0]
	for _, key := range []string{"quantity", "package_weight", "package_width", "package_height", "package_length"} {
		if _, ok := sku[key]; ok {
			t.Fatalf("unexpected %s in %v", key, sku)
		}
	}
	if sku["SkuId"] != "123456780" {
		t.Fatal(sku)
	}
	input.Spec.SKUs[0].PackageSource = "manual"
	input.Spec.SKUs[0].PackageWidth = "4"
	if _, err = buildProductPayload(input); err == nil {
		t.Fatal("accepted partial manual package")
	}
	input.Spec.SKUs[0] = SKUSpec{VariantID: "v"}
	input.RemoteSKUIDs = nil
	if _, err = buildProductPayload(input); err == nil {
		t.Fatal("accepted unmapped SKU")
	}
	input.Operation = publishOperationCreate
	if _, err = buildProductPayload(input); err == nil {
		t.Fatal("created without package")
	}
}

func TestSingleSKUSaleProperties(t *testing.T) {
	price := int64(1266000)
	input := publishBuildInput{
		Core: corePublicationProduct{Name: "Jeans", Status: "active", Active: true, Currency: "VND",
			Variants: []corePublicationVariant{{ID: "v", SKU: "HM-754627-BLUE", Active: true, Color: "BLUE", Size: "FREE", Price: &price}}},
		Spec: ProductSpec{CategoryID: "7968", BrandID: "123", BrandName: "Test",
			SKUs: []SKUSpec{{VariantID: "v", PackageSource: "manual", PackageLength: "30", PackageWidth: "20", PackageHeight: "5", PackageWeight: "0.3"}}},
		Images: ProductImageState{Items: []ImageAsset{{Status: "ready", LazadaURL: "https://example.com/image.jpg"}}},
		CategoryAttributes: []categoryAttribute{
			{Type: "sku", Name: "color_family", SaleProp: []byte("1")},
			{Type: "sku", Name: "size", SaleProp: []byte("true"), Mandatory: []byte("1")},
			{Type: "sku", Name: "style", SaleProp: []byte("1")},
		},
	}
	check := func(size string) {
		t.Helper()
		payload, err := buildProductPayload(input)
		if err != nil {
			t.Fatal(err)
		}
		sku := payload.Request.Product.Skus.Sku[0]
		props, _ := sku["saleProp"].(map[string]string)
		if len(props) != 2 || props["color_family"] != "BLUE" || props["size"] != size || sku["size"] != nil {
			t.Fatalf("unexpected SKU: %v", sku)
		}
	}
	check("FREE")
	input.Spec.SKUs[0].Attributes = map[string]string{"size": "One Size"}
	check("One Size")
	input.Core.Variants[0].Size = ""
	input.Spec.SKUs[0].Attributes = nil
	if _, err := buildProductPayload(input); err == nil {
		t.Fatal("missing mandatory size accepted")
	}
	preview := evaluatePreflight(preflightInput{
		Core: input.Core, Spec: input.Spec,
		Category: categoryVerification{AttributesChecked: true, Attributes: input.CategoryAttributes},
	})
	for _, issue := range preview.Issues {
		if issue.Code == "SKU_ATTRIBUTE_REQUIRED" && issue.Field == "size" && issue.VariantID == "v" {
			return
		}
	}
	t.Fatalf("missing size was not flagged during preflight: %v", preview.Issues)
}
