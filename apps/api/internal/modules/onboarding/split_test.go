package onboarding

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestCatalogWindowAndWire(t *testing.T) {
	in := CreateSession{ShopID: "10000000-0000-4000-8000-000000000001", ChannelIDs: []string{"10000000-0000-4000-8000-000000000002"}}
	if _, e := normalizeSessionInput(in); e != nil {
		t.Fatal(e)
	}
	in.OrdersFrom = time.Now().Add(-time.Hour)
	if _, e := normalizeSessionInput(in); e == nil {
		t.Fatal("one date accepted")
	}
	b, e := json.Marshal(Session{ScanMode: "CATALOG_ONLY"})
	if e != nil {
		t.Fatal(e)
	}
	var wire map[string]any
	json.Unmarshal(b, &wire)
	if wire["orders_from"] != nil || wire["orders_to"] != nil {
		t.Fatal("fake date in wire", string(b))
	}
}
func TestRelatedOrdersRequireNativeTupleAndAccount(t *testing.T) {
	now := time.Now()
	scope := ReadScope{ShopID: "shop", ChannelID: "account-a", Environment: "production", AccountKey: "seller-a", Generation: 1, From: now.Add(-time.Hour), To: now.Add(time.Hour)}
	d := OrderDelivery{ShopID: scope.ShopID, ChannelID: scope.ChannelID, Environment: scope.Environment, AccountKey: scope.AccountKey, Generation: 1, Source: "polling", Order: OrderEvidence{CreatedAt: &now, LinesComplete: true, ExpectedLineCount: 2, Lines: []OrderLineEvidence{{ProductID: "item-a", VariantID: "sku-a", SKU: "AWQS-1", Quantity: 1}, {ProductID: "item-b", VariantID: "sku-b", SKU: "AWQS-1", Quantity: 2}}}}
	rows, e := relatedOrderItems(scope, "item-a", "sku-a", []OrderDelivery{d})
	if e != nil || len(rows) != 1 || len(rows[0].Lines) != 1 || rows[0].Lines[0].Quantity != 1 {
		t.Fatal(rows, e)
	}
	d.ChannelID = "account-b"
	if _, e = relatedOrderItems(scope, "item-a", "sku-a", []OrderDelivery{d}); e == nil {
		t.Fatal("cross-account leak")
	}
	d.ChannelID = scope.ChannelID
	d.Order.Lines[0].ProductID = ""
	if _, e = relatedOrderItems(scope, "item-a", "sku-a", []OrderDelivery{d}); e == nil {
		t.Fatal("SKU-only result considered complete")
	}
	_ = context.Background()
}
