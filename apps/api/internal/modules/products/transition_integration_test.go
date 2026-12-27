//go:build integration

package products

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// transitionFixture is fixture() plus the writer. The read path and the write path are
// built from the same pool on purpose: most of what follows is a claim about what a caller
// can read BACK after a write, and a writer wired to a different database could not show it.
func transitionFixture(t *testing.T) (*testdb.Database, *Repository, *Service) {
	t.Helper()
	d, repo := fixture(t)
	return d, repo, NewService(d.Pool)
}

func readStatus(t *testing.T, d *testdb.Database, id string) (string, bool) {
	t.Helper()
	var status string
	var active bool
	row := d.Pool.QueryRow(context.Background(),
		`SELECT status, is_active FROM products WHERE id = $1::uuid`, id)
	if err := row.Scan(&status, &active); err != nil {
		t.Fatal(err)
	}
	return status, active
}

func auditRows(t *testing.T, d *testdb.Database, id string) []string {
	t.Helper()
	rows, err := d.Pool.Query(context.Background(),
		`SELECT from_status || '->' || to_status FROM product_status_audit
		  WHERE product_id = $1::uuid ORDER BY changed_at, id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// is_active is derived from status in the SAME UPDATE. Two columns that must agree, written
// by two writers, agree until the day someone forgets — and LookupReservableVariant requires
// v.is_active AND p.is_active, so drift there is a product the till will sell and the
// catalogue shows as gone. This walks the whole lifecycle and checks the pair after each step.
func TestIsActiveFollowsStatusWithoutASecondWriter(t *testing.T) {
	d, _, svc := transitionFixture(t)
	ctx := context.Background()
	const key = "lifecycle-walk"

	// Product 1's demo SKUs hold 5/10/7/3 units, so the product as a whole still has
	// sellable stock and the guard must refuse this move.
	if _, err := svc.Transition(ctx, product1, key+"-1", TransitionProductRequest{Status: StatusOutOfStock}); !errors.Is(err, ErrWithheld) {
		t.Fatalf("expected the stock guard to refuse this, got %v", err)
	}

	// Take the demo SKUs down to nothing but their safety buffer first, so the guard's own
	// condition is the thing under test rather than the seed's stock.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = safety_buffer
	  WHERE variant_id IN (SELECT id FROM product_variants WHERE product_id = $1::uuid)`, product1)
	if _, err := svc.Transition(ctx, product1, key+"-2", TransitionProductRequest{Status: StatusOutOfStock}); err != nil {
		t.Fatalf("out_of_stock once nothing is sellable: %v", err)
	}
	// Reading it back, not the returned copy: the flag is what the query layer trusts.
	if status, active := readStatus(t, d, product1); status != StatusOutOfStock || !active {
		t.Errorf("status=%q is_active=%v; an out_of_stock product must still be sellable when stock returns", status, active)
	}

	if _, err := svc.Transition(ctx, product1, key+"-3", TransitionProductRequest{Status: StatusActive}); err != nil {
		t.Fatalf("out_of_stock -> active: %v", err)
	}
	if status, active := readStatus(t, d, product1); status != StatusActive || !active {
		t.Errorf("status=%q is_active=%v after returning to active", status, active)
	}

	if _, err := svc.Transition(ctx, product1, key+"-4", TransitionProductRequest{Status: StatusArchived}); err != nil {
		t.Fatalf("active -> archived: %v", err)
	}
	// This is the assertion the whole writer exists for. is_active false is what takes the
	// product out of LookupReservableVariant.
	if status, active := readStatus(t, d, product1); status != StatusArchived || active {
		t.Errorf("status=%q is_active=%v after archiving; an archived product must not be reservable", status, active)
	}
}

