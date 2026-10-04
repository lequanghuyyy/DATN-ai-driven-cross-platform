package reservations

import (
	"errors"
	"testing"
	"time"
)

// TestAnUntouchedMonitorReportsNeverRunRatherThanStale separates the two states a caller has
// to act on differently. Both look like "readiness says bad" without this distinction, and
// they have opposite causes: no sweeper running at all, versus a sweeper that started and
// then stopped reporting.
func TestAnUntouchedMonitorReportsNeverRunRatherThanStale(t *testing.T) {
	h := NewSweepHealth()
	s := h.Snapshot(time.Nanosecond)
	if !s.NeverRun {
		t.Fatal("a monitor nobody has observed must report NeverRun")
	}
	if s.Stale {
		t.Fatal("a monitor that never ran is not stale; it is absent")
	}
	if !h.NeverRun() {
		t.Error("NeverRun() disagrees with Snapshot().NeverRun")
	}
}

// The monitor's job is to catch a sweeper that is failing silently, so a failure has to be
// recorded as something a reader can see — and a later success has to clear the error, or
// the report would keep naming a fault that was fixed.
func TestAFailedSweepIsVisibleAndASuccessClearsIt(t *testing.T) {
	h := NewSweepHealth()
	h.Observe(0, errors.New("connection refused"))
	s := h.Snapshot(time.Hour)
	if s.Failures != 1 {
		t.Errorf("failures=%d after one failed sweep, want 1", s.Failures)
	}
	if s.LastError != "connection refused" {
		t.Errorf("last_error=%q, want the failure to be readable", s.LastError)
	}
	if s.NeverRun {
		t.Error("a sweep that ran and failed has run; NeverRun must not mask the failure")
	}

	h.Observe(3, nil)
	s = h.Snapshot(time.Hour)
	if s.Failures != 1 {
		t.Errorf("failures=%d after a later success; the historical count must not be reset", s.Failures)
	}
	if s.LastError != "" {
		t.Errorf("last_error=%q after a successful sweep; the current fault is over", s.LastError)
	}
	if s.ReleasedTotal != 3 {
		t.Errorf("released_total=%d, want 3", s.ReleasedTotal)
	}
	if s.Runs != 2 {
		t.Errorf("runs=%d, want 2", s.Runs)
	}
}

// Staleness is measured against the caller's threshold, not a constant. A sweeper configured
// at five minutes is not broken because it has been quiet for forty seconds.
//
// The old-sweep case sets lastRun directly rather than waiting. time.Now() has coarser
// granularity than a single comparison on some platforms — Windows reports 100ns ticks but a
// sub-tick delta can measure as zero — so a test that sweeps and immediately asserts
// "older than a nanosecond" fails at random. Backdating the timestamp is the honest way to
// construct a sweep that happened long ago.
func TestStalenessUsesTheCallerThreshold(t *testing.T) {
	h := NewSweepHealth()
	h.Observe(0, nil)
	if h.Stale(time.Hour) {
		t.Error("a sweep one instant old was reported stale against an hour")
	}
	// Zero means the caller has not chosen a threshold, which is not the same as
	// "everything is stale".
	if h.Stale(0) {
		t.Error("a zero threshold must disable the check rather than report every sweep as stale")
	}
	h.mu.Lock()
	h.lastRun = time.Now().Add(-time.Hour)
	h.mu.Unlock()
	if !h.Stale(time.Minute) {
		t.Error("a sweep from an hour ago was not stale against a minute threshold")
	}
}

// A failing worker is the case this exists for. If lastRun refreshed on failure, a sweeper
// erroring on every tick would look permanently healthy to a staleness check — which is
// exactly the silent failure that motivated the monitor.
func TestAFailingSweeperGoesStaleEvenWhileItKeepsTrying(t *testing.T) {
	h := NewSweepHealth()
	// Five consecutive failures, the shape of a worker wedged on a database that is refusing
	// connections. It has run — so NeverRun is false — but it has never done its job.
	for i := 0; i < 5; i++ {
		h.Observe(0, errors.New("connection refused"))
	}
	if h.NeverRun() {
		t.Error("five sweeps have run; NeverRun would hide the failure behind 'no sweeper'")
	}
	h.mu.Lock()
	lastRun := h.lastRun
	h.mu.Unlock()
	if !lastRun.IsZero() {
		t.Error("a sweep that failed refreshed lastRun; a worker stuck failing would then " +
			"report itself as recently alive forever")
	}
	if !h.Stale(time.Hour) {
		t.Error("a sweeper that has never succeeded is stale, however many times it has tried")
	}
	// The snapshot must name the fault too, not just go stale. "stale" says something is
	// wrong; the error is what tells an operator where to look.
	if s := h.Snapshot(time.Hour); s.Failures != 5 || s.LastError == "" {
		t.Errorf("failures=%d last_error=%q; a wedged worker has to be diagnosable from here",
			s.Failures, s.LastError)
	}
}

// A nil monitor is what a server that never configured a sweeper holds. It must not panic
// when readiness asks it a question — that would turn a missing background job into a crash
// on every health probe.
func TestANilMonitorAnswersWithoutPanicking(t *testing.T) {
	var h *SweepHealth
	h.Observe(1, nil) // must not panic
	if !h.NeverRun() {
		t.Error("a nil monitor should report that it has never run")
	}
	if h.Stale(time.Nanosecond) {
		t.Error("a nil monitor is not stale; it does not exist")
	}
	if s := h.Snapshot(time.Hour); !s.NeverRun {
		t.Error("a nil monitor's snapshot should report NeverRun")
	}
}
