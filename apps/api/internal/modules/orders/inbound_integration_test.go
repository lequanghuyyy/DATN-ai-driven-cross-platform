//go:build integration

package orders

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	inboundShop    = "10000000-0000-4000-8000-0000000000f1"
	inboundChannel = "30000000-0000-4000-8000-000000000001"
)

func inboundFixture(t *testing.T) (*testdb.Database, *InboundService) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Inbound Test Shop','VND')`, inboundShop)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'simulator-inbound','Inbound Simulator','marketplace','simulated','connected')`, inboundChannel, inboundShop)
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 12 WHERE variant_id IN ($1::uuid,$2::uuid)`, v41, v42)
	return d, NewInboundService(d.Pool)
}

func inboundMap(t *testing.T, d *testdb.Database, variantID, external string) {
	t.Helper()
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,$2::uuid,$3,true)`, inboundChannel, variantID, external)
}

func inboundPayload(t *testing.T, orderID, eventID, eventType string, lines []CanonicalOrderLine, reason string) []byte {
	t.Helper()
	event := CanonicalOrderEvent{
		ShopID: inboundShop, ChannelID: inboundChannel, ExternalOrderID: orderID, EventID: eventID,
		EventType: eventType, ExternalStatus: eventType, EventTimestamp: time.Now().UTC(), Currency: "VND",
		Reason: reason, Lines: lines,
	}
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func receiveInbound(t *testing.T, service *InboundService, raw []byte) InboundResult {
	t.Helper()
	result, err := service.Receive(context.Background(), SimulatorAdapter{}, raw)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestInboundDuplicateEventCreatesOneOrderAndMovesInventoryOnce(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	payload := inboundPayload(t, "EXT-DUP", "EV-DUP", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 2}}, "")
	first := receiveInbound(t, service, payload)
	second := receiveInbound(t, service, payload)
	if first.OrderID == "" || first.OrderID != second.OrderID || first.Status != InboundProcessed || second.Status != InboundProcessed {
		t.Fatalf("replay results differ: %+v / %+v", first, second)
	}
	third := receiveInbound(t, service, inboundPayload(t, "EXT-DUP", "EV-DUP-SECOND", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 2}}, ""))
	if third.OrderID != first.OrderID || third.Status != InboundProcessed {
		t.Fatalf("same external order on another event created a new result: %+v", third)
	}
	assertBalance(t, d, v41, balance{onHand: 10, version: 3, ats: 10})
	var orders, events int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE shop_id=$1::uuid`, inboundShop).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_order_events WHERE external_order_id='EXT-DUP'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if orders != 1 || events != 2 {
		t.Fatalf("orders/events = %d/%d, want 1/2", orders, events)
	}
}

func TestInboundMultilineOrderUsesAllCanonicalMappings(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	inboundMap(t, d, v42, "LIST-42")
	result := receiveInbound(t, service, inboundPayload(t, "EXT-MULTI", "EV-MULTI", InboundCreated, []CanonicalOrderLine{
		{ExternalListingID: "LIST-41", Quantity: 2}, {ExternalListingID: "LIST-42", Quantity: 1},
	}, ""))
	if result.Status != InboundProcessed {
		t.Fatalf("result = %+v", result)
	}
	order, err := serviceOrder(t, d, result.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if order.ItemCount != 3 || len(order.Items) != 2 || order.TotalMinor != 3*unit {
		t.Fatalf("unexpected order totals: %+v", order)
	}
	if order.Items[0].SKU != sku41 || order.Items[0].Quantity != 2 || order.Items[1].SKU != sku42 || order.Items[1].Quantity != 1 {
		t.Fatalf("external listings were not resolved to canonical variants: %+v", order.Items)
	}
	var inboundOutbox int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE correlation_id=$1::uuid AND source='orders'`, result.OrderID).Scan(&inboundOutbox); err != nil {
		t.Fatal(err)
	}
	if inboundOutbox != 4 {
		t.Fatalf("inbound sale wrote %d order outbox events, want 4 (hold and sell per line)", inboundOutbox)
	}
	assertBalance(t, d, v41, balance{onHand: 10, version: 3, ats: 10})
	assertBalance(t, d, v42, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundMissingMappingQuarantinesAndReprocessesWithoutPartialOrder(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	payload := inboundPayload(t, "EXT-MAP", "EV-MAP", InboundCreated, []CanonicalOrderLine{
		{ExternalListingID: "LIST-41", Quantity: 1}, {ExternalListingID: "LIST-MISSING", Quantity: 1},
	}, "")
	first := receiveInbound(t, service, payload)
	if first.Status != InboundQuarantined || len(first.MissingListings) != 1 {
		t.Fatalf("missing mapping result = %+v", first)
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 1, ats: 12})
	var orders int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders`).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if orders != 0 {
		t.Fatalf("quarantined event created %d orders", orders)
	}
	inboundMap(t, d, v42, "LIST-MISSING")
	second := receiveInbound(t, service, payload)
	if second.Status != InboundProcessed || second.OrderID == "" {
		t.Fatalf("reprocess result = %+v", second)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
	assertBalance(t, d, v42, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundCancellationReplayRestoresStockOnce(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	created := receiveInbound(t, service, inboundPayload(t, "EXT-CANCEL", "EV-CREATE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 2}}, ""))
	cancel := inboundPayload(t, "EXT-CANCEL", "EV-CANCEL", InboundCancelled, nil, "customer cancelled")
	first := receiveInbound(t, service, cancel)
	second := receiveInbound(t, service, cancel)
	if first.Status != InboundProcessed || second.Status != InboundProcessed || first.OrderID != created.OrderID {
		t.Fatalf("cancel replay = %+v / %+v", first, second)
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 4, ats: 12})
	var restored, cancelled int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE operation='restored' AND correlation_id=$1::uuid`, created.OrderID).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_order_events WHERE external_order_id='EXT-CANCEL' AND event_type='cancelled'`).Scan(&cancelled); err != nil {
		t.Fatal(err)
	}
	if restored != 1 || cancelled != 1 {
		t.Fatalf("restored/cancel events = %d/%d, want 1/1", restored, cancelled)
	}
}

func TestInboundConcurrentDuplicateEventsCommitOneBusinessResult(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	payload := inboundPayload(t, "EXT-RACE", "EV-RACE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 1}}, "")
	var wg sync.WaitGroup
	results := make(chan InboundResult, 2)
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := service.Receive(context.Background(), SimulatorAdapter{}, payload)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]bool{}
	for result := range results {
		ids[result.OrderID] = true
	}
	if len(ids) != 1 {
		t.Fatalf("concurrent results point to %v", ids)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundEventIDConflictDoesNotOverwriteHistory(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	first := inboundPayload(t, "EXT-CONFLICT", "EV-CONFLICT", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 1}}, "")
	receiveInbound(t, service, first)
	conflict := inboundPayload(t, "EXT-CONFLICT", "EV-CONFLICT", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 2}}, "")
	if _, err := service.Receive(context.Background(), SimulatorAdapter{}, conflict); !errors.Is(err, ErrInboundConflict) {
		t.Fatalf("expected event conflict, got %v", err)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
	var fingerprint string
	if err := d.Pool.QueryRow(context.Background(), `SELECT payload_fingerprint FROM inbound_order_events WHERE external_event_id='EV-CONFLICT'`).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	if fingerprint == "" {
		t.Fatal("event conflict erased the original fingerprint")
	}
	orderConflict := receiveInbound(t, service, inboundPayload(t, "EXT-CONFLICT", "EV-CONFLICT-ORDER", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 2}}, ""))
	if orderConflict.Status != InboundConflict || orderConflict.OrderID != "" {
		t.Fatalf("different event ID changed an existing external order: %+v", orderConflict)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundTransactionFailureRollsBackEventOrderAndInventoryAndRetrySucceeds(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	mustExec(t, d, `DELETE FROM inventory_balances WHERE variant_id=$1::uuid`, v41)
	payload := inboundPayload(t, "EXT-FAIL", "EV-FAIL", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 1}}, "")
	if _, err := service.Receive(context.Background(), SimulatorAdapter{}, payload); err == nil {
		t.Fatal("transaction failure was not surfaced")
	}
	var orders, events int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders`).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_order_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if orders != 0 || events != 0 {
		t.Fatalf("rollback left orders/events = %d/%d", orders, events)
	}
	mustExec(t, d, `INSERT INTO inventory_balances (variant_id,on_hand) VALUES ($1::uuid,12)`, v41)
	result := receiveInbound(t, service, payload)
	if result.Status != InboundProcessed {
		t.Fatalf("retry result = %+v", result)
	}
}

