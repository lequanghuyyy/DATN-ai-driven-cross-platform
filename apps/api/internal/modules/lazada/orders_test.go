package lazada

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func TestClassifyItemsPreservesEveryExternalLine(t *testing.T) {
	items := []orderItem{
		{ID: "1", OrderID: "100", SKUID: "11", SellerSKU: "CORE-A", Status: "pending"},
		{ID: "2", OrderID: "100", SKUID: "11", SellerSKU: "CORE-A", Status: "pending"},
	}
	status, reason := classifyItems("100", items)
	if status != "pending" || reason != "" {
		t.Fatalf("classification = %q, %q", status, reason)
	}
	event := makeOrderEvent("shop", "channel", orderHeader{ID: "100", Currency: "VND"}, time.Now(), items, orders.InboundCreated, "")
	if len(event.Lines) != 2 || event.Lines[0].ExternalLineID == event.Lines[1].ExternalLineID {
		t.Fatalf("distinct Lazada order items must remain distinct: %+v", event.Lines)
	}
	if event.Lines[0].Quantity != 1 || event.Lines[1].Quantity != 1 {
		t.Fatalf("each order item must represent one unit: %+v", event.Lines)
	}
	reversed := []orderItem{items[1], items[0]}
	if replay := makeOrderEvent("shop", "channel", orderHeader{ID: "100", Currency: "VND"}, event.EventTimestamp, reversed, orders.InboundCreated, ""); replay.EventID != event.EventID {
		t.Fatal("remote item ordering changed the idempotency key")
	}
}

func TestClassifyItemsQuarantinesIncompleteOrMixedOrders(t *testing.T) {
	valid := orderItem{ID: "1", OrderID: "100", SKUID: "11", SellerSKU: "CORE-A", Status: "pending"}
	for name, items := range map[string][]orderItem{
		"missing item id": {valid, {OrderID: "100", SKUID: "11", SellerSKU: "CORE-A", Status: "pending"}},
		"duplicate id":    {valid, valid},
		"mixed status":    {valid, {ID: "2", OrderID: "100", SKUID: "11", SellerSKU: "CORE-A", Status: "canceled"}},
		"FBL":             {{ID: "1", OrderID: "100", SKUID: "11", SellerSKU: "CORE-A", Status: "pending", FBL: true}},
	} {
		_, reason := classifyItems("100", items)
		if reason == "" {
			t.Errorf("%s: expected quarantine", name)
		}
	}
}

func TestOrderItemFBLAcceptsProviderFlagFormats(t *testing.T) {
	for _, raw := range []string{`true`, `1`, `"1"`, `"true"`} {
		var item orderItem
		if err := json.Unmarshal([]byte(`{"is_fbl":`+raw+`}`), &item); err != nil || !bool(item.FBL) {
			t.Errorf("FBL flag %s was not recognized: %v", raw, err)
		}
	}
	for _, raw := range []string{`false`, `0`, `"0"`, `"false"`, `null`} {
		var item orderItem
		if err := json.Unmarshal([]byte(`{"is_fbl":`+raw+`}`), &item); err != nil || bool(item.FBL) {
			t.Errorf("non-FBL flag %s was not recognized: %v", raw, err)
		}
	}
}

func TestRepackedItemCanReturnToPack(t *testing.T) {
	status, reason := classifyItems("100", []orderItem{{ID: "1", OrderID: "100", SKUID: "11", SellerSKU: "CORE-A", Status: "repacked"}})
	if status != "repacked" || reason != "" {
		t.Fatalf("classification = %q, %q", status, reason)
	}
}
