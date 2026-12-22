package tiki

import "testing"

func TestTikiShippingWeight(t *testing.T) {
	for _, tc := range []struct{ category, l, w, h, kg, code string }{
		{"67159", "120", "120", "120", "5", "TIKI_SHIPPING_WEIGHT_OUT_OF_RANGE"},
		{"67159", "30", "20", "5", "0.3", ""},
		{"67159", "30", "20", "5", "11", "TIKI_SHIPPING_WEIGHT_OUT_OF_RANGE"},
		{"67159", "1", "1", "1", "0.0001", "TIKI_SHIPPING_WEIGHT_OUT_OF_RANGE"},
		{"67159", "1", "1", "1", "0.001", ""},
		{"67159", "30", "20", "100", "10", ""},
		{"67159", "30", "20", "", "1", "TIKI_MEASURE_REQUIRED"},
		{"67159", "30", "20", "NaN", "1", "TIKI_MEASURE_REQUIRED"},
		{"999", "120", "120", "120", "5", ""},
	} {
		spec := &PublicationSpec{CategoryID: tc.category, Attributes: map[string]string{"product_length": tc.l, "product_width": tc.w, "product_height": tc.h, "product_weight_kg": tc.kg}}
		got := ""
		if issue := shippingWeightIssue(spec, PublicationProjection{}); issue != nil {
			got = issue.Code
		}
		if got != tc.code {
			t.Errorf("%+v got %s", tc, got)
		}
	}
	grams := int64(11000)
	spec := &PublicationSpec{CategoryID: "67159", Attributes: map[string]string{"product_length": "30", "product_width": "20", "product_height": "5", "product_weight_kg": "0.3"}}
	if shippingWeightIssue(spec, PublicationProjection{PublicationCatalogFields: PublicationCatalogFields{WeightGrams: &grams}}) == nil {
		t.Fatal("Core weight must take precedence")
	}
}
