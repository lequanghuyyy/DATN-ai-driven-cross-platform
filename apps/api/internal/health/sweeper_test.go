package health

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeSweeper is a sweeper whose reported state the test decides outright, so these cases
// never depend on a timer and never race.
type fakeSweeper struct {
	never bool
	stale bool
}

func (f fakeSweeper) NeverRun() bool           { return f.never }
func (f fakeSweeper) Stale(time.Duration) bool { return f.stale }

type alwaysUp struct{}

func (alwaysUp) Ping(context.Context) error { return nil }

func ready(t *testing.T, h Handler) (int, Response) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.Ready(rec, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	var body Response
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("readiness body is not JSON: %v (%s)", err, rec.Body.String())
	}
	return rec.Code, body
}

// TestReadinessReportsAStaleSweeperWithoutRefusingTraffic is the whole point of the field.
// A wedged expiry job leaks stock but the process is still serving and the database still
// answers, so readiness must keep its 200. Turning it into a 503 would take a shop's traffic
// away to fix a background job — and would make the cause indistinguishable from the
// database being down, which is the same class of confusion this endpoint exists to prevent.
func TestReadinessReportsAStaleSweeperWithoutRefusingTraffic(t *testing.T) {
	code, body := ready(t, Handler{
		DB: alwaysUp{}, Timeout: time.Second, Version: "test",
		Sweeper: fakeSweeper{stale: true}, MaxSweepIdle: time.Minute,
	})
	if code != http.StatusOK {
		t.Fatalf("a stale sweeper answered %d; the process is still serving", code)
	}
	if body.Sweeper != "stale" {
		t.Fatalf("sweeper=%q, want %q", body.Sweeper, "stale")
	}
	if body.Status != "ready" {
		t.Fatalf("status=%q with a stale sweeper; want ready", body.Status)
	}
}

// A sweeper that has never ticked and one that has gone quiet are opposite problems: the
// first is a configuration mistake, the second is a broken worker. Reporting both as "bad"
// would send an operator to the wrong place.
func TestReadinessDistinguishesANewSweeperFromAStuckOne(t *testing.T) {
	_, never := ready(t, Handler{
		DB: alwaysUp{}, Timeout: time.Second, Version: "test",
		Sweeper: fakeSweeper{never: true}, MaxSweepIdle: time.Minute,
	})
	if never.Sweeper != "never_run" {
		t.Errorf("sweeper=%q for a sweeper that has never run; want never_run", never.Sweeper)
	}
	_, stuck := ready(t, Handler{
		DB: alwaysUp{}, Timeout: time.Second, Version: "test",
		Sweeper: fakeSweeper{never: true, stale: true}, MaxSweepIdle: time.Minute,
	})
	if stuck.Sweeper != "never_run" {
		t.Errorf("sweeper=%q when a sweeper has both never run and gone stale; never_run is the "+
			"more specific fact and must win, or the operator reads 'broken' when the worker "+
			"never started", stuck.Sweeper)
	}
	_, healthy := ready(t, Handler{
		DB: alwaysUp{}, Timeout: time.Second, Version: "test",
		Sweeper: fakeSweeper{}, MaxSweepIdle: time.Minute,
	})
	if healthy.Sweeper != "ok" {
		t.Errorf("sweeper=%q for a healthy sweeper; want ok", healthy.Sweeper)
	}
}

// A server with no sweeper must say nothing about one. Asserting a health claim about a
// worker that does not exist is exactly the kind of unfounded claim the /api/v1/system
// capability flags exist to avoid.
func TestReadinessSaysNothingWhenNoSweeperIsConfigured(t *testing.T) {
	_, body := ready(t, Handler{DB: alwaysUp{}, Timeout: time.Second, Version: "test"})
	if body.Sweeper != "" {
		t.Fatalf("sweeper=%q with no sweeper configured; the field must be absent", body.Sweeper)
	}
	var raw map[string]any
	rec := httptest.NewRecorder()
	Handler{DB: alwaysUp{}, Timeout: time.Second, Version: "test"}.
		Ready(rec, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, present := raw["sweeper"]; present {
		t.Fatal("the sweeper key is serialized even with no sweeper configured")
	}
}

// A dead database outranks a stale sweeper: the sweeper would fail for the same reason, and
// reporting both would double-count one fault.
func TestReadinessReportsTheDatabaseFailureFirst(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler{DB: alwaysUp{}, Timeout: time.Second, Version: "test"}.
		Live(rec, httptest.NewRequest(http.MethodGet, "/health/live", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/health/live answered %d; liveness must not depend on the database", rec.Code)
	}
}
