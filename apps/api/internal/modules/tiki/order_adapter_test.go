package tiki

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Reduced official Order V2 sample with explicit seller-confirmation evidence;
// it is synthetic, not a live seller payload or an acceptance claim.
func acceptedDetail(t *testing.T, status string) []byte {
	t.Helper()
	var root map[string]json.RawMessage
	if err := json.Unmarshal(fixture(t, "order-v2.json"), &root); err != nil {
		t.Fatal(err)
	}
	root["status"], _ = json.Marshal(status)
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(root["items"], &items); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		item["confirmation"] = json.RawMessage(`{"status":"seller_confirmed"}`)
	}
	root["items"], _ = json.Marshal(items)
	root["status_histories"] = json.RawMessage(`[{"status":"queueing"},{"status":"canceled"}]`)
	raw, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestIntakeUsesLatestAcceptedDetailAndStableCanonicalIdentity(t *testing.T) {
	raw := acceptedDetail(t, "queueing")
	scope := normalizationScope()
	a, reason := intakeOrder(raw, scope, 3)
	if reason != "" {
		t.Fatal(reason)
	}
	scope.ObservedAt = scope.ObservedAt.Add(time.Hour)
	b, reason := intakeOrder(raw, scope, 3)
	if reason != "" || a.EventID != b.EventID {
		t.Fatal("retry wall clock changed idempotency")
	}
	if a.ConnectionGeneration != "3" || a.EventType != "created" || a.PaymentStatus != "unknown" || a.AmountPaid != nil ||
		a.Lines[0].ExternalListingID != "" || a.Lines[0].ExternalVariantID != "11464923" || a.Lines[0].ExternalSKU != "8609380684187" {
		t.Fatal("identity, source or payment contract was bypassed")
	}
	if a.Lines[0].ExternalLineID != "9007199254740993" || *a.MarketplaceTotal != "0" {
		t.Fatal("exact external values lost")
	}
	if a.Shipping == nil || a.Shipping.VerificationSource != "tiki_order_detail" {
		t.Fatal("shipping not shared")
	}
	c, _ := intakeOrder(raw, scope, 4)
	if c.EventID == a.EventID {
		t.Fatal("generation not part of canonical fence")
	}
}

func TestIntakeAcceptsQueueingOrdersAwaitingSellerConfirmation(t *testing.T) {
	for _, status := range []string{"queueing", "cho_in"} {
		t.Run(status, func(t *testing.T) {
			raw := []byte(strings.ReplaceAll(string(acceptedDetail(t, status)), "seller_confirmed", "waiting"))
			event, reason := intakeOrder(raw, normalizationScope(), 1)
			if reason != "" || event.EventType != "created" || event.ExternalStatus != status || event.LifecycleTarget != "" {
				t.Fatalf("accepted Tiki order awaiting seller confirmation was not imported as placed: reason=%q type=%q status=%q target=%q", reason, event.EventType, event.ExternalStatus, event.LifecycleTarget)
			}
		})
	}
}

func TestOrderLifecycleTargetKeepsUnconfirmedQueueingOrdersPlaced(t *testing.T) {
	for _, tc := range []struct {
		name, raw, status, target string
	}{
		{"waiting", `{"items":[{"confirmation":{"status":"waiting"}}]}`, "queueing", ""},
		{"waiting_vn", `{"items":[{"confirmation":{"status":"waiting"}}]}`, "cho_in", ""},
		{"confirmed", `{"items":[{"confirmation":{"status":"seller_confirmed"}}]}`, "queueing", "confirmed"},
		{"ready_to_pick", `{"items":[{"confirmation":{"status":"ready_to_pick"}}]}`, "queueing", "confirmed"},
		{"mixed", `{"items":[{"confirmation":{"status":"seller_confirmed"}},{"confirmation":{"status":"waiting"}}]}`, "queueing", ""},
		{"missing", `{"items":[{}]}`, "queueing", ""},
		{"empty", `{"items":[]}`, "queueing", ""},
		{"invalid", `{`, "queueing", ""},
		{"packed", `{}`, "packaging", "packed"},
		{"shipped", `{}`, "shipping", "shipped"},
		{"delivered", `{}`, "delivered", "delivered"},
		{"cancelled", `{}`, "canceled", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if target := orderLifecycleTarget([]byte(tc.raw), tc.status); target != tc.target {
				t.Fatalf("target=%q, want %q", target, tc.target)
			}
		})
	}
	for _, status := range []string{"picking", "packaging", "shipping", "delivered"} {
		raw := []byte(strings.ReplaceAll(string(acceptedDetail(t, status)), "seller_confirmed", "waiting"))
		if _, reason := intakeOrder(raw, normalizationScope(), 1); reason != "SELLER_CONFIRMATION_REQUIRED" {
			t.Fatalf("advanced order %q bypassed seller confirmation: %q", status, reason)
		}
	}
}

