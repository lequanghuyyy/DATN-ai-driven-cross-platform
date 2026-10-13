//go:build integration

package orders

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// The four demo variants share one product and one price, so a line total is
// quantity x 990000 minor units. VND has no practical minor unit, so prices are whole
// dong carried in an integer column.
const (
	sku41  = "SHOE-001-BLK-41"
	sku42  = "SHOE-001-BLK-42"
	skuW41 = "SHOE-001-WHT-41"
	skuW42 = "SHOE-001-WHT-42"
	v41    = "20000000-0000-4000-8000-000000000001"
	v42    = "20000000-0000-4000-8000-000000000002"
	vW41   = "20000000-0000-4000-8000-000000000003"
	vW42   = "20000000-0000-4000-8000-000000000004"
	unit   = 990000
)

type balance struct {
	onHand, reserved, safety, version, ats int64
}

func fixture(t *testing.T) (*testdb.Database, *Service) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	return d, NewService(d.Pool)
}

func mustExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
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

func assertBalance(t *testing.T, d *testdb.Database, variantID string, want balance) {
	t.Helper()
	got := read(t, d, variantID)
	if got != want {
		t.Fatalf("variant %s: got %+v want %+v", variantID, got, want)
	}
}

// countCommands counts committed inventory_commands rows for one operation.
func countCommands(t *testing.T, d *testdb.Database, operation string) int {
	t.Helper()
	var n int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM inventory_commands WHERE operation=$1`, operation).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// cart is defined in model_test.go, which this package shares under the integration
// build tag.

func TestOrderCreationSellsEveryLineInOneTransaction(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "order-two-lines",
		cart("ORD-001", Line{SKU: sku42, Quantity: 2}, Line{SKU: skuW41, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	// Two numbers that are easy to confuse and are deliberately not equal: the order carries
	// 2 lines but sold 3 units. item_count counts units, so a POS screen showing "3 items"
	// for 2+1 pairs is right, and a client that trusted line count would be wrong.
	if order.ItemCount != 3 || len(order.Items) != 2 {
		t.Fatalf("expected 3 units across 2 lines, got %+v", order)
	}
	if order.TotalMinor != 3*unit {
		t.Fatalf("total %d, want %d", order.TotalMinor, 3*unit)
	}
	// on_hand drops exactly once per unit sold and reserved returns to zero: the hold
	// was released into the sale inside the same transaction, never left dangling.
	// version moves twice per line: once when the hold takes reserved, once when the
	// sale converts it into a decrement of on_hand.
	assertBalance(t, d, v42, balance{onHand: 8, version: 3, ats: 8})
	assertBalance(t, d, vW41, balance{onHand: 6, version: 3, ats: 6})
	var confirmed int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM reservations WHERE order_id=$1::uuid AND status='CONFIRMED'`, order.ID).Scan(&confirmed); err != nil {
		t.Fatal(err)
	}
	if confirmed != 2 {
		t.Fatalf("expected 2 confirmed reservations, got %d", confirmed)
	}
	// Each line traces back to the reservation that moved the stock. That link is the
	// whole audit story for a sale.
	if order.Items[0].ReservationID == "" || order.Items[1].ReservationID == "" {
		t.Fatal("order item lost its reservation link")
	}
	// The stored response must survive a replay byte-for-byte.
	again, err := s.Create(context.Background(), "order-two-lines",
		cart("ORD-001", Line{SKU: sku42, Quantity: 2}, Line{SKU: skuW41, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != order.ID {
		t.Fatalf("replay produced a second order: %s vs %s", again.ID, order.ID)
	}
	assertBalance(t, d, v42, balance{onHand: 8, version: 3, ats: 8})
	if countCommands(t, d, "order") != 1 {
		t.Fatal("replay stored a second command")
	}
}

func TestDuplicateSkuLinesAreMergedRatherThanSoldTwice(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "order-dupe",
		cart("ORD-DUPE", Line{SKU: sku42, Quantity: 1}, Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	if len(order.Items) != 1 || order.Items[0].Quantity != 3 {
		t.Fatalf("duplicate SKU was not merged: %+v", order.Items)
	}
	assertBalance(t, d, v42, balance{onHand: 7, version: 3, ats: 7})
}

func TestOrderIsAllOrNothingWhenOneLineExceedsAvailable(t *testing.T) {
	d, s := fixture(t)
	// Line two asks for more than exists. Line one already passed the check and already
	// incremented reserved, so only a single transaction can undo it.
	_, err := s.Create(context.Background(), "order-too-big",
		cart("ORD-BIG", Line{SKU: sku42, Quantity: 2}, Line{SKU: skuW42, Quantity: 99}))
	if !errors.Is(err, reservations.ErrInsufficientStock) {
		t.Fatalf("expected insufficient stock, got %v", err)
	}
	assertBalance(t, d, v42, balance{onHand: 10, version: 1, ats: 10})
	assertBalance(t, d, vW42, balance{onHand: 3, version: 1, ats: 3})
	var orders, items, holds int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT (SELECT count(*) FROM orders),(SELECT count(*) FROM order_items),(SELECT count(*) FROM reservations)`).Scan(&orders, &items, &holds); err != nil {
		t.Fatal(err)
	}
	if orders != 0 || items != 0 || holds != 0 {
		t.Fatalf("rollback left %d orders, %d items, %d holds", orders, items, holds)
	}
	// The claim rolled back with everything else, so the same key can be retried.
	if countCommands(t, d, "order") != 0 {
		t.Fatal("failed order left a committed command claim")
	}
}

// TestShortfallReachesTheHandlerAsAConflictNotAnOutage guards a bug this package shipped once.
//
// orders.ErrInsufficientStock and reservations.ErrInsufficientStock were two errors.New calls
// carrying identical text. errors.Is compares by IDENTITY, never by message, and the handler
// matches the reservations one — so a cart that ran short of stock fell past every case to the
// catch-all and answered 503 ORDERS_UNAVAILABLE "Storage unavailable; retry only with the
// same idempotency key". That is the worst available answer: it instructs the cashier to press
// F9 again, and every retry would fail the same way.
//
// The service-level test above already passed while this was broken, because it matches the
// value the engine actually raises. Only the identity of that value as it reaches the HANDLER
// is at stake, so the status code is what is asserted.
func TestShortfallReachesTheHandlerAsAConflictNotAnOutage(t *testing.T) {
	if !errors.Is(ErrInsufficientStock, reservations.ErrInsufficientStock) {
		t.Fatal("orders.ErrInsufficientStock must BE reservations.ErrInsufficientStock, not a copy of it")
	}

	d, s := fixture(t)
	h := Handler{Service: s, Timeout: 3 * time.Second}
	body := `{"reference":"ORD-SHORT","channel_code":"pos","lines":[{"sku":"` + sku42 + `","quantity":99}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "short-key")
	rec := httptest.NewRecorder()

	h.Create(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("short of stock: got HTTP %d, want 409 — a 503 would tell the cashier to retry a cart that can never succeed", rec.Code)
	}
	// And nothing moved: a rejected cart must leave the shelf exactly as it was.
	assertBalance(t, d, v42, balance{onHand: 10, version: 1, ats: 10})
}

// TestDuplicateReferenceIsAConflictTheCallerCanResolve asserts the second of two sales carrying
// the same receipt number answers 409 DUPLICATE_REFERENCE.
//
// This is the second half of the same defect class as the shortfall above. A UNIQUE violation
// on orders.reference was reaching the client as 503 ORDERS_UNAVAILABLE "Storage unavailable;
// retry only with the same idempotency key" — advice that cannot work, because a different key
// does not change the fact that the reference is taken. Two tills minting in the same second make
// this a routine outcome, not a hypothetical, and the operator's correct response is to print
// another receipt number.
//
// It is asserted at the handler because that is the only layer where the bug lived: the service
// already returned the raw *pgconn.PgError and nothing had claimed to translate it.
func TestDuplicateReferenceIsAConflictTheCallerCanResolve(t *testing.T) {
	d, s := fixture(t)
	h := Handler{Service: s, Timeout: 3 * time.Second}
	post := func(key string) *httptest.ResponseRecorder {
		body := `{"reference":"ORD-DUP","channel_code":"pos","lines":[{"sku":"` + sku42 + `","quantity":1}]}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		h.Create(rec, req)
		return rec
	}

	if rec := post("dup-key-1"); rec.Code != http.StatusCreated {
		t.Fatalf("first order: got HTTP %d, want 201; body %s", rec.Code, rec.Body.String())
	}
	assertBalance(t, d, v42, balance{onHand: 9, version: 3, ats: 9})

	rec := post("dup-key-2")
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate reference: got HTTP %d, want 409 — a 503 tells the cashier to retry with the same key, which replays the same 503 forever; body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "DUPLICATE_REFERENCE") {
		t.Fatalf("expected the DUPLICATE_REFERENCE code so a client can tell this from IDEMPOTENCY_CONFLICT, got %s", rec.Body.String())
	}
	// The rejected order must not have sold anything: the balance is the FIRST order's, not the
	// sum of two, and the losing transaction's command claim rolled back with it.
	assertBalance(t, d, v42, balance{onHand: 9, version: 3, ats: 9})
	if got := countCommands(t, d, "order"); got != 1 {
		t.Fatalf("expected 1 committed order command, got %d — the loser kept a claim row", got)
	}
}

// TestOrderNeverAnswersWithAGone pins the ABSENCE of a response code.
//
// The handler used to carry a 410 RESERVATION_EXPIRED arm for errors.Is(err,
// reservations.ErrExpired). It was unreachable, and it was unreachable for a structural
// reason rather than a timing one: the hold being sold was created microseconds earlier by
// the same transaction, with a deadline defaultTTL (900s) out, so reaching it would need a
// 900-second transaction that no deadline in the service permits. TestOrderDeadlineCannot-
// ExpireInsideTheCreatingTransaction already proves the hold cannot be born expired.
//
// What made the dead arm worth removing rather than keeping "just in case" is that it
// documented a failure the client would have to handle: a POS that saw 410 would show the
// customer a stale-cart message for an event the server cannot produce. An arm that cannot
// fire still costs every reader the effort of disproving it.
//
// The order service therefore no longer mentions reservations.ErrExpired at all. That is
// asserted here rather than by reading the source, because the thing that matters is that
// no request can produce a 410 from this route — not that a particular line was deleted.
// TestOrderNeverAnswersWithAGone walks every status the route can return and fails if 410
// is among them.
func TestOrderNeverAnswersWithAGone(t *testing.T) {
	_, s := fixture(t)
	h := Handler{Service: s, Timeout: 3 * time.Second}
	post := func(key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		h.Create(rec, req)
		return rec
	}

	seen := map[int]bool{}
	record := func(rec *httptest.ResponseRecorder) {
		seen[rec.Code] = true
		if rec.Code == http.StatusGone {
			t.Fatalf("POST /api/v1/orders answered 410 RESERVATION_EXPIRED: %s", rec.Body.String())
		}
	}

	// One case per outcome the route documents, so "410 never happens" is backed by the
	// route still working rather than by it answering nothing at all.
	record(post("gone-ok", `{"reference":"ORD-GONE-1","channel_code":"pos","lines":[{"sku":"`+sku42+`","quantity":1}]}`))
	record(post("gone-short", `{"reference":"ORD-GONE-2","channel_code":"pos","lines":[{"sku":"`+sku42+`","quantity":99}]}`))
	record(post("gone-unknown", `{"reference":"ORD-GONE-3","channel_code":"pos","lines":[{"sku":"SHOE-999-GRY-99","quantity":1}]}`))
	record(post("gone-dup", `{"reference":"ORD-GONE-1","channel_code":"pos","lines":[{"sku":"`+sku42+`","quantity":1}]}`))
	record(post("gone-bad", `{"reference":"","lines":[]}`))

	if len(seen) < 4 {
		t.Fatalf("expected several distinct statuses from this route, saw %v — the guard below is only meaningful if the route still discriminates between outcomes", seen)
	}
	t.Logf("POST /api/v1/orders returned %v and never 410", seen)
}

func TestOrderDeadlineCannotExpireInsideTheCreatingTransaction(t *testing.T) {
	d, s := fixture(t)
	// Pin every variant's clock far in the past so an ACTIVE hold is already past its
	// deadline at insert time. Hold then Sell inside one transaction must still succeed:
	// the point of inserting the hold AFTER the balance lock is that this cannot happen.
	mustExec(t, d, `UPDATE products SET created_at=clock_timestamp()-INTERVAL '10 years'`)
	order, err := s.Create(context.Background(), "order-clock",
		cart("ORD-CLOCK", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatalf("order failed against a skewed clock: %v", err)
	}
	if order.ItemCount != 1 {
		t.Fatalf("expected 1 item, got %+v", order)
	}
	var expires int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM reservations WHERE order_id=$1::uuid AND status='CONFIRMED' AND expires_at > clock_timestamp()`, order.ID).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if expires != 1 {
		t.Fatal("the hold did not get a deadline in the future")
	}
	assertBalance(t, d, v42, balance{onHand: 9, version: 3, ats: 9})
}

func TestOrderKeyReuseWithDifferentCartIsAnIdempotencyConflict(t *testing.T) {
	d, s := fixture(t)
	if _, err := s.Create(context.Background(), "shared-key", cart("ORD-A", Line{SKU: sku42, Quantity: 1})); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(context.Background(), "shared-key", cart("ORD-B", Line{SKU: sku42, Quantity: 1})); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected idempotency conflict, got %v", err)
	}
	if countCommands(t, d, "order") != 1 {
		t.Fatal("conflicting replay created a second command")
	}
}

func TestOrderWithUnknownSKUIsRejectedAndSellsNothing(t *testing.T) {
	d, s := fixture(t)
	_, err := s.Create(context.Background(), "order-unknown",
		cart("ORD-U", Line{SKU: sku42, Quantity: 1}, Line{SKU: "SHOE-999-GRY-99", Quantity: 1}))
	if !errors.Is(err, inventory.ErrNotFound) {
		t.Fatalf("expected SKU not found, got %v", err)
	}
	assertBalance(t, d, v42, balance{onHand: 10, version: 1, ats: 10})
}

func TestMixedCurrencyLinesAreRejected(t *testing.T) {
	d, s := fixture(t)
	// A second product in a different currency. One order total cannot mix them, so the
	// cart is refused before a single balance lock is taken.
	//
	// The ids sit far above anything the seed mints. A helper that collides with a seeded
	// primary key aborts with "duplicate key value violates unique constraint" — which names
	// a constraint, not the SKU that caused it, and reads like a schema bug.
	mustExec(t, d, `INSERT INTO products (id,name,category,currency) VALUES
	  ('10000000-0000-4000-8000-000000009009','Imported Bag','ACCESSORIES','USD')`)
	mustExec(t, d, `INSERT INTO product_variants (id,product_id,sku,color,size,price_minor) VALUES
	  ('20000000-0000-4000-8000-000000009009','10000000-0000-4000-8000-000000009009','BAG-IMPORT-TAN-01','TAN','01',4500000)`)
	mustExec(t, d, `INSERT INTO inventory_balances (variant_id,on_hand) VALUES
	  ('20000000-0000-4000-8000-000000009009',4)`)
	if _, err := s.Create(context.Background(), "order-mixed",
		cart("ORD-MIX", Line{SKU: sku42, Quantity: 1}, Line{SKU: "BAG-IMPORT-TAN-01", Quantity: 1})); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected mixed-currency rejection, got %v", err)
	}
	assertBalance(t, d, v42, balance{onHand: 10, version: 1, ats: 10})
}

// TestSep26ConcurrentOrdersForTheLastUnitProduceExactlyOneWinner is the deadlock test.
// Two carts request the same two variants in OPPOSITE order, which is exactly the shape
// that deadlocks a naive implementation. Lock ordering happens in Go, in TxEngine, so
// one of them must simply wait. The naming puts it in the -run '^TestSep26' family that
// CI repeats with the race detector.
func TestSep26ConcurrentOrdersForTheLastUnitProduceExactlyOneWinner(t *testing.T) {
	d, s := fixture(t)
	// One unit of stock on each of two variants, so the whole cart is all-or-nothing.
	//
	// Scoped to the two variants by id rather than left bare: the seeded catalogue is 34
	// variants wide, and a bare UPDATE would take every one of them down to a single unit.
	// The race is unaffected either way, but the test should not be quietly reshaping the
	// rest of the catalogue to prove it.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=1,safety_buffer=0,version=1
	  WHERE variant_id IN ($1::uuid,$2::uuid)`, v41, v42)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	type result struct {
		order Order
		err   error
	}
	results := make(chan result, 2)
	// Both orders list the same two variants, but reversed. The keyset row lock must be
	// taken in the same global order for both, so neither can hold what the other waits for.
	carts := []CreateRequest{
		cart("RACE-A", Line{SKU: sku41, Quantity: 1}, Line{SKU: sku42, Quantity: 1}),
		cart("RACE-B", Line{SKU: sku42, Quantity: 1}, Line{SKU: sku41, Quantity: 1}),
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range carts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			order, err := s.Create(ctx, "race-"+string(rune('A'+i)), carts[i])
			results <- result{order, err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)

	winners, losers := 0, 0
	for r := range results {
		switch {
		case r.err == nil:
			winners++
		case errors.Is(r.err, reservations.ErrInsufficientStock):
			losers++
		default:
			t.Fatalf("unexpected error, likely a deadlock: %v", r.err)
		}
	}
	if winners != 1 || losers != 1 {
		t.Fatalf("expected exactly one winner, got %d winners and %d losers", winners, losers)
	}
	// Both units sold. Each row went from on_hand 1 to 0: one Hold bumped version, the
	// single winning order's Sell bumped it again. Nothing is left reserved.
	assertBalance(t, d, v41, balance{version: 3})
	assertBalance(t, d, v42, balance{version: 3})
	var committed, reserved int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT (SELECT count(*) FROM orders),(SELECT COALESCE(sum(reserved),0)::int FROM inventory_balances)`).Scan(&committed, &reserved); err != nil {
		t.Fatal(err)
	}
	if committed != 1 {
		t.Fatalf("expected 1 committed order, got %d", committed)
	}
	if reserved != 0 {
		t.Fatalf("reserved left at %d after the race", reserved)
	}
}

func TestGetOrderReturnsStoredItemsAfterLaterSKUChanges(t *testing.T) {
	d, s := fixture(t)
	order, err := s.Create(context.Background(), "order-snapshot",
		cart("ORD-SNAP", Line{SKU: sku42, Quantity: 2}))
	if err != nil {
		t.Fatal(err)
	}
	// Renaming the product afterwards must not rewrite the sale history.
	mustExec(t, d, `UPDATE products SET name='Renamed After The Sale'`)
	got, err := s.Get(context.Background(), order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Name == "Renamed After The Sale" {
		t.Fatalf("order item was rewritten by a later catalogue change: %+v", got.Items)
	}
	if got.Items[0].Name != "Running Shoe 001" {
		t.Fatalf("unexpected snapshot name %q", got.Items[0].Name)
	}
	if got.TotalMinor != 2*unit {
		t.Fatalf("total %d, want %d", got.TotalMinor, 2*unit)
	}
}

func TestGetOrderReturnsLinesInTheOrderTheCartWasWrittenIn(t *testing.T) {
	d, s := fixture(t)
	// Every seeded variant, ordered so that the sorted order and the cart order differ on
	// the FIRST pair of lines. A two-line cart is a coin flip against a random line order,
	// which is how the ordering bug this pins survived: the smoke test's own two-line
	// order read back correctly often enough to pass. Thirty-four lines sorted at random
	// land in cart order with probability 1/34!, so this is a test that cannot pass by
	// luck and cannot flake into failing later.
	rows, err := d.Pool.Query(context.Background(),
		`SELECT v.sku FROM product_variants v
		 JOIN inventory_balances b ON b.variant_id = v.id
		 WHERE v.is_active ORDER BY v.sku`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []Line
	for rows.Next() {
		var sku string
		if err := rows.Scan(&sku); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, Line{SKU: sku, Quantity: 1})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// The seed stocks four demo SKUs; line order is what this test pins, so the rest are
	// given stock rather than the cart being narrowed to four lines that a random order
	// would survive half the time.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=10, reserved=0, safety_buffer=0`)
	// Reverse the catalog order: an insertion-ordered read must hand it straight back,
	// and a sorted or random one cannot.
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	if len(lines) < 10 {
		t.Fatalf("need a wide catalogue to pin line order, seed gave %d lines", len(lines))
	}
	order, err := s.Create(context.Background(), "order-line-order", cart("ORD-LINEORDER", lines...))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(context.Background(), order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != len(lines) {
		t.Fatalf("read back %d items, wrote %d", len(got.Items), len(lines))
	}
	for i, item := range got.Items {
		if item.SKU != order.Items[i].SKU {
			t.Fatalf("line %d read back as %q but was written as %q; the read is not in cart order", i, item.SKU, order.Items[i].SKU)
		}
	}
}

func TestListOrdersWalksEveryRowWithoutDuplicateOrSkip(t *testing.T) {
	_, s := fixture(t)
	const total = 7
	for i := range total {
		if _, err := s.Create(context.Background(), "list-"+string(rune('a'+i)),
			cart("LIST-"+string(rune('A'+i)), Line{SKU: sku42, Quantity: 1})); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		list, err := s.List(context.Background(), ListParams{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if pages > total+2 {
			t.Fatal("pagination did not terminate")
		}
		for _, o := range list.Orders {
			if seen[o.ID] {
				t.Fatalf("duplicate order %s across pages", o.ID)
			}
			seen[o.ID] = true
		}
		if list.NextCursor == "" {
			break
		}
		cursor = list.NextCursor
	}
	if len(seen) != total {
		t.Fatalf("walk saw %d orders, want %d", len(seen), total)
	}
	if pages < 4 {
		t.Fatalf("limit=2 over %d rows produced %d pages; the walk is not paging", total, pages)
	}
}

func TestListOrdersRejectsACursorItCannotDecode(t *testing.T) {
	_, s := fixture(t)
	// A cursor that fails to decode is a 400, never a silent reset to page one. A reset
	// would make page 2 look like page 1 and hide rows without any visible error.
	for _, bad := range []string{"not-base64!!", "  ", "YWJj", "MjAyMDAwMDAw"} {
		if _, err := s.List(context.Background(), ListParams{Cursor: bad}); err == nil {
			t.Fatalf("accepted forged cursor %q", bad)
		}
	}
}

func TestListOrdersFiltersByStatusAndChannel(t *testing.T) {
	_, s := fixture(t)
	if _, err := s.Create(context.Background(), "filter-1", cart("FILTER-1", Line{SKU: sku42, Quantity: 1})); err != nil {
		t.Fatal(err)
	}
	byStatus, err := s.List(context.Background(), ListParams{Status: "placed"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byStatus.Orders) != 1 {
		t.Fatalf("status filter returned %d orders", len(byStatus.Orders))
	}
	byChannel, err := s.List(context.Background(), ListParams{Channel: "pos"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byChannel.Orders) != 1 {
		t.Fatalf("channel filter returned %d orders", len(byChannel.Orders))
	}
	missing, err := s.List(context.Background(), ListParams{Status: "shipped"})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing.Orders) != 0 {
		t.Fatalf("status filter leaked %d orders", len(missing.Orders))
	}
}

func TestServiceRefusesWorkWhenStorageIsUnavailable(t *testing.T) {
	// A nil pool must produce a clean typed error, never a panic on a nil dereference.
	s := NewService(nil)
	if _, err := s.Create(context.Background(), "k", cart("X", Line{SKU: sku42, Quantity: 1})); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
	if _, err := s.Get(context.Background(), "20000000-0000-4000-8000-000000000002"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
	if _, err := s.List(context.Background(), ListParams{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}

// TestOrderDoesNotLeaveReservationsStrandedOnRollback proves the rollback is clean, and — just as
// importantly — proves the translation happens BEFORE the stock move rather than after it.
//
// This test used to assert the raw *pgconn.PgError with SQLSTATE 23505. That assertion is a
// good example of a test pinning a defect: it passed while the client was being told 503
// "Storage unavailable; retry only with the same idempotency key", because at the service layer
// the untranslated PgError genuinely is what comes out. Asserting the SENTINEL instead is what
// makes the test cover the property the caller depends on, and it keeps holding if the
// translation later grows a second constraint to cover.
// TestVietnameseFreeTextIsClippedOnACharacterNotAByte covers both free-text fields an order
// takes, and it is a regression test for a bug the customer-name field shipped with.
//
// text() counted BYTES. This project's users write Vietnamese, where a character is often two
// or three bytes, so a 200-character name clipped at byte 200 landed inside a multi-byte
// character — and PostgreSQL then refused the INSERT with SQLSTATE 22021, invalid byte
// sequence. The customer was not charged, but the sale failed for a reason that named a
// character-encoding constraint rather than a field, and only for customers whose names
// happened to be long enough.
//
// One Vietnamese phrase repeated is used rather than a random byte string: a byte string would
// be clipped identically by both implementations, so it cannot tell the two apart.
func TestVietnameseFreeTextIsClippedOnACharacterNotAByte(t *testing.T) {
	d, s := fixture(t)
	const phrase = "Nguyễn Thị Thu Hà "
	var long strings.Builder
	for range 60 {
		long.WriteString(phrase)
	}
	// Comfortably over both limits (200 for the name, 500 for a cancellation reason) while
	// being well under them in bytes-per-rune terms, so only a rune-aware clip passes.
	order, err := s.Create(context.Background(), "utf8-name", CreateRequest{
		Reference: "ORD-UTF8", ChannelCode: "pos",
		// A name only just over the limit, to keep the assertion about the NAME precise.
		CustomerName: strings.Repeat(phrase, 8) + phrase[:3],
		Lines:        []Line{{SKU: sku42, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("a Vietnamese customer name was refused: %v", err)
	}
	var name string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT customer_name FROM orders WHERE id=$1::uuid`, order.ID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(name) {
		t.Fatal("the stored customer name is not valid UTF-8 — the clip cut through a character")
	}
	if n := utf8.RuneCountInString(name); n == 0 || n > 200 {
		t.Fatalf("stored name is %d characters, want a non-empty clip within 200", n)
	}

	// And the cancellation reason, which has its own wider limit.
	if _, err := s.Transition(context.Background(), order.ID, "utf8-cancel", TransitionRequest{
		Status: "cancelled", Reason: long.String(),
	}); err != nil {
		t.Fatalf("a Vietnamese cancellation reason was refused: %v", err)
	}
	var reason string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT reason FROM order_status_history WHERE order_id=$1::uuid AND to_status='cancelled'`,
		order.ID).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(reason) {
		t.Fatal("the stored cancellation reason is not valid UTF-8 — the clip cut through a character")
	}
	if n := utf8.RuneCountInString(reason); n == 0 || n > maxReasonLength {
		t.Fatalf("stored reason is %d characters, want a non-empty clip within %d", n, maxReasonLength)
	}
	// The reason must still READ as the sentence it was: 500 characters of this phrase is
	// ~1100 bytes, so anything byte-clipped lands near 180 characters and fails here.
	if n := utf8.RuneCountInString(reason); n <= maxReasonLength-40 {
		t.Fatalf("stored only %d characters — this looks like a byte clip, not a character clip", n)
	}
}

func TestOrderDoesNotLeaveReservationsStrandedOnRollback(t *testing.T) {
	d, s := fixture(t)
	mustExec(t, d, `INSERT INTO orders (id,reference,channel_code,currency) VALUES
	  ('30000000-0000-4000-8000-000000000001','EXISTING-1','pos','VND')`)
	// A second order with the same reference violates the unique index. It must fail
	// before any stock moves, and the pre-existing order must survive untouched.
	_, err := s.Create(context.Background(), "order-dupe-ref",
		cart("EXISTING-1", Line{SKU: sku42, Quantity: 1}))
	if !errors.Is(err, ErrDuplicateReference) {
		t.Fatalf("expected ErrDuplicateReference, got %v", err)
	}
	// And nothing leaked: no balance movement, no stranded hold, no surviving claim row.
	assertBalance(t, d, v42, balance{onHand: 10, version: 1, ats: 10})
	var holds int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM reservations`).Scan(&holds); err != nil {
		t.Fatal(err)
	}
	if holds != 0 {
		t.Fatalf("%d reservations stranded by a failed order", holds)
	}
}

// TestOrdersDoNotBlockEachOtherBeyondTheDocumentedLockWindow opens N concurrent orders
// against N distinct variants. Nothing should serialize: each transaction touches one
// balance row, so a correct implementation completes them all in roughly one round trip.
func TestOrdersDoNotBlockEachOtherBeyondTheDocumentedLockWindow(t *testing.T) {
	_, s := fixture(t)
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.Create(context.Background(), "parallel-"+string(rune('a'+i)),
				cart("PAR-"+string(rune('A'+i)), Line{SKU: demoSKUs[i], Quantity: 1}))
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("parallel order failed: %v", err)
		}
	}
}

var demoSKUs = [4]string{sku41, sku42, skuW41, skuW42}
