//go:build integration

package transport_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/transport"
)

const raceSKU = "SHOE-001-BLK-42"
const raceVariant = "20000000-0000-4000-8000-000000000002"
const orderA = "30000000-0000-4000-8000-000000000001"
const orderB = "30000000-0000-4000-8000-000000000002"

// Separate HTTP servers and one-connection pools prevent an in-memory mutex or
// a single pooled connection from accidentally making the test look concurrent.
// staffTestManager authenticates every caller as a staff member. Concurrency behaviour is
// what is under test here, so the role check is satisfied rather than exercised.
type staffTestManager struct{}

func (staffTestManager) Login(context.Context, string, string, auth.ClientType) (auth.LoginResult, error) {
	return auth.LoginResult{}, auth.ErrInvalidCredentials
}
func (staffTestManager) Authenticate(context.Context, string) (auth.Principal, error) {
	return auth.Principal{
		User:      auth.User{ID: "10000000-0000-4000-8000-000000000001", Email: "race@example.invalid", Role: auth.RoleStaff},
		SessionID: "20000000-0000-4000-8000-000000000002",
		Client:    auth.ClientMobile,
	}, nil
}
func (staffTestManager) Revoke(context.Context, string) error { return nil }

type contender struct {
	pool   *pgxpool.Pool
	server *httptest.Server
	pid    int32
}
type httpResult struct {
	status    int
	body      []byte
	requestID string
	noStore   bool
	err       error
}

func newContender(t *testing.T, d *testdb.Database, name string) *contender {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(d.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns, cfg.MinConns = 1, 1
	cfg.ConnConfig.RuntimeParams["application_name"] = d.Schema + "_" + name
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	c := &contender{pool: pool}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&c.pid); err != nil {
		t.Fatal(err)
	}
	// The reservation routes sit behind the same authentication and role guards as in
	// production, so this harness authenticates too. Without a session every request would
	// be refused at the door and the lock contention below would never happen, which reads
	// as a timeout rather than as a missing credential.
	handler := transport.New(
		health.Handler{DB: pool, Timeout: 10 * time.Second, Version: "sep26-test"},
		[]string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		&transport.Dependencies{
			Inventory:    inventory.NewRepository(pool),
			Reservations: reservations.NewService(pool),
			Auth:         staffTestManager{},
		},
	)
	c.server = httptest.NewServer(handler)
	c.server.Client().Timeout = 12 * time.Second
	t.Cleanup(c.server.Close)
	return c
}

func raceFixture(t *testing.T) (*testdb.Database, *contender, *contender) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	a, b := newContender(t, d, "a"), newContender(t, d, "b")
	if a.pid == b.pid {
		t.Fatal("race requires two distinct PostgreSQL backend PIDs")
	}
	return d, a, b
}

