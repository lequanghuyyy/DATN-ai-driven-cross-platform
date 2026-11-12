package lazada

import "testing"

func TestReadableStockRefusesManagedAndAmbiguousModels(t *testing.T) {
	sellable := stockValue(5)
	physical := stockValue(9)
	base := stockSKU{Status: "Active", Sellable: &sellable, Quantity: &physical}
	if quantity, ok := base.readableQuantity(); !ok || quantity != 5 {
		t.Fatalf("readable single-warehouse stock: %d, %v", quantity, ok)
	}
	for name, change := range map[string]func(*stockSKU){
		"FBL":       func(s *stockSKU) { s.FBL = []any{struct{}{}} },
		"warehouse": func(s *stockSKU) { s.Warehouses = []any{struct{}{}} },
		"campaign":  func(s *stockSKU) { s.Campaigns = []any{struct{}{}} },
		"inactive":  func(s *stockSKU) { s.Status = "inactive" },
	} {
		sku := base
		change(&sku)
		if _, ok := sku.readableQuantity(); ok {
			t.Errorf("%s stock was accepted", name)
		}
	}
	if _, ok := (stockSKU{Status: "active"}).readableQuantity(); ok {
		t.Fatal("missing sellable/quantity stock was accepted")
	}
}
