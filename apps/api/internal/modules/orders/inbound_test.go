package orders

import (
	"strings"
	"testing"
	"time"
)

func TestSimulatorAdapterProducesCanonicalEvent(t *testing.T) {
	raw := []byte(`{"shop_id":"10000000-0000-4000-8000-0000000000f1","channel_id":"30000000-0000-4000-8000-000000000001","external_order_id":"EXT-1","event_id":"EV-1","event_type":"created","external_status":"placed","event_timestamp":"2026-10-19T10:00:00Z","currency":"VND","lines":[{"external_listing_id":"LIST-1","quantity":2}]}`)
	event, err := (SimulatorAdapter{}).Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if event.EventType != InboundCreated || event.Lines[0].ExternalListingID != "LIST-1" || event.Lines[0].Quantity != 2 {
		t.Fatalf("unexpected canonical event: %+v", event)
	}
}

func TestSimulatorAdapterRejectsUnknownFieldsAndOversizedPayload(t *testing.T) {
	adapter := SimulatorAdapter{}
	if _, err := adapter.Normalize([]byte(`{"unknown":true}`)); err == nil {
		t.Fatal("unknown simulator fields were accepted")
	}
	if _, err := adapter.Normalize([]byte(strings.Repeat("x", maxInboundPayload+1))); err == nil {
		t.Fatal("oversized simulator payload was accepted")
	}
	usd := []byte(`{"shop_id":"10000000-0000-4000-8000-0000000000f1","channel_id":"30000000-0000-4000-8000-000000000001","external_order_id":"EXT-USD","event_id":"EV-USD","event_type":"created","external_status":"placed","event_timestamp":"2026-10-19T10:00:00Z","currency":"USD","lines":[{"external_listing_id":"LIST-1","quantity":1}]}`)
	if _, err := adapter.Normalize(usd); err == nil {
		t.Fatal("simulator must keep its existing VND-only contract")
	}
}

func TestInboundValidationRequiresCancellationReasonAndExternalMappingIdentifier(t *testing.T) {
	event := CanonicalOrderEvent{
		ShopID: "10000000-0000-4000-8000-0000000000f1", ChannelID: "30000000-0000-4000-8000-000000000001",
		ExternalOrderID: "EXT-1", EventID: "EV-1", EventType: InboundCancelled,
		ExternalStatus: "cancelled", EventTimestamp: nowForInboundTest(), Currency: "VND",
	}
	if err := validateInboundEvent(event); err == nil {
		t.Fatal("cancellation without a reason was accepted")
	}
	event.EventType = InboundCreated
	event.Lines = []CanonicalOrderLine{{Quantity: 1}}
	if err := validateInboundEvent(event); err == nil {
		t.Fatal("line without an external listing or variant identifier was accepted")
	}
}

func TestInboundValidationAcceptsWooFulfillmentEvidenceStages(t *testing.T) {
	for _, status := range []string{"confirmed", "packed", "shipped", "delivered"} {
		event := CanonicalOrderEvent{
			ShopID: "10000000-0000-4000-8000-0000000000f1", ChannelID: "30000000-0000-4000-8000-000000000001",
			ExternalOrderID: "901", EventID: "EV-" + status, EventType: InboundUpdated,
			LifecycleTarget: status, ExternalStatus: "completed", EventTimestamp: nowForInboundTest(), Currency: "VND",
			Lines: []CanonicalOrderLine{{ExternalListingID: "SKU-1", Quantity: 1}},
		}
		if err := validateInboundEvent(event); err != nil {
			t.Errorf("%s evidence was rejected: %v", status, err)
		}
	}
}

func TestInboundValidationRetainsExternalMarketplaceCurrency(t *testing.T) {
	event := CanonicalOrderEvent{
		ShopID: "10000000-0000-4000-8000-0000000000f1", ChannelID: "30000000-0000-4000-8000-000000000001",
		ExternalOrderID: "EXT-USD", EventID: "EV-USD", EventType: InboundCreated,
		ExternalStatus: "PAID/NOT_STARTED", EventTimestamp: nowForInboundTest(), Currency: "USD",
		Lines: []CanonicalOrderLine{{ExternalListingID: "SKU-1", Quantity: 1}},
	}
	if err := validateInboundEvent(event); err != nil {
		t.Fatalf("external marketplace currency should be retained without changing Core accounting: %v", err)
	}
	event.Currency = "usd"
	if err := validateInboundEvent(event); err == nil {
		t.Fatal("noncanonical lowercase currency was accepted")
	}
}

func TestExternalAmountsPreserveObservedZeroAndRejectUnsafeValues(t *testing.T) {
	for _, value := range []string{"0", "0.0000", "125.25", "9999999999999999.9999"} {
		if !ValidateExternalAmount(value) {
			t.Errorf("valid external amount %q was rejected", value)
		}
	}
	for _, value := range []string{"", "-1", "+1", "01", "1.00000", "1e3", "NaN", "10000000000000000"} {
		if ValidateExternalAmount(value) {
			t.Errorf("unsafe external amount %q was accepted", value)
		}
	}
	event := CanonicalOrderEvent{ShopID: "10000000-0000-4000-8000-0000000000f1", ChannelID: "30000000-0000-4000-8000-000000000001", ExternalOrderID: "EXT-1", EventID: "EV-1", EventType: InboundCreated, ExternalStatus: "placed", EventTimestamp: nowForInboundTest(), Currency: "USD", MarketplaceTotal: ptr("0"), Lines: []CanonicalOrderLine{{ExternalListingID: "SKU-1", Quantity: 1, FinalLineTotal: ptr("0")}}}
	if err := validateInboundEvent(event); err != nil {
		t.Fatalf("observed zero should be valid and distinct from missing: %v", err)
	}
	event.MarketplaceTotal = ptr("not-a-number")
	if err := validateInboundEvent(event); err == nil {
		t.Fatal("malformed external amount was accepted")
	}
}

func ptr(value string) *string { return &value }

func TestInboundReferenceIsStableAndScopedToFullIdentity(t *testing.T) {
	first := inboundReference("10000000-0000-4000-8000-000000000001", "30000000-0000-4000-8000-000000000001", "EXT-1")
	if first != inboundReference("10000000-0000-4000-8000-000000000001", "30000000-0000-4000-8000-000000000001", "EXT-1") {
		t.Fatal("reference changed for the same inbound identity")
	}
	for _, other := range [][3]string{
		{"10000000-0000-4000-8000-000000000002", "30000000-0000-4000-8000-000000000001", "EXT-1"},
		{"10000000-0000-4000-8000-000000000001", "30000000-0000-4000-8000-000000000002", "EXT-1"},
		{"10000000-0000-4000-8000-000000000001", "30000000-0000-4000-8000-000000000001", "EXT-2"},
	} {
		if got := inboundReference(other[0], other[1], other[2]); got == first || !referencePattern.MatchString(got) {
			t.Fatalf("reference %q collides or violates the order reference contract", got)
		}
	}
}

func nowForInboundTest() (value time.Time) { return time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC) }
