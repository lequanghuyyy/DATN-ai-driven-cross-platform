package products

import (
	"errors"
	"testing"
)

func TestProductCatalogFieldsValidation(t *testing.T) {
	weight, length := int64(850), int64(310)
	fields, err := (ProductCatalogFields{
		ShortDescription: "  Cotton tee  ", Attributes: map[string]string{" Material ": "  cotton  "},
		WeightGrams: &weight, LengthMM: &length, Condition: " USED ",
	}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	if fields.ShortDescription != "Cotton tee" || fields.Attributes["Material"] != "cotton" || fields.Condition != "used" {
		t.Fatalf("fields were not normalized: %+v", fields)
	}
	for _, fields := range []ProductCatalogFields{
		{Condition: "unknown"},
		{WeightGrams: ptrInt64(0)},
		{LengthMM: ptrInt64(-1)},
		{Attributes: map[string]string{" Material ": "cotton", "material": "linen"}},
	} {
		if _, err := fields.normalized(); !errors.Is(err, ErrValidation) {
			t.Errorf("invalid fields %+v returned %v, want ErrValidation", fields, err)
		}
	}
}

func TestUpdateProductCatalogRequiresARevisionAndValidCoreFields(t *testing.T) {
	request := UpdateProductCatalogRequest{
		Name: "Cotton tee", Category: "Clothing", ExpectedProductVersion: 4,
		ProductCatalogFields: ProductCatalogFields{Attributes: map[string]string{}},
	}
	if _, err := request.normalized(); err != nil {
		t.Fatalf("valid catalog update = %v", err)
	}
	request.ExpectedProductVersion = 0
	if _, err := request.normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("missing product revision = %v, want ErrValidation", err)
	}
}

func ptrInt64(value int64) *int64 { return &value }
