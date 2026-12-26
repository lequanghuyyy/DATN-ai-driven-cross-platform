package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

var monitorEnd = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

func ms(v int64) *int64 { return &v }

func attempt(minutesBeforeEnd float64, status string, no int, latency *int64) attemptRow {
	return attemptRow{No: no, Status: status, FinishedAt: monitorEnd.Add(-time.Duration(minutesBeforeEnd * float64(time.Minute))), LatencyMs: latency}
}

func last(windows []SyncWindow) SyncWindow { return windows[len(windows)-1] }

func TestWindowRatesLatencyAndRetryShare(t *testing.T) {
	attempts := []attemptRow{
		attempt(0.9, "succeeded", 1, ms(100)), attempt(0.8, "succeeded", 1, ms(200)), attempt(0.7, "succeeded", 1, ms(300)),
		attempt(0.6, "succeeded", 2, ms(400)), attempt(0.5, "succeeded", 1, ms(500)),
		attempt(0.4, "failed", 1, nil), attempt(0.3, "superseded", 1, nil),
		attempt(0.2, "dead", 3, nil), attempt(0.1, "failed", 2, nil),
	}
	w := last(BuildSyncWindows(attempts, nil, nil, monitorEnd, 3))
	f := w.Features
	if !w.Active {
		t.Fatal("a window with attempts must be active")
	}
	if f.FailRate != 3.0/8 || f.SkipRate != 1.0/9 || f.RetryShare != 3.0/9 {
		t.Errorf("rates = fail %v skip %v retry %v", f.FailRate, f.SkipRate, f.RetryShare)
	}
	if f.LatMeanMs == nil || *f.LatMeanMs != 300 || f.LatP95Ms == nil || *f.LatP95Ms != 480 {
		t.Errorf("latency mean/p95 = %v / %v, want 300 / 480 (interpolated as numpy does)", *f.LatMeanMs, *f.LatP95Ms)
	}
}

func TestWindowWithoutASuccessHasNoLatencyNotZero(t *testing.T) {
	w := last(BuildSyncWindows([]attemptRow{attempt(0.5, "failed", 1, nil)}, nil, nil, monitorEnd, 1))
	if w.Features.LatMeanMs != nil || w.Features.LatP95Ms != nil {
		t.Fatalf("latency must be absent, not 0, when nothing succeeded: %v %v", w.Features.LatMeanMs, w.Features.LatP95Ms)
	}
}

func TestFailStreakCrossesWindowsAndStepsOverSupersededUntilASuccess(t *testing.T) {
	attempts := []attemptRow{
		attempt(10, "succeeded", 1, ms(100)),
		attempt(5, "failed", 1, nil), attempt(4, "superseded", 1, nil), attempt(3, "dead", 2, nil), attempt(2.5, "failed", 3, nil),
	}
	windows := BuildSyncWindows(attempts, nil, nil, monitorEnd, 8) // the first window ends 7 minutes before monitorEnd
	if got := last(windows).Features.FailStreak; got != 3 {
		t.Fatalf("streak = %v, want 3 (superseded is skipped, the success at -10 min stops it)", got)
	}
	if got := windows[0].Features.FailStreak; got != 0 {
		t.Fatalf("at 7 minutes before the end only the success has happened, streak = %v", got)
	}
}

func TestRatesAndLatencyCoverFiveWindowsButNotTheSixth(t *testing.T) {
	f := last(BuildSyncWindows([]attemptRow{
		attempt(5.5, "failed", 1, nil), attempt(4.5, "succeeded", 1, ms(100)), attempt(0.5, "succeeded", 1, ms(300)),
	}, nil, nil, monitorEnd, 1)).Features
	if f.FailRate != 0 || f.FailStreak != 0 || f.LatMeanMs == nil || *f.LatMeanMs != 200 {
		t.Fatalf("features = %+v, want the two successes of the last five minutes only", f)
	}
}

func TestStalenessIsTheTimeWorkWaitsWithoutASuccess(t *testing.T) {
	at := func(minutes float64) time.Time { return monitorEnd.Add(-time.Duration(minutes * float64(time.Minute))) }
	job := func(queued, finished float64) jobRow {
		j := jobRow{QueuedAt: at(queued)}
		if finished > 0 {
			f := at(finished)
			j.FinishedAt = &f
		}
		return j
	}
	stale := func(attempts []attemptRow, jobs ...jobRow) float64 {
		return last(BuildSyncWindows(attempts, jobs, nil, monitorEnd, 1)).Features.StalenessS
	}
	success := []attemptRow{attempt(5, "succeeded", 1, ms(100))}
	// A quiet shop sells once in a while. Everything was delivered, so the channel is up to date, not stuck.
	if got := stale(success, job(5.1, 5)); got != syncCycle.Seconds() {
		t.Errorf("nothing waiting: staleness = %v, want %v", got, syncCycle.Seconds())
	}
	if got := stale(success, job(2, 0)); got != 120 {
		t.Errorf("a job waiting for two minutes: staleness = %v, want 120", got)
	}
	if got := stale(success, job(20, 0)); got != 300 {
		t.Errorf("last success five minutes ago while older work waits: staleness = %v, want 300", got)
	}
	// The queue never emptied since the oldest of three overlapping jobs.
	if got := stale(nil, job(9, 6), job(7, 2), job(3, 0)); got != 540 {
		t.Errorf("overlapping work: staleness = %v, want 540", got)
	}
	if got := stale(nil, job(500, 0)); got != syncMaxSeconds {
		t.Errorf("staleness 500 min = %v, want cap %v", got, syncMaxSeconds)
	}
}

