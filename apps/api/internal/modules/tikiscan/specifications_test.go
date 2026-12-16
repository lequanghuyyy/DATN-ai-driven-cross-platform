package tikiscan

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTikiRichAttributesAndSpecifications(t *testing.T) {
	f := newNative(t, "full")
	p := f.clone("product")
	p["attributes"] = map[string]any{
		"brand":            map[string]any{"name": "Native brand label", "value": "Native brand label", "id": 17},
		"optional_empty":   map[string]any{"attribute_code": "optional_empty", "value": nil},
		"meta_description": map[string]any{"attribute_code": "meta_description", "value": strings.Repeat("Native SEO text ", 40)},
		"specifications": []any{map[string]any{"attributes": []any{
			map[string]any{"name": "Color", "value": "BLACK"},
			map[string]any{"name": "Size", "value": "M"},
			map[string]any{"code": "brand", "name": "Thương hiệu", "value": map[string]any{"id": 17, "value": "Native brand label"}},
			map[string]any{"code": "Organization_name", "name": "Tên đơn vị/tổ chức chịu trách nhiệm về hàng hóa", "value": "Native organization"},
		}}},
	}
	var product product
	b, _ := json.Marshal(p)
	if e := json.Unmarshal(b, &product); e != nil {
		t.Fatal(e)
	}
	v, e := mapProduct(product, "5678")
	if e != nil || v.Attributes["brand"] != "Native brand label" || v.Attributes["Color"] != "BLACK" || v.Attributes["Size"] != "M" || v.Attributes["Native brand label"] != "" {
		t.Fatalf("native attribute projection: %v %#v", e, v.Attributes)
	}
	if _, present := v.Attributes["optional_empty"]; present {
		t.Fatal("missing native value became verified attribute")
	}
	if _, present := v.Attributes["meta_description"]; present {
		t.Fatal("SEO copy became a verified variant option")
	}
	if v.Attributes["Thương hiệu"] != "Native brand label" || v.Attributes["Organization_name"] != "Native organization" {
		t.Fatal("lost native option label or stable attribute code")
	}
	var evidence map[string]string
	if e := json.Unmarshal(v.RawAllowed["attributes"], &evidence); e != nil || evidence["Size"] != "M" || evidence["Color"] != "BLACK" {
		t.Fatal("lost native specification evidence", e)
	}
	product.Attributes = append(product.Attributes, attribute{Name: "Color", Value: json.RawMessage(`"WHITE"`)})
	if _, e = mapProduct(product, "5678"); e == nil {
		t.Fatal("conflicting native specification was ignored")
	}
}
