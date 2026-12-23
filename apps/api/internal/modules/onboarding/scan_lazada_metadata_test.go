package onboarding

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLazadaMetadataAndStockContract(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		valid     bool
	}{{"empty", `[]`, true}, {"stock", `[{"warehouse_code":"dropshipping","kind":"seller","sellable_quantity":7,"withhold_quantity":2,"occupy_quantity":3}]`, true}, {"fbl", `[{"warehouse_code":"FBL","kind":"fbl","sellable_quantity":99}]`, true}, {"negative", `[{"warehouse_code":"dropshipping","kind":"seller","sellable_quantity":-1}]`, false}, {"secret", `[{"warehouse_code":"dropshipping","kind":"seller","access_token":"secret"}]`, false}, {"missing_warehouse", `[{"kind":"seller"}]`, false}, {"null", `null`, false}} {
		t.Run(tc.name, func(t *testing.T) {
			if validSourceInventory([]byte(tc.raw)) != tc.valid {
				t.Fatal("bounded inventory contract")
			}
		})
	}
	v := VariantSnapshot{ProductID: "1", VariantID: "2", SKU: "LZ-original", Title: "Authored", Status: "active", Currency: "VND", SourceAt: time.Now(), Attributes: map[string]string{"seller_id": "original option"}, RawAllowed: map[string]json.RawMessage{"source_metadata": json.RawMessage(`{"source_platform":"lazada","seller_id":"900100","country":"vn","fbl":"true","warehouse_mode":"external","draft_read":"UNVERIFIED","product_status":"Active"}`), "source_inventory": json.RawMessage(`[{"warehouse_code":"FBL","kind":"fbl","sellable_quantity":99}]`)}}
	got, e := validateVariant(v)
	if e != nil {
		t.Fatal(e)
	}
	if got.Attributes["seller_id"] != "original option" || !strings.Contains(strings.Join(got.ReasonCodes, ","), "PLATFORM_MANAGED_INVENTORY") || got.Stock != nil {
		t.Fatal("option/warehouse namespaces collided")
	}
	if !validLazadaLineMetadata(map[string]string{"warehouse_code": "dropshipping", "return_status": "1", "quantity_basis": "NATIVE_ITEM_UNIT"}) || validLazadaLineMetadata(map[string]string{"customer_email": "forbidden"}) || validLazadaLineMetadata(map[string]string{"warehouse_code": strings.Repeat("x", 257)}) {
		t.Fatal("line metadata bounds")
	}
	raw, _ := json.Marshal(OrderLineEvidence{ID: "1", Quantity: 1})
	if strings.Contains(string(raw), "source_metadata") {
		t.Fatal("legacy fingerprint changed")
	}
}
