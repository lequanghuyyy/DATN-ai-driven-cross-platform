package onboarding

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestScanSourceMetadataContract(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		valid     bool
	}{
		{"legacy_without_namespace", "", true},
		{"typed_metadata", `{"vendor":"Brand","location:gid://shopify/Location/1":"{\"available\":3}"}`, true},
		{"null_namespace", `null`, false},
		{"wrong_type", `{"vendor":1}`, false},
		{"secret_key", `{"access_token":"forbidden"}`, false},
		{"invalid_location_key", `{"location:gid://shopify/Shop/1":"3"}`, false},
		{"oversized_value", `{"vendor":"` + strings.Repeat("v", 257) + `"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := VariantSnapshot{ProductID: "product", VariantID: "variant", Title: "Authored", Status: "draft", Currency: "VND", SourceAt: time.Now().UTC(), Attributes: map[string]string{"Color": "Navy", "vendor": "option value"}, RawAllowed: map[string]json.RawMessage{}}
			if tc.raw != "" {
				v.RawAllowed["source_metadata"] = json.RawMessage(tc.raw)
			}
			got, e := validateVariant(v)
			if tc.valid && e != nil || !tc.valid && !errors.Is(e, ErrSessionInvalid) {
				t.Fatalf("metadata contract: %v", e)
			}
			if tc.valid && (got.Attributes["Color"] != "Navy" || got.Attributes["vendor"] != "option value") {
				t.Fatal("consumer option projection changed")
			}
		})
	}
}
