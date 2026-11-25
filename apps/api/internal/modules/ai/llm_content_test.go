package ai

import (
	"errors"
	"strings"
	"testing"
)

func TestContentPromptsCarryOnlyWhatTheSellerTypedAndTreatItAsData(t *testing.T) {
	system, user, err := ContentPrompts(ContentRequest{
		Name: "Áo khoác gió nam", Category: "Áo khoác", Description: "Dòng 1\n\nDòng 2 <b>đậm</b>",
		Attributes: map[string]string{"Chất liệu": "Polyester", "": "bỏ"},
		Variants:   []VariantSketch{{SKU: "NOT-SENT", Color: "ĐEN", Size: "M"}, {SKU: "X", Color: "ĐEN", Size: "L"}, {Color: "NAVY", Size: "M"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: Áo khoác gió nam", "category: Áo khoác", "current description: Dòng 1 Dòng 2 đậm", "attributes: Chất liệu=Polyester", "colors: NAVY, ĐEN", "sizes: L, M"} {
		if !strings.Contains(user, want) {
			t.Errorf("the prompt should contain %q:\n%s", want, user)
		}
	}
	if strings.Contains(user, "NOT-SENT") || strings.Contains(user, "<b>") {
		t.Errorf("SKUs are not needed and markup must be removed:\n%s", user)
	}
	if !strings.Contains(system, "untrusted data") || !strings.Contains(system, "return it unchanged") || !strings.Contains(user, `"""`) {
		t.Error("the note is fenced as data and the system prompt keeps the seller's own category")
	}
	if _, _, err := ContentPrompts(ContentRequest{Name: " "}); !errors.Is(err, ErrLLMInput) {
		t.Error("a product with no name has nothing to complete")
	}
}

func TestContentSuggestionIsCleaned(t *testing.T) {
	got, err := ParseContentSuggestion("Đây:\n```json\n" + `{"category":" Áo khoác nam ","brand":"","short_description":"<i>Áo khoác</i> nhẹ.","description":"Câu 1.\n\n\n\nCâu 2.<script>x()</script>","attributes":{"Chất liệu":"Polyester","":"x","Số":3}}` + "\n```")
	if err != nil {
		t.Fatal(err)
	}
	if got.Category != "Áo khoác nam" || got.ShortDescription != "Áo khoác nhẹ." || strings.Contains(got.Description, "x()") || strings.Contains(got.Description, "\n\n\n") {
		t.Errorf("not cleaned: %+v", got)
	}
	if len(got.Attributes) != 1 || got.Attributes["Chất liệu"] != "Polyester" || len(got.Warnings) == 0 {
		t.Errorf("attributes = %v warnings = %v", got.Attributes, got.Warnings)
	}
	for _, reply := range []string{"", "xin lỗi", `{}`, `{"category":"Áo","brand":"X"}`, `{"description": 5}`} {
		if _, err := ParseContentSuggestion(reply); !errors.Is(err, ErrLLMBadResponse) {
			t.Errorf("%q has no description to offer and must be refused, got %v", reply, err)
		}
	}
}
