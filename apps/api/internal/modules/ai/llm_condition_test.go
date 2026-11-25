package ai

import (
	"strings"
	"testing"
)

func TestConditionIsMappedOntoTheFourValuesTheProductAPIAccepts(t *testing.T) {
	for in, want := range map[string]string{
		"used": "used", "Used": "used", "second hand": "used", "second-hand": "used", "secondhand": "used", "pre-owned": "used", "2hand": "used", "đã qua sử dụng": "used", "cũ": "used",
		"new": "new", "brand new": "new", "mới": "new",
		"refurbished": "refurbished", "tân trang": "refurbished",
		"for_parts": "for_parts", "for parts": "for_parts", "lấy linh kiện": "for_parts",
		"": "", "like new": "", "unknown": "", "hàng đẹp": "",
	} {
		if got := cleanCondition(in); got != want {
			t.Errorf("cleanCondition(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSecondHandFromTheNoteReachesTheConditionBoxAndIsNotAssumedAsNew(t *testing.T) {
	got, err := ParseProductSuggestion(`{"name":"Áo thun Teelab","condition":"Second-hand","variants":[]}`, "TEE")
	if err != nil || got.Condition != "used" {
		t.Fatalf("condition = %q err %v", got.Condition, err)
	}
	got, err = ParseProductSuggestion(`{"name":"Áo thun Teelab","condition":"hàng đẹp như mới"}`, "TEE")
	if err != nil || got.Condition != "" {
		t.Fatalf("a value that is not one of the four must be left empty, never guessed: %q %v", got.Condition, err)
	}
	system, _, err := ProductPrompts(ProductRequest{Hint: "áo thun hãng teelab, áo second hand"})
	if err != nil || !strings.Contains(system, `"condition"`) || !strings.Contains(system, "never assume") {
		t.Errorf("the prompt must name the field and forbid assuming 'new' (err %v)", err)
	}

	content, err := ParseContentSuggestion(`{"description":"Mô tả.","condition":"used"}`)
	if err != nil || content.Condition != "used" {
		t.Fatalf("content condition = %q err %v", content.Condition, err)
	}
	_, user, err := ContentPrompts(ContentRequest{Name: "Áo thun", Condition: "Second hand"})
	if err != nil || !strings.Contains(user, "condition: used") {
		t.Errorf("a condition already chosen in the form is sent: %v\n%s", err, user)
	}
}