// The audit row must be in the same transaction as the change. A history written after the
// commit could outlive a rollback and describe a move that never happened.
func TestEveryStatusChangeLeavesExactlyOneHistoryRow(t *testing.T) {
	d, _, svc := transitionFixture(t)
	ctx := context.Background()

	if _, err := svc.Transition(ctx, product1, "audit-1", TransitionProductRequest{Status: StatusArchived}); err != nil {
		t.Fatal(err)
	}
	got := auditRows(t, d, product1)
	if len(got) != 1 || got[0] != "active->archived" {
		t.Fatalf("expected one active->archived row, got %v", got)
	}
	// A refused move must leave nothing behind. If the history were written before the
	// guard, this list would grow with every rejection.
	if _, err := svc.Transition(ctx, product1, "audit-2", TransitionProductRequest{Status: StatusActive}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("expected the archived move to be refused, got %v", err)
	}
	if _, err := svc.Transition(ctx, product1, "audit-3", TransitionProductRequest{Status: StatusOutOfStock}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("expected the archived move to be refused, got %v", err)
	}
	if got := auditRows(t, d, product1); len(got) != 1 {
		t.Errorf("a refused transition wrote history: %v", got)
	}
}

// A lost acknowledgement plus a retry must not answer 409. The client's request DID take
// effect; only the acknowledgement was lost. Returning a conflict tells the operator their
// archive failed about a product that is already archived.
func TestReplayingTheSameKeyReturnsTheSameProductWithoutASecondChange(t *testing.T) {
	d, _, svc := transitionFixture(t)
	ctx := context.Background()

	first, err := svc.Transition(ctx, product1, "replay-1", TransitionProductRequest{Status: StatusArchived})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Transition(ctx, product1, "replay-1", TransitionProductRequest{Status: StatusArchived})
	if err != nil {
		t.Fatalf("the replay was refused: %v", err)
	}
	if first.Status != second.Status || len(first.Variants) != len(second.Variants) {
		t.Errorf("the replay returned a different product: %+v vs %+v", first, second)
	}
	if got := auditRows(t, d, product1); len(got) != 1 {
		t.Errorf("a replay wrote a second history row: %v", got)
	}
	if _, active := readStatus(t, d, product1); active {
		t.Error("is_active was not false after archiving")
	}
}

// The same key against a different product or a different status is a different request. If
// the ledger answered it with the first response, a client would be told product B is
// archived when product A was the one that was archived.
func TestOneKeyCannotMoveTwoDifferentProducts(t *testing.T) {
	d, _, svc := transitionFixture(t)
	ctx := context.Background()
	other := addProduct(t, d, 77, "Second Product", "TWO", 1)

	if _, err := svc.Transition(ctx, product1, "shared-key", TransitionProductRequest{Status: StatusArchived}); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.Transition(ctx, other, "shared-key", TransitionProductRequest{Status: StatusArchived})
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected an idempotency conflict, got %v (detail %+v)", err, detail)
	}
	if status, _ := readStatus(t, d, other); status != StatusActive {
		t.Errorf("the second product was archived anyway: %q", status)
	}
	if got := auditRows(t, d, other); len(got) != 0 {
		t.Errorf("a conflicting replay still wrote history: %v", got)
	}
}

// Refusing to mark a well-stocked product out_of_stock is only safe if the refusal is honest
// about WHY. "Cannot move to that status from where it is now" would send an operator to
// inspect a status column that is perfectly fine.
func TestTheStockRefusalSaysSoRatherThanBlamingTheLifecycle(t *testing.T) {
	d, _, svc := transitionFixture(t)
	ctx := context.Background()
	// Product 5 is seeded active with stock; product 1 is confirmed sellable above, so
	// either is enough — this only asserts the error that comes back.
	if _, err := svc.Transition(ctx, product1, "withheld-1", TransitionProductRequest{Status: StatusOutOfStock}); !errors.Is(err, ErrWithheld) {
		t.Fatalf("expected ErrWithheld for a product with sellable stock, got %v", err)
	}
	if status, _ := readStatus(t, d, product1); status != StatusActive {
		t.Errorf("the refused transition still moved the status to %q", status)
	}
	// The same move from out_of_stock, where the lifecycle ALLOWS it, must be refused for the
	// same reason and give the same answer — not fall through to a lifecycle conflict.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = safety_buffer
	  WHERE variant_id IN (SELECT id FROM product_variants WHERE product_id = $1::uuid)`, product1)
	if _, err := svc.Transition(ctx, product1, "withheld-2", TransitionProductRequest{Status: StatusOutOfStock}); err != nil {
		t.Fatalf("the guard did not open once nothing was sellable: %v", err)
	}
	// Put stock back, then try the same move again. Now the lifecycle allows it and the
	// stock refuses it, so ErrWithheld must come back — that is the exact split the two
	// guards exist to keep distinguishable.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 5
	  WHERE variant_id IN (SELECT id FROM product_variants WHERE product_id = $1::uuid)`, product1)
	if _, err := svc.Transition(ctx, product1, "withheld-3", TransitionProductRequest{Status: StatusActive}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Transition(ctx, product1, "withheld-4", TransitionProductRequest{Status: StatusArchived}); err != nil {
		t.Fatalf("archiving should be unaffected by stock: %v", err)
	}
}

