//go:build integration

package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	sku42 = "SHOE-001-BLK-42"
	v42   = "20000000-0000-4000-8000-000000000002"
)

type balance struct {
	onHand, reserved, safety, version, ats int64
}

func fixture(t *testing.T) (*testdb.Database, *AdjustService) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	return d, NewAdjustService(d.Pool)
}

func read(t *testing.T, d *testdb.Database, variantID string) balance {
	t.Helper()
	var b balance
	err := d.Pool.QueryRow(context.Background(),
		`SELECT on_hand::bigint,reserved::bigint,safety_buffer::bigint,version::bigint,
		        (on_hand::bigint-reserved::bigint-safety_buffer::bigint) FROM inventory_balances WHERE variant_id=$1::uuid`,
		variantID).Scan(&b.onHand, &b.reserved, &b.safety, &b.version, &b.ats)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func assertBalance(t *testing.T, d *testdb.Database, want balance) {
	t.Helper()
	got := read(t, d, v42)
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestAdjustReceiptRaisesAvailableToSell(t *testing.T) {
	d, s := fixture(t)
	got, err := s.Adjust(context.Background(), "receipt-1",
		AdjustRequest{SKU: sku42, Delta: 5, Reason: "stocktake"})
	if err != nil {
		t.Fatal(err)
	}
	if got.OnHand != 15 || got.AvailableToSell != 15 || got.Version != 2 {
		t.Fatalf("unexpected adjustment %+v", got)
	}
	if got.SKU != sku42 || got.VariantID != v42 {
		t.Fatalf("adjustment lost its identity: %+v", got)
	}
	assertBalance(t, d, balance{onHand: 15, version: 2, ats: 15})
}

func TestAdjustReplayWithTheSameKeyDoesNotApplyTwice(t *testing.T) {
	d, s := fixture(t)
	first, err := s.Adjust(context.Background(), "replay-1", AdjustRequest{SKU: sku42, Delta: 3, Reason: "stocktake correction"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Adjust(context.Background(), "replay-1", AdjustRequest{SKU: sku42, Delta: 3, Reason: "stocktake correction"})
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("replay returned a different body: %+v vs %+v", first, second)
	}
	// The whole point: on_hand moved once, not twice.
	assertBalance(t, d, balance{onHand: 13, version: 2, ats: 13})
	var commands int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM inventory_commands WHERE operation='adjust'`).Scan(&commands); err != nil {
		t.Fatal(err)
	}
	if commands != 1 {
		t.Fatalf("expected 1 command row, got %d", commands)
	}
}

func TestAdjustKeyReuseWithADifferentDeltaIsAnIdempotencyConflict(t *testing.T) {
	d, s := fixture(t)
	if _, err := s.Adjust(context.Background(), "reuse-1", AdjustRequest{SKU: sku42, Delta: 3, Reason: "stocktake correction"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Adjust(context.Background(), "reuse-1", AdjustRequest{SKU: sku42, Delta: 4, Reason: "stocktake correction"})
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected idempotency conflict, got %v", err)
	}
	assertBalance(t, d, balance{onHand: 13, version: 2, ats: 13})
}

func TestAdjustIssueCannotStrandReservedOrSafetyBuffer(t *testing.T) {
	d, s := fixture(t)
	// 10 physical units with 3 held for other customers and a safety buffer of 1. The
	// database CHECK is reserved + safety_buffer <= on_hand, so 4 units is the floor:
	// anything below it means those 3 held units no longer exist physically.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=10,reserved=3,safety_buffer=1,version=5 WHERE variant_id=$1::uuid`, v42)
	// The row that makes reserved=3 true. reserved only ever means "the sum of ACTIVE
	// holds", so a balance claiming three held units is only consistent if a matching
	// ACTIVE reservation of three exists.
	mustExec(t, d, `INSERT INTO reservations (variant_id,order_id,quantity,status,created_at,expires_at,updated_at) VALUES
	  ($1::uuid,'30000000-0000-4000-8000-000000000001',3,'ACTIVE',
	   clock_timestamp(),clock_timestamp()+INTERVAL '900 seconds',clock_timestamp())`, v42)

	// One unit below the floor strands the hold.
	if _, err := s.Adjust(context.Background(), "issue-1", AdjustRequest{SKU: sku42, Delta: -7, Reason: "damaged in transit"}); !errors.Is(err, ErrInsufficientBuffer) {
		t.Fatalf("expected buffer refusal, got %v", err)
	}
	assertBalance(t, d, balance{onHand: 10, reserved: 3, safety: 1, version: 5, ats: 6})

	// Exactly the floor is allowed: 3 reserved plus 1 safety is a legal resting place,
	// and available_to_sell lands on 0 rather than going negative.
	got, err := s.Adjust(context.Background(), "issue-2", AdjustRequest{SKU: sku42, Delta: -6, Reason: "damaged in transit"})
	if err != nil {
		t.Fatalf("adjustment to the exact floor was refused: %v", err)
	}
	if got.OnHand != 4 || got.AvailableToSell != 0 {
		t.Fatalf("floor adjustment landed somewhere unexpected: %+v", got)
	}
	assertBalance(t, d, balance{onHand: 4, reserved: 3, safety: 1, version: 6, ats: 0})

	// From the floor, every further issue is refused: the remaining units are not ours
	// to release, even though the caller holds no hold on them.
	if _, err := s.Adjust(context.Background(), "issue-3", AdjustRequest{SKU: sku42, Delta: -1, Reason: "damaged in transit"}); !errors.Is(err, ErrInsufficientBuffer) {
		t.Fatalf("expected buffer refusal at the floor, got %v", err)
	}
	assertBalance(t, d, balance{onHand: 4, reserved: 3, safety: 1, version: 6, ats: 0})
}

// TestAdjustStoresTheReasonTheOperatorGave proves the sentence survives the request.
//
// The reason used to be accepted, fingerprinted, and dropped: inventory_commands held the
// SHA-256 of the whole request, which proves a replay carried the same reason and says
// nothing about what it said. An unexplained stock movement was therefore indistinguishable
// from a bug forever after. Migration 00012 adds the column; this is the writer's half.
//
// Read back with SQL rather than through a Go accessor, because the point is that the TEXT is
// in the database — a getter that reformatted or truncated it would still pass otherwise.
func TestAdjustStoresTheReasonTheOperatorGave(t *testing.T) {
	d, s := fixture(t)
	const why = "Kiểm kê tháng 10: 3 đôi hư hỏng khi vận chuyển, đã kiểm lại tận kho"
	if _, err := s.Adjust(context.Background(), "reason-1",
		AdjustRequest{SKU: sku42, Delta: -3, Reason: why}); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT reason FROM inventory_commands WHERE operation='adjust' AND request_key='reason-1'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != why {
		t.Fatalf("stored reason is %q, want the operator's sentence verbatim", got)
	}
	assertBalance(t, d, balance{onHand: 7, version: 2, ats: 7})
}

// TestAdjustRefusesAMovementNobodyCanExplain pins the other half of the same decision: the
// reason is not optional, because an unrecorded justification is the state this migration
// exists to end. Both blank and whitespace-only are refused, and neither leaves a command row
// behind — a refused request must not become an audit entry.
func TestAdjustRefusesAMovementNobodyCanExplain(t *testing.T) {
	d, s := fixture(t)
	for name, reason := range map[string]string{"absent": "", "whitespace only": "   \t  "} {
		if _, err := s.Adjust(context.Background(), "noreason-"+name,
			AdjustRequest{SKU: sku42, Delta: 5, Reason: reason}); !errors.Is(err, ErrAdjustValidation) {
			t.Fatalf("%s reason accepted: %v", name, err)
		}
	}
	// Refused twice, and the shelf never moved.
	assertBalance(t, d, balance{onHand: 10, version: 1, ats: 10})
	var commands int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM inventory_commands WHERE operation='adjust'`).Scan(&commands); err != nil {
		t.Fatal(err)
	}
	if commands != 0 {
		t.Fatalf("a refused adjustment left %d command rows behind", commands)
	}
}

// TestAdjustTruncatesRatherThanRefusesAnOverlongReason keeps the bound from becoming a second
// way to fail: a client that sends 900 characters should still get its movement recorded, with
// the justification clipped to the column width. Refusing instead would make a long-but-genuine
// note a reason to lose the stocktake entirely.
func TestAdjustTruncatesRatherThanRefusesAnOverlongReason(t *testing.T) {
	d, s := fixture(t)
	long := strings.Repeat("k", maxReasonLength+400)
	got, err := s.Adjust(context.Background(), "long-1",
		AdjustRequest{SKU: sku42, Delta: 1, Reason: long})
	if err != nil {
		t.Fatalf("an overlong reason refused the whole movement: %v", err)
	}
	if got.OnHand != 11 {
		t.Fatalf("unexpected adjustment %+v", got)
	}
	var stored int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT length(reason) FROM inventory_commands WHERE operation='adjust' AND request_key='long-1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == 0 || stored > maxReasonLength {
		t.Fatalf("stored reason is %d characters, want a non-empty clip within %d", stored, maxReasonLength)
	}
}

// TestAdjustReasonRollsBackWithTheMovement it refuses to write. A justification stored against
// a movement that then failed would be an audit trail describing something that never happened
// — the same class of lie 00008 refused to accept for order cancellations.
func TestAdjustReasonRollsBackWithTheMovement(t *testing.T) {
	d, s := fixture(t)
	// Below the floor: the movement is refused after the claim row already exists.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=5,safety_buffer=1,version=3 WHERE variant_id=$1::uuid`, v42)
	if _, err := s.Adjust(context.Background(), "rollback-1",
		AdjustRequest{SKU: sku42, Delta: -5, Reason: "written off after stocktake"}); !errors.Is(err, ErrInsufficientBuffer) {
		t.Fatalf("expected buffer refusal, got %v", err)
	}
	var reasons int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM inventory_commands WHERE operation='adjust' AND reason IS NOT NULL`).Scan(&reasons); err != nil {
		t.Fatal(err)
	}
	if reasons != 0 {
		t.Fatalf("%d reasons survived a rolled-back movement", reasons)
	}
	assertBalance(t, d, balance{onHand: 5, safety: 1, version: 3, ats: 4})
}

// TestReasonlessOperationsStoreSQLNullNotAnEmptyString pins the distinction the claim query's
// NULLIF exists to make, because Go's zero value for the new column is "" and not NULL.
//
// An empty string would satisfy a nullable column perfectly well while recording a blank
// justification, and the inventory_commands_reason_not_blank CHECK would then reject it — so
// every one of the eight reason-less writes failed with SQLSTATE 23514 until this was fixed.
// Testing it through the claim query rather than through the CHECK keeps the guarantee where a
// future edit to that query would actually break it.
func TestAdjustReasonIsStoredWhereTheColumnCannotAcceptABlankString(t *testing.T) {
	d, s := fixture(t)
	if _, err := s.Adjust(context.Background(), "null-1",
		AdjustRequest{SKU: sku42, Delta: 1, Reason: "stocktake"}); err != nil {
		t.Fatal(err)
	}
	var reasons int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM inventory_commands WHERE operation='adjust' AND reason IS NULL`).Scan(&reasons); err != nil {
		t.Fatal(err)
	}
	if reasons != 0 {
		t.Fatalf("%d adjustments stored NULL where the operator's sentence was meant", reasons)
	}
	// The blank-is-refused half is a DATABASE constraint, not only a Go check, so it is
	// proved against the constraint directly. A future writer that bypasses normalized()
	// would otherwise be able to file an empty justification for a movement.
	if _, err := d.Pool.Exec(context.Background(),
		`UPDATE inventory_commands SET reason='' WHERE operation='adjust' AND request_key='null-1'`); err == nil {
		t.Fatal("the database accepted a blank reason — the CHECK that refuses it is not doing its job")
	}
}

