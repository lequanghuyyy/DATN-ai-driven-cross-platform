//go:build integration

package ai

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func channel(t *testing.T, d *testdb.Database, code string) string {
	t.Helper()
	var id string
	err := d.Pool.QueryRow(context.Background(), `
WITH s AS (INSERT INTO shops (name) VALUES ('shop ' || $1::text) RETURNING id)
INSERT INTO channels (shop_id, code, name, type, environment, status) SELECT s.id, $1, 'channel ' || $1::text, 'simulator', 'simulated', 'connected' FROM s RETURNING id::text`, code).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// delivered inserts one finished push job of the channel with one attempt, `minutesAgo` before flowNow.
func delivered(t *testing.T, d *testdb.Database, channelID string, minutesAgo float64, status string, latencyMs int) {
	t.Helper()
	finished := flowNow.Add(-time.Duration(minutesAgo * float64(time.Minute)))
	started := finished.Add(-time.Duration(latencyMs) * time.Millisecond)
	queued := started.Add(-2 * time.Second)
	_, err := d.Pool.Exec(context.Background(), `
WITH j AS (
  INSERT INTO sync_jobs (channel_id, kind, status, attempts, latency_ms, queued_at, started_at, finished_at, last_error)
  VALUES ($1::uuid, 'full_sync', $2::text, 1, CASE WHEN $2::text = 'succeeded' THEN $3::bigint END, $4, $5, $6, CASE WHEN $2::text = 'succeeded' THEN NULL ELSE 'boom' END) RETURNING id)
INSERT INTO sync_job_attempts (job_id, attempt_no, status, error, started_at, finished_at)
SELECT j.id, 1, $2::text, CASE WHEN $2::text = 'succeeded' THEN NULL ELSE 'boom' END, $5, $6 FROM j`,
		channelID, status, latencyMs, queued, started, finished)
	if err != nil {
		t.Fatal(err)
	}
}

func TestSyncHealthScoresOnlyActiveWindowsAndReportsIdleChannelsWithoutCallingTheMonitor(t *testing.T) {
	d := fixture(t)
	busy := channel(t, d, "shop-a")
	channel(t, d, "shop-b") // no traffic at all
	for _, m := range []float64{3.5, 3.4, 2.5, 1.5, 0.4} {
		delivered(t, d, busy, m, "failed", 800)
	}
	var seen []int
	monitor := monitorServer(t, 200, func(n int) any {
		results := make([]map[string]any, n)
		for i := range results {
			results[i] = map[string]any{"score": 0.9, "over_threshold": true, "alarm": i == n-1, "explanation": []any{map[string]any{"feature": "fail_rate", "value": 1.0, "robust_z": 9.0}}}
		}
		return map[string]any{"model": "octoflow-sync-health", "version": "v", "threshold": 0.68, "simulated_training_data": true, "results": results}
	}, &seen)
	report, err := service(d, nil).WithSyncMonitor(monitor).SyncHealth(context.Background(), 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if !report.Ready || report.Model != "octoflow-sync-health" || !report.Simulated || report.Threshold != 0.68 || len(report.Channels) != 2 {
		t.Fatalf("report = %+v", report)
	}
	a, b := report.Channels[0], report.Channels[1]
	if a.Code != "shop-a" || b.Code != "shop-b" {
		t.Fatalf("channels = %s, %s", a.Code, b.Code)
	}
	if a.ActiveWindows != 4 || a.IdleWindows != 6 || len(a.Series) != 4 || a.Status != "alarm" || a.Latest == nil || !a.Latest.Alarm || a.PeakScore != 0.9 {
		t.Fatalf("busy channel = %+v", a)
	}
	if b.Status != "idle" || b.ActiveWindows != 0 || b.IdleWindows != 10 || len(b.Series) != 0 || b.Latest != nil {
		t.Fatalf("quiet channel must be idle and unscored: %+v", b)
	}
	if len(seen) != 1 || seen[0] != 4 {
		t.Fatalf("monitor calls = %v, want exactly one call carrying the 4 active windows", seen)
	}
	if len(a.Latest.Explanation) != 1 || a.Latest.Explanation[0].Feature != "fail_rate" {
		t.Fatalf("explanation lost: %+v", a.Latest.Explanation)
	}
}

func TestSyncHealthWithoutAMonitorSaysSoAndFailuresAreErrors(t *testing.T) {
	d := fixture(t)
	busy := channel(t, d, "shop-a")
	delivered(t, d, busy, 0.5, "succeeded", 300)
	report, err := service(d, nil).SyncHealth(context.Background(), 10, "")
	if err != nil || report.Ready || report.Reason != "no_sync_monitor_configured" || len(report.Channels) != 0 {
		t.Fatalf("no monitor: report=%+v err=%v", report, err)
	}
	down := monitorServer(t, 503, func(int) any { return map[string]any{} }, nil)
	if _, err := service(d, nil).WithSyncMonitor(down).SyncHealth(context.Background(), 10, ""); !errors.Is(err, ErrProviderFailed) {
		t.Fatalf("a monitor outage must be an error, not an all-clear: %v", err)
	}
	for _, minutes := range []int{4, 241, -1} {
		if _, err := service(d, nil).WithSyncMonitor(down).SyncHealth(context.Background(), minutes, ""); !errors.Is(err, ErrValidation) {
			t.Errorf("minutes=%d accepted", minutes)
		}
	}
}

func TestSyncHealthHealthyTrafficIsOkAndDoesNotTouchSyncState(t *testing.T) {
	d := fixture(t)
	busy := channel(t, d, "shop-a")
	for _, m := range []float64{2.5, 1.5, 0.5} {
		delivered(t, d, busy, m, "succeeded", 300)
	}
	var before, after int
	count := `SELECT (SELECT count(*) FROM sync_jobs) + (SELECT count(*) FROM sync_job_attempts) + (SELECT count(*) FROM sync_events)`
	_ = d.Pool.QueryRow(context.Background(), count).Scan(&before)
	monitor := monitorServer(t, 200, okScores, nil)
	report, err := service(d, nil).WithSyncMonitor(monitor).SyncHealth(context.Background(), 10, "shop-a")
	if err != nil || len(report.Channels) != 1 || report.Channels[0].Status != "ok" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	_ = d.Pool.QueryRow(context.Background(), count).Scan(&after)
	if before != after {
		t.Fatal("reading sync health changed sync rows: the monitor must be read-only")
	}
}

func TestSyncHealthAlarmsOnlyForTwoBadMinutesInARow(t *testing.T) {
	d := fixture(t)
	busy := channel(t, d, "shop-a")
	for _, m := range []float64{6.5, 0.5} {
		delivered(t, d, busy, m, "failed", 800)
	}
	// The service sees two neighbours in its list and alarms on the second, but six quiet minutes lie between them.
	monitor := monitorServer(t, 200, func(n int) any {
		results := make([]map[string]any, n)
		for i := range results {
			results[i] = map[string]any{"score": 0.9, "over_threshold": true, "alarm": i > 0, "explanation": []any{}}
		}
		return map[string]any{"model": "octoflow-sync-health", "version": "v", "threshold": 0.68, "simulated_training_data": true, "results": results}
	}, nil)
	report, err := service(d, nil).WithSyncMonitor(monitor).SyncHealth(context.Background(), 10, "shop-a")
	if err != nil {
		t.Fatal(err)
	}
	if c := report.Channels[0]; len(c.Series) != 2 || c.Status != "watch" || c.Latest.Alarm {
		t.Fatalf("channel = %+v, want two scored minutes and no alarm", c)
	}
}
