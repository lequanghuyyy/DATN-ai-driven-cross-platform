//go:build integration

package reservations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const sku = "SHOE-001-BLK-42"
const variant = "20000000-0000-4000-8000-000000000002"

func fixture(t *testing.T) (*testdb.Database, *Service) {
	t.Helper()
	d := testdb.New(t)
	// testdb.New migrates up once, when the schema is created. A sibling test may have rolled
	// some of it back since, on the shared schema, and a seed that silently lands on a
	// half-migrated database leaves the failure to surface somewhere unrelated. `up` is a
	// no-op when everything is already applied, so this costs nothing on a clean schema.
	if err := d.MigrateBackUp(d.MigrationDir); err != nil {
		t.Fatal(err)
	}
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
func snapshot(t *testing.T, d *testdb.Database) inventory.Snapshot {
	t.Helper()
	b, err := inventory.NewRepository(d.Pool).Get(context.Background(), sku)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func counts(t *testing.T, d *testdb.Database) (int, int) {
	t.Helper()
	var r, c int
	if err := d.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM reservations),(SELECT count(*) FROM inventory_commands)`).Scan(&r, &c); err != nil {
		t.Fatal(err)
	}
	return r, c
}
func assertBalance(t *testing.T, d *testdb.Database, h, r, b, version int64) {
	t.Helper()
	got := snapshot(t, d)
	if got.OnHand != h || got.Reserved != r || got.SafetyBuffer != b || got.Version != version || got.AvailableToSell != h-r-b {
		t.Fatalf("wrong balance: %+v", got)
	}
	var active int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT COALESCE(sum(quantity),0)::bigint FROM reservations WHERE variant_id=$1::uuid AND status='ACTIVE'`, variant).Scan(&active); err != nil || active != r {
		t.Fatalf("active=%d reserved=%d err=%v", active, r, err)
	}
}
func reserve(t *testing.T, s *Service, key string, qty int64) Reservation {
	t.Helper()
	in := validInput()
	in.Quantity = qty
	r, err := s.Reserve(context.Background(), key, in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestReserveConfirmBalancesAndReplay(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	mustExec(t, d, `UPDATE inventory_balances SET safety_buffer=1 WHERE variant_id=$1::uuid`, variant)
	r := reserve(t, s, "reserve-1", 9)
	if r.Status != "ACTIVE" || r.Quantity != 9 || r.OrderID != testOrder || r.ExpiresAt.Sub(r.CreatedAt) != 900*time.Second {
		t.Fatalf("wrong reservation: %+v", r)
	}
	assertBalance(t, d, 10, 9, 1, 2)
	repeat := reserve(t, NewService(d.Pool), "reserve-1", 9)
	if !reflect.DeepEqual(r, repeat) {
		t.Fatal("restart/key replay changed response or TTL")
	}
	assertBalance(t, d, 10, 9, 1, 2)
	conflict := validInput()
	conflict.Quantity = 8
	if _, err := s.Reserve(ctx, "reserve-1", conflict); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	if _, err := s.Reserve(ctx, "exceeds", validInput()); !errors.Is(err, ErrInsufficientStock) {
		t.Fatal(err)
	}
	assertBalance(t, d, 10, 9, 1, 2)
	sold, err := s.Confirm(ctx, "sell-1", ConfirmRequest{r.ID})
	if err != nil || sold.Status != "CONFIRMED" || sold.ConfirmedAt == nil {
		t.Fatalf("%+v %v", sold, err)
	}
	assertBalance(t, d, 1, 0, 1, 3)
	for _, key := range []string{"sell-1", "sell-other"} {
		got, err := NewService(d.Pool).Confirm(ctx, key, ConfirmRequest{r.ID})
		if err != nil || !reflect.DeepEqual(sold, got) {
			t.Fatalf("confirm replay %+v %v", got, err)
		}
		assertBalance(t, d, 1, 0, 1, 3)
	}
	old := reserve(t, s, "reserve-1", 9)
	if !reflect.DeepEqual(old, r) {
		t.Fatal("key must replay original committed response, not create another hold")
	}
	if a, _ := counts(t, d); a != 1 {
		t.Fatal("duplicate reservation")
	}
	t.Log("reserve: H=10 R=9 B=1 ATS=0; confirm: H=1 R=0 B=1 ATS=0; repeated keys and repeated confirm have no stock effect")
}

func TestConfirmUsesUUIDAfterRenameAndDeactivation(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "reserve", 1)
	mustExec(t, d, `UPDATE product_variants SET sku='RENAMED',is_active=false WHERE id=$1::uuid`, variant)
	got, err := s.Confirm(context.Background(), "sell", ConfirmRequest{r.ID})
	if err != nil || got.VariantID != variant || got.Status != "CONFIRMED" {
		t.Fatalf("%+v %v", got, err)
	}
	b, err := inventory.NewRepository(d.Pool).Get(context.Background(), "RENAMED")
	if err != nil || b.OnHand != 9 || b.Reserved != 0 {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestRejectedRequestsPreserveState(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	before := snapshot(t, d)
	in := validInput()
	in.Quantity = 11
	if _, err := s.Reserve(ctx, "large", in); !errors.Is(err, ErrInsufficientStock) {
		t.Fatal(err)
	}
	in = validInput()
	in.SKU = "MISSING"
	if _, err := s.Reserve(ctx, "missing", in); !errors.Is(err, inventory.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.Confirm(ctx, "invalid", ConfirmRequest{}); !errors.Is(err, ErrValidation) {
		t.Fatal(err)
	}
	if _, err := s.Confirm(ctx, "unknown", ConfirmRequest{testOrder}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	mustExec(t, d, `UPDATE product_variants SET is_active=false WHERE id=$1::uuid`, variant)
	if _, err := s.Reserve(ctx, "inactive", validInput()); !errors.Is(err, ErrStateConflict) {
		t.Fatal(err)
	}
	if got := snapshot(t, d); !reflect.DeepEqual(before, got) {
		t.Fatal("rejected request changed balance")
	}
	if r, c := counts(t, d); r != 0 || c != 0 {
		t.Fatalf("partial state r=%d c=%d", r, c)
	}
}

func TestInconsistentReservedIsRejected(t *testing.T) {
	d, s := fixture(t)
	mustExec(t, d, `UPDATE inventory_balances SET reserved=2 WHERE variant_id=$1::uuid`, variant)
	if _, err := s.Reserve(context.Background(), "key", validInput()); !errors.Is(err, inventory.ErrInconsistent) {
		t.Fatal(err)
	}
	if got := snapshot(t, d); got.Reserved != 2 || got.Version != 1 {
		t.Fatal("must not silently repair inconsistent stock")
	}
	if r, c := counts(t, d); r != 0 || c != 0 {
		t.Fatal("inconsistent request committed")
	}
}

func TestRollbackAtReservationInsertAndCommit(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		t.Run(fmt.Sprintf("deferred=%v", deferred), func(t *testing.T) {
			d, s := fixture(t)
			mustExec(t, d, `CREATE FUNCTION reject_reservation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SECRET injected database fault'; END $$`)
			if deferred {
				mustExec(t, d, `CREATE CONSTRAINT TRIGGER fail_insert AFTER INSERT ON reservations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_reservation()`)
			} else {
				mustExec(t, d, `CREATE TRIGGER fail_insert BEFORE INSERT ON reservations FOR EACH ROW EXECUTE FUNCTION reject_reservation()`)
			}
			if _, err := s.Reserve(context.Background(), "retry-key", validInput()); err == nil {
				t.Fatal("fault was ignored")
			}
			assertBalance(t, d, 10, 0, 0, 1)
			if r, c := counts(t, d); r != 0 || c != 0 {
				t.Fatalf("failed tx persisted r=%d c=%d", r, c)
			}
			mustExec(t, d, `DROP TRIGGER fail_insert ON reservations`)
			reserve(t, s, "retry-key", 1)
			assertBalance(t, d, 10, 1, 0, 2)
		})
	}
}

func TestRollbackAfterStockDecrementAndBeforeReply(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "reserve", 2)
	ctx := context.Background()
	mustExec(t, d, `CREATE FUNCTION reject_confirm() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SECRET after decrement'; END $$; CREATE TRIGGER fail_confirm BEFORE UPDATE ON reservations FOR EACH ROW WHEN (NEW.status='CONFIRMED') EXECUTE FUNCTION reject_confirm()`)
	if _, err := s.Confirm(ctx, "sell", ConfirmRequest{r.ID}); err == nil {
		t.Fatal("fault ignored")
	}
	assertBalance(t, d, 10, 2, 0, 2)
	var status string
	if err := d.Pool.QueryRow(ctx, `SELECT status FROM reservations WHERE id=$1::uuid`, r.ID).Scan(&status); err != nil || status != "ACTIVE" {
		t.Fatal(status, err)
	}
	if _, c := counts(t, d); c != 1 {
		t.Fatal("failed confirm saved a key")
	}
	mustExec(t, d, `DROP TRIGGER fail_confirm ON reservations`)
	mustExec(t, d, `CREATE TRIGGER fail_reply BEFORE UPDATE ON inventory_commands FOR EACH ROW EXECUTE FUNCTION reject_confirm()`)
	if _, err := s.Confirm(ctx, "sell", ConfirmRequest{r.ID}); err == nil {
		t.Fatal("response fault ignored")
	}
	assertBalance(t, d, 10, 2, 0, 2)
	mustExec(t, d, `DROP TRIGGER fail_reply ON inventory_commands`)
	if _, err := s.Confirm(ctx, "sell", ConfirmRequest{r.ID}); err != nil {
		t.Fatal(err)
	}
	assertBalance(t, d, 8, 0, 0, 3)
}

func TestExpiryCommitsReleaseBeforeReturningError(t *testing.T) {
	d, s := fixture(t)
	r := reserve(t, s, "reserve", 2)
	mustExec(t, d, `UPDATE reservations SET created_at=clock_timestamp()-INTERVAL '2 minutes', updated_at=clock_timestamp()-INTERVAL '1 minute', expires_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1::uuid`, r.ID)
	for _, key := range []string{"expired-sell", "expired-sell", "other-key"} {
		got, err := s.Confirm(context.Background(), key, ConfirmRequest{r.ID})
		if !errors.Is(err, ErrExpired) || got.Status != "EXPIRED" {
			t.Fatalf("%+v %v", got, err)
		}
		assertBalance(t, d, 10, 0, 0, 3)
	}
	t.Log("expiry returned ErrExpired only AFTER committing one release; retries do not release twice")
}

func TestConcurrentReplayAndConfirm(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	start := make(chan struct{})
	var wg sync.WaitGroup
	const n = 8
	results := make([]Reservation, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); <-start; results[i], errs[i] = s.Reserve(ctx, "same-key", validInput()) }(i)
	}
	close(start)
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i].ID != results[0].ID {
			t.Fatalf("replay[%d] %+v %v", i, results[i], errs[i])
		}
	}
	assertBalance(t, d, 10, 1, 0, 2)
	if r, c := counts(t, d); r != 1 || c != 1 {
		t.Fatalf("%d %d", r, c)
	}
	id := results[0].ID
	start = make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = s.Confirm(ctx, fmt.Sprintf("confirm-%d", i), ConfirmRequest{id})
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i].Status != "CONFIRMED" {
			t.Fatal(errs[i])
		}
	}
	assertBalance(t, d, 9, 0, 0, 3)
}

