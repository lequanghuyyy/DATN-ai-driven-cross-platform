package ai

import (
	"strings"
	"testing"
)

func TestProductSuggestionCarriesMeasurementsAndNeverLeavesTheVariantTableEmpty(t *testing.T) {
	got, err := ParseProductSuggestion(`{
	  "name": "Áo cotton thun giãn Teelab", "master_sku": "teelab cotton", "category": "Áo thun", "brand": "Teelab",
	  "short_description": "Áo mát.", "description": "Áo thun cotton.",
	  "weight_grams": "250", "length_mm": 1500, "width_mm": 1500.4, "height_mm": 0,
	  "assumptions": ["Không có đơn vị nên coi là cm", ""],
	  "variants": [{"color": "", "size": ""}]
	}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.WeightGrams == nil || *got.WeightGrams != 250 || got.LengthMM == nil || *got.LengthMM != 1500 || got.WidthMM == nil || *got.WidthMM != 1500 {
		t.Errorf("measurements = %+v", got.Measurements)
	}
	if got.HeightMM != nil {
		t.Errorf("a zero measurement means 'not given', not zero: %v", *got.HeightMM)
	}
	if len(got.Variants) != 1 || got.Variants[0].SKU != "TEELAB-COTTON-DEFAULT-ONESIZE" || got.Variants[0].Color != "DEFAULT" || got.Variants[0].Size != "ONESIZE" || got.Variants[0].PriceMinor != nil {
		t.Errorf("a product with no usable variant gets one default variant without a price: %+v", got.Variants)
	}
	joined := strings.Join(got.Warnings, " | ")
	if !strings.Contains(joined, "biến thể mặc định") || !strings.Contains(joined, "AI giả định: Không có đơn vị nên coi là cm") {
		t.Errorf("the screen must be told about the default variant and the assumption: %v", got.Warnings)
	}
	for _, v := range got.Variants {
		if !codeOK.MatchString(v.SKU) || !codeOK.MatchString(v.Color) || !codeOK.MatchString(v.Size) {
			t.Errorf("the default variant must pass the API's code pattern: %+v", v)
		}
	}
}

func TestMeasurementsStayWithinTheProductAPILimits(t *testing.T) {
	got, err := ParseProductSuggestion(`{"name":"X","weight_grams":1e12,"length_mm":-5,"width_mm":"abc","height_mm":null}`, "SKU")
	if err != nil {
		t.Fatal(err)
	}
	if got.WeightGrams != nil || got.LengthMM != nil || got.WidthMM != nil || got.HeightMM != nil {
		t.Errorf("absurd, negative, non-numeric and null values are all 'not given': %+v", got.Measurements)
	}
}

func TestMoreVariantsDoNotGetADefaultVariant(t *testing.T) {
	got, err := ParseVariantSuggestions(`{"variants":[]}`, "TEE", nil)
	if err != nil || len(got.Variants) != 0 {
		t.Fatalf("an empty answer to 'more variants' stays empty: %+v %v", got, err)
	}
}

func TestContentSuggestionCarriesAMasterSKUAndMeasurementsAndTheRequestListsWhatIsKnown(t *testing.T) {
	weight, length := int64(250), int64(1500)
	_, user, err := ContentPrompts(ContentRequest{Name: "Áo thun", Measurements: Measurements{WeightGrams: &weight, LengthMM: &length}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(user, "weight (grams): 250") || !strings.Contains(user, "length (mm): 1500") || strings.Contains(user, "width") {
		t.Errorf("only the measurements that are known are sent:\n%s", user)
	}
	got, err := ParseContentSuggestion(`{"master_sku":"áo thun teelab","description":"Mô tả.","length_mm":1500,"width_mm":"1200","assumptions":["Coi số đo là cm"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.MasterSKU != "AO-THUN-TEELAB" || got.LengthMM == nil || *got.LengthMM != 1500 || got.WidthMM == nil || *got.WidthMM != 1200 || got.HeightMM != nil {
		t.Errorf("got %+v", got)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "Coi số đo là cm") {
		t.Errorf("warnings = %v", got.Warnings)
	}
}
