//go:build integration

package orders

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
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
