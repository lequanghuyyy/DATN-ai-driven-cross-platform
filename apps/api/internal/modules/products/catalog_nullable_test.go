package products

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

type catalogCapture struct {
	Writer
	saved *UpdateProductCatalogRequest
}

func (c *catalogCapture) UpdateCatalog(_ context.Context, _, _ string, input UpdateProductCatalogRequest) (Detail, error) {
	normalized, err := input.normalized()
	if err != nil {
		return Detail{}, err
	}
	c.saved = &normalized
	return Detail{}, nil
}
func TestCatalogOptionalDimensions(t *testing.T) {
	for _, tc := range []struct {
		fields string
		want   int
	}{
		{`"weight_grams":null,"length_mm":null,"width_mm":null,"height_mm":null`, 200},
		{`"weight_grams":123,"height_mm":null`, 200},
		{`"weight_grams":-1`, 400},
		{`"height_mm":0`, 400},
		{`"weight_grams":null,"weight_grams":100`, 400},
		{`"brand":null`, 400},
	} {
		capture := &catalogCapture{}
		req := httptest.NewRequest("PATCH", "/", strings.NewReader(`{"name":"Test","category":"Test","expected_product_version":1,`+tc.fields+"}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "catalog-nullable")
		w := httptest.NewRecorder()
		Handler{Writer: capture}.UpdateCatalog(w, req)
		if w.Code != tc.want || (tc.want == 200 && capture.saved == nil) {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}
