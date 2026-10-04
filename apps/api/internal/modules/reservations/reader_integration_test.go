//go:build integration

package reservations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// Variant ids chosen from the seeded catalogue. Four of them, because a ledger page of holds
// on a single SKU would make every keyset boundary trivial: a walk that sorted by id alone
// would pass on one variant and skip on four.
//
// These four variants carry the ONLY stock in the demo seed (5, 10, 7 and 3); the other thirty
// are seeded at zero. That is why the helpers below keep the fixtures on this set rather than
// spreading holds across the catalogue: there is no other stock to hold, and a hold against an
// empty balance is not a thing this API can express.
var ledgerVariants = []struct {
	id  string
	sku string
	// Stock in the seed. A hold of `onHand` or fewer is what these rows can actually back.
	onHand int64
}{
	{"20000000-0000-4000-8000-000000000002", "SHOE-001-BLK-42", 10},
	{"20000000-0000-4000-8000-000000000003", "SHOE-001-WHT-41", 7},
	{"20000000-0000-4000-8000-000000000004", "SHOE-001-WHT-42", 3},
	{"20000000-0000-4000-8000-000000000001", "SHOE-001-BLK-41", 5},
}

// topUp gives the stock-holding variants enough on_hand that the tests below can place as many
// fixture rows as they need on any of them, rather than being at the mercy of whatever quantity
// the seed happened to choose.
//
// It goes through the balance column directly rather than POST /api/v1/inventory/adjust on
// purpose: this is fixture setup for a schema the migrations created moments earlier, not a
// stock movement in a shop, and an adjust command would leave claim rows behind that the ledger
// assertions would then have to account for.
func topUp(t *testing.T, d *testdb.Database) {
	t.Helper()
	ids := make([]string, 0, len(ledgerVariants))
	for _, v := range ledgerVariants {
		ids = append(ids, v.id)
	}
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=500 WHERE variant_id = ANY($1::uuid[])`, ids)
}

// settleHold makes an ACTIVE fixture row add up.
//
// The write path moves `reserved` in the same transaction that inserts the reservation, and
// lockBalance re-derives it from the reservations table on every lock — if the column and the
// sum disagree, the NEXT write against that variant fails with ErrInconsistent rather than
// touching the row. That check is the API's central anti-oversell invariant, so these fixtures
// obey it instead of routing around it: a ledger fixture that left reserved=0 behind an ACTIVE
// row would be a database state this API could never reach, and a test that reads it proves
// nothing about behaviour the shop will ever see.
//
// It also bumps version. A balance row that is wrong in more ways than one number is exactly
// what the version counter exists to make detectable.
func settleHold(t *testing.T, d *testdb.Database, variantID string, quantity int64, active bool) {
	t.Helper()
	if active {
		mustExec(t, d, `UPDATE inventory_balances SET reserved=reserved+$2::integer, version=version+1
			WHERE variant_id=$1::uuid`, variantID, quantity)
		return
	}
	mustExec(t, d, `UPDATE inventory_balances SET reserved=reserved-$2::integer, version=version+1
		WHERE variant_id=$1::uuid AND reserved>=$2::integer`, variantID, quantity)
}

// orderIDFor builds a distinct correlation UUID per hold. The seed contains no orders, so
// every hold in this file has has_order = false — which is the normal case for a standalone
// reserve and exactly the thing a reader must be able to tell apart from a broken join.
func orderIDFor(i int) string {
	return fmt.Sprintf("30000000-0000-4000-8000-%012d", i+1)
}

// hold writes a reservation row straight into the ledger.
//
// It bypasses Service.Reserve on purpose: these tests need dozens of rows with specific
// created_at values, and holds taken through the write path would all land within a few
// hundred microseconds of each other — exactly the shared-timestamp case that makes the id
// tiebreaker load-bearing, and therefore exactly the case a walk that ignored id would pass.
//
// createdAt is applied explicitly for the same reason, and `ledger` deliberately hands it a
// SHARED timestamp rather than a distinct one. That is the whole point: a keyset that pages on
// created_at ALONE skips every row sharing the timestamp it resumes from, and rows sharing a
// timestamp is the normal case, not an exotic one — one order's lines are all held in a single
// transaction, so they all carry the same created_at. Verified rather than assumed: mutating
// the query to drop the id tiebreaker leaves this fixture's walk tests green, which is why they
// now build the shared-timestamp case on purpose.
func hold(t *testing.T, d *testdb.Database, index int, status string, createdAt time.Time, quantity int64) string {
	t.Helper()
	id := fmt.Sprintf("40000000-0000-4000-8000-%012d", index+1)
	variantID := ledgerVariants[index%len(ledgerVariants)].id
	expiresAt := createdAt.UTC().Add(15 * time.Minute)
	mustExec(t, d, `INSERT INTO reservations (id,variant_id,order_id,quantity,status,created_at,expires_at,updated_at,confirmed_at)
		VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$6,$8)`,
		id, variantID, orderIDFor(index), quantity, status,
		createdAt.UTC(), expiresAt,
		// reservation_confirmation requires confirmed_at to be NULL for anything that is not
		// CONFIRMED, and to sit before expires_at when it is. An empty string here would fail
		// the constraint; the nullableText rule the cancellation reason obeys is the same one.
		nullableConfirmedAt(status, createdAt.UTC()))
	// Only ACTIVE holds count against `reserved`. A CONFIRMED one has already been sold: the
	// write path decremented reserved and on_hand together, so adding it back would double-count.
	settleHold(t, d, variantID, quantity, status == "ACTIVE")
	return id
}

func nullableConfirmedAt(status string, createdAt time.Time) any {
	if status != "CONFIRMED" {
		return nil
	}
	return createdAt.Add(time.Minute)
}

// ledger bulk-fills the hold table with `count` rows so a walk at a small page size crosses
// many page boundaries.
//
// Four timestamps for `count` rows, one per variant. That is deliberately awkward: it means
// every timestamp carries several rows that differ ONLY by id, which is the one input a keyset
// on created_at alone gets wrong. It also models what the write path actually produces — an
// order's lines are held in one transaction and share a created_at.
//
// The stock is topped up first because `count` holds spread over four variants can exceed what
// the seed's 5/10/7/3 have to give, and a fixture that only fits at the current seed quantities
// breaks the moment somebody changes them.
func ledger(t *testing.T, d *testdb.Database, count int, status string) []string {
	t.Helper()
	topUp(t, d)
	ids := make([]string, 0, count)
	// Backdated so a CONFIRMED fixture's confirmed_at stays ahead of nothing in particular,
	// and so every hold is comfortably inside its own 15-minute deadline.
	base := time.Now().UTC().Add(-time.Duration(count) * time.Minute)
	for i := range count {
		ids = append(ids, hold(t, d, i, status, base.Add(time.Duration(i%4)*time.Second), 1))
	}
	return ids
}

func countHolds(t *testing.T, d *testdb.Database) int {
	t.Helper()
	return countRows(t, d, `SELECT count(*) FROM reservations`)
}

// countClaims counts the idempotency ledger. A write leaves one row per command; a read must
// leave none.
func countClaims(t *testing.T, d *testdb.Database) int {
	t.Helper()
	return countRows(t, d, `SELECT count(*) FROM inventory_commands`)
}

func countRows(t *testing.T, d *testdb.Database, sql string) int {
	t.Helper()
	var n int
	if err := d.Pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// extremeIDs returns the id at one end of the (created_at DESC, id DESC) ordering, using the
// same two columns the query and the cursor both key on. "ASC" gives the oldest.
func extremeIDs(t *testing.T, d *testdb.Database, direction string) string {
	t.Helper()
	var id string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT id::text FROM reservations ORDER BY created_at `+direction+`, id `+direction+` LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAHoldIsReadableAfterTheFact is the reason the audit surface exists at all.
//
// Before it, a hold's existence could only be inferred from the aggregate `reserved` column on
// GET /api/v1/inventory. That number cannot distinguish a customer checking out from a
// sweeper that stopped working: both leave stock held and both keep the self-consistency
// check green, because the check counts the same rows the aggregate sums.
func TestAHoldIsReadableAfterTheFact(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "audit-hold", 2)

	view, err := s.Get(context.Background(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.ID != r.ID || view.VariantID != r.VariantID || view.OrderID != r.OrderID {
		t.Fatalf("read a different hold than was written: %+v", view)
	}
	if view.SKU != sku || view.Quantity != 2 || view.Status != "ACTIVE" {
		t.Fatalf("view lost the row: %+v", view)
	}
	// The reservation the write path returned and the view the audit route returns must be the
	// same facts. A drift here is invisible unless something compares them, and nothing else
	// does.
	if !view.CreatedAt.Equal(r.CreatedAt.UTC()) || !view.ExpiresAt.Equal(r.ExpiresAt.UTC()) {
		t.Fatalf("timestamps disagree with the write response: write=%+v view=%+v", r, view)
	}
	// A fresh hold is neither due nor overdue; the pair has to be exactly one-true while ACTIVE
	// or a client cannot tell "held" from "already gone".
	if view.IsDue || !view.IsHeld {
		t.Fatalf("a live hold reported is_due=%v is_held=%v", view.IsDue, view.IsHeld)
	}
	// testOrder names an order this API never created, and the seed has no orders at all.
	// has_order=false with no reference is the CORRECT answer, not a broken join.
	if view.HasOrder || view.OrderReference != nil {
		t.Fatalf("standalone reserve claimed an order: %+v", view)
	}
	// The read must not touch the ledger's write machinery. The reserve above legitimately
	// left one claim row, so the assertion is on the COUNT MOVING, not on the count being zero:
	// an audit read that inserted an idempotency claim would make inventory_commands grow on
	// every page of every ledger view, which is the unbounded-growth risk R6 describes.
	before, commands := countHolds(t, d), countClaims(t, d)
	if _, err := s.Get(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(context.Background(), ListParams{Limit: 100}); err != nil {
		t.Fatal(err)
	} else if len(list.Reservations) != 1 {
		t.Fatalf("ledger listed %d holds, want the 1 that was written", len(list.Reservations))
	}
	if after := countHolds(t, d); after != before {
		t.Fatalf("reading the ledger wrote to it: %d holds became %d", before, after)
	}
	if after := countClaims(t, d); after != commands {
		t.Fatalf("reading the ledger wrote %d idempotency claims", after-commands)
	}
}

// TestAHoldPastItsDeadlineReadsAsDueWithoutPretendingTheSweeperRan is the distinction the
// is_due field exists to draw, and it is a real one: is_due is computed from the clock, while
// the status column is only changed by the sweeper or a lazy expiry.
//
// Collapsing the two would make the ledger lie in the direction that loses stock. A client
// that reads is_due as "already released" stops counting the hold while the row still counts
// it, and the units it believed were free are the units still blocked.
func TestAHoldPastItsDeadlineReadsAsDueWithoutPretendingTheSweeperRan(t *testing.T) {
	d, s := fixture(t)
	topUp(t, d)
	// Older than the row's 15-minute deadline and its own +1s fallback, so both the is_due
	// read and any lazy expiry agree that it is overdue. A hold backdated to less than that
	// would read as due while still being inside its deadline, and the test would be judging a
	// clock rather than the mapping.
	past := time.Now().UTC().Add(-30 * time.Minute)
	id := hold(t, d, 0, "ACTIVE", past, 1)

	view, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !view.IsDue {
		t.Fatal("an ACTIVE hold past its deadline did not read as due")
	}
	if view.IsHeld {
		t.Fatal("an overdue hold reported itself as still held; exactly one of the two must be true")
	}
	// The row is untouched. A read that expired it would be a write, and it would make the
	// audit page the thing that mutates the ledger it exists to observe.
	if view.Status != "ACTIVE" {
		t.Fatalf("reading a due hold changed its status to %s", view.Status)
	}
	if view.ExpiresAt.After(time.Now().UTC()) {
		t.Fatalf("fixture is not actually overdue: expires_at=%s", view.ExpiresAt)
	}

	// The same hold after a lazy expiry, for contrast. Both flags go false and the status is
	// the only thing that records what happened — which is why is_due must not be read as it.
	if _, err := s.Expire(context.Background(), "expire-due", LifecycleRequest{ReservationID: id}); err != nil {
		t.Fatal(err)
	}
	after, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "EXPIRED" || after.IsDue || after.IsHeld {
		t.Fatalf("expired hold reads as %+v", after)
	}
}

// TestBothFlagsAreFalseOnceAHoldIsNoLongerActive closes the complement half of the is_due /
// is_held contract. Only the ACTIVE status has a deadline to be past or inside of.
func TestBothFlagsAreFalseOnceAHoldIsNoLongerActive(t *testing.T) {
	d, s := fixture(t)
	ids := ledger(t, d, len(ledgerVariants), "ACTIVE")
	for _, id := range ids {
		if _, err := s.Confirm(context.Background(), "confirm-"+id, ConfirmRequest{ReservationID: id}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List(context.Background(), ListParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Reservations) != len(ids) {
		t.Fatalf("listed %d holds, want %d", len(list.Reservations), len(ids))
	}
	for _, row := range list.Reservations {
		if row.Status != "CONFIRMED" {
			continue
		}
		if row.IsDue || row.IsHeld {
			t.Fatalf("CONFIRMED hold %s reported is_due=%v is_held=%v", row.ID, row.IsDue, row.IsHeld)
		}
		if row.ConfirmedAt == nil {
			t.Fatalf("CONFIRMED hold %s has no confirmed_at", row.ID)
		}
	}
}

// TestTheLedgerWalkCrossesEveryPageWithoutSkippingOrRepeating is the pagination bug class that
// only shows up in production, because it needs more rows than one page and a table that
// moves underneath the walk.
func TestTheLedgerWalkCrossesEveryPageWithoutSkippingOrRepeating(t *testing.T) {
	d, s := fixture(t)
	const count = 47
	want := ledger(t, d, count, "ACTIVE")
	if got := countHolds(t, d); got != count {
		t.Fatalf("fixture wrote %d holds, want %d", got, count)
	}

	// limit 7 over 47 rows is seven full pages, and the seventh is full too — so the last
	// response hands back a cursor whose target page is empty. That trailing empty page is the
	// case most hand-rolled keyset walkers get wrong by treating a full page as "there is more"
	// forever, or by looping on a cursor that never advances.
	const limit = 7
	seen := map[string]int{}
	var order []ReservationView
	cursorValue := ""
	pages := 0
	for {
		list, err := s.List(context.Background(), ListParams{Limit: limit, Cursor: cursorValue})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if pages > count/limit+10 {
			t.Fatalf("walk did not terminate after %d pages", pages)
		}
		if len(list.Reservations) > limit {
			t.Fatalf("page %d returned %d rows for limit %d", pages, len(list.Reservations), limit)
		}
		for _, row := range list.Reservations {
			if _, repeated := seen[row.ID]; repeated {
				t.Fatalf("hold %s came back on page %d after being seen already", row.ID, pages)
			}
			seen[row.ID] = pages
			order = append(order, row)
		}
		if list.NextCursor == "" {
			break
		}
		// A cursor that does not advance would spin forever while pages stays under the bound
		// above; rejecting it here names the actual fault instead of timing out.
		if list.NextCursor == cursorValue {
			t.Fatalf("page %d returned the same cursor it was given", pages)
		}
		cursorValue = list.NextCursor
	}
	if len(seen) != count {
		t.Fatalf("walk saw %d of %d holds", len(seen), count)
	}
	// Strictly newest-first on the WHOLE key, not just the timestamp. Comparing timestamps
	// alone would be satisfied by any tiebreak at all, including no tiebreak — which is why the
	// ordering is checked against (created_at, id) together, the same pair the cursor encodes.
	// The fixture gives several rows the same created_at, so this is the assertion that has
	// teeth: with the id half removed from the predicate, rows 3 and 4 of every group go missing.
	for i := 1; i < len(order); i++ {
		previous, current := order[i-1], order[i]
		if previous.CreatedAt.After(current.CreatedAt) {
			continue // strictly newer timestamp: unambiguously earlier in a DESC walk
		}
		if previous.CreatedAt.Equal(current.CreatedAt) && previous.ID > current.ID {
			continue // same instant, so the id must be descending to match
		}
		t.Fatalf("rows %d and %d are out of (created_at DESC, id DESC) order: (%s,%s) then (%s,%s)",
			i-1, i,
			previous.CreatedAt.Format(time.RFC3339Nano), previous.ID,
			current.CreatedAt.Format(time.RFC3339Nano), current.ID)
	}
	// The fixture must actually contain the case the previous loop just judged. If every row
	// had a distinct timestamp the tiebreak would be untested and the test would be quietly
	// weaker than it reads.
	shared := map[int64]int{}
	for _, row := range order {
		shared[row.CreatedAt.UnixNano()]++
	}
	for stamp, n := range shared {
		if n < 2 {
			t.Fatalf("no two holds share a created_at; the id tiebreak is untested (stamp %d appears once)", stamp)
		}
	}
	// The walk starts at the newest and ends at the oldest. Both endpoints are read from the
	// database rather than assumed from the order the fixture wrote them, because the fixture's
	// timestamps cycle and "the last row written" is not the newest row — an assumption that
	// would be wrong here and silently so.
	oldest, newest := extremeIDs(t, d, "ASC"), extremeIDs(t, d, "DESC")
	if order[0].ID != newest {
		t.Fatalf("walk opened on %s, want the newest hold %s", order[0].ID, newest)
	}
	if order[len(order)-1].ID != oldest {
		t.Fatalf("walk ended on %s, want the oldest hold %s", order[len(order)-1].ID, oldest)
	}
	// And every id the fixture wrote must be the set the walk returned — not just the right
	// count. A walk that repeated one row and dropped another still has the right total.
	for _, id := range want {
		if _, ok := seen[id]; !ok {
			t.Fatalf("hold %s never appeared in the walk", id)
		}
	}
	// The walk must actually page. A reader that returned every row on the first call would
	// satisfy the set check above while quietly ignoring limit.
	if pages < count/limit {
		t.Fatalf("%d rows at limit %d came back in %d pages; the walk is not paging", count, limit, pages)
	}
}

// TestTheLedgerWalkSurvivesTheSweeperRewritingRowsUnderneathIt is the reason this list is
// keyset and not OFFSET.
//
// The sweeper changes status and updated_at while a walk is in progress. Neither column is in
// this ordering, so a keyset walk is unaffected — but an OFFSET walk counts rows it skips
// past, and a row that changes under it does not move its position in an offset sense; it
// simply becomes a different row than the one the next page was going to start at. The
// failure is silent in both directions: a hold appears twice, or it never appears at all.
func TestTheLedgerWalkSurvivesTheSweeperRewritingRowsUnderneathIt(t *testing.T) {
	d, s := fixture(t)
	const count = 31
	ids := ledger(t, d, count, "ACTIVE")

	// Read the first page, then rewrite rows across the whole table — including rows already
	// returned and rows not yet reached — exactly as an expiry pass does.
	first, err := s.List(context.Background(), ListParams{Limit: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Reservations) != 4 {
		t.Fatalf("first page returned %d rows", len(first.Reservations))
	}
	mustExec(t, d, `UPDATE reservations
		SET status='EXPIRED', updated_at=clock_timestamp() WHERE status='ACTIVE' AND quantity=1`)

	seen := map[string]bool{}
	for _, row := range first.Reservations {
		seen[row.ID] = true
	}
	cursorValue := first.NextCursor
	if cursorValue == "" {
		t.Fatal("a full first page offered no cursor")
	}
	pages := 1
	for cursorValue != "" {
		list, err := s.List(context.Background(), ListParams{Limit: 4, Cursor: cursorValue})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if pages > count {
			t.Fatal("walk did not terminate after the table was rewritten")
		}
		for _, row := range list.Reservations {
			if seen[row.ID] {
				t.Fatalf("hold %s repeated on page %d after the table was rewritten", row.ID, pages)
			}
			seen[row.ID] = true
		}
		cursorValue = list.NextCursor
	}
	// The rewrite touched every row, so nothing was skipped — and nothing repeated, which is
	// the half an OFFSET walk would get wrong.
	if len(seen) != count {
		t.Fatalf("walk saw %d of %d holds after a rewrite under it", len(seen), count)
	}
	for _, id := range ids {
		if !seen[id] {
			t.Fatalf("hold %s vanished from the walk when the sweeper rewrote the table", id)
		}
	}
}

// TestATamperedCursorIsRefusedRatherThanRestartingTheWalk guards the quietest failure a
// keyset walk has: a cursor that does not decode being treated as "no cursor", which makes
// page 2 serve page 1 forever and hides every hold after the first page.
func TestATamperedCursorIsRefusedRatherThanRestartingTheWalk(t *testing.T) {
	d, s := fixture(t)
	ledger(t, d, 12, "ACTIVE")
	for _, bad := range []string{
		"not-base64!!",
		"bm8tc2VwYXJhdG9y", // decodes, but there is no "|" in it
		"MjAyNC0xfDI=",     // decodes to a non-UUID id
		cursor.Encode("not-a-timestamp", "20000000-0000-4000-8000-000000000002"),
	} {
		if _, err := s.List(context.Background(), ListParams{Cursor: bad}); !errors.Is(err, cursor.ErrInvalid) {
			t.Fatalf("cursor %q: got %v, want a refusal rather than a reset", bad, err)
		}
	}
}

// TestTheLedgerFiltersAreExactRatherThanFuzzy covers the filters an operator actually uses
// when asking "what is stuck". Every one of them is a filter that must return nothing rather
// than everything when the value is wrong.
func TestTheLedgerFiltersAreExactRatherThanFuzzy(t *testing.T) {
	d, s := fixture(t)
	ids := ledger(t, d, 8, "ACTIVE")
	// One hold on a different variant, so a variant filter has something to exclude and a
	// filter that ignored the column entirely would show it.
	other := hold(t, d, 8, "ACTIVE", time.Now().UTC().Add(-9*time.Hour), 1)

	byStatus, err := s.List(context.Background(), ListParams{Status: []string{"ACTIVE"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(byStatus.Reservations) != 9 {
		t.Fatalf("status=ACTIVE returned %d holds, want 9", len(byStatus.Reservations))
	}
	// A status nothing has is an empty page, not an unfiltered one.
	none, err := s.List(context.Background(), ListParams{Status: []string{"RELEASED"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(none.Reservations) != 0 {
		t.Fatalf("status=RELEASED returned %d holds, want none", len(none.Reservations))
	}
	byVariant, err := s.List(context.Background(), ListParams{VariantID: ledgerVariants[0].id})
	if err != nil {
		t.Fatal(err)
	}
	if len(byVariant.Reservations) == 0 {
		t.Fatal("variant filter matched nothing")
	}
	for _, row := range byVariant.Reservations {
		if row.VariantID != ledgerVariants[0].id {
			t.Fatalf("variant filter leaked hold %s on %s", row.ID, row.VariantID)
		}
	}
	byOrder, err := s.List(context.Background(), ListParams{OrderID: orderIDFor(0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(byOrder.Reservations) != 1 || byOrder.Reservations[0].ID != ids[0] {
		t.Fatalf("order filter returned %+v, want just %s", byOrder.Reservations, ids[0])
	}
	// The combination is a real filter rather than the last one winning: a hold matching the
	// order but not the variant must not appear.
	both, err := s.List(context.Background(), ListParams{OrderID: orderIDFor(0), VariantID: other})
	if err != nil {
		t.Fatal(err)
	}
	if len(both.Reservations) != 0 {
		t.Fatalf("order+variant filter returned %d holds, want none", len(both.Reservations))
	}
	// An uppercase UUID is the same UUID. A filter that rejected it would push callers to
	// lowercase by hand for no reason, and one that compared case-sensitively in SQL would
	// silently match nothing.
	upper := strings.ToUpper(ledgerVariants[0].id)
	mixed, err := s.List(context.Background(), ListParams{VariantID: upper})
	if err != nil {
		t.Fatal(err)
	}
	if len(mixed.Reservations) != len(byVariant.Reservations) {
		t.Fatalf("uppercase uuid matched %d holds, lowercase matched %d",
			len(mixed.Reservations), len(byVariant.Reservations))
	}
}

// TestTheLedgerRefusesFilterValuesItCannotMean covers the alternative to every filter above:
// accept the nonsense, run the query, and return an empty page. A typo'd status returning an
// empty list reads to an operator as "nothing is stuck", which is the exact inverse of the
// situation they are trying to diagnose.
func TestTheLedgerRefusesFilterValuesItCannotMean(t *testing.T) {
	_, s := fixture(t)
	handler := ReadHandler{Reader: s, Timeout: 2 * time.Second}
	for _, query := range []string{
		"status=active",  // the enum is upper case; lowercase is a typo
		"status=PENDING", // a status this schema does not have
		"status=ACTIVE&status=RELEASED&status=EXPIRED&status=CANCELLED&status=CONFIRMED&status=ACTIVE",
		"variant_id=not-a-uuid",
		"order_id=not-a-uuid",
		"limit=0",
		"limit=101",
		"limit=many",
		"cursor=not-a-cursor",
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reservations?"+query, nil)
		rec := httptest.NewRecorder()
		handler.List(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("?%s: got %d, want 400", query, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "VALIDATION_ERROR") {
			t.Fatalf("?%s: body was %s, want a VALIDATION_ERROR", query, rec.Body.String())
		}
	}
	// A UUID that is well-formed but nil is not a filter any caller can have meant: validUUID
	// rejects it everywhere else in this package, and a filter that let it through would return
	// the same empty page as a typo, which is the outcome this whole test exists to prevent.
	for _, page := range []ListParams{
		{VariantID: "00000000-0000-0000-0000-000000000000"},
		{OrderID: "00000000-0000-0000-0000-000000000000"},
	} {
		if _, err := s.List(context.Background(), page); !errors.Is(err, ErrValidation) {
			t.Fatalf("%+v: got %v, want a validation refusal", page, err)
		}
	}
}

// TestALedgerReadWithoutStorageIsRefusedRatherThanEmpty is the shape every read in this API
// takes: no storage is an error, never an empty result. An empty ledger is indistinguishable
// from "no holds exist", and that is the one answer a shop must never be given about its own
// stock.
func TestALedgerReadWithoutStorageIsRefusedRatherThanEmpty(t *testing.T) {
	var s *Service
	if _, err := s.Get(context.Background(), "40000000-0000-4000-8000-000000000001"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Get without storage: %v", err)
	}
	if _, err := s.List(context.Background(), ListParams{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("List without storage: %v", err)
	}
}

// TestTheSweeperOutcomeIsVisibleInTheLedgerOnceItHasRun is the end-to-end version of the
// audit argument: a hold goes out, comes back due, and only an actual sweep moves it. Reading
// the ledger before and after shows an operator exactly which holds the sweeper has handled.
func TestTheSweeperOutcomeIsVisibleInTheLedgerOnceItHasRun(t *testing.T) {
	d, s := fixture(t)
	sweeper := NewSweeper(d.Pool, 100)
	held := reserve(t, s, "audit-sweep", 2)
	expireHold(t, d, held.ID)

	before, err := s.List(context.Background(), ListParams{Status: []string{"ACTIVE", "EXPIRED"}})
	if err != nil {
		t.Fatal(err)
	}
	due := 0
	for _, row := range before.Reservations {
		if row.ID == held.ID {
			if row.IsDue {
				due++
			}
			continue
		}
		if row.IsDue {
			t.Fatalf("a hold this test never touched reported as due: %s", row.ID)
		}
	}
	if due != 1 {
		t.Fatalf("the one overdue hold reported as due %d times", due)
	}

	if _, err := sweeper.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	after, err := s.Get(context.Background(), held.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "EXPIRED" {
		t.Fatalf("after a sweep the hold reads %s, want EXPIRED", after.Status)
	}
	if after.IsDue || after.IsHeld {
		t.Fatalf("an expired hold still reports a deadline flag: %+v", after)
	}
	// The stock came back, which is the whole point of the sweep and the reason an operator
	// wants to read the ledger rather than trust the flags alone.
	if got := snapshot(t, d); got.Reserved != 0 || got.OnHand != 10 {
		t.Fatalf("sweep did not return the stock: %+v", got)
	}
	// And the same flags are true of a replayed read: nothing about the sweep is inferred.
	again, err := s.Get(context.Background(), held.ID)
	if err != nil || again.Status != "EXPIRED" || again.IsDue {
		t.Fatalf("second read disagreed with the first: %+v err=%v", again, err)
	}
}

// TestAReadOfAnUnknownHoldIsNotFoundRatherThanABlankRow keeps the 404 honest.
func TestAReadOfAnUnknownHoldIsNotFoundRatherThanABlankRow(t *testing.T) {
	_, s := fixture(t)
	if _, err := s.Get(context.Background(), "40000000-0000-4000-8000-0000000000ff"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	for _, bad := range []string{"not-a-uuid", "", "00000000-0000-0000-0000-000000000000"} {
		if _, err := s.Get(context.Background(), bad); !errors.Is(err, ErrValidation) {
			t.Fatalf("id %q: %v", bad, err)
		}
	}
}

// TestTheViewMapsEveryColumnTheRowHas guards the shared toViewOf. Get and List get distinct
// generated row types with identical fields, so one mapper serves both — which is exactly why
// a field added to one query and not the other would otherwise surface as a page that quietly
// omits a column the detail read shows.
func TestTheViewMapsEveryColumnTheRowHas(t *testing.T) {
	d, s := fixture(t)
	ids := ledger(t, d, 3, "ACTIVE")
	one, err := s.Get(context.Background(), ids[1])
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List(context.Background(), ListParams{VariantID: ledgerVariants[1].id})
	if err != nil {
		t.Fatal(err)
	}
	var fromList *ReservationView
	for i := range list.Reservations {
		if list.Reservations[i].ID == ids[1] {
			fromList = &list.Reservations[i]
		}
	}
	if fromList == nil {
		t.Fatalf("hold %s missing from the filtered list", ids[1])
	}
	if one != *fromList {
		t.Fatalf("the same hold reads differently from Get and List:\n get =%+v\nlist =%+v", one, *fromList)
	}
	// Non-zero, in-range values for the columns that carry meaning. A mapper that forgot a
	// field would pass the comparison above only if BOTH mappers forgot it.
	if one.SKU == "" || one.Quantity == 0 || one.Status == "" ||
		one.CreatedAt.IsZero() || one.ExpiresAt.IsZero() || one.UpdatedAt.IsZero() ||
		!one.ExpiresAt.After(one.CreatedAt) {
		t.Fatalf("view is missing values: %+v", one)
	}
}

// TestTheLedgerSpeaksForTheBalanceAggregate pins the ledger and the inventory read to the same
// facts. They are separate routes backed by separate SQL, and this is the check that keeps
// them from disagreeing about how much stock is held.
func TestTheLedgerSpeaksForTheBalanceAggregate(t *testing.T) {
	d, s := fixture(t)
	ledger(t, d, 6, "ACTIVE")

	// Per-variant: everything the ledger says is ACTIVE on a SKU, summed, must equal the
	// `reserved` column on that variant's balance row. The SKU comes from the variant table —
	// reservations store the variant id and nothing else, which is why the audit view has to
	// JOIN for a name an operator can read.
	type held struct {
		variant string
		sku     string
		units   int64
	}
	var byVariant []held
	rows, err := d.Pool.Query(context.Background(),
		`SELECT r.variant_id, v.sku, COALESCE(sum(r.quantity),0)::bigint
		 FROM reservations r JOIN product_variants v ON v.id=r.variant_id
		 WHERE r.status='ACTIVE' GROUP BY r.variant_id, v.sku`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var h held
		if err := rows.Scan(&h.variant, &h.sku, &h.units); err != nil {
			t.Fatal(err)
		}
		byVariant = append(byVariant, h)
	}
	rows.Close()
	if len(byVariant) == 0 {
		t.Fatal("no ACTIVE holds to reconcile")
	}

	ledgerView, err := s.List(context.Background(), ListParams{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	// Walk the WHOLE ledger rather than trusting one page. Per-variant totals built from a
	// partial page would reconcile against the fixtures that happen to be on it and quietly
	// skip the ones that are not — which is the exact failure this comparison exists to catch,
	// reproduced in the test that looks for it.
	for ledgerView.NextCursor != "" {
		page, err := s.List(context.Background(), ListParams{Limit: 100, Cursor: ledgerView.NextCursor})
		if err != nil {
			t.Fatal(err)
		}
		ledgerView.Reservations = append(ledgerView.Reservations, page.Reservations...)
		ledgerView.NextCursor = page.NextCursor
	}
	totals := map[string]int64{}
	skus := map[string]string{}
	for _, row := range ledgerView.Reservations {
		if row.Status == "ACTIVE" {
			totals[row.VariantID] += int64(row.Quantity)
			skus[row.VariantID] = row.SKU
		}
	}
	for _, h := range byVariant {
		if totals[h.variant] != h.units {
			t.Fatalf("ledger reports %d held on %s, database says %d", totals[h.variant], h.sku, h.units)
		}
		// The SKU the ledger reports must be the one the variant actually has. A view that
		// carried a stale or wrong sku would still reconcile on the numbers.
		if skus[h.variant] != h.sku {
			t.Fatalf("ledger names variant %s as %s, it is %s", h.variant, skus[h.variant], h.sku)
		}
		balance, err := inventory.NewRepository(d.Pool).Get(context.Background(), h.sku)
		if err != nil {
			t.Fatal(err)
		}
		if balance.Reserved != h.units {
			t.Fatalf("balance for %s reports reserved=%d, ledger holds %d", h.sku, balance.Reserved, h.units)
		}
		if balance.AvailableToSell != balance.OnHand-balance.Reserved-balance.SafetyBuffer {
			t.Fatalf("available_to_sell is not on_hand-reserved-buffer: %+v", balance)
		}
	}
}
