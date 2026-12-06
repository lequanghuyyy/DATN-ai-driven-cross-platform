package tiki

import "testing"

func TestOctoflowDefaultsOverrideOldSettingsWithoutChangingCaller(t *testing.T) {
	spec := completePublicationSpec()
	spec.Attributes["origin"] = "Other origin"
	spec.Attributes["Organization_name"] = "Old name"
	spec.OperationModel = "instock"
	next := WithOctoflowDefaults(spec)
	if next.Attributes["origin"] != "Việt Nam" || next.Attributes["Organization_name"] != "octoflow" || next.Attributes["Organization_address"] != "Octoflow" || next.OperationModel != "dropship" || len(next.WarehouseIDs) != 1 || next.WarehouseIDs[0] != "425372" || next.InitialState != "inactive" {
		t.Fatalf("fixed seller settings missing: %+v", next)
	}
	if spec.Attributes["origin"] != "Other origin" || spec.OperationModel != "instock" || next.CategoryID != spec.CategoryID || next.BrandID != spec.BrandID {
		t.Fatal("defaults changed caller data or product choices")
	}
}