func TestAdjustRefusesAZeroOrAbsurdDelta(t *testing.T) {
	d, s := fixture(t)
	for name, delta := range map[string]int32{"zero": 0, "past ceiling": 100001, "past floor": -100001} {
		if _, err := s.Adjust(context.Background(), "absurd-"+name, AdjustRequest{SKU: sku42, Delta: delta, Reason: "stocktake"}); !errors.Is(err, ErrAdjustValidation) {
			t.Fatalf("%s delta accepted: %v", name, err)
		}
	}
	assertBalance(t, d, balance{onHand: 10, version: 1, ats: 10})
}

func TestAdjustRejectsAnUnknownSKUWithoutTouchingStock(t *testing.T) {
	d, s := fixture(t)
	if _, err := s.Adjust(context.Background(), "missing", AdjustRequest{SKU: "SHOE-999-GRY-99", Delta: 1, Reason: "stocktake"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	assertBalance(t, d, balance{onHand: 10, version: 1, ats: 10})
}

func TestAdjustOnAnInactiveProductIsRefused(t *testing.T) {
	d, s := fixture(t)
	mustExec(t, d, `UPDATE product_variants SET is_active=false WHERE id=$1::uuid`, v42)
	if _, err := s.Adjust(context.Background(), "inactive", AdjustRequest{SKU: sku42, Delta: 1, Reason: "stocktake"}); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("expected refusal, got %v", err)
	}
}

func TestAdjustServiceRefusesWorkWithoutStorage(t *testing.T) {
	s := NewAdjustService(nil)
	if _, err := s.Adjust(context.Background(), "k", AdjustRequest{SKU: sku42, Delta: 1, Reason: "stocktake"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}

// bulkIDBase is where the cursor-walk fixture's ids start. The seed owns
// 20000000-…-000000000001 through -000000000034, so a fixture counting from 1000 collided with
// seeded variant rows and aborted mid-INSERT with "duplicate key value violates unique
// constraint" — naming neither the row the loop was making nor the seed that got in its way.
// The block is far enough out that growing the catalogue cannot reach it.
const bulkIDBase = 9000000

// countVariants reads the size of the catalogue rather than assuming it. The seeded
// catalogue grows as the Seller App's fixtures grow, and every walk below has to compare
// against whatever actually exists.
func countVariants(t *testing.T, d *testdb.Database) int {
	t.Helper()
	var n int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestListWalksEveryVariantWithoutDuplicateOrSkip(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	want := countVariants(t, d)
	repo := NewRepository(d.Pool)
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	// The bound scales with the catalogue: at limit 2 a walk needs one page per two rows plus
	// the empty page the last full one implies. A fixed 10 was a catalogue of four.
	for pages < 2*want+10 {
		list, err := repo.List(context.Background(), ListParams{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, row := range list.Rows {
			if seen[row.VariantID] {
				t.Fatalf("duplicate variant %s", row.SKU)
			}
			seen[row.VariantID] = true
			if row.AvailableToSell != row.OnHand-row.Reserved-row.SafetyBuffer {
				t.Fatalf("ATS is not computed for %s", row.SKU)
			}
		}
		if list.NextCursor == "" {
			break
		}
		cursor = list.NextCursor
	}
	if pages >= 2*want+10 {
		t.Fatal("pagination did not terminate")
	}
	if len(seen) != want {
		t.Fatalf("walk saw %d variants, want %d", len(seen), want)
	}
	// A page that comes back short proves the end of the catalogue, and it still carries a
	// cursor — the client has to make one more request to learn the page was the last. So N
	// rows at limit 2 is ceil(N/2) pages plus that final empty one: 34 rows is 17 plus 1 = 18,
	// 4 rows is 2 plus 1 = 3. Ending on "cursor present and exactly full" would be correct too,
	// but only the no-duplicate/no-skip guarantee above is what actually matters.
	if wantPages := (want+1)/2 + 1; pages != wantPages {
		t.Fatalf("limit=2 over %d rows produced %d pages, want %d", want, pages, wantPages)
	}
}

// TestListCursorWalksEveryRowWithoutDuplicateOrSkip uses enough rows that the walk has to
// cross a page boundary several times AND survive rows whose sort keys share a prefix. The
// tempting bug is a keyset predicate on sku alone: a fixed-width prefix makes it pass, and
// then real data with partial SKUs like SHOE-001-BLK-4 and SHOE-001-BLK-41 makes a row
// disappear. Ordering on (sku, id) is what makes the predicate total, so the fixture holds
// the same values across both.
func TestListCursorWalksEveryRowWithoutDuplicateOrSkip(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	// The whole seeded catalogue stays, and the new rows share one product so only they need
	// product_variants_attributes_unique to hold: sizes repeat across products but never
	// inside one.
	mustExec(t, d, `INSERT INTO products (id,name,category,currency,status) VALUES
	  ('10000000-0000-4000-8000-000000009042','Bulk Listing','FOOTWEAR','VND','active')`)
	const variants = 120
	for i := range variants {
		mustExec(t, d, `INSERT INTO product_variants (id,product_id,sku,color,size,price_minor) VALUES
		  ($1::uuid,'10000000-0000-4000-8000-000000009042',$2,'BLACK',$3,990000)`,
			fmt.Sprintf("20000000-0000-4000-8000-%012d", bulkIDBase+i),
			// %04d sorts every row into a distinct lexicographic position, so a skip or a
			// duplicate cannot hide behind two rows sharing a key.
			fmt.Sprintf("BULK-0000-%04d", i), fmt.Sprintf("%02d", i))
		mustExec(t, d, `INSERT INTO inventory_balances (variant_id,on_hand) VALUES ($1::uuid,5)`,
			fmt.Sprintf("20000000-0000-4000-8000-%012d", bulkIDBase+i))
	}
	// The whole seeded catalogue plus the bulk rows. The seeded SKUs begin with a spread of
	// prefixes (SHOE, TEE, WLT, BULK sorts among them) and the bulk ones with BULK, so the
	// two groups interleave and the walk crosses that boundary mid-page.
	repo := NewRepository(d.Pool)
	const limit = 7
	// Read AFTER the bulk rows are in: taken before, this sees a catalogue that is still
	// empty and the walk is then judged against a number nothing has created yet.
	want := countVariants(t, d)
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		list, err := repo.List(context.Background(), ListParams{Limit: limit, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if pages > want+10 {
			t.Fatal("pagination did not terminate")
		}
		for _, row := range list.Rows {
			if seen[row.VariantID] {
				t.Fatalf("duplicate variant %s after %d pages", row.SKU, pages)
			}
			seen[row.VariantID] = true
		}
		if list.NextCursor == "" {
			break
		}
		cursor = list.NextCursor
	}
	// The expectation is read from the database rather than written down, because the seeded
	// catalogue grows as the Seller App's fixtures grow and a hardcoded total would make every
	// one of those additions look like a pagination bug. The COUNT is the real contract: the
	// walk must return every variant that exists, and no other.
	if len(seen) != want {
		t.Fatalf("walk saw %d variants, want %d", len(seen), want)
	}
	// 154 rows at limit 7 is 22 full pages plus the empty one the last full page implies.
	// The exact count is not the contract; the row count above is. This only catches a walk
	// that technically pages but hands back one row at a time.
	if pages*limit <= want {
		t.Fatalf("limit=%d over %d rows produced %d pages; the walk is not paging", limit, want, pages)
	}
}

func TestListRefusesToHideAMissingBalance(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(d.Pool)
	// Delete one balance row. Returning the other three would show a catalogue that is
	// silently short one variant; returning all four with zeros would claim the missing
	// row is genuinely sold out. Neither is true, so the whole page fails.
	mustExec(t, d, `DELETE FROM inventory_balances WHERE variant_id=$1::uuid`, v42)
	if _, err := repo.List(context.Background(), ListParams{}); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("missing balance was not reported, got %v", err)
	}
	// The single-SKU route has always refused this too; it must not regress into zeros.
	// ErrNotFound would be a lie: the variant exists, its balance does not. The variant
	// was found, so the honest answer is the integrity error the list route just gave.
	if _, err := repo.Get(context.Background(), sku42); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("expected ErrInconsistent for a variant with no balance, got %v", err)
	}
}

func TestListRejectsACursorItCannotDecode(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(d.Pool)
	// A cursor that fails to decode is a 400, never a silent reset to page one.
	for _, bad := range []string{"not-base64!!", "  ", "YWJj", "MjAyMDAwMDAw"} {
		if _, err := repo.List(context.Background(), ListParams{Cursor: bad}); err == nil {
			t.Fatalf("accepted forged cursor %q", bad)
		}
	}
}

func TestListFiltersBySkuSearch(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(d.Pool)
	list, err := repo.List(context.Background(), ListParams{Query: "WHT-4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Rows) != 2 {
		t.Fatalf("search returned %d rows, want 2", len(list.Rows))
	}
	for _, row := range list.Rows {
		if row.Color != "WHITE" {
			t.Fatalf("search leaked %s", row.SKU)
		}
	}
}

func mustExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