// These changes only affect the disposable schema owned by testdb.New.
func resetRace(t *testing.T, d *testdb.Database, h, b int) {
	t.Helper()
	if len(d.Schema) < 10 || d.Schema[:10] != "datt_test_" {
		t.Fatal("refuse to reset a non-test schema")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	// Every id this test generates is derived from round 1, so a second run of the same
	// test collides with the rows the first run committed — assertRaceState then finds no
	// row at all instead of one that is merely wrong. Clearing first makes a repeated run
	// observe the same starting state a first run does.
	//
	// Order is dictated by the foreign keys and only by them. The previous comment here also
	// claimed order_items "references reservations"; it does not — order_items carries
	// reservation_id as a plain column with no foreign key, deliberately, because a hold can
	// name an order this API never created (decision D1). Naming a constraint that does not
	// exist is worse than naming none: the next person adds a delete in the order the prose
	// implies and it fails for a reason the prose promised was fine.
	//
	// The two real inbound keys are order_items.order_id -> orders and
	// order_status_history.order_id -> orders, so the history table has to go before orders
	// does. It is absent from this list, which is harmless today only because this test's
	// orders are never cancelled — a cancelled order writes a history row, and the next
	// DELETE FROM orders then fails on the key.
	for _, sql := range []string{
		"DELETE FROM order_items",
		"DELETE FROM order_status_history",
		"DELETE FROM orders",
		"DELETE FROM inventory_commands",
		"DELETE FROM reservations",
	} {
		if _, err = tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE inventory_balances SET on_hand=$1,reserved=0,safety_buffer=$2,version=1 WHERE variant_id=$3::uuid`, h, b, raceVariant); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func post(c *contender, path, key string, body any) httpResult {
	raw, err := json.Marshal(body)
	if err != nil {
		return httpResult{err: err}
	}
	req, err := http.NewRequest(http.MethodPost, c.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		return httpResult{err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	// The reserve route requires a staff session. This is an external test package, so it
	// cannot inject a principal the way the in-package tests do and must present the
	// credential over HTTP like any other client.
	req.Header.Set("Authorization", "Bearer race-test-session")
	resp, err := c.server.Client().Do(req)
	if err != nil {
		return httpResult{err: err}
	}
	defer resp.Body.Close()
	raw, err = io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	return httpResult{status: resp.StatusCode, body: raw, requestID: resp.Header.Get("X-Request-ID"), noStore: resp.Header.Get("Cache-Control") == "no-store", err: err}
}
func startReserve(c *contender, key, order string) <-chan httpResult {
	done := make(chan httpResult, 1)
	go func() {
		done <- post(c, "/api/v1/inventory/reserve", key, reservations.ReserveRequest{SKU: raceSKU, OrderID: order, Quantity: 1})
	}()
	return done
}
func receive(t *testing.T, done <-chan httpResult) httpResult {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(13 * time.Second):
		t.Fatal("HTTP contender did not finish")
		return httpResult{}
	}
}
func assertHTTP(t *testing.T, r httpResult, status int, code string) {
	t.Helper()
	if r.err != nil || r.status != status || !r.noStore || r.requestID == "" {
		t.Fatalf("HTTP want=%d got=%d request_id=%s error=%v body=%s", status, r.status, r.requestID, r.err, r.body)
	}
	if code != "" {
		var e struct {
			Error struct {
				Code      string `json:"code"`
				RequestID string `json:"request_id"`
			} `json:"error"`
		}
		if json.Unmarshal(r.body, &e) != nil || e.Error.Code != code || e.Error.RequestID != r.requestID {
			t.Fatalf("invalid error envelope: %s", r.body)
		}
	}
}

// Observe the DB, not sleeps or goroutine start times. All listed backend PIDs
// must be blocked simultaneously on a real lock before the gate is released.
func waitBlocked(t *testing.T, d *testdb.Database, pids []int32) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var count int
		err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid=ANY($1::integer[]) AND wait_event_type='Lock' AND cardinality(pg_blocking_pids(pid))>0`, pids).Scan(&count)
		if err != nil {
			t.Fatalf("cannot observe DB lock contention: %v", err)
		}
		if count == len(pids) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("expected %d simultaneous DB waiters; saw %d", len(pids), count)
		case <-ticker.C:
		}
	}
}
func assertRaceState(t *testing.T, d *testdb.Database, h, r, b, version int64, resCount, cmdCount int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := inventory.NewRepository(d.Pool).Get(ctx, raceSKU)
	if err != nil || got.OnHand != h || got.Reserved != r || got.SafetyBuffer != b || got.AvailableToSell != h-r-b || got.Version != version {
		t.Fatalf("invalid final stock: %+v err=%v", got, err)
	}
	var active int64
	var rs, cs, pending int
	err = d.Pool.QueryRow(ctx, `SELECT (SELECT COALESCE(sum(quantity),0)::bigint FROM reservations WHERE variant_id=$1::uuid AND status='ACTIVE'), (SELECT count(*) FROM reservations), (SELECT count(*) FROM inventory_commands), (SELECT count(*) FROM inventory_commands WHERE http_status=0)`, raceVariant).Scan(&active, &rs, &cs, &pending)
	if err != nil || active != r || rs != resCount || cs != cmdCount || pending != 0 {
		t.Fatalf("invariant: ACTIVE=%d R=%d reservations=%d commands=%d pending=%d err=%v", active, r, rs, cs, pending, err)
	}
}

func TestSep26LastUnitTwoHTTPRequests(t *testing.T) {
	d, a, b := raceFixture(t)
	for _, buffer := range []int{0, 1} {
		t.Run(fmt.Sprintf("buffer_%d", buffer), func(t *testing.T) {
			for round := 1; round <= 25; round++ {
				resetRace(t, d, 1+buffer, buffer)
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				gate, err := d.Pool.Begin(ctx)
				if err != nil {
					cancel()
					t.Fatal(err)
				}
				// Rollback on every failure path before server/pool cleanup.
				func() {
					defer cancel()
					defer gate.Rollback(context.Background())
					if _, err := gate.Exec(ctx, `SELECT 1 FROM inventory_balances WHERE variant_id=$1::uuid FOR UPDATE`, raceVariant); err != nil {
						t.Fatal(err)
					}
					// Different keys AND different order IDs: this is not a dedup test.
					da, db := startReserve(a, "race-a", orderA), startReserve(b, "race-b", orderB)
					waitBlocked(t, d, []int32{a.pid, b.pid})
					assertRaceState(t, d, int64(1+buffer), 0, int64(buffer), 1, 0, 0)
					if err := gate.Rollback(ctx); err != nil {
						t.Fatal(err)
					}
					ra, rb := receive(t, da), receive(t, db)
					winner, loser := ra, rb
					if rb.status == 200 {
						winner, loser = rb, ra
					}
					assertHTTP(t, winner, 200, "")
					assertHTTP(t, loser, 409, "INSUFFICIENT_STOCK")
					if ra.requestID == rb.requestID {
						t.Fatal("requests must have distinct request IDs")
					}
					var hold reservations.Reservation
					if json.Unmarshal(winner.body, &hold) != nil || hold.Status != "ACTIVE" || hold.Quantity != 1 || hold.VariantID != raceVariant {
						t.Fatalf("bad winner: %s", winner.body)
					}
					assertRaceState(t, d, int64(1+buffer), 1, int64(buffer), 2, 1, 1)
					// Once the only sellable unit is held, another order must still fail.
					denied := post(a, "/api/v1/inventory/reserve", "third", reservations.ReserveRequest{SKU: raceSKU, OrderID: orderA, Quantity: 1})
					assertHTTP(t, denied, 409, "INSUFFICIENT_STOCK")
					assertRaceState(t, d, int64(1+buffer), 1, int64(buffer), 2, 1, 1)
					t.Logf("LAST_UNIT round=%02d buffer=%d pid_a=%d pid_b=%d blocked=2 status_a=%d status_b=%d on_hand=%d reserved=1 ats=0 reservations=1 commands=1 request_a=%s request_b=%s", round, buffer, a.pid, b.pid, ra.status, rb.status, 1+buffer, ra.requestID, rb.requestID)
				}()
			}
		})
	}
}

