package lazada

import "testing"

func TestChangedCoreFields(t *testing.T) {
	before := []byte(`{"name":"Áo","metadata":{"weight_grams":250,"length_mm":100},"variants":[{"sku":"A","color":"Đỏ"}]}`)
	after := []byte(`{"name":"Áo","metadata":{"weight_grams":300,"length_mm":100},"variants":[{"sku":"A","color":"Xanh"}]}`)
	fields := changedCoreFields(before, after)
	if len(fields) != 2 || fields[0] != "variants" || fields[1] != "weight_grams" {
		t.Fatalf("unexpected changed fields: %v", fields)
	}
}

func TestPackageMeasureUsesExactDecimal(t *testing.T) {
	for _, value := range []string{"0.01", "100000", "10.25"} {
		if !validPositiveMeasure(value) {
			t.Errorf("valid measure %q rejected", value)
		}
	}
	for _, value := range []string{"0", "0.00", "100000.01", "0.125", "1e3"} {
		if validPositiveMeasure(value) {
			t.Errorf("invalid measure %q accepted", value)
		}
	}
}
