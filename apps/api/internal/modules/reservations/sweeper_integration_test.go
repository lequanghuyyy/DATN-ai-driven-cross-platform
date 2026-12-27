//go:build integration

package reservations

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func expireHold(t *testing.T, d *testdb.Database, id string) {
	t.Helper()
	mustExec(t, d, `UPDATE reservations SET created_at=clock_timestamp()-INTERVAL '20 minutes', updated_at=clock_timestamp()-INTERVAL '19 minutes', expires_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1::uuid`, id)
}

// reserveOn holds a quantity on a specific SKU. The shared reserve helper only ever
// touches the one fixture SKU, which is fine for single-variant tests and useless the
// moment a test needs two DIFFERENT variants in one transaction.
func reserveOn(t *testing.T, s *Service, key, sku string, qty int64) Reservation {
	t.Helper()
	r, err := s.Reserve(context.Background(), key, ReserveRequest{SKU: sku, OrderID: testOrder, Quantity: qty})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestAbandonedHoldLeaksNothingOnceSwept is the regression this sweeper exists for.
//
// Before it, expiry was only lazy: a customer who abandoned checkout was never called
// back, so their ACTIVE row kept its quantity inside `reserved` forever. available_to_sell
// is computed, never stored, so the cost was not a stale display value — the SKU was
// genuinely unsellable, and the self-consistency check still passed because it counted
// the same expired-but-ACTIVE row. Nothing anywhere reported a problem.
func TestAbandonedHoldLeaksNothingOnceSwept(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	r := reserve(t, s, "abandoned", 6)
	expireHold(t, d, r.ID)

	// The leak, stated plainly: nobody has touched this reservation since it expired.
	got := snapshot(t, d)
	if got.Reserved != 6 || got.AvailableToSell != 4 {
		t.Fatalf("precondition: expected the hold to still be holding 6, got %+v", got)
	}
	// Even the consistency check passes, which is why this bug is silent rather than loud.
	if _, err := inventory.NewRepository(d.Pool).Get(ctx, sku); err != nil {
		t.Fatal(err)
	}

	expired, err := NewSweeper(d.Pool, 100).Sweep(ctx)
	if err != nil || expired != 1 {
		t.Fatalf("sweep released %d holds, err=%v", expired, err)
	}
	after := snapshot(t, d)
	if after.Reserved != 0 || after.AvailableToSell != 10 || after.OnHand != 10 {
		t.Fatalf("sweep did not restore sellable stock: %+v", after)
	}
	var status string
	if err := d.Pool.QueryRow(ctx, `SELECT status FROM reservations WHERE id=$1::uuid`, r.ID).Scan(&status); err != nil || status != "EXPIRED" {
		t.Fatalf("reservation is %s, err=%v", status, err)
	}
	// on_hand must NOT move: an expiry gives stock back, it never sells it.
	if after.OnHand != 10 {
		t.Fatalf("expiry changed physical stock: %+v", after)
	}
}

func TestSweepWithNothingDueIsANoOp(t *testing.T) {
	d, s := fixture(t)
	reserve(t, s, "live", 2)

	expired, err := NewSweeper(d.Pool, 100).Sweep(context.Background())
	if err != nil || expired != 0 {
		t.Fatalf("a live hold must not be swept: %d %v", expired, err)
	}
	assertBalance(t, d, 10, 2, 0, 2)
}

func TestRepeatedSweepDoesNotDoubleRelease(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "once", 5)
	expireHold(t, d, r.ID)

	for attempt := 1; attempt <= 3; attempt++ {
		expired, err := NewSweeper(d.Pool, 100).Sweep(context.Background())
		if attempt > 1 && (err != nil || expired != 0) {
			t.Fatalf("second sweep must be a no-op, got %d %v", expired, err)
		}
		// The critical assertion: reserved never goes NEGATIVE on a repeat pass, which is
		// what a double release would look like.
		got := snapshot(t, d)
		if got.Reserved < 0 {
			t.Fatalf("attempt %d double-released: %+v", attempt, got)
		}
	}
	// Version is the witness. A reserve takes the balance to v2 and the ONE sweep that
	// actually released the hold takes it to v3; the two later no-op sweeps must not touch
	// it again. A version of 4 or more would mean a sweep dirtied a row it had no work for.
	assertBalance(t, d, 10, 0, 0, 3)
}

// TestSweepIgnoresHoldsWonByAnotherWriter is the race that decides whether the sweeper is
// safe to run on more than one instance.
func TestSweepIgnoresHoldsWonByAnotherWriter(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	// A hold that expires, and is sold by Confirm BEFORE the sweeper reaches it.
	r := reserve(t, s, "racing", 3)
	expireHold(t, d, r.ID)
	if _, err := s.Confirm(ctx, "won-the-race", ConfirmRequest{r.ID}); !errors.Is(err, ErrExpired) {
		t.Fatalf("confirm should have expired it, got %v", err)
	}
	assertBalance(t, d, 10, 0, 0, 3)

	expired, err := NewSweeper(d.Pool, 100).Sweep(ctx)
	if err != nil || expired != 0 {
		t.Fatalf("sweeper must not touch an already-decided hold: %d %v", expired, err)
	}
	assertBalance(t, d, 10, 0, 0, 3)
}