func TestSep26RollbackUnblocksCompetingRequest(t *testing.T) {
	for _, atCommit := range []bool{false, true} {
		t.Run(fmt.Sprintf("deferred_commit_%t", atCommit), func(t *testing.T) {
			d, a, b := raceFixture(t)
			resetRace(t, d, 1, 0)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			gate, err := d.Pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			var gatePID int32
			if err := gate.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&gatePID); err != nil {
				t.Fatal(err)
			}
			if _, err := gate.Exec(ctx, `SELECT pg_advisory_xact_lock($1::integer,2609)`, gatePID); err != nil {
				t.Fatal(err)
			}
			// The selected order pauses AFTER IncreaseReserved, or at deferred COMMIT.
			// No production fault-injection switch or modified service implementation.
			function := fmt.Sprintf(`CREATE FUNCTION fail_selected_race() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.order_id='%s'::uuid THEN PERFORM pg_advisory_xact_lock(%d,2609); RAISE EXCEPTION 'sep26 injected failure'; END IF; RETURN NEW; END $$`, orderA, gatePID)
			if _, err := d.Pool.Exec(ctx, function); err != nil {
				t.Fatal(err)
			}
			trigger := `CREATE TRIGGER race_failure BEFORE INSERT ON reservations FOR EACH ROW EXECUTE FUNCTION fail_selected_race()`
			if atCommit {
				trigger = `CREATE CONSTRAINT TRIGGER race_failure AFTER INSERT ON reservations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail_selected_race()`
			}
			if _, err := d.Pool.Exec(ctx, trigger); err != nil {
				t.Fatal(err)
			}
			da := startReserve(a, "rollback-a", orderA)
			waitBlocked(t, d, []int32{a.pid})
			db := startReserve(b, "winner-b", orderB)
			waitBlocked(t, d, []int32{a.pid, b.pid})
			// On a loaded machine a single look can fall between two lock states, so B is watched
			// for up to five seconds. It must still be seen waiting for A.
			blockedByA := false
			for deadline := time.Now().Add(5 * time.Second); !blockedByA; time.Sleep(5 * time.Millisecond) {
				if err := d.Pool.QueryRow(ctx, `SELECT $1::integer=ANY(pg_blocking_pids($2::integer))`, a.pid, b.pid).Scan(&blockedByA); err != nil {
					t.Fatal(err)
				}
				if !blockedByA && time.Now().After(deadline) {
					t.Fatal("request B not blocked by A")
				}
			}
			assertRaceState(t, d, 1, 0, 0, 1, 0, 0) // No dirty stock, hold or command visible.
			if err := gate.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			ra, rb := receive(t, da), receive(t, db)
			assertHTTP(t, ra, 503, "INVENTORY_UNAVAILABLE")
			assertHTTP(t, rb, 200, "")
			if bytes.Contains(ra.body, []byte("injected")) {
				t.Fatal("SQL details leaked to HTTP")
			}
			assertRaceState(t, d, 1, 1, 0, 2, 1, 1)
			// Failed key must not be left committed or keep locks after rollback.
			var failed int
			if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM inventory_commands WHERE request_key='rollback-a'`).Scan(&failed); err != nil || failed != 0 {
				t.Fatalf("failed command survived rollback: %d %v", failed, err)
			}
			retry := post(a, "/api/v1/inventory/reserve", "rollback-a", reservations.ReserveRequest{SKU: raceSKU, OrderID: orderA, Quantity: 1})
			assertHTTP(t, retry, 409, "INSUFFICIENT_STOCK")
			var hold reservations.Reservation
			if err := json.Unmarshal(rb.body, &hold); err != nil {
				t.Fatal(err)
			}
			sold := post(b, "/api/v1/inventory/sell", "sell-winner", reservations.ConfirmRequest{ReservationID: hold.ID})
			assertHTTP(t, sold, 200, "")
			assertRaceState(t, d, 0, 0, 0, 3, 1, 2)
			t.Logf("ROLLBACK deferred_commit=%t pid_a=%d pid_b=%d observed_b_waits_for_a=true status_a=503 status_b=200 failed_key_absent=true final_h=0 final_r=0 final_ats=0", atCommit, a.pid, b.pid)
		})
	}
}
