package lazada

import "testing"

func TestRecheckRequiresExactRemoteProductAndSellableStock(t *testing.T) {
	rows := []nativeEvidence{{Item: "42", RemoteSKU: "1", SKU: "white", Quantity: 12}, {Item: "42", RemoteSKU: "2", SKU: "green", Quantity: 5}}
	cases := map[string]func(*stockResponse){
		"another product":     func(r *stockResponse) { r.Data.ID = "43" },
		"unpublished":         func(r *stockResponse) { r.Data.Status = "inactive" },
		"missing sibling":     func(r *stockResponse) { r.Data.SKUs = r.Data.SKUs[:1] },
		"duplicate sku id":    func(r *stockResponse) { r.Data.SKUs[1].ID = r.Data.SKUs[0].ID },
		"another sku id":      func(r *stockResponse) { r.Data.SKUs[1].ID = "3" },
		"changed seller sku":  func(r *stockResponse) { r.Data.SKUs[0].SellerSKU = "other" },
		"inactive variant":    func(r *stockResponse) { r.Data.SKUs[1].Status = "inactive" },
		"physical stock only": func(r *stockResponse) { r.Data.SKUs[0].Warehouses = nil },
		"stock drift":         func(r *stockResponse) { *r.Data.SKUs[1].Warehouses[0].Sellable = 4 },
		"wrong warehouse":     func(r *stockResponse) { r.Data.SKUs[0].Warehouses[0].Code = "other" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			var resp stockResponse
			resp.Data.ID = "42"
			resp.Data.Status = "active"
			for i := len(rows) - 1; i >= 0; i-- {
				n := stockValue(rows[i].Quantity)
				resp.Data.SKUs = append(resp.Data.SKUs, stockSKU{ID: remoteID(rows[i].RemoteSKU), SellerSKU: rows[i].SKU, Quantity: &n, Status: "active", Warehouses: []warehouseStock{{Code: dropshippingCode, Sellable: &n}}})
			}
			if !matchesReceipt(rows, resp, true) {
				t.Fatal("matching variants in reverse order should pass")
			}
			change(&resp)
			if matchesReceipt(rows, resp, true) {
				t.Fatal("accepted invalid evidence")
			}
		})
	}
}