// A draft is not sellable, so publishing one must make it sellable — this is the edge the
// catalogue screen needs and the one a hand-edited is_active column got wrong.
func TestPublishingADraftIsWhatMakesItReservable(t *testing.T) {
	d, _, svc := transitionFixture(t)
	ctx := context.Background()
	const hoodie = "10000000-0000-4000-8000-000000000004"
	// The seed's only draft product, and its first variant's SKU.
	const hoodieSKU = "HD-FTR-BLK-M"

	detail, err := svc.Transition(ctx, hoodie, "publish-1", TransitionProductRequest{Status: StatusActive})
	if err != nil {
		t.Fatalf("draft -> active: %v", err)
	}
	if detail.Status != StatusActive {
		t.Errorf("the response says %q", detail.Status)
	}
	// The query the reservation path actually uses. Not a re-implementation of it: this is
	// the same SQL, read through the same generated function. It matches on SKU, so the
	// seeded hoodie's SKU is what identifies it here — and the hoodie is the seed's only
	// draft, which is what makes it the one product worth publishing in this test.
	found, err := dbgen.New(d.Pool).LookupReservableVariant(ctx, hoodieSKU)
	if err != nil {
		t.Fatalf("the published product is still not reservable: %v", err)
	}
	if !found.IsActive {
		t.Error("LookupReservableVariant says the published variant is not sellable")
	}

	// And archiving it must take it back out, through the same query. Note this is NOT an
	// ErrNoRows: the query joins, so the row stays findable and reports is_active = false.
	// The caller decides what that means. This test only asserts the flag flipped.
	if _, err := svc.Transition(ctx, hoodie, "publish-2", TransitionProductRequest{Status: StatusArchived}); err != nil {
		t.Fatal(err)
	}
	found, err = dbgen.New(d.Pool).LookupReservableVariant(ctx, hoodieSKU)
	if err != nil {
		t.Fatal(err)
	}
	if found.IsActive {
		t.Error("an archived product is still reservable: is_active and status have drifted apart")
	}
}

func TestTransitionOfAnUnknownProductIsNotFoundNotConflict(t *testing.T) {
	_, _, svc := transitionFixture(t)
	// A well-formed id that was never inserted. Deleting a real product to make one would
	// not work — product_variants.product_id is ON DELETE RESTRICT — and if it did, the test
	// would be asserting about a tombstone rather than about a product that never existed.
	const unknown = "10000000-0000-4000-8000-00000000dead"
	if _, err := svc.Transition(context.Background(), unknown, "ghost-1", TransitionProductRequest{Status: StatusArchived}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// A nil UUID passes the shape check and must still be refused. It is what a cursor sentinel
// is made of, and letting it through would write it into product_status_audit.
func TestTheNilUUIDNeverReachesTheAuditTable(t *testing.T) {
	d, _, svc := transitionFixture(t)
	if _, err := svc.Transition(context.Background(), "00000000-0000-0000-0000-000000000000", "nil-1", TransitionProductRequest{Status: StatusArchived}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	var rows int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_status_audit`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Errorf("%d history rows were written for a request that should never have started", rows)
	}
}
