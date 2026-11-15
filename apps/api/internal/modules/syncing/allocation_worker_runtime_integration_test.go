//go:build integration

package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

const (
	allocationRuntimeBenchmarkInterval         = 100 * time.Millisecond
	allocationRuntimeBenchmarkRecoveryInterval = 2 * time.Second
)

type allocationRuntimeSample struct {
	Sample               int     `json:"sample"`
	CommitToDiscoveredMS float64 `json:"commit_to_projected_ms"`
	CommitToApplyingMS   float64 `json:"commit_to_applying_ms"`
	CommitToVerifiedMS   float64 `json:"commit_to_final_verification_ms"`
	Queries              int64   `json:"queries"`
	QueryMS              float64 `json:"query_ms"`
	BufferHits           int64   `json:"database_buffer_hits_delta"`
	BufferReads          int64   `json:"database_buffer_reads_delta"`
	PlansCreated         int     `json:"plans_created"`
	PlansSuperseded      int     `json:"plans_superseded"`
	RemoteWrites         int     `json:"remote_writes"`
	RetryAttempts        int64   `json:"retry_attempts"`
}

type allocationRuntimeModeReport struct {
	Mode                    string                    `json:"mode"`
	Samples                 int                       `json:"samples"`
	WorkerInterval          string                    `json:"worker_interval"`
	IdleWindowMS            float64                   `json:"idle_window_ms"`
	IdleQueries             int64                     `json:"idle_queries"`
	IdleQueriesPerMinute    float64                   `json:"idle_queries_per_minute"`
	IdleBufferHits          int64                     `json:"idle_database_buffer_hits_delta"`
	IdleBufferReads         int64                     `json:"idle_database_buffer_reads_delta"`
	ProjectLatency          allocationPerfStat        `json:"commit_to_projected_ms"`
	ApplyingLatency         allocationPerfStat        `json:"commit_to_applying_ms"`
	VerificationLatency     allocationPerfStat        `json:"commit_to_final_verification_ms"`
	SamplesRaw              []allocationRuntimeSample `json:"samples_raw"`
	MissingEventPath        string                    `json:"missing_event_path"`
	MissingEventPlanMS      float64                   `json:"missing_event_to_projected_ms"`
	MissingEventQueries     int64                     `json:"missing_event_queries"`
	MissingEventBufferHits  int64                     `json:"missing_event_database_buffer_hits_delta"`
	MissingEventBufferReads int64                     `json:"missing_event_database_buffer_reads_delta"`
	MissingEventPlans       int                       `json:"missing_event_plans_created"`
}

type allocationRuntimeReport struct {
	GeneratedAt      string                        `json:"generated_at"`
	Commit           string                        `json:"commit"`
	PostgreSQL       string                        `json:"postgresql"`
	Dataset          string                        `json:"dataset"`
	WorkerInterval   string                        `json:"worker_interval"`
	RecoveryInterval string                        `json:"recovery_interval"`
	Note             string                        `json:"note"`
	Modes            []allocationRuntimeModeReport `json:"modes"`
}

