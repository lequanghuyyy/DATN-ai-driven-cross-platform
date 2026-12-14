package onboarding

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWooReviewReasonsAndNamespaces(t *testing.T) {
	for _, tc := range []struct{ name, status, stock, backorder, price, regular, kind, reason string }{
		{"draft", "draft", "managed", "no", "100", "100", "simple", "LISTING_DRAFT"},
		{"parent_stock", "publish", "parent", "no", "100", "100", "variation", "PARENT_STOCK_SHARED"},
		{"disabled_stock", "publish", "disabled", "no", "100", "100", "simple", "STOCK_NOT_MANAGED"},
		{"unknown_stock", "publish", "unknown", "no", "100", "100", "simple", "STOCK_MODE_UNKNOWN"},
		{"backorders", "publish", "managed", "notify", "100", "100", "variation", "BACKORDERS_ENABLED"},
		{"unknown_backorders", "publish", "managed", "", "100", "100", "simple", "BACKORDERS_UNKNOWN"},
		{"price", "publish", "managed", "no", "100", "120", "simple", "SOURCE_PRICE_DIFFERS_REGULAR"},
		{"missing_price", "publish", "managed", "no", "", "120", "simple", "PRICE_UNKNOWN"},
		{"unsupported", "publish", "managed", "no", "100", "100", "grouped", "UNSUPPORTED_PRODUCT_TYPE"},
		{"regular_invalid", "publish", "managed", "no", "100", "-1", "simple", "REGULAR_PRICE_UNVERIFIED"},
		{"valid", "publish", "managed", "no", "100", "100", "simple", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stock := int64(2)
			v := VariantSnapshot{ProductID: "100", VariantID: "wc:p:100", SKU: "original", Title: "Authored", Status: tc.status, Currency: "VND", SourceAt: time.Now(), Stock: &stock, Attributes: map[string]string{"stock_mode": "option", "vendor": "literal"}, RawAllowed: map[string]json.RawMessage{}}
			if tc.price != "" {
				v.Price = &tc.price
			}
			m := map[string]string{"source_platform": "woocommerce", "stock_mode": tc.stock, "backorders": tc.backorder, "regular_price": tc.regular, "product_type": tc.kind}
			b, _ := json.Marshal(m)
			v.RawAllowed["source_metadata"] = b
			got, e := validateVariant(v)
			if e != nil {
				t.Fatal(e)
			}
			if tc.reason != "" && !strings.Contains(strings.Join(got.ReasonCodes, ","), tc.reason) || tc.reason == "" && len(got.ReasonCodes) != 0 {
				t.Fatalf("reason lost %#v", got.ReasonCodes)
			}
			if got.Attributes["stock_mode"] != "option" || got.Attributes["vendor"] != "literal" || got.SKU != "original" {
				t.Fatal("original option/SKU changed")
			}
		})
	}
	for _, tc := range []struct {
		name, raw string
		valid     bool
	}{{"multi", `{"Size":["M","L"],"Màu sắc":["Xanh"]}`, true}, {"secret", `{"Size":[3]}`, false}, {"oversized", `{"Size":["` + strings.Repeat("x", 257) + `"]}`, false}, {"null", `null`, false}} {
		t.Run(tc.name, func(t *testing.T) {
			v := VariantSnapshot{ProductID: "100", VariantID: "wc:p:100", Title: "Authored", Status: "draft", Currency: "VND", SourceAt: time.Now(), RawAllowed: map[string]json.RawMessage{"attribute_options": json.RawMessage(tc.raw)}}
			_, e := validateVariant(v)
			if (e == nil) != tc.valid {
				t.Fatalf("multi-option bound %v", e)
			}
		})
	}
}

func TestWooOrderSanitizedSourceMetadata(t *testing.T) {
	for _, tc := range []struct {
		name  string
		m     map[string]string
		valid bool
	}{
		{"legacy", nil, true}, {"financial", map[string]string{"store_origin": "http://woo-fixture.test", "line_subtotals": `[{"id":901,"quantity":2,"price":75000,"taxes":[{"id":1,"subtotal":"15000","total":"14000"}]}]`}, true},
		{"buyer_key", map[string]string{"customer_email": "buyer"}, false}, {"buyer_nested", map[string]string{"line_subtotals": `[{"billing":{"email":"buyer"}}]`}, false},
		{"buyer_tax", map[string]string{"line_subtotals": `[{"taxes":[{"buyer":"buyer"}]}]`}, false},
		{"oversized", map[string]string{"timezone": strings.Repeat("x", 257)}, false}, {"wrong_type", map[string]string{"fee_lines": `[{"total":{}}]`}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if validOrderSourceMetadata(tc.m) != tc.valid {
				t.Fatal("sanitized metadata contract")
			}
		})
	}
	// The optional extension does not alter legacy serialized identities.
	b, _ := json.Marshal(OrderEvidence{})
	if strings.Contains(string(b), "source_metadata") {
		t.Fatal("legacy fingerprint changed")
	}
}
