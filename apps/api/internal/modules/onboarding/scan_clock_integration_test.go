//go:build integration

package onboarding

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func orderDBTime(t *testing.T, f *sessionFixture) time.Time {
	t.Helper()
	at, err := NewOrderIntake(f.db.Pool).ObservationTime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// Shadow only this fixture's SQL clock, never the host/container system clock.
// Explicit pg_catalog references in the function prevent recursive resolution.
func skewScanDBClock(t *testing.T, f *sessionFixture, seconds int) {
	t.Helper()
	schema := pgx.Identifier{f.db.Schema}.Sanitize()
	mustSessionSQL(t, f.db.Pool, fmt.Sprintf(`CREATE FUNCTION %s.clock_timestamp() RETURNS timestamptz LANGUAGE sql VOLATILE AS $$ SELECT pg_catalog.clock_timestamp()+interval '%d seconds' $$`, schema, seconds))
	cfg := f.db.Pool.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",pg_catalog"
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f.db.Pool = pool
	f.s = NewScanSessionService(pool)
	delta := orderDBTime(t, f).Sub(time.Now()).Seconds()
	if seconds > 0 && delta < 1 || seconds < 0 && delta > -1 {
		t.Fatalf("clock skew not active: %f", delta)
	}
	t.Logf("DB minus host seconds: %.3f", delta)
}

func TestScanR6DatabaseObservationClock(t *testing.T) {
	for _, offset := range []int{-2, 2} {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("db%+d/late%t", offset, late), func(t *testing.T) {
				f := newSessionFixture(t)
				skewScanDBClock(t, f, offset)
				ctx := context.Background()
				session := f.create(t, f.woo)
				// Queue defaults predate the shadow clock; make this authored job due.
				mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET available_at=clock_timestamp() WHERE session_id=$1::uuid`, session.ID)
				reader := &fakeNativeScan{f: f, t: t}
				c, w := runScanWorker(t, f, reader)
				// Fast empty source plus a delivery after the final read and before staging.
				scanRunPages(t, w, 4)
				l := f.claim(t)
				final, err := c.ReadPage(ctx, l)
				if err != nil {
					t.Fatal(err)
				}
				if final.orderCapture == nil {
					t.Fatal("missing sealed capture")
				}
				if late {
					d := authoredOrder(f, f.woo, "clock-late")
					if _, err = c.Intake.Receive(ctx, d); err != nil {
						t.Fatal(err)
					}
					if err = f.s.CompletePage(ctx, l, final); err == nil {
						t.Fatal("late delivery accepted stale final page")
					}
					if _, err = c.Intake.FinishCatchup(ctx, f.admin, session.ID, l.ScopeID, final.orderCapture.Revision, true); !errors.Is(err, ErrSessionStale) {
						t.Fatalf("stale ack: %v", err)
					}
					if err = f.s.FailSourceLease(ctx, l, "NEW_EVENTS_REQUIRE_CATCHUP", true); err != nil {
						t.Fatal(err)
					}
					mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_jobs SET available_at=clock_timestamp() WHERE id=$1::uuid`, l.JobID)
					scanTicks(t, w, 12)
				} else if err = f.s.CompletePage(ctx, l, final); err != nil {
					t.Fatal(err)
				}
				result, err := f.s.Snapshots(ctx, f.admin, f.shop, session.ID, l.ScopeID, "", 100)
				capture, ce := c.Intake.CaptureStatus(ctx, f.admin, session.ID, l.ScopeID)
				if err != nil || ce != nil || result.Status != "COMPLETE" || !result.OrdersReady || !capture.LatestRefetched || capture.TakeoverEligible {
					t.Fatalf("clock scan: %v %v %#v %#v", err, ce, result, capture)
				}
				if late && (capture.Cycle < 2 || reader.details != 1) {
					t.Fatalf("late event not refetched: %#v details=%d", capture, reader.details)
				}
				// Neither source coverage nor an obsolete observation can attest a new cycle.
				capture, err = c.Intake.BeginCapture(ctx, f.admin, session.ID, l.ScopeID)
				if err != nil {
					t.Fatal(err)
				}
				for _, at := range []time.Time{{}, capture.ReadStartedAt.Add(-time.Second), orderDBTime(t, f).Add(6 * time.Minute)} {
					if _, err = c.Intake.CatchupPage(ctx, f.admin, session.ID, l.ScopeID, OrderCatchupPage{ExpectedRevision: capture.Revision, Done: true, ObservedAt: at}); !errors.Is(err, ErrSessionInvalid) {
						t.Fatalf("invalid observation accepted: %v", err)
					}
				}
			})
		}
	}
}

type wrongClockCoverage struct{ NativeReader }

func (r wrongClockCoverage) ReadOrders(ctx context.Context, scope ReadScope, p PageRequest) (OrderReadPage, error) {
	page, err := r.NativeReader.ReadOrders(ctx, scope, p)
	page.CoveredTo = page.CoveredTo.Add(time.Second)
	return page, err
}

func TestScanR6ClockDoesNotInventSourceCoverage(t *testing.T) {
	f := newSessionFixture(t)
	skewScanDBClock(t, f, 2)
	session := f.create(t, f.woo)
	reader := &fakeNativeScan{f: f, t: t}
	c, w := runScanWorker(t, f, reader)
	c.Readers["woocommerce"] = wrongClockCoverage{reader}
	scanTicks(t, w, 8)
	result, err := f.s.Snapshots(context.Background(), f.admin, f.shop, session.ID, session.Scopes[0].ID, "", 100)
	var reason string
	if e := f.db.Pool.QueryRow(context.Background(), `SELECT safe_error_code FROM onboarding_jobs WHERE session_id=$1::uuid`, session.ID).Scan(&reason); e != nil {
		t.Fatal(e)
	}
	if err != nil || result.Status != "PARTIAL" || result.OrdersReady || reason != "ORDERS_COVERAGE_INCOMPLETE" {
		t.Fatalf("wrong source coverage: %v %#v %s", err, result, reason)
	}
}
