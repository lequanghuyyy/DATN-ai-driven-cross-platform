package tiki

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

func TestOEMChoiceKeepsExactNameAndIDAfterLegacyWhitespaceEntries(t *testing.T) {
	data := []map[string]any{
		{"id": 561415, "value": "\tOEM", "attribute_code": "brand"},
		{"id": 579813, "value": " OEM", "attribute_code": "brand"},
	}
	for i := 0; i < 21; i++ {
		data = append(data, map[string]any{"id": 1000 + i, "value": fmt.Sprintf("Fixture OEM %d", i), "attribute_code": "brand"})
	}
	data = append(data, map[string]any{"id": 111461, "value": "OEM", "attribute_code": "brand"})
	raw, err := json.Marshal(map[string]any{"data": data, "paging": map[string]int{"total": len(data), "per_page": 100, "current_page": 1, "last_page": 1}})
	if err != nil {
		t.Fatal(err)
	}
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatal("attribute lookup mutated Tiki")
		}
		if req.URL.Path == "/integration/v2/brands" && req.URL.Query().Get("name") == "OEM" {
			return response(200, `{"data":[{"name":"OEM","is_active":true,"is_document_required":false}]}`), nil
		}
		if req.URL.Path == "/integration/v2/categories/9/attributes" {
			return response(200, `{"data":[{"id":603,"code":"brand","is_required":true,"input_type":"select","data_type":"int"}]}`), nil
		}
		if req.URL.Path != "/integration/v2/attributes/603/values" || req.URL.Query().Get("limit") != "100" {
			t.Fatalf("OEM lookup omitted exact matches after the first 20 suggestions: %s", req.URL)
		}
		return response(200, string(raw)), nil
	})
	verified, err := c.publicationOptions(context.Background(), "fixture", "values", url.Values{"attribute_id": {"603"}, "q": {"OEM"}})
	if err != nil || len(verified.Choices) != 1 || verified.Choices[0].ID != "111461" || verified.Choices[0].Name != "OEM" {
		t.Fatalf("registry did not resolve the canonical brand: %+v %v", verified, err)
	}
	options, err := c.publicationAttributeValues(context.Background(), "fixture", "603", "OEM")
	if err != nil || len(options.Choices) != len(data) || options.HasMore || options.Choices[len(data)-1].ID != "111461" {
		t.Fatalf("canonical OEM choice lost: %+v %v", options, err)
	}
	for name, id := range map[string]string{"OEM": "111461", "\tOEM": "561415", " OEM": "579813"} {
		attrs, err := c.validatedAttributes(context.Background(), "fixture", &PublicationSpec{CategoryID: "9", BrandID: id, Attributes: map[string]string{"brand": name}}, PublicationProjection{})
		if err != nil || attrs["brand"] != name {
			t.Fatalf("choice identity changed for %q: %+v %v", name, attrs, err)
		}
	}
	if _, err = c.validatedAttributes(context.Background(), "fixture", &PublicationSpec{CategoryID: "9", BrandID: "561415", Attributes: map[string]string{"brand": "OEM"}}, PublicationProjection{}); err != ErrIdentity {
		t.Fatalf("accepted the ID of a different OEM entry: %v", err)
	}
}

func TestMissingBrandReportsTheFieldBeforeAnyRemoteCreate(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/integration/v2/categories/9/attributes" {
			t.Fatal("empty brand reached another remote request")
		}
		return response(200, `{"data":[{"id":603,"code":"brand","is_required":true,"input_type":"select","data_type":"int"}]}`), nil
	})
	_, err := c.validatedAttributes(context.Background(), "fixture", &PublicationSpec{CategoryID: "9", Attributes: map[string]string{"brand": ""}}, PublicationProjection{})
	if err == nil || err.Error() != "TIKI_BRAND_ATTRIBUTE_REQUIRED" {
		t.Fatalf("missing brand returned an unhelpful attribute error: %v", err)
	}
}