func TestIntakeQuarantinesUnsafeOrdersWithoutInferringStockReturns(t *testing.T) {
	base := string(acceptedDetail(t, "queueing"))
	for _, tc := range []struct{ old, new, reason string }{
		{`"status":"queueing"`, `"status":"processing"`, "ORDER_NOT_ACCEPTED_OR_HELD"},
		{`"status":"queueing"`, `"status":"FUTURE"`, "UNKNOWN_ORDER_STATUS"},
		{`"is_rma":false`, `"is_rma":true`, "RMA_OR_SPLIT_REQUIRES_REVIEW"},
		{`"inventory_type":"backorder"`, `"inventory_type":"instock"`, "NON_CORE_WAREHOUSE_STOCK"},
		{`"seller_confirmed"`, `"FUTURE"`, "SELLER_CONFIRMATION_REQUIRED"},
		{`"seller_confirmed"`, `"seller_canceled"`, "PARTIAL_CANCELLATION_OR_WITHDRAWAL"},
		{`"fulfillment_type":"cross_border"`, `"fulfillment_type":"instant_delivery"`, "UNSUPPORTED_FULFILLMENT"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			if !strings.Contains(base, tc.old) {
				t.Fatal("fixture substitution did not match")
			}
			_, reason := intakeOrder([]byte(strings.Replace(base, tc.old, tc.new, 1)), normalizationScope(), 1)
			if reason != tc.reason {
				t.Fatalf("got %q", reason)
			}
		})
	}
	cancel := acceptedDetail(t, "canceled")
	event, reason := intakeOrder(cancel, normalizationScope(), 1)
	if reason != "" || event.EventType != "cancelled" {
		t.Fatalf("full cancellation not canonical: %s", reason)
	}
	var root map[string]json.RawMessage
	_ = json.Unmarshal(cancel, &root)
	root["status_histories"] = json.RawMessage(`[{"status":"shipping"},{"status":"returned"},{"status":"canceled"}]`)
	afterReturn, _ := json.Marshal(root)
	if _, reason = intakeOrder(afterReturn, normalizationScope(), 1); reason != "CANCELLATION_AFTER_FULFILLMENT_REQUIRES_REVIEW" {
		t.Fatal("cancellation/refund became an unproven stock return")
	}
	delete(root, "status_histories")
	missing, _ := json.Marshal(root)
	if _, reason = intakeOrder(missing, normalizationScope(), 1); reason != "CANCELLATION_HISTORY_REQUIRED" {
		t.Fatal("missing cancellation evidence accepted")
	}
}

func TestPagingRequiresEveryCompletenessField(t *testing.T) {
	for _, raw := range []string{`{}`, `{"total":0,"current_page":1,"last_page":0}`,
		`{"current_page":1,"last_page":0,"per_page":50}`, `{"total":null,"current_page":1,"last_page":0,"per_page":50}`} {
		var p Paging
		if json.Unmarshal([]byte(raw), &p) == nil {
			t.Fatal("partial pagination accepted")
		}
	}
}

func TestNotificationFingerprintPreservesExactNumbers(t *testing.T) {
	a := []byte(`{"id":"fixture","payload":{"id":9007199254740993}}`)
	reordered := []byte(`{ "payload": { "id": 9007199254740993 }, "id": "fixture" }`)
	other := []byte(`{"id":"fixture","payload":{"id":9007199254740992}}`)
	if notificationDigest(a) != notificationDigest(reordered) || notificationDigest(a) == notificationDigest(other) {
		t.Fatal("notification deduplication used formatting or rounded an identifier")
	}
}
