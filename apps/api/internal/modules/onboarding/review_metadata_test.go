package onboarding

import (
	"encoding/json"
	"strings"
	"testing"
)

func textPointer(s string) *string { return &s }
func TestReviewV102MetadataValidation(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		override   *ReviewMetadataOverride
		valid      bool
	}{
		{"omitted", "create", nil, true}, {"name", "create", &ReviewMetadataOverride{Name: textPointer("Áo nội bộ")}, true}, {"sku", "create", &ReviewMetadataOverride{SKU: textPointer("CORE-NEW.01")}, true}, {"unicode_200", "create", &ReviewMetadataOverride{Name: textPointer(strings.Repeat("Á", 200))}, true},
		{"empty_object", "create", &ReviewMetadataOverride{}, false}, {"blank_name", "create", &ReviewMetadataOverride{Name: textPointer("  ")}, false}, {"long_name", "create", &ReviewMetadataOverride{Name: textPointer(strings.Repeat("Á", 201))}, false}, {"control_name", "create", &ReviewMetadataOverride{Name: textPointer("A\nB")}, false}, {"lowercase_sku", "create", &ReviewMetadataOverride{SKU: textPointer("new-sku")}, false}, {"space_sku", "create", &ReviewMetadataOverride{SKU: textPointer("NEW SKU")}, false}, {"empty_sku", "create", &ReviewMetadataOverride{SKU: textPointer("")}, false}, {"long_sku", "create", &ReviewMetadataOverride{SKU: textPointer(strings.Repeat("A", 65))}, false}, {"match", "match", &ReviewMetadataOverride{Name: textPointer("Override old Core")}, false}, {"skip", "skip", &ReviewMetadataOverride{SKU: textPointer("NEW")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := validateMetadataOverride(ReviewChoice{Kind: tc.kind, MetadataOverride: tc.override})
			if (e == nil) != tc.valid {
				t.Fatal(e)
			}
		})
	}
}
func TestReviewV102MetadataStrictJSON(t *testing.T) {
	for _, body := range []string{`{"metadata_override":null}`, `{"metadata_override":{}}`, `{"metadata_override":{"sku":null}}`, `{"metadata_override":{"name":null}}`, `{"metadata_override":{"name":42}}`, `{"metadata_override":{"sku":"A","sku":"B"}}`, `{"metadata_override":{"name":"A","price":4}}`} {
		t.Run(body, func(t *testing.T) {
			var c ReviewChoice
			if strictMatcherJSON([]byte(body), &c) == nil {
				t.Fatal("malformed override accepted")
			}
		})
	}
	var choice ReviewChoice
	if e := strictMatcherJSON([]byte(`{"kind":"create","metadata_override":{"name":"Internal title","sku":"NEW-1"}}`), &choice); e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(choice)
	var copy ReviewChoice
	if e := json.Unmarshal(b, &copy); e != nil || copy.MetadataOverride == nil || *copy.MetadataOverride.Name != "Internal title" || *copy.MetadataOverride.SKU != "NEW-1" {
		t.Fatal("override roundtrip", e)
	}
}
func TestReviewV102MetadataKeepsNativeIdentityProof(t *testing.T) {
	a := matcherFixtureNode(newSessionID(), "snapshot", "woocommerce", "SOURCE-A", "M")
	b := matcherFixtureNode(newSessionID(), "snapshot", "lazada", "SOURCE-B", "L")
	choice := ReviewChoice{Kind: "create", Members: []string{a.ID, b.ID}, MetadataSourceID: a.ID, UnitListingConfirmed: true, MetadataOverride: &ReviewMetadataOverride{Name: textPointer("Size M"), SKU: textPointer("CORE-NEW")}}
	rules, e := applyReviewProof(choice, []reviewNode{a, b})
	if e != nil {
		t.Fatal(e)
	}
	if rules[0].Title != a.Title || rules[0].ExternalSKU != "SOURCE-A" || rules[1].ExternalSKU != "SOURCE-B" {
		t.Fatal("override changed source identity")
	}
	group, e := CompareGroup(rules, nil)
	if e != nil || !group.HardConflict || !contains(group.ReasonCodes, "SIZE_CONFLICT") {
		t.Fatal("override erased size conflict", e)
	}
	metadata, e := proposedReviewMetadata(choice, []reviewNode{a, b})
	if e != nil || metadata.Name != "Size M" || metadata.SKU != "CORE-NEW" || choice.MetadataSourceID != a.ID {
		t.Fatal("proposed fields conflated with native IDs", e)
	}
}
