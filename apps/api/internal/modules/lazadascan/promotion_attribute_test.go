package lazadascan

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

func TestLazadaPromotionalMediaIsNotVariantOption(t *testing.T) {
	f := newNative(t, "full")
	p := f.clone("product")
	attrs := p["attributes"].(map[string]any)
	attrs["promotion_whitebkg_image"] = []any{"https://img.fixture.invalid/white-background.jpg"}
	attrs["short_description"] = strings.Repeat("Native short description ", 30)
	attrs["product_warranty"] = strings.Repeat("Native warranty copy ", 20)
	p["skus"].([]any)[0].(map[string]any)["price"] = json.Number("9.9912111E7")
	var product product
	b, _ := json.Marshal(p)
	if e := json.Unmarshal(b, &product); e != nil {
		t.Fatal(e)
	}
	v, e := mapProduct(onboarding.ReadScope{}, "900100", "vn", product, product.SKUs[0])
	if e != nil {
		t.Fatal(e)
	}
	if _, exists := v.Attributes["promotion_whitebkg_image"]; exists {
		t.Fatal("promotional media became a verified variant option")
	}
	if _, exists := v.Attributes["short_description"]; exists {
		t.Fatal("descriptive copy became a verified variant option")
	}
	if _, exists := v.Attributes["product_warranty"]; exists {
		t.Fatal("warranty copy became a verified variant option")
	}
	if len(v.ImageURLs) == 0 || v.SKU != product.SKUs[0].SellerSKU || v.Price == nil || v.Stock == nil {
		t.Fatal("lost native image, identity, price or stock evidence")
	}
	if *v.Price != "99912111" || string(v.RawAllowed["price"]) != `"9.9912111E7"` {
		t.Fatal("native exponent price was rounded or lost", *v.Price)
	}
	product.Attributes["unknown_option"] = json.RawMessage(`["M","L"]`)
	if _, e = mapProduct(onboarding.ReadScope{}, "900100", "vn", product, product.SKUs[0]); e == nil {
		t.Fatal("unknown composite variant option was silently accepted")
	}
	delete(product.Attributes, "unknown_option")
	delete(product.Attributes, "description")
	v, e = mapProduct(onboarding.ReadScope{}, "900100", "vn", product, product.SKUs[0])
	if e != nil || v.Description != attrs["short_description"] {
		t.Fatal("lost native short-description fallback", e)
	}
}

func TestLazadaCatalogExponentMoney(t *testing.T) {
	for input, want := range map[string]string{
		"9.9912111E7": "99912111", "1.501487366E9": "1501487366",
		"9.007199254740993E15": "9007199254740993", "1.23e-2": "0.0123",
		"0e9": "0", "100e0": "100", "1.00": "1.00",
	} {
		if got, ok := catalogMoney(input); !ok || got != want {
			t.Fatalf("%s: %q %v, want %s", input, got, ok, want)
		}
	}
	for _, input := range []string{"-1e2", "1e1000000", "1e-5", "1e16", "1/2", "NaN", "1e", "1ee2", "1.12345"} {
		if value, ok := catalogMoney(input); ok {
			t.Fatalf("accepted invalid or inexact price %s as %s", input, value)
		}
	}
}

func TestLazadaInventoryObservationCount(t *testing.T) {
	for _, input := range []string{`22200020`, `"3715536"`, `0`, `9223372036854775807`} {
		var n stockCount
		if e := json.Unmarshal([]byte(input), &n); e != nil {
			t.Fatal("rejected native inventory observation", input, e)
		}
	}
	for _, input := range []string{`-1`, `1.5`, `9223372036854775808`, `"1e9"`, `true`} {
		var n stockCount
		if e := json.Unmarshal([]byte(input), &n); e == nil {
			t.Fatal("accepted invalid inventory observation", input)
		}
	}
	var orderCount Count
	if e := json.Unmarshal([]byte(`22200020`), &orderCount); e == nil {
		t.Fatal("native inventory support weakened the order/page count bound")
	}
}
