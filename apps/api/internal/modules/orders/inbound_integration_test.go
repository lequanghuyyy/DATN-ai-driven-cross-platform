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
	inboundMapWithVariant(t, d, variantID, external, "")
}

func inboundMapWithVariant(t *testing.T, d *testdb.Database, variantID, external, externalVariant string) {
	t.Helper()
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,external_variant_id,listed)
		VALUES ($1,$2::uuid,$3,NULLIF($4,''),true)`, inboundChannel, variantID, external, externalVariant)
}

func inboundPayload(t *testing.T, orderID, eventID, eventType string, lines []CanonicalOrderLine, reason string) []byte {
	return inboundPayloadFor(t, inboundShop, inboundChannel, orderID, eventID, eventType, lines, reason)
}

func inboundPayloadFor(t *testing.T, shopID, channelID, orderID, eventID, eventType string, lines []CanonicalOrderLine, reason string) []byte {
	t.Helper()
	event := CanonicalOrderEvent{
		ShopID: shopID, ChannelID: channelID, ExternalOrderID: orderID, EventID: eventID,
		EventType: eventType, ExternalStatus: eventType, EventTimestamp: time.Now().UTC(), Currency: "VND",
		Reason: reason, Lines: lines,
	}
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestInboundReferenceDoesNotCollideAcrossShops(t *testing.T) {
	d, service := inboundFixture(t)
	const secondShop = "10000000-0000-4000-8000-0000000000f2"
	const secondChannel = "30000000-0000-4000-8000-000000000002"
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Second Inbound Shop','VND')`, secondShop)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'simulator-inbound','Second Inbound Simulator','marketplace','simulated','connected')`, secondChannel, secondShop)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,$2::uuid,'SHOE-001-BLK-41',true)`, secondChannel, v41)
	first := receiveInbound(t, service, inboundPayloadFor(t, inboundShop, inboundChannel, "SAME-EXT", "EV-FIRST", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, ""))
	second := receiveInbound(t, service, inboundPayloadFor(t, secondShop, secondChannel, "SAME-EXT", "EV-SECOND", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, ""))
	if first.Status != InboundProcessed || second.Status != InboundProcessed || first.OrderID == second.OrderID {
		t.Fatalf("cross-shop external identity was not independent: %+v / %+v", first, second)
	}
	var firstReference, secondReference string
	if err := d.Pool.QueryRow(context.Background(), `SELECT reference FROM orders WHERE id=$1::uuid`, first.OrderID).Scan(&firstReference); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT reference FROM orders WHERE id=$1::uuid`, second.OrderID).Scan(&secondReference); err != nil {
		t.Fatal(err)
	}
	if firstReference == secondReference {
		t.Fatalf("cross-shop references collided: %q", firstReference)
	}
}

func TestInboundRejectsInvalidShopChannelWithoutMutation(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	const secondShop = "10000000-0000-4000-8000-0000000000f2"
	const secondChannel = "30000000-0000-4000-8000-000000000002"
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Other Inbound Shop','VND')`, secondShop)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'other-inbound','Other Inbound','marketplace','simulated','connected')`, secondChannel, secondShop)

	valid := receiveInbound(t, service, inboundPayload(t, "EXT-OWNERSHIP-VALID", "EV-OWNERSHIP-VALID", InboundCreated,
		[]CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, ""))
	if valid.Status != InboundProcessed {
		t.Fatalf("valid shop/channel pair was rejected: %+v", valid)
	}

	cases := []struct {
		name      string
		shopID    string
		channelID string
	}{
		{name: "channel belongs to another shop", shopID: inboundShop, channelID: secondChannel},
		{name: "channel does not exist", shopID: inboundShop, channelID: "30000000-0000-4000-8000-000000000099"},
		{name: "shop does not exist", shopID: "10000000-0000-4000-8000-000000000099", channelID: inboundChannel},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := inboundPayloadFor(t, tc.shopID, tc.channelID, "EXT-OWNERSHIP-INVALID-"+string(rune('A'+i)),
				"EV-OWNERSHIP-INVALID-"+string(rune('A'+i)), InboundCreated,
				[]CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, "")
			if _, err := service.Receive(context.Background(), SimulatorAdapter{}, payload); !errors.Is(err, ErrInboundSourceNotFound) {
				t.Fatalf("invalid source error = %v, want ErrInboundSourceNotFound", err)
			}
		})
	}

	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
	var orders, events int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE shop_id=$1::uuid`, inboundShop).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_order_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if orders != 1 || events != 1 {
		t.Fatalf("invalid source requests mutated orders/events = %d/%d, want 1/1", orders, events)
	}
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
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	payload := inboundPayload(t, "EXT-DUP", "EV-DUP", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 2}}, "")
	first := receiveInbound(t, service, payload)
	second := receiveInbound(t, service, payload)
	if first.OrderID == "" || first.OrderID != second.OrderID || first.Status != InboundProcessed || second.Status != InboundProcessed {
		t.Fatalf("replay results differ: %+v / %+v", first, second)
	}
	third := receiveInbound(t, service, inboundPayload(t, "EXT-DUP", "EV-DUP-SECOND", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 2}}, ""))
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
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	inboundMap(t, d, v42, "SHOE-001-BLK-42")
	result := receiveInbound(t, service, inboundPayload(t, "EXT-MULTI", "EV-MULTI", InboundCreated, []CanonicalOrderLine{
		{ExternalListingID: "SHOE-001-BLK-41", Quantity: 2}, {ExternalListingID: "SHOE-001-BLK-42", Quantity: 1},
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
	// Hold events correlate directly to the order. Sell events correlate to the reservation
	// they convert, so trace both correlation shapes through order_items instead of assuming
	// every outbox row carries the order UUID.
	var reservedEvents, soldEvents, inboundOutbox int
	if err := d.Pool.QueryRow(context.Background(), `
		SELECT count(*) FILTER (WHERE e.operation='reserved'),
		       count(*) FILTER (WHERE e.operation='sold'), count(*)
		FROM sync_events e
		WHERE e.source='orders'
		  AND (e.correlation_id=$1::uuid OR e.correlation_id IN (
			SELECT reservation_id FROM order_items WHERE order_id=$1::uuid
		  ))`, result.OrderID).Scan(&reservedEvents, &soldEvents, &inboundOutbox); err != nil {
		t.Fatal(err)
	}
	if inboundOutbox != 4 || reservedEvents != 2 || soldEvents != 2 {
		t.Fatalf("inbound sale wrote reserved=%d sold=%d total=%d order outbox events, want 2/2/4", reservedEvents, soldEvents, inboundOutbox)
	}
	assertBalance(t, d, v41, balance{onHand: 10, version: 3, ats: 10})
	assertBalance(t, d, v42, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundMappingRejectsConflictingExternalIdentifiers(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMapWithVariant(t, d, v41, "SHOE-001-BLK-41", "VAR-41")
	inboundMapWithVariant(t, d, v42, "SHOE-001-BLK-42", "VAR-42")
	result := receiveInbound(t, service, inboundPayload(t, "EXT-AMBIGUOUS", "EV-AMBIGUOUS", InboundCreated, []CanonicalOrderLine{{
		ExternalListingID: "SHOE-001-BLK-41", ExternalVariantID: "VAR-42", Quantity: 1,
	}}, ""))
	if result.Status != InboundQuarantined || len(result.MissingListings) != 1 {
		t.Fatalf("conflicting identifiers were not quarantined: %+v", result)
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 1, ats: 12})
	assertBalance(t, d, v42, balance{onHand: 12, version: 1, ats: 12})
}

func TestInboundExternalVariantIdentifierIsUniquePerChannel(t *testing.T) {
	d, _ := inboundFixture(t)
	inboundMapWithVariant(t, d, v41, "SHOE-001-BLK-41", "VAR-SHARED")
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO channel_listings (channel_id,variant_id,external_sku,external_variant_id,listed)
		VALUES ($1,$2::uuid,'SHOE-001-BLK-42','VAR-SHARED',true)`, inboundChannel, v42); err == nil {
		t.Fatal("duplicate external_variant_id was accepted in one channel")
	}
}

func TestInboundMissingMappingQuarantinesAndReprocessesWithoutPartialOrder(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	payload := inboundPayload(t, "EXT-MAP", "EV-MAP", InboundCreated, []CanonicalOrderLine{
		{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}, {ExternalListingID: "SHOE-001-BLK-42", Quantity: 1},
	}, "")
	first := receiveInbound(t, service, payload)
	if first.Status != InboundQuarantined || len(first.MissingListings) != 1 {
		t.Fatalf("missing mapping result = %+v", first)
	}
	var missingReason string
	if err := d.Pool.QueryRow(context.Background(), `SELECT reason_code FROM inbound_order_events WHERE external_event_id='EV-MAP'`).Scan(&missingReason); err != nil {
		t.Fatal(err)
	}
	if missingReason != reasonMappingMissing {
		t.Fatalf("missing mapping reason_code=%q", missingReason)
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 1, ats: 12})
	var orders int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders`).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if orders != 0 {
		t.Fatalf("quarantined event created %d orders", orders)
	}
	inboundMap(t, d, v42, "SHOE-001-BLK-42")
	second := receiveInbound(t, service, payload)
	if second.Status != InboundProcessed || second.OrderID == "" {
		t.Fatalf("reprocess result = %+v", second)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
	assertBalance(t, d, v42, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundCancellationReplayRestoresStockOnce(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	created := receiveInbound(t, service, inboundPayload(t, "EXT-CANCEL", "EV-CREATE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 2}}, ""))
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
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	payload := inboundPayload(t, "EXT-RACE", "EV-RACE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, "")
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

func TestInboundReprocessAndReceiveUseOneLockOrder(t *testing.T) {
	d, service := inboundFixture(t)
	payload := inboundPayload(t, "EXT-LOCK-ORDER", "EV-LOCK-ORDER", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, "")
	first := receiveInbound(t, service, payload)
	if first.Status != InboundQuarantined || first.EventRecordID == "" {
		t.Fatalf("setup quarantine = %+v", first)
	}
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := make(chan error, 2)
	go func() {
		_, err := service.Reprocess(ctx, first.EventRecordID)
		results <- err
	}()
	go func() {
		_, err := service.Receive(ctx, SimulatorAdapter{}, payload)
		results <- err
	}()
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundConcurrentCancellationEventsRestoreOnce(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	created := receiveInbound(t, service, inboundPayload(t, "EXT-CANCEL-RACE", "EV-CANCEL-RACE-CREATE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 2}}, ""))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := make(chan error, 2)
	for _, eventID := range []string{"EV-CANCEL-RACE-A", "EV-CANCEL-RACE-B"} {
		go func(eventID string) {
			_, err := service.Receive(ctx, SimulatorAdapter{}, inboundPayload(t, "EXT-CANCEL-RACE", eventID, InboundCancelled, nil, "race cancellation"))
			results <- err
		}(eventID)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 4, ats: 12})
	var restored int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE operation='restored' AND correlation_id=$1::uuid`, created.OrderID).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != 1 {
		t.Fatalf("concurrent cancellations wrote %d restored events", restored)
	}
}

func TestInboundCreationAndCancellationSameIdentityDoNotDeadlock(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := make(chan error, 2)
	go func() {
		_, err := service.Receive(ctx, SimulatorAdapter{}, inboundPayload(t, "EXT-CREATE-CANCEL", "EV-CREATE-RACE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, ""))
		results <- err
	}()
	go func() {
		_, err := service.Receive(ctx, SimulatorAdapter{}, inboundPayload(t, "EXT-CREATE-CANCEL", "EV-CANCEL-RACE", InboundCancelled, nil, "arrived together"))
		results <- err
	}()
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 4, ats: 12})
}

func TestInboundEventIDConflictDoesNotOverwriteHistory(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	first := inboundPayload(t, "EXT-CONFLICT", "EV-CONFLICT", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, "")
	receiveInbound(t, service, first)
	conflict := inboundPayload(t, "EXT-CONFLICT", "EV-CONFLICT", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 2}}, "")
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
	orderConflict := receiveInbound(t, service, inboundPayload(t, "EXT-CONFLICT", "EV-CONFLICT-ORDER", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 2}}, ""))
	if orderConflict.Status != InboundConflict || orderConflict.OrderID != "" {
		t.Fatalf("different event ID changed an existing external order: %+v", orderConflict)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 3, ats: 11})
}

func TestInboundTransactionFailureRollsBackEventOrderAndInventoryAndRetrySucceeds(t *testing.T) {
	d, service := inboundFixture(t)
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	mustExec(t, d, `DELETE FROM inventory_balances WHERE variant_id=$1::uuid`, v41)
	payload := inboundPayload(t, "EXT-FAIL", "EV-FAIL", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, "")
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
	inboundMap(t, d, v41, "SHOE-001-BLK-41")
	cancel := inboundPayload(t, "EXT-ORDER", "EV-CANCEL-FIRST", InboundCancelled, nil, "arrived first")
	deferred := receiveInbound(t, service, cancel)
	if deferred.Status != InboundQuarantined {
		t.Fatalf("out-of-order cancellation = %+v", deferred)
	}
	var deferredReason string
	if err := d.Pool.QueryRow(context.Background(), `SELECT reason_code FROM inbound_order_events WHERE external_event_id='EV-CANCEL-FIRST'`).Scan(&deferredReason); err != nil {
		t.Fatal(err)
	}
	if deferredReason != reasonCancellationBeforeCreation {
		t.Fatalf("deferred cancellation reason_code=%q", deferredReason)
	}
	created := receiveInbound(t, service, inboundPayload(t, "EXT-ORDER", "EV-CREATE-LATE", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, ""))
	if created.Status != InboundProcessed {
		t.Fatalf("late creation = %+v", created)
	}
	assertBalance(t, d, v41, balance{onHand: 12, version: 4, ats: 12})
	pos := NewService(d.Pool)
	second := receiveInbound(t, service, inboundPayload(t, "EXT-DELIVERED", "EV-DELIVERED", InboundCreated, []CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}}, ""))
	for i, status := range []string{"confirmed", "packed", "shipped", "delivered"} {
		if _, err := pos.Transition(context.Background(), second.OrderID, "terminal-"+string(rune('a'+i)), TransitionRequest{Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	if terminal := receiveInbound(t, service, inboundPayload(t, "EXT-DELIVERED", "EV-CANCEL-TERMINAL", InboundCancelled, nil, "too late")).Status; terminal != InboundQuarantined {
		t.Fatalf("terminal cancellation status = %q", terminal)
	}
	var terminalReason string
	if err := d.Pool.QueryRow(context.Background(), `SELECT reason_code FROM inbound_order_events WHERE external_event_id='EV-CANCEL-TERMINAL'`).Scan(&terminalReason); err != nil {
		t.Fatal(err)
	}
	if terminalReason != reasonCancellationStateConflict {
		t.Fatalf("terminal cancellation reason_code=%q", terminalReason)
	}
	assertBalance(t, d, v41, balance{onHand: 11, version: 6, ats: 11})
}

func serviceOrder(t *testing.T, d *testdb.Database, id string) (Order, error) {
	t.Helper()
	return NewService(d.Pool).Get(context.Background(), id)
}
