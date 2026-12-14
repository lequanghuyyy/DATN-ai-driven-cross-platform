package onboarding

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTikiReadMetadataNeverAuthorizesWrites(t *testing.T) {
	v := VariantSnapshot{ProductID: "tiki:request:2045489602936406126", VariantID: "tiki:request:2045489602936406126:279895788", Title: "Draft", Status: "drafted", Currency: "VND", SourceAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Attributes: map[string]string{"seller_id": "option"}, RawAllowed: map[string]json.RawMessage{"source_metadata": json.RawMessage(`{"source_platform":"tiki","identity_kind":"request","request_id":"2045489602936406126","request_state":"drafted","request_kind":"create_product","tentative_product_id":"279895788","seller_id":"5678","warehouse_scope":"UNVERIFIED"}`), "source_inventory": json.RawMessage(`[{"warehouse_code":"9999","kind":"seller","available_quantity":50,"reserved_quantity":1,"sellable_quantity":49}]`)}}
	got, e := validateVariant(v)
	if e != nil || !got.RequiresReview || !strings.Contains(strings.Join(got.ReasonCodes, ","), "DRAFT_REQUEST_NOT_LIVE_PRODUCT") || got.Stock != nil || got.Attributes["seller_id"] != "option" {
		t.Fatal("unsafe metadata", e)
	}
	v.RawAllowed["source_metadata"] = json.RawMessage(`{"source_platform":"tiki","access_token":"no"}`)
	if _, e := validateVariant(v); e == nil {
		t.Fatal("secret key allowed")
	}
	for _, b := range []string{`[{"warehouse_code":"9999","kind":"seller","reserved_quantity":-1}]`, `[{"warehouse_code":"9999","kind":"seller","buyer":"no"}]`} {
		if validSourceInventory([]byte(b)) {
			t.Fatal("inventory contract widened")
		}
	}
	if !validOrderSourceMetadata(map[string]string{"status_histories": `[{"status":"complete","created_at":"2026-10-01 07:00:00"}]`, "fulfillment_type": "tiki_delivery", "updated_filter": "DEPRECATED_NOT_USED"}) || validOrderSourceMetadata(map[string]string{"status_histories": `[{"status":"complete","created_at":"2026-10-01 07:00:00","buyer":"no"}]`}) {
		t.Fatal("history metadata contract")
	}
}