// TestAllocationWorkerRunLoopBenchmark measures the production Run loop, including its
// ticker, instead of calling Step directly. Both modes use the same fixture, simulator,
// planner policy, worker interval and sample count. The interval is accelerated for test time;
// it is recorded in the output and is not a production configuration change.
func TestAllocationWorkerRunLoopBenchmark(t *testing.T) {
	if os.Getenv("ALLOCATION_RUNTIME_BENCHMARK") != "1" {
		t.Skip("set ALLOCATION_RUNTIME_BENCHMARK=1 to measure the Run loop on scan and event modes")
	}
	report := allocationRuntimeReport{
		GeneratedAt:      time.Now().UTC().Format(time.RFC3339),
		Commit:           os.Getenv("ALLOCATION_BENCHMARK_COMMIT"),
		Dataset:          fmt.Sprintf("%d variants, %d participating simulator listings", benchmarkVariantRows, benchmarkActiveRows),
		WorkerInterval:   allocationRuntimeBenchmarkInterval.String(),
		RecoveryInterval: allocationRuntimeBenchmarkRecoveryInterval.String(),
		Note:             "Run loop interval (100ms) and event recovery interval (2s) are accelerated equally for both modes. Samples are descriptive; 10 samples are not used to claim a statistically significant p95 improvement. Database buffer deltas include test-side status polling; pgx query counts isolate the orchestrator pool.",
	}
	report.PostgreSQL = os.Getenv("ALLOCATION_BENCHMARK_POSTGRES")
	for _, mode := range []benchmarkMode{benchmarkScan, benchmarkEvent} {
		t.Run(string(mode), func(t *testing.T) {
			report.Modes = append(report.Modes, measureAllocationWorkerRunLoop(t, mode))
		})
	}
	if out := os.Getenv("ALLOCATION_RUNTIME_BENCH_OUT"); out != "" {
		payload, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, append(payload, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", out)
	}
	for _, mode := range report.Modes {
		t.Logf("%s Run idle: %d queries / %.0f ms (%.1f queries/min), %d buffer hits; latency p50/p95 projected %.2f/%.2f ms, applying %.2f/%.2f ms, verified %.2f/%.2f ms; missing-event-to-projected %.2f ms",
			mode.Mode, mode.IdleQueries, mode.IdleWindowMS, mode.IdleQueriesPerMinute,
			mode.IdleBufferHits, mode.ProjectLatency.P50MS, mode.ProjectLatency.P95MS,
			mode.ApplyingLatency.P50MS, mode.ApplyingLatency.P95MS,
			mode.VerificationLatency.P50MS, mode.VerificationLatency.P95MS, mode.MissingEventPlanMS)
	}
}

func measureAllocationWorkerRunLoop(t *testing.T, mode benchmarkMode) allocationRuntimeModeReport {
	t.Helper()
	f := newBenchmarkFixture(t, mode, nil)
	f.orch.Interval = allocationRuntimeBenchmarkInterval
	f.orch.WithRecoveryInterval(allocationRuntimeBenchmarkRecoveryInterval)
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- f.orch.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-runDone:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("Run did not stop after cancellation")
		}
	}()

	// Let the immediate startup pass settle, then measure idle work over a fixed window.
	time.Sleep(3 * allocationRuntimeBenchmarkInterval)
	f.counter.reset()
	idleHitsBefore, idleReadsBefore := databaseBufferStats(t, f.h)
	idleStart := time.Now()
	time.Sleep(500 * time.Millisecond)
	idleElapsed := time.Since(idleStart)
	idleQueries, _ := f.counter.snapshot()
	idleHitsAfter, idleReadsAfter := databaseBufferStats(t, f.h)

	report := allocationRuntimeModeReport{
		Mode: modeString(mode), Samples: 10, WorkerInterval: allocationRuntimeBenchmarkInterval.String(),
		IdleWindowMS: float64(idleElapsed) / float64(time.Millisecond), IdleQueries: idleQueries,
		IdleQueriesPerMinute: float64(idleQueries) / idleElapsed.Seconds() * 60,
		IdleBufferHits:       idleHitsAfter - idleHitsBefore, IdleBufferReads: idleReadsAfter - idleReadsBefore,
		SamplesRaw: make([]allocationRuntimeSample, 0, 10),
	}
	projected, applying, verified := make([]time.Duration, 0, 10), make([]time.Duration, 0, 10), make([]time.Duration, 0, 10)
	for sampleIndex := 0; sampleIndex < 10; sampleIndex++ {
		variantIndex := sampleIndex % len(f.ids)
		variantIDs := []string{f.ids[variantIndex]}
		baseline := f.snapshotPlans(t, variantIDs)
		pushBefore := len(f.adapter.pushes())
		beforeHits, beforeReads := databaseBufferStats(t, f.h)
		f.counter.reset()
		f.adjustStock(t, variantIndex, 1, "run-loop-benchmark")
		commit := time.Now()
		start := time.Now()
		var discoveryAt, applyingAt, verifiedAt time.Time
		deadline := time.Now().Add(15 * time.Second)
		var finalStats benchmarkPlanStats
		for {
			finalStats = f.currentPlanStats(t, variantIDs, baseline)
			now := time.Now()
			if discoveryAt.IsZero() && finalStats.created > 0 {
				discoveryAt = now
			}
			if applyingAt.IsZero() && finalStats.started > 0 {
				applyingAt = now
			}
			if finalStats.paused+finalStats.blocked > 0 {
				t.Fatalf("Run benchmark plan stopped: paused=%d blocked=%d detail=%s", finalStats.paused, finalStats.blocked, finalStats.stopDetail)
			}
			if finalStats.open == 0 && finalStats.created == 1 && finalStats.completed == 1 {
				verifiedAt = now
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("Run benchmark did not complete within 15s: mode=%s stats=%+v", mode, finalStats)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if discoveryAt.IsZero() || applyingAt.IsZero() {
			t.Fatalf("Run benchmark missed lifecycle timestamps: projected=%v applying=%v", discoveryAt, applyingAt)
		}
		queries, queryDuration := f.counter.snapshot()
		afterHits, afterReads := databaseBufferStats(t, f.h)
		sample := allocationRuntimeSample{
			Sample:               sampleIndex,
			CommitToDiscoveredMS: float64(discoveryAt.Sub(commit)) / float64(time.Millisecond),
			CommitToApplyingMS:   float64(applyingAt.Sub(commit)) / float64(time.Millisecond),
			CommitToVerifiedMS:   float64(verifiedAt.Sub(commit)) / float64(time.Millisecond),
			Queries:              queries, QueryMS: float64(queryDuration) / float64(time.Millisecond),
			BufferHits: afterHits - beforeHits, BufferReads: afterReads - beforeReads,
			PlansCreated: finalStats.created, PlansSuperseded: finalStats.superseded,
			RemoteWrites:  len(f.adapter.pushes()) - pushBefore,
			RetryAttempts: f.retryCount(t, variantIDs, baseline),
		}
		if sample.CommitToVerifiedMS <= 0 {
			t.Fatalf("invalid Run benchmark sample: %+v (start-to-time=%s)", sample, time.Since(start))
		}
		report.SamplesRaw = append(report.SamplesRaw, sample)
		projected = append(projected, time.Duration(sample.CommitToDiscoveredMS*float64(time.Millisecond)))
		applying = append(applying, time.Duration(sample.CommitToApplyingMS*float64(time.Millisecond)))
		verified = append(verified, time.Duration(sample.CommitToVerifiedMS*float64(time.Millisecond)))
	}

	// Recovery receives a Core version change with no outbox row after the Run startup pass.
	variantIDs := []string{f.ids[0]}
	baseline := f.snapshotPlans(t, variantIDs)
	beforeHits, beforeReads := databaseBufferStats(t, f.h)
	f.counter.reset()
	bumpCoreVersion(t, f.h, f.ids[0])
	recoveryStart := time.Now()
	deadline := time.Now().Add(15 * time.Second)
	for {
		stats := f.currentPlanStats(t, variantIDs, baseline)
		if stats.created == 1 {
			report.MissingEventPlanMS = float64(time.Since(recoveryStart)) / float64(time.Millisecond)
			report.MissingEventPlans = stats.created
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Run did not recover missing event: mode=%s stats=%+v", mode, stats)
		}
		time.Sleep(5 * time.Millisecond)
	}
	report.MissingEventQueries, _ = f.counter.snapshot()
	afterHits, afterReads := databaseBufferStats(t, f.h)
	report.MissingEventBufferHits = afterHits - beforeHits
	report.MissingEventBufferReads = afterReads - beforeReads
	if mode == benchmarkScan {
		// Scan discovers this through its primary Core query. It has the same measured property
		// (missing event to projected plan) but is not labeled a recovery pass.
		report.MissingEventPath = "legacy primary scan"
	} else {
		report.MissingEventPath = "scheduled recovery scan"
	}
	report.ProjectLatency = summariseAllocationPerf(projected)
	report.ApplyingLatency = summariseAllocationPerf(applying)
	report.VerificationLatency = summariseAllocationPerf(verified)
	return report
}

func modeString(mode benchmarkMode) string { return string(mode) }
