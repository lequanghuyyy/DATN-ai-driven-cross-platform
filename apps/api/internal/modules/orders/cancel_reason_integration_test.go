//go:build integration

package orders

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// history returns the append-only trail for one order oldest first — the order the moves
// happened in, not the newest-first order the keyset query returns.
func history(t *testing.T, d *testdb.Database, orderID string) []StatusChange {
	t.Helper()
	rows, err := d.Pool.Query(context.Background(),
		`SELECT from_status, to_status, reason, changed_at
		   FROM order_status_history WHERE order_id=$1::uuid ORDER BY id`, orderID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	changes := make([]StatusChange, 0, 4)
	for rows.Next() {
		var change StatusChange
		var reason *string
		if err := rows.Scan(&change.FromStatus, &change.ToStatus, &reason, &change.ChangedAt); err != nil {
			t.Fatal(err)
		}
		change.Reason = reason
		changes = append(changes, change)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return changes
}

// TestTheReasonACancellationGaveIsStillReadableAfterwards is the whole point of gap 4.
//
// Before this, "why was this order cancelled?" had no answer anywhere: the reason rode into
// the idempotency fingerprint as a SHA-256 digest and then nowhere else. Validation demanded
// an explanation, the fingerprint proved a replay carried the same one, and then the text was
// discarded — so the API asked a person to type a reason and threw it away.
func TestTheReasonACancellationGaveIsStillReadableAfterwards(t *testing.T) {
	d, s := fixture(t)
	const why = "customer changed their mind, refund agreed by phone"
	order, err := s.Create(context.Background(), "reason-src",
		cart("ORD-REASON", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	// Before the cancellation there is no reason to show. The column must be absent rather
	// than empty, because an empty string reads back as an explanation nobody gave.
	fresh, err := s.Get(context.Background(), order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.CancelledReason != nil {
		t.Fatalf("a live order carries a cancellation reason: %q", *fresh.CancelledReason)
	}

	cancelled, err := s.Transition(context.Background(), order.ID, "reason-cancel",
		TransitionRequest{Status: "cancelled", Reason: why})
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.CancelledReason == nil {
		t.Fatal("the cancel response omits the reason the caller just sent")
	}
	if *cancelled.CancelledReason != why {
		t.Fatalf("response reason is %q, want %q", *cancelled.CancelledReason, why)
	}
	// ...and it survives a later read from a fresh query, rather than only being echoed from
	// the row the UPDATE happened to return.
	fetched, err := s.Get(context.Background(), order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fetched.CancelledReason == nil || *fetched.CancelledReason != why {
		t.Fatalf("a later read lost the reason: %+v", fetched.CancelledReason)
	}
	// The list is a summary view, but for a cancelled order the reason is the summary's
	// whole point, so it has to be there too.
	list, err := s.List(context.Background(), ListParams{Limit: 10, Status: "cancelled"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Orders) != 1 {
		t.Fatalf("want one cancelled order in the list, got %d", len(list.Orders))
	}
	if list.Orders[0].CancelledReason == nil || *list.Orders[0].CancelledReason != why {
		t.Fatalf("the order list hides the reason: %+v", list.Orders[0].CancelledReason)
	}

	changes := history(t, d, order.ID)
	if len(changes) != 1 {
		t.Fatalf("want exactly one recorded move, got %d: %+v", len(changes), changes)
	}
	got := changes[0]
	if got.FromStatus != "placed" || got.ToStatus != "cancelled" {
		t.Fatalf("history describes %+v, want placed->cancelled", got)
	}
	if got.Reason == nil || *got.Reason != why {
		t.Fatalf("history reason is %+v, want %q", got.Reason, why)
	}
	if got.ChangedAt.IsZero() {
		t.Fatal("history has no timestamp")
	}
	apiHistory, err := s.History(context.Background(), order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(apiHistory.History) != 1 || apiHistory.History[0].ToStatus != "cancelled" || apiHistory.History[0].Reason == nil || *apiHistory.History[0].Reason != why {
		t.Fatalf("history API did not return the persisted cancellation: %+v", apiHistory)
	}
}

// The history must be written by the transaction that moved the status. Written after it, a
// rollback leaves a trail describing a move that never happened — an audit record that lies
// about the one thing it exists to record. Here the cancellation fails partway through, and
// nothing may survive it.
func TestARefusedCancellationLeavesNoHistory(t *testing.T) {
	d, s := fixture(t)
	// An order with no items is the inconsistency the cancel path guards against: the stock
	// return cannot credit what the order never took out. It fails inside the transaction
	// that has already written the status, which is exactly when a history row written
	// outside that transaction would become an orphan.
	var orderID string
	if err := d.Pool.QueryRow(context.Background(),
		`INSERT INTO orders (reference,channel_code,currency)
		 VALUES ('ORD-NOHIST','pos','VND') RETURNING id::text`).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(context.Background(), orderID, "nohistory-cancel",
		TransitionRequest{Status: "cancelled", Reason: "should not be recorded"}); !errors.Is(err, inventory.ErrInconsistent) {
		t.Fatalf("cancelling an order with no items returned %v, want inconsistent", err)
	}
	if changes := history(t, d, orderID); len(changes) != 0 {
		t.Fatalf("a rolled-back cancellation left history behind: %+v", changes)
	}
	var status string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT status FROM orders WHERE id=$1::uuid`, orderID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "placed" {
		t.Fatalf("the status rolled back to %q, want placed", status)
	}
}

// A fulfilment step carries no reason and must leave none behind. The reverse implication —
// a reason on an order that is not cancelled — is what orders_cancelled_reason_matches_status
// rejects, so this is the case where getting it wrong fails the whole transition.
func TestAFulfilmentStepLeavesNoReasonOnAShippedOrder(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "fulfil-src",
		cart("ORD-FULFIL", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"confirmed", "packed"} {
		// A reason on a fulfilment step is dropped by normalization, but send one anyway:
		// what is under test is the database state, not that the caller behaved.
		if _, err := s.Transition(context.Background(), order.ID, "fulfil-"+step,
			TransitionRequest{Status: step, Reason: "irrelevant text"}); err != nil {
			t.Fatal(err)
		}
	}
	shipped, err := s.Transition(context.Background(), order.ID, "fulfil-shipped",
		TransitionRequest{Status: "shipped"})
	if err != nil {
		t.Fatal(err)
	}
	if shipped.CancelledReason != nil {
		t.Fatalf("a shipped order carries a cancellation reason: %q", *shipped.CancelledReason)
	}
	changes := history(t, d, order.ID)
	if len(changes) != 3 {
		t.Fatalf("want three recorded moves, got %d: %+v", len(changes), changes)
	}
	for _, change := range changes {
		if change.Reason != nil {
			t.Fatalf("a fulfilment move recorded a reason: %+v", change)
		}
	}
}
