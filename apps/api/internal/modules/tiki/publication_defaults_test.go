package tiki

import "testing"

func TestOctoflowDefaultsPreserveDeliveryChoiceWithoutChangingCaller(t *testing.T) {
	spec := completePublicationSpec()
	spec.Attributes["origin"] = "Other origin"
	spec.Attributes["Organization_name"] = "Old name"
	spec.OperationModel = "instock"
	next := WithOctoflowDefaults(spec)
	if next.Attributes["origin"] != "Việt Nam" || next.Attributes["Organization_name"] != "octoflow" || next.Attributes["Organization_address"] != "Octoflow" || next.OperationModel != "instock" || len(next.WarehouseIDs) != 1 || next.WarehouseIDs[0] != "425372" || next.InitialState != "inactive" {
		t.Fatalf("fixed seller settings missing: %+v", next)
	}
	if spec.Attributes["origin"] != "Other origin" || spec.OperationModel != "instock" || next.CategoryID != spec.CategoryID || next.BrandID != spec.BrandID {
		t.Fatal("defaults changed caller data or product choices")
	}
}

func TestOctoflowDeliveryDefaultOnlyAppliesWhenMissing(t *testing.T) {
	for _, model := range []string{"", "dropship", "seller_backorder", "backorder", "instock", "cross_border", "invalid"} {
		spec := &PublicationSpec{OperationModel: model}
		expected := model
		if expected == "" {
			expected = "dropship"
		}
		if got := WithOctoflowDefaults(spec).OperationModel; got != expected || spec.OperationModel != model {
			t.Fatalf("delivery choice %q became %q, expected %q", model, got, expected)
		}
	}
}