func TestSweepRollsBackTheWholeBatchWhenOneBalanceCannotCoverIt(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	// The batch needs two variants, one releasable and one not, or there is nothing to roll
	// back. This hold is sound: due, and its two units are still in `reserved`.
	first := reserveOn(t, s, "batch-a", "SHOE-001-BLK-42", 2)
	expireHold(t, d, first.ID)

	// Split the second variant's brain in half, using only moves a real writer could make.
	// Cancel a live hold first: the row stops counting, which is what frees `reserved` to
	// go down. Then release a second live hold the ordinary way — what any writer does when
	// it gives those three units back. What is left is a hold whose row is ACTIVE but whose
	// quantity no longer sits in `reserved`, which is exactly the state the sweeper must
	// refuse: crediting it would subtract the same three units from `reserved` twice.
	//
	// Both holds are cancelled/released while still LIVE. That is not a convenience: a
	// writer that reaches a hold after its deadline lazily expires it instead, which would
	// hand back the quantity through the very path under test.
	//
	// Neither move can push `reserved` below zero or above `on_hand` — the schema enforces
	// both — so in production this inconsistency can only ever arrive as "a hold was
	// credited twice", never as a negative balance.
	stale := reserveOn(t, s, "batch-b", "SHOE-001-WHT-42", 3)
	if _, err := s.Cancel(ctx, "cancel-stale", LifecycleRequest{ReservationID: stale.ID}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	other := reserveOn(t, s, "batch-c", "SHOE-001-WHT-42", 3)
	if _, err := s.Release(ctx, "release-other", LifecycleRequest{ReservationID: other.ID}); err != nil {
		t.Fatalf("release: %v", err)
	}
	var counted int64
	if err := d.Pool.QueryRow(ctx, `SELECT reserved FROM inventory_balances WHERE variant_id='20000000-0000-4000-8000-000000000004'`).Scan(&counted); err != nil || counted != 0 {
		t.Fatalf("setup: the second variant should hold nothing, reserved=%d err=%v", counted, err)
	}
	// Put the stale hold back to ACTIVE-and-due, without restoring its balance.
	mustExec(t, d, `UPDATE reservations SET status='ACTIVE' WHERE id=$1::uuid`, stale.ID)
	expireHold(t, d, stale.ID)

	if _, err := NewSweeper(d.Pool, 100).Sweep(ctx); !errors.Is(err, inventory.ErrInconsistent) {
		t.Fatalf("expected the unreleasable batch to be rejected, got %v", err)
	}
	// The point of rolling the whole batch back rather than releasing what it can: the FIRST
	// variant is releasable, so a sweeper that credited what it could before failing would
	// leave that variant released and this one still holding — precisely the silent
	// inconsistency this subsystem forbids. Neither may move.
	if got := snapshot(t, d); got.Reserved != 2 || got.AvailableToSell != 8 {
		t.Fatalf("rollback must restore the first variant exactly: %+v", got)
	}
	var active, expiredRows int
	if err := d.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM reservations WHERE status='ACTIVE'),(SELECT count(*) FROM reservations WHERE status='EXPIRED')`).Scan(&active, &expiredRows); err != nil {
		t.Fatal(err)
	}
	if active != 2 || expiredRows != 0 {
		t.Fatalf("partial sweep leaked state: active=%d expired=%d", active, expiredRows)
	}
}

func TestSweepAggregatesRepeatedHoldsOnOneVariant(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		r := reserve(t, s, fmt.Sprintf("multi-%d", i), 1)
		expireHold(t, d, r.ID)
	}
	// reserved holds 3 from three separate holds on ONE variant. If the sweeper released
	// them one at a time with a stale aggregate it would decrement reserved by the wrong
	// total; this asserts the per-variant sum is what lands.
	assertBalance(t, d, 10, 3, 0, 4)

	expired, err := NewSweeper(d.Pool, 100).Sweep(ctx)
	if err != nil || expired != 3 {
		t.Fatalf("expected all three released, got %d %v", expired, err)
	}
	assertBalance(t, d, 10, 0, 0, 5)
}

func TestSweepBatchSizeBoundsOneTransaction(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		r := reserve(t, s, fmt.Sprintf("batched-%d", i), 1)
		expireHold(t, d, r.ID)
	}
	// A batch smaller than the work list must make progress across calls rather than
	// either looping internally or dropping the remainder.
	sweeper := NewSweeper(d.Pool, 2)
	first, err := sweeper.Sweep(ctx)
	if err != nil || first != 2 {
		t.Fatalf("first batch: %d %v", first, err)
	}
	second, err := sweeper.Sweep(ctx)
	if err != nil || second != 2 {
		t.Fatalf("second batch: %d %v", second, err)
	}
	// Four holds were taken (v1 seed + 4 = v5) and each batch moved this one variant once
	// (v6, v7). Version 5 here would mean the second batch released nothing while still
	// reporting 2 — the batch-size path that reports work without doing it.
	assertBalance(t, d, 10, 0, 0, 7)
}

func TestSweepRunStopsOnContextCancel(t *testing.T) {
	d, _ := fixture(t)
	sweeper := NewSweeper(d.Pool, 10)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	started := time.Now()
	go func() {
		defer close(done)
		sweeper.Run(ctx, 10*time.Millisecond, func(int, error) {})
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}
	// A cancelled loop must stop promptly rather than finishing its current interval;
	// otherwise shutdown blocks on the sweeper for up to SWEEP_INTERVAL.
	if time.Since(started) > time.Second {
		t.Fatalf("shutdown took too long: %v", time.Since(started))
	}
}