func TestDeadlineWhileWaitingForBalanceRollsBack(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	block, err := d.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer block.Rollback(ctx)
	if _, err = block.Exec(ctx, `SELECT 1 FROM inventory_balances WHERE variant_id=$1::uuid FOR UPDATE`, variant); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if _, err = s.Reserve(short, "timeout-key", validInput()); err == nil {
		t.Fatal("expected lock timeout")
	}
	if err = block.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	assertBalance(t, d, 10, 0, 0, 1)
	if r, c := counts(t, d); r != 0 || c != 0 {
		t.Fatal("cancelled transaction leaked data")
	}
	reserve(t, s, "timeout-key", 1)
	assertBalance(t, d, 10, 1, 0, 2)
}

func TestCannotDowngradeAwayActiveHolds(t *testing.T) {
	d, s := fixture(t)
	// This test is the only one that rolls migrations back, and it does it on the schema
	// every later test in this package shares. Leaving it at 00002 would strip orders,
	// order_items and the widened inventory_commands CHECK out from under them, so the next
	// test would fail on a missing table rather than on anything it asserts. Restore before
	// seeding, not after: the hold this test needs is created against the full schema.
	t.Cleanup(func() {
		if err := d.MigrateBackUp(d.MigrationDir); err != nil {
			t.Errorf("schema left downgraded for the rest of the package: %v", err)
		}
	})
	reserve(t, s, "key", 1)
	// 00003 only widens the replay-operation CHECK and may safely roll back
	// when no lifecycle replay command exists. 00002 owns reservations and must
	// still refuse to disappear while an ACTIVE hold backs reserved stock.
	//
	// Every migration newer than 00002 is rolled back by name rather than by step
	// count. Counting ("down twice means we reached 00002") silently stopped testing
	// the reservation guard the moment 00004-00006 were added: the second step then
	// reverted 00005, which has nothing to refuse, and the real refusal one step
	// later went unchecked.
	if err := d.MigrateTo(d.MigrationDir, 2); err != nil {
		t.Fatalf("rollback of the newer migrations should be safe here: %v", err)
	}
	// down-to N lands AT N; it never attempts to roll migration N back. Migration 00002
	// is the guarded one, so the refusal is only reachable by asking for 1.
	if err := d.MigrateTo(d.MigrationDir, 1); err == nil {
		t.Fatal("unsafe downgrade of reservation migration accepted")
	}
	assertBalance(t, d, 10, 1, 0, 2)
	var version int
	if err := d.Pool.QueryRow(context.Background(), `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil || version != 2 {
		t.Fatalf("%d %v", version, err)
	}
}

// TestHoldStoresSQLNullForAReasonItDoesNotHave pins the NULLIF in ClaimInventoryCommand from
// this side of the write, which is where the empty-string zero value actually originates.
//
// Migration 00012 added inventory_commands.reason for adjustments and a CHECK that refuses a
// blank justification. Go's zero value for the new column is "", not SQL NULL, so every hold —
// which has no reason to give — arrived as a blank string and was rejected outright with
// SQLSTATE 23514, surfacing to callers as 503 INVENTORY_UNAVAILABLE. NULLIF turns the two into
// one value on the way in; this asserts that it still does.
func TestHoldStoresSQLNullForAReasonItDoesNotHave(t *testing.T) {
	d, s := fixture(t)
	if _, err := s.Reserve(context.Background(), "null-reason-1", ReserveRequest{
		SKU: sku, OrderID: "30000000-0000-4000-8000-000000000009", Quantity: 1,
	}); err != nil {
		t.Fatalf("a hold with no reason was rejected by the reason constraints: %v", err)
	}
	var reason *string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT reason FROM inventory_commands WHERE operation='reserve' AND request_key='null-reason-1'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason != nil {
		t.Fatalf("stored %q where NULL was meant — a blank reason is not the same claim as no reason", *reason)
	}
}

func TestHTTPReserveConfirmOnRealPostgres(t *testing.T) {
	d, s := fixture(t)
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Request-ID", "integration-request")
			next.ServeHTTP(w, r)
		})
	})
	h := Handler{Service: s}
	router.Post("/api/v1/inventory/reserve", h.Reserve)
	router.Post("/api/v1/inventory/sell", h.Confirm)
	server := httptest.NewServer(router)
	defer server.Close()
	post := func(path, key, body string) (int, []byte) {
		t.Helper()
		r, _ := http.NewRequest("POST", server.URL+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var raw json.RawMessage
		if err = json.NewDecoder(response.Body).Decode(&raw); err != nil {
			t.Fatal(err)
		}
		if response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("X-Request-ID") == "" {
			t.Fatal("missing response headers")
		}
		return response.StatusCode, raw
	}
	status, body := post("/api/v1/inventory/reserve", "http-r", `{"sku":"SHOE-001-BLK-42","order_id":"`+testOrder+`","quantity":10}`)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	r, err := decodeReservation(body)
	if err != nil {
		t.Fatal(err)
	}
	assertBalance(t, d, 10, 10, 0, 2)
	status, body = post("/api/v1/inventory/sell", "http-c", `{"reservation_id":"`+r.ID+`"}`)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	assertBalance(t, d, 0, 0, 0, 3)
	status, _ = post("/api/v1/inventory/sell", "http-c", `{"reservation_id":"`+r.ID+`"}`)
	if status != 200 {
		t.Fatal(status)
	}
	assertBalance(t, d, 0, 0, 0, 3)
	status, body = post("/api/v1/inventory/reserve", "no-stock", `{"sku":"SHOE-001-BLK-42","order_id":"`+testOrder+`","quantity":1}`)
	if status != 409 || !strings.Contains(string(body), "INSUFFICIENT_STOCK") {
		t.Fatalf("%d %s", status, body)
	}
	d.Pool.Close()
	status, body = post("/api/v1/inventory/sell", "db-down", `{"reservation_id":"`+r.ID+`"}`)
	if status != 503 || strings.Contains(string(body), "closed pool") {
		t.Fatalf("%d %s", status, body)
	}
}
