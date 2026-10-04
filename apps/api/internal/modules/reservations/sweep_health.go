package reservations

import (
	"sync"
	"time"
)

// SweepHealth is what a running sweeper reports about itself, so a failing background job can
// be observed from outside the process.
//
// Without it, a sweeper that has been erroring on every tick for a week is indistinguishable
// from one that has been releasing holds correctly. The failure is not self-announcing:
// Sweep returns an error, the callback in cmd/server logs it, and then the loop immediately
// tries again. Nothing accumulates, nothing escalates, and /health/ready stays green because
// the pool still answers Ping. The stock keeps leaking, silently, which is exactly the
// failure mode Sweeper exists to prevent.
//
// The report is in-memory on purpose. Persisting it would mean a migration and a table for a
// value nothing reads, and the process restarting is the honest signal that the in-memory
// counter is gone: after a restart nobody has swept yet, and Stale() reports that.
type SweepHealth struct {
	mu sync.Mutex

	started   bool
	startedAt time.Time
	lastRun   time.Time
	lastError string
	runs      uint64
	failures  uint64
	released  uint64
}

// NewSweepHealth returns a monitor. It is usable before the first tick: NeverRun() is true,
// which is what a readiness check should report for a sweeper that has not had its turn yet.
func NewSweepHealth() *SweepHealth {
	return &SweepHealth{}
}

// Observe records the outcome of one sweep. It is called from the sweeper's own goroutine,
// so it must not block on the sweep it is reporting.
func (h *SweepHealth) Observe(released int, err error) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.started = true
	h.runs++
	if err != nil {
		h.failures++
		h.lastError = err.Error()
		// lastRun is deliberately NOT refreshed here. It answers "when did this worker last
		// do its job successfully", and a sweep that failed did not do it. Refreshing it on
		// failure would let a worker that has errored on every tick for a week report itself
		// as recently alive, which is the exact case this monitor was added to catch.
		return
	}
	h.lastRun = time.Now()
	h.lastError = ""
	if released > 0 {
		h.released += uint64(released)
	}
}

// Snapshot is a consistent copy of the monitor's state, safe to serialize.
type Snapshot struct {
	Runs          uint64    `json:"runs"`
	Failures      uint64    `json:"failures"`
	ReleasedTotal uint64    `json:"released_total"`
	LastRun       time.Time `json:"last_run,omitempty"`
	NeverRun      bool      `json:"never_run"`
	Stale         bool      `json:"stale"`
	LastError     string    `json:"last_error,omitempty"`
}

// Snapshot returns the current state.
//
// Stale is computed here rather than stored, so the answer cannot be left behind as true
// after the sweeper recovers. Staleness is measured against max, not against the configured
// interval: the caller decides what counts as late, because a sweeper configured at 15
// seconds is not broken at 40 seconds of silence while one configured at 5 minutes is.
func (h *SweepHealth) Snapshot(staleAfter time.Duration) Snapshot {
	if h == nil {
		return Snapshot{NeverRun: true}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := Snapshot{
		Runs:          h.runs,
		Failures:      h.failures,
		ReleasedTotal: h.released,
		LastRun:       h.lastRun,
		NeverRun:      !h.started,
		LastError:     h.lastError,
	}
	if !h.started {
		// Never run and stale are different facts. A monitor that has never ticked is
		// reported as NeverRun so a caller can tell "no sweeper here" from "the sweeper is
		// wedged", which are opposite problems with opposite fixes.
		return s
	}
	if staleAfter > 0 {
		s.Stale = time.Since(h.lastRun) > staleAfter
	}
	return s
}

// NeverRun satisfies health.Sweeper. Safe on a nil receiver so a server that never built a
// monitor can still pass it around.
func (h *SweepHealth) NeverRun() bool { return h.Snapshot(0).NeverRun }

// Stale satisfies health.Sweeper. A maxIdle of zero disables the check rather than declaring
// everything stale, so a caller that has not decided on a threshold gets no opinion instead
// of a false alarm on every probe.
func (h *SweepHealth) Stale(maxIdle time.Duration) bool {
	if maxIdle <= 0 {
		return false
	}
	return h.Snapshot(maxIdle).Stale
}