func TestInboundOutOfOrderCancellationIsDeferredAndTerminalCancellationIsQuarantined(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "LIST-41")
	cancel := inboundPayload(t, "EXT-ORDER", "EV-CANCEL-FIRST", InboundCancelled, nil, "arrived first")
	deferred := receiveInbound(t, service, cancel)
	if deferred.Status != InboundQuarantined {
		t.Fatalf("out-of-order cancellation = %+v", deferred)
	}
	created := receiveInbound(t, service, inboundPayload(t, "EXT-ORDER", "EV-CREATE-LATE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 1}}, ""))
	if created.Status != InboundProcessed {
		t.Fatalf("late creation = %+v", created)
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 4, ats: 12})
	pos := NewService(d.Pool)
	second := receiveInbound(t, service, inboundPayload(t, "EXT-DELIVERED", "EV-DELIVERED", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "LIST-41", Quantity: 1}}, ""))
	for i, status := range []string{"confirmed", "packed", "shipped", "delivered"} {
		if _, err := pos.Transition(context.Background(), second.OrderID, "terminal-"+string(rune('a'+i)), TransitionRequest{Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	if terminal := receiveInbound(t, service, inboundPayload(t, "EXT-DELIVERED", "EV-CANCEL-TERMINAL", InboundCancelled, nil, "too late")).Status; terminal != InboundQuarantined {
		t.Fatalf("terminal cancellation status = %q", terminal)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 6, ats: 11})
}

func serviceOrder(t *testing.T, d *testdb.Database, id string) (Order, error) {
	t.Helper()
	return NewService(d.Pool).Get(context.Background(), id)
}
