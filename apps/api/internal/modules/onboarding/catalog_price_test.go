package onboarding

import (
	"encoding/json"
	"testing"
)

func TestCatalogPriceFromReviewedVariant(t *testing.T) {
	basePrice, alternatePrice := "590000", "111111.0"
	base := VariantSnapshot{Currency: "VND", Price: &basePrice}
	other := VariantSnapshot{Currency: "VND", Price: &alternatePrice}
	if price, ok := catalogPrice(base, &other, false); !ok || price == nil || *price != 590000 {
		t.Fatal("default must stay with metadata source")
	}
	if price, ok := catalogPrice(base, &other, true); !ok || price == nil || *price != 111111 {
		t.Fatal("explicit price did not use selected member")
	}
	for _, invalid := range []string{"0.5", "-1", "NaN", "1.0.0", "9223372036854775808"} {
		other.Price = &invalid
		if _, ok := catalogPrice(base, &other, true); ok {
			t.Fatalf("unexpected price accepted %s", invalid)
		}
	}
	zero := "0.00"
	other.Price = &zero
	if price, ok := catalogPrice(base, &other, true); !ok || price == nil || *price != 0 {
		t.Fatal("observed zero was lost")
	}
	other.Currency = "USD"
	if _, ok := catalogPrice(base, &other, true); ok {
		t.Fatal("mixed currencies")
	}
	base.Price = nil
	if price, ok := catalogPrice(base, nil, false); !ok || price != nil {
		t.Fatal("unknown price must stay nil")
	}
	if _, ok := catalogPrice(base, nil, true); ok {
		t.Fatal("missing explicit source")
	}
}

func TestReviewPriceMemberScope(t *testing.T) {
	id := newSessionID()
	choice := ReviewChoice{Kind: "create", Members: []string{id}, PriceSourceID: id}
	if validateMetadataOverride(choice) != nil {
		t.Fatal("member rejected")
	}
	choice.PriceSourceID = newSessionID()
	if validateMetadataOverride(choice) == nil {
		t.Fatal("foreign price source accepted")
	}
	choice.PriceSourceID, choice.Kind = id, "match"
	if validateMetadataOverride(choice) == nil {
		t.Fatal("price overrides existing product")
	}
	for _, raw := range []string{`{"price_source_id":null}`, `{"price_source_id":""}`, `{"price_minor":1}`} {
		if json.Unmarshal([]byte(raw), &choice) == nil {
			t.Fatal("malformed price input")
		}
	}
}
