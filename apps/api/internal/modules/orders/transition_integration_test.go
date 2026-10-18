//go:build integration

package orders

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// --- order status transitions -------------------------------------------------

// TestCancellingAnOrderReturnsItsStockToTheShelf is the reason this endpoint exists.
// Without it there is no way to undo a mistaken sale: the units left on_hand and stayed
// there, so the shop was permanently short by exactly what was returned.
func TestCancellingAnOrderReturnsItsStockToTheShelf(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "cancel-me",
		cart("ORD-CANCEL", Line{SKU: sku42, Quantity: 2}, Line{SKU: skuW41, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	assertBalance(t, d, v42, balance{onHand: 8, version: 3, ats: 8})
	assertBalance(t, d, vW41, balance{onHand: 6, version: 3, ats: 6})

	moved, err := s.Transition(context.Background(), order.ID, "cancel-1",
		TransitionRequest{Status: "cancelled", Reason: "customer never collected"})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Status != "cancelled" || moved.ItemCount != 3 || moved.TotalMinor != 3*unit {
		t.Fatalf("wrong post-state: %+v", moved)
	}
	// The order keeps its items and its money. Cancelling a sale does not rewrite history:
	// what was bought, at what price, stays on the order. GetOrder aggregates items by
	// their own id, which is not the cart order, so compare the set rather than a position.
	if len(moved.Items) != 2 {
		t.Fatalf("cancel changed the line count: %+v", moved.Items)
	}
	skus := map[string]bool{}
	for _, item := range moved.Items {
		skus[item.SKU] = true
	}
	if !skus[sku42] || !skus[skuW41] {
		t.Fatalf("cancel dropped a line: %+v", moved.Items)
	}
	// Both lines credited back, exactly once each.
	assertBalance(t, d, v42, balance{onHand: 10, version: 4, ats: 10})
	assertBalance(t, d, vW41, balance{onHand: 7, version: 4, ats: 7})
	// fulfillment_status follows the cancellation. Leaving it at pending would report
	// returned goods as not yet picked.
	var fulfillment string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT fulfillment_status FROM orders WHERE id=$1::uuid`, order.ID).Scan(&fulfillment); err != nil {
		t.Fatal(err)
	}
	if fulfillment != "returned" {
		t.Fatalf("fulfillment_status is %q, want returned", fulfillment)
	}
	// A second cancel with a NEW key must be refused: the order is already terminal.
	if _, err := s.Transition(context.Background(), order.ID, "cancel-2",
		TransitionRequest{Status: "cancelled", Reason: "again"}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("a terminal order accepted another cancel: %v", err)
	}
	// ...and must not have credited the stock a second time.
	assertBalance(t, d, v42, balance{onHand: 10, version: 4, ats: 10})
}

func TestCancellingAnOrderEmitsRestoredOutboxEvent(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "cancel-event-src",
		cart("ORD-CANCEL-EVT", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.Transition(context.Background(), order.ID, "cancel-evt-key",
		TransitionRequest{Status: "cancelled", Reason: "damaged goods"})
	if err != nil {
		t.Fatal(err)
	}

	var count int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM sync_events WHERE operation = 'restored' AND correlation_id = $1::uuid`,
		order.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 restored sync_event for cancelled order, got %d", count)
	}
}

type syncEventRow struct {
	ID            int64
	EventID       string
	Operation     string
	Source        string
	Before        outbox.Snapshot
	After         outbox.Snapshot
	Version       int64
	CorrelationID string
}

func readRestoredEventsByCorrelation(t *testing.T, d *testdb.Database, correlationID string) []syncEventRow {
	t.Helper()
	rows, err := d.Pool.Query(context.Background(),
		`SELECT id, event_id::text, operation, source, before, after, version, COALESCE(correlation_id::text, '')
		 FROM sync_events WHERE operation = 'restored' AND correlation_id = $1::uuid ORDER BY id ASC`, correlationID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var events []syncEventRow
	for rows.Next() {
		var e syncEventRow
		var beforeBytes, afterBytes []byte
		if err := rows.Scan(&e.ID, &e.EventID, &e.Operation, &e.Source, &beforeBytes, &afterBytes, &e.Version, &e.CorrelationID); err != nil {
			t.Fatal(err)
		}
		var err error
		e.Before, err = outbox.DecodeSnapshot(beforeBytes)
		if err != nil {
			t.Fatal(err)
		}
		e.After, err = outbox.DecodeSnapshot(afterBytes)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	return events
}

type failingRecorder struct{}

func (f *failingRecorder) Record(ctx context.Context, e outbox.Event) error {
	return errors.New("simulated outbox storage failure")
}

func TestCancellingOrderOutboxSnapshotsMatchBalance(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "cancel-snap-src",
		cart("ORD-CANCEL-SNAP", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	// Before cancel, on_hand = 8, ats = 8, version = 3
	balBefore := read(t, d, v42)

	_, err = s.Transition(context.Background(), order.ID, "cancel-snap-key",
		TransitionRequest{Status: "cancelled", Reason: "return to shelf"})
	if err != nil {
		t.Fatal(err)
	}
	// After cancel, on_hand = 10, ats = 10, version = 4
	balAfter := read(t, d, v42)

	events := readRestoredEventsByCorrelation(t, d, order.ID)
	if len(events) != 1 {
		t.Fatalf("expected 1 restored event, got %d", len(events))
	}
	e := events[0]
	if e.Operation != outbox.OpRestored || e.Source != outbox.SourceOrders {
		t.Errorf("expected operation %s and source %s, got %s / %s",
			outbox.OpRestored, outbox.SourceOrders, e.Operation, e.Source)
	}
	if e.CorrelationID != order.ID {
		t.Errorf("correlation_id = %s, want %s", e.CorrelationID, order.ID)
	}
	if e.Before.OnHand != balBefore.onHand || e.After.OnHand != balAfter.onHand {
		t.Errorf("on_hand snapshot mismatch: before %d (want %d), after %d (want %d)",
			e.Before.OnHand, balBefore.onHand, e.After.OnHand, balAfter.onHand)
	}
	if e.Version != balAfter.version {
		t.Errorf("version in event = %d, want %d", e.Version, balAfter.version)
	}
	if e.Before.AvailableToSell != balBefore.ats || e.After.AvailableToSell != balAfter.ats {
		t.Errorf("ATS mismatch: before %d (want %d), after %d (want %d)",
			e.Before.AvailableToSell, balBefore.ats, e.After.AvailableToSell, balAfter.ats)
	}
}

func TestCancellingMultiSkuOrderEventCardinality(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "cancel-multi-src",
		cart("ORD-CANCEL-MULTI", Line{SKU: sku42, Quantity: 2}, Line{SKU: skuW41, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.Transition(context.Background(), order.ID, "cancel-multi-key",
		TransitionRequest{Status: "cancelled", Reason: "multi-sku cancel"})
	if err != nil {
		t.Fatal(err)
	}

	events := readRestoredEventsByCorrelation(t, d, order.ID)
	if len(events) != 2 {
		t.Fatalf("expected exactly 2 restored events for 2 SKUs, got %d", len(events))
	}
	for _, e := range events {
		if e.Operation != outbox.OpRestored || e.Source != outbox.SourceOrders {
			t.Errorf("unexpected event: %+v", e)
		}
		if e.CorrelationID != order.ID {
			t.Errorf("correlation_id = %s, want %s", e.CorrelationID, order.ID)
		}
	}
}

func TestCancellingOrderWithMergedDuplicateSkuOneEvent(t *testing.T) {
	d, s := fixture(t)
	// 2 lines of the SAME SKU in cart
	order, err := s.Create(context.Background(), "cancel-dup-src",
		cart("ORD-CANCEL-DUP", Line{SKU: sku42, Quantity: 1}, Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.Transition(context.Background(), order.ID, "cancel-dup-key",
		TransitionRequest{Status: "cancelled", Reason: "merged lines cancel"})
	if err != nil {
		t.Fatal(err)
	}

	// Must be consolidated: exactly 1 restored event for sku42, restoring 3 units
	events := readRestoredEventsByCorrelation(t, d, order.ID)
	if len(events) != 1 {
		t.Fatalf("expected exactly 1 restored event for merged SKU, got %d", len(events))
	}
	if events[0].After.OnHand != 10 {
		t.Errorf("expected on_hand restored to 10, got %d", events[0].After.OnHand)
	}
}

func TestCancelRollbackOnOutboxFailure(t *testing.T) {
	d, s := fixture(t)
	// Create through the healthy service so the order (and its reservation event) is real;
	// only the cancellation uses the failing recorder.
	order, err := s.Create(context.Background(), "cancel-fail-src",
		cart("ORD-CANCEL-FAIL", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	// Wire a cancellation service whose outbox recorder always fails.
	failSvc := NewService(d.Pool).WithEvents(func(q *dbgen.Queries) outbox.Recorder {
		return &failingRecorder{}
	})
	balBeforeCancel := read(t, d, v42)

	_, err = failSvc.Transition(context.Background(), order.ID, "cancel-fail-key",
		TransitionRequest{Status: "cancelled", Reason: "recorder will fail"})
	if err == nil {
		t.Fatal("expected cancel to fail when outbox recorder returns error, got nil")
	}

	// Order status MUST remain placed
	var status string
	if err := d.Pool.QueryRow(context.Background(), `SELECT status FROM orders WHERE id=$1::uuid`, order.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "placed" {
		t.Fatalf("order status was not rolled back: got %s, want placed", status)
	}

	// Stock balance MUST be rolled back (still 8, not 10)
	balAfterCancel := read(t, d, v42)
	if balAfterCancel.onHand != balBeforeCancel.onHand || balAfterCancel.version != balBeforeCancel.version {
		t.Fatalf("stock was not rolled back: before %+v, after %+v", balBeforeCancel, balAfterCancel)
	}

	// Outbox events for restored must be 0
	events := readRestoredEventsByCorrelation(t, d, order.ID)
	if len(events) != 0 {
		t.Fatalf("failed cancel left behind restored sync events: count = %d", len(events))
	}
}

func TestCancelReplayDoesNotDuplicateOutboxEvents(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "cancel-replay-evt-src",
		cart("ORD-CANCEL-REPLAY", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}

	input := TransitionRequest{Status: "cancelled", Reason: "customer cancelled"}
	first, err := s.Transition(context.Background(), order.ID, "cancel-replay-evt-key", input)
	if err != nil {
		t.Fatal(err)
	}

	eventsFirst := readRestoredEventsByCorrelation(t, d, order.ID)
	if len(eventsFirst) != 1 {
		t.Fatalf("expected 1 restored event after first cancel, got %d", len(eventsFirst))
	}

	// Replay with identical key and payload
	second, err := s.Transition(context.Background(), order.ID, "cancel-replay-evt-key", input)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.Status != second.Status {
		t.Fatalf("replay returned inconsistent order: %+v vs %+v", first, second)
	}

	// Events must NOT duplicate
	eventsSecond := readRestoredEventsByCorrelation(t, d, order.ID)
	if len(eventsSecond) != 1 {
		t.Fatalf("replay duplicated restored sync event: count = %d", len(eventsSecond))
	}
}

// A cancellation puts stock back with no hold behind it, so the retry is the dangerous
// case: a client that times out and resends would otherwise double the inventory.
func TestCancelReplayReturnsTheSameOrderWithoutRestockingTwice(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "replay-src",
		cart("ORD-REPLAY", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	input := TransitionRequest{Status: "cancelled", Reason: "duplicate tap"}
	first, err := s.Transition(context.Background(), order.ID, "cancel-key", input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Transition(context.Background(), order.ID, "cancel-key", input)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.Status != second.Status || first.UpdatedAt != second.UpdatedAt {
		t.Fatalf("replay differed: %+v vs %+v", first, second)
	}
	// on_hand is 10, not 12. The claim row is what makes this safe.
	assertBalance(t, d, v42, balance{onHand: 10, version: 4, ats: 10})
}

// The same key against a different target must be refused rather than silently answering
// with the first order answer.
func TestCancelKeyReuseAcrossOrdersIsAConflict(t *testing.T) {
	d, s := fixture(t)
	a, err := s.Create(context.Background(), "src-a", cart("ORD-A", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Create(context.Background(), "src-b", cart("ORD-B", Line{SKU: skuW41, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(context.Background(), a.ID, "shared-key",
		TransitionRequest{Status: "cancelled", Reason: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(context.Background(), b.ID, "shared-key",
		TransitionRequest{Status: "cancelled", Reason: "second"}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("one key served two orders: %v", err)
	}
	// The refused cancel must not have credited anything: the second order's single unit
	// is still out of on_hand.
	assertBalance(t, d, vW41, balance{onHand: 6, version: 3, ats: 6})
}

// Fulfilment moves no stock, so it must not touch a balance at all. A version bump here
// would mean a transition that reports work it did not do.
func TestFulfilmentWalksForwardWithoutTouchingStock(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "fulfil",
		cart("ORD-FULFIL", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ to, fulfillment string }{
		{"confirmed", "pending"}, {"packed", "picking"}, {"shipped", "shipped"}, {"delivered", "delivered"},
	} {
		moved, err := s.Transition(context.Background(), order.ID, "step-"+step.to,
			TransitionRequest{Status: step.to})
		if err != nil {
			t.Fatalf("%s: %v", step.to, err)
		}
		if moved.Status != step.to || moved.FulfillmentStatus != step.fulfillment {
			t.Fatalf("%s landed as %s/%s, want %s/%s", step.to,
				moved.Status, moved.FulfillmentStatus, step.to, step.fulfillment)
		}
	}
	// on_hand and version are exactly what Create left: 9 units, version 3.
	assertBalance(t, d, v42, balance{onHand: 9, version: 3, ats: 9})
}

// Once a parcel is with a courier the units are not in the shop. Crediting them back would
// create stock that cannot physically be picked, which is worse than refusing.
func TestShippedAndDeliveredOrdersCannotBeCancelled(t *testing.T) {
	d, s := fixture(t)
	shipped, err := s.Create(context.Background(), "ship-src", cart("ORD-SHIP", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"confirmed", "packed", "shipped"} {
		if _, err := s.Transition(context.Background(), shipped.ID, "s-"+step, TransitionRequest{Status: step}); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	if _, err := s.Transition(context.Background(), shipped.ID, "ship-cancel",
		TransitionRequest{Status: "cancelled", Reason: "changed my mind"}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("a shipped order was cancellable: %v", err)
	}
	assertBalance(t, d, v42, balance{onHand: 9, version: 3, ats: 9})
}

// Skipping a step is how a status column stops meaning anything.
func TestSkippingAFulfilmentStepIsRefused(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "skip-src", cart("ORD-SKIP", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(context.Background(), order.ID, "skip", TransitionRequest{Status: "delivered"}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("placed went straight to delivered: %v", err)
	}
	var status string
	if err := d.Pool.QueryRow(context.Background(), `SELECT status FROM orders WHERE id=$1::uuid`, order.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "placed" {
		t.Fatalf("a refused transition still moved the order to %q", status)
	}
}

// Two operators cancelling the same order at once: exactly one may win. The loser
// conditional UPDATE finds no row, because the first already moved the status.
func TestConcurrentCancelsOfOneOrderRestockExactlyOnce(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "race-src",
		cart("ORD-RACE", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = s.Transition(context.Background(), order.ID, fmt.Sprintf("race-%d", i),
				TransitionRequest{Status: "cancelled", Reason: "double clicked"})
		}(i)
	}
	wg.Wait()
	winners := 0
	for _, err := range errs {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, ErrStateConflict):
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("%d cancels succeeded, want exactly 1", winners)
	}
	// 8 + 2 = 10. A double restore would read 12.
	assertBalance(t, d, v42, balance{onHand: 10, version: 4, ats: 10})
	// Exactly one restore event, matching the one winning cancel. A loser that recorded an
	// event against its rolled-back transaction would surface here as a second row.
	if events := readRestoredEventsByCorrelation(t, d, order.ID); len(events) != 1 {
		t.Fatalf("expected exactly 1 restored event after the race, got %d", len(events))
	}
}

// A cancellation touches balances before the order row, exactly like Create does. Two
// orders over the SAME pair of SKUs in OPPOSITE line order is the deadlock this guards:
// if the lock order came from the request, one of these two transactions would hang.
func TestConcurrentCancelsOverTheSameSkusInOppositeOrderDoNotDeadlock(t *testing.T) {
	d, _ := fixture(t)
	ctx := context.Background()
	first, err := NewService(d.Pool).Create(ctx, "dl-a",
		cart("ORD-DL-A", Line{SKU: sku42, Quantity: 1}, Line{SKU: skuW41, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewService(d.Pool).Create(ctx, "dl-b",
		cart("ORD-DL-B", Line{SKU: skuW41, Quantity: 1}, Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i, id := range []string{first.ID, second.ID} {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			if _, err := NewService(d.Pool).Transition(ctx, id, fmt.Sprintf("dl-%d", i),
				TransitionRequest{Status: "cancelled", Reason: "concurrent"}); err != nil {
				t.Errorf("cancel %s: %v", id, err)
			}
		}(i, id)
	}
	wg.Wait()
	// Both variants are back where they started. Version is 7 on each: Create moves it
	// twice per line (hold, then sell) and each order sold one line per variant, so both
	// orders together account for four writes before either cancellation adds its own.
	assertBalance(t, d, v42, balance{onHand: 10, version: 7, ats: 10})
	assertBalance(t, d, vW41, balance{onHand: 7, version: 7, ats: 7})
	// Each cancel restored both of its own lines: one restored event per variant per order,
	// none dropped or duplicated by the interleaving.
	if events := readRestoredEventsByCorrelation(t, d, first.ID); len(events) != 2 {
		t.Fatalf("order %s: expected 2 restored events, got %d", first.ID, len(events))
	}
	if events := readRestoredEventsByCorrelation(t, d, second.ID); len(events) != 2 {
		t.Fatalf("order %s: expected 2 restored events, got %d", second.ID, len(events))
	}
}

// A reservation cancel must not be able to collide with an order cancel on one key: both
// would be replaying the same (operation, request_key) pair.
func TestEveryCancellationLeavesItsOwnCommandRow(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "audit-src", cart("ORD-AUDIT", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(context.Background(), order.ID, "audit",
		TransitionRequest{Status: "cancelled", Reason: "charged the wrong card"}); err != nil {
		t.Fatal(err)
	}
	var fingerprint string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT fingerprint FROM inventory_commands WHERE operation='order_cancel' AND request_key='audit'`).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	if len(fingerprint) != 64 {
		t.Fatalf("the cancellation left no replay row: %q", fingerprint)
	}
	if got := countCommands(t, d, "cancel"); got != 0 {
		t.Fatalf("an order cancel wrote %d rows under the reservation cancel operation", got)
	}
	if got := countCommands(t, d, "order_cancel"); got != 1 {
		t.Fatalf("expected 1 order_cancel row, got %d", got)
	}
}

// The transition endpoint must refuse work when storage is gone, not panic on a nil pool.
func TestTransitionRefusesWorkWhenStorageIsUnavailable(t *testing.T) {
	s := NewService(nil)
	_, err := s.Transition(context.Background(),
		"20000000-0000-4000-8000-000000000002", "k",
		TransitionRequest{Status: "cancelled", Reason: "x"})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}

// An order that exists but has no items at all is not something Create can produce. It can
// be planted directly, and cancelling it must not be allowed to silently succeed while
// moving no stock — the caller is told the order state is wrong instead.
func TestCancellingAnOrderWithNoItemsReportsInconsistency(t *testing.T) {
	d, s := fixture(t)
	var orderID string
	if err := d.Pool.QueryRow(context.Background(),
		`INSERT INTO orders (reference,channel_code,currency) VALUES ('ORD-EMPTY','pos','VND') RETURNING id::text`).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	_, err := s.Transition(context.Background(), orderID, "empty-cancel",
		TransitionRequest{Status: "cancelled", Reason: "not a real sale"})
	if !errors.Is(err, inventory.ErrInconsistent) {
		t.Fatalf("cancelling an order with no items reported %v, want ErrInconsistent", err)
	}
	// The refusal must be total: the status was not moved either, because the transition
	// and the stock movement share one transaction.
	var status string
	if err := d.Pool.QueryRow(context.Background(), `SELECT status FROM orders WHERE id=$1::uuid`, orderID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "placed" {
		t.Fatalf("the failed cancel still moved the order to %q", status)
	}
}
