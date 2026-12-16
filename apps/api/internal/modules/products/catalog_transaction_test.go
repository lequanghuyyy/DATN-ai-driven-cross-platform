package products

import "testing"

func TestCatalogImportUsesCoreConstraints(t *testing.T) {
	base := CreateProductRequest{Name: "Authored", MasterSKU: "CORE-1", Currency: "VND", Variants: []CreateVariantRequest{{SKU: "CORE-1", Color: "BLACK", Size: "M"}}}
	if e := ValidateCatalogImport(base); e != nil {
		t.Fatal("unknown category/price must remain representable", e)
	}
	for _, kind := range []string{"sku", "size", "currency", "duplicate", "price"} {
		t.Run(kind, func(t *testing.T) {
			in := base
			in.Variants = append([]CreateVariantRequest{}, base.Variants...)
			switch kind {
			case "sku":
				in.Variants[0].SKU = "lower case"
			case "size":
				in.Variants[0].Size = "EU:40"
			case "currency":
				in.Currency = "USD"
			case "duplicate":
				in.Variants = append(in.Variants, in.Variants[0])
			case "price":
				n := int64(-1)
				in.Variants[0].PriceMinor = &n
			}
			if ValidateCatalogImport(in) == nil {
				t.Fatal("invalid Core request accepted")
			}
		})
	}
}