func TestQueueDepthAndAgeCountOnlyJobsStillWaitingAtTheWindowEnd(t *testing.T) {
	at := func(minutes float64) time.Time { return monitorEnd.Add(-time.Duration(minutes * float64(time.Minute))) }
	started, finished := at(1), at(0.5)
	jobs := []jobRow{
		{QueuedAt: at(5)},                      // waiting 5 min
		{QueuedAt: at(3)},                      // waiting 3 min
		{QueuedAt: at(2), StartedAt: &started}, // running, not waiting
		{QueuedAt: at(4), StartedAt: &started, FinishedAt: &finished}, // finished before the end
		{QueuedAt: monitorEnd.Add(time.Minute)},                       // queued after the end
	}
	f := last(BuildSyncWindows(nil, jobs, nil, monitorEnd, 1)).Features
	if f.PendingDepth != 3 || f.QueueAgeS != 300 {
		t.Fatalf("pending=%v queue_age=%v, want 3 jobs and the oldest waiting 300 s", f.PendingDepth, f.QueueAgeS)
	}
}

func TestMismatchRateComesFromReconciliationAndIdleWindowsAreNotScored(t *testing.T) {
	recon := []reconRow{
		{Status: "in_sync", FinishedAt: monitorEnd.Add(-10 * time.Second)}, {Status: "channel_drift", FinishedAt: monitorEnd.Add(-20 * time.Second)},
		{Status: "delivery_failed", FinishedAt: monitorEnd.Add(-30 * time.Second)}, {Status: "recovered", FinishedAt: monitorEnd.Add(-40 * time.Second)},
	}
	windows := BuildSyncWindows(nil, nil, recon, monitorEnd, 5)
	if got := last(windows).Features.MismatchRate; got != 0.5 {
		t.Errorf("mismatch rate = %v, want 0.5", got)
	}
	for i, w := range windows {
		if w.Active {
			t.Errorf("window %d has no attempts and nothing waiting; it must be idle (reconciliation alone does not make a window active)", i)
		}
	}
}

func monitorServer(t *testing.T, status int, body func(n int) any, seen *[]int) *SyncMonitor {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Channel string           `json:"channel"`
			Windows []map[string]any `json:"windows"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if seen != nil {
			*seen = append(*seen, len(req.Windows))
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body(len(req.Windows)))
	}))
	t.Cleanup(server.Close)
	return &SyncMonitor{BaseURL: server.URL, Client: server.Client()}
}

func okScores(n int) any {
	results := make([]map[string]any, n)
	for i := range results {
		results[i] = map[string]any{"score": 0.4, "over_threshold": false, "alarm": false, "explanation": []any{}}
	}
	return map[string]any{"model": "octoflow-sync-health", "version": "v", "threshold": 0.68, "simulated_training_data": true, "scores_are_probabilities": false, "results": results}
}

func TestSyncMonitorClientParsesAndValidatesTheAnswer(t *testing.T) {
	monitor := monitorServer(t, 200, okScores, nil)
	windows := []SyncWindow{{End: monitorEnd, Active: true}, {End: monitorEnd.Add(time.Minute), Active: true}}
	got, err := monitor.Score(context.Background(), "shop-a", windows)
	if err != nil || len(got.Results) != 2 || got.Threshold != 0.68 || !got.SimulatedTrainingData {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	short := monitorServer(t, 200, func(int) any { return okScores(1) }, nil)
	if _, err := short.Score(context.Background(), "x", windows); !errors.Is(err, ErrInvalidResponse) {
		t.Errorf("a result count that does not match the windows must be invalid, got %v", err)
	}
	down := monitorServer(t, 503, func(int) any { return map[string]any{} }, nil)
	if _, err := down.Score(context.Background(), "x", windows); !errors.Is(err, ErrProviderFailed) {
		t.Errorf("HTTP 503 = %v", err)
	}
	var none *SyncMonitor
	if _, err := none.Score(context.Background(), "x", windows); !errors.Is(err, ErrProviderUnavailable) {
		t.Errorf("nil monitor = %v", err)
	}
}
