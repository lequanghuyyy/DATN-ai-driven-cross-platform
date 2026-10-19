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

func nowForInboundTest() (value time.Time) { return time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC) }
