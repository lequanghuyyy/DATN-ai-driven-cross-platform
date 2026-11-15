//go:build integration

package syncing

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Phase 04 deliberately measures the outbox selector instead of assuming it is cheaper than
// the legacy balance scan. The fixture is the same shape Phase 02 used (20k variants, 242k
// history rows) plus the shapes the phase brief calls out: idle, more history, one SKU with
// thousands of events, many concurrent candidates, and many variants with a tiny change rate.
//
// Run it opt-in on a disposable test schema:
//
//	$env:ALLOCATION_PERF='1'
//	$env:ALLOCATION_PERF_OUT='..\..\evidence\allocation-outbox-phase04\outbox-performance.json'
//	go test -tags integration -count=1 -timeout=30m -run '^TestAllocationOutboxQueryPerformance$' -v ./internal/modules/syncing/
func TestAllocationOutboxQueryPerformance(t *testing.T) {
	if os.Getenv("ALLOCATION_PERF") != "1" {
		t.Skip("set ALLOCATION_PERF=1 to measure outbox selector latency and buffers")
	}
	h := newHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	seedAllocationExplainFixture(t, h, ctx)
	// The migration owns this index. CREATE IF NOT EXISTS makes the measurement independent of
	// whichever opt-in explain test ran last against this disposable schema.
	mustExec(t, h.db, `CREATE INDEX IF NOT EXISTS sync_events_variant_version ON sync_events(variant_id,version)`)
	mustExec(t, h.db, `ANALYZE sync_events`)
	mustExec(t, h.db, `ANALYZE inventory_balances`)
	mustExec(t, h.db, `ANALYZE variant_allocation_state`)
	mustExec(t, h.db, `ANALYZE channel_listings`)

	report := allocationPerfReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Commit:      os.Getenv("ALLOCATION_BENCHMARK_COMMIT"),
		PostgreSQL:  os.Getenv("ALLOCATION_BENCHMARK_POSTGRES"),
		Fixture:     "20,000 active variants, 2,000 changed, 242,000 historical events",
	}
	measurePerf := func(name string, limit, runs, wantRows int, expectLatest int64) {
		t.Helper()
		scenario := measureAllocationCandidateQuery(t, ctx, h, name, limit, runs, wantRows, expectLatest)
		report.Scenarios = append(report.Scenarios, scenario)
		t.Logf("%s: rows=%d p50=%.2fms p95=%.2fms explain=%.2fms buffers hit=%d read=%d index=%t idx_scan_delta=%d",
			scenario.Name, scenario.Rows, scenario.Latency.P50MS, scenario.Latency.P95MS,
			scenario.ExplainExecutionMS, scenario.BuffersHit, scenario.BuffersRead,
			scenario.IndexUsed, scenario.IndexScanDelta)
	}

	// 1. Idle: every watermark equals the Core version. The selector must return nothing while
	// still walking the variant set, which is the cost a continuously running worker pays.
	mustExec(t, h.db, `UPDATE variant_allocation_state s SET core_version=b.version,updated_at=clock_timestamp()
		FROM inventory_balances b WHERE b.variant_id=s.variant_id`)
	mustExec(t, h.db, `ANALYZE variant_allocation_state`)
	measurePerf("idle_no_new_events", 1, 30, 0, 0)

	var historyRows int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events`).Scan(&historyRows); err != nil {
		t.Fatal(err)
	}
	// 2. More history but still no new Core version. This proves the selector does not walk
	// the outbox tail as a queue: delivered rows at or below the watermark are invisible.
	mustExec(t, h.db, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version,state,delivered_at,occurred_at)
		SELECT v.id,v.sku,'adjusted','adjust','{}'::jsonb,'{}'::jsonb,0,'delivered',
			clock_timestamp(),clock_timestamp()-(g||' minutes')::interval
		FROM product_variants v CROSS JOIN generate_series(1,3) AS g
		WHERE v.product_id=$1::uuid`, explainProductID)
	mustExec(t, h.db, `ANALYZE sync_events`)
	var historyRowsAfter int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events`).Scan(&historyRowsAfter); err != nil {
		t.Fatal(err)
	}
	measurePerf("large_history_no_new_events", 1, 30, 0, 0)
	report.HistoryRowsBefore = historyRows
	report.HistoryRowsAfter = historyRowsAfter

	// 3. One SKU with thousands of events. Coalescing must keep it a single candidate and the
	// (variant_id,version) index must keep the lateral lookup bounded by the newest version.
	var thousandsVariant string
	var thousandsSKU string
	if err := h.pool.QueryRow(ctx, `SELECT id::text,sku FROM product_variants
		WHERE product_id=$1::uuid ORDER BY sku LIMIT 1`, explainProductID).Scan(&thousandsVariant, &thousandsSKU); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE inventory_balances SET version=5001,updated_at=clock_timestamp() WHERE variant_id=$1::uuid`, thousandsVariant)
	mustExec(t, h.db, `UPDATE variant_allocation_state SET core_version=1,updated_at=clock_timestamp() WHERE variant_id=$1::uuid`, thousandsVariant)
	mustExec(t, h.db, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version,state)
		SELECT $1::uuid,$2,'adjusted','adjust','{}'::jsonb,'{}'::jsonb,g,'pending'
		FROM generate_series(2,5001) AS g`, thousandsVariant, thousandsSKU)
	mustExec(t, h.db, `ANALYZE sync_events`)
	measurePerf("thousands_events_one_sku", 1, 20, 1, 5001)

	// 4. Many concurrent candidates. Reset every watermark to 1 so the 2,000 fixture variants
	// that already carry version 2 are candidates again, and keep the one high-volume SKU.
	mustExec(t, h.db, `UPDATE variant_allocation_state SET core_version=1,updated_at=clock_timestamp()`)
	mustExec(t, h.db, `ANALYZE variant_allocation_state`)
	measurePerf("many_concurrent_skus_limit1", 1, 20, 1, 0)
	measurePerf("many_concurrent_skus_limit1000", 1000, 10, 1000, 0)

	// 5. Large variant set with a low change rate: 20 candidates out of 20,000 active
	// variants. This is the shape where a selector that walks history would be worst.
	mustExec(t, h.db, `UPDATE variant_allocation_state s SET core_version=b.version,updated_at=clock_timestamp()
		FROM inventory_balances b WHERE b.variant_id=s.variant_id`)
	tag, err := h.pool.Exec(ctx, `UPDATE inventory_balances b SET version=b.version+1,updated_at=clock_timestamp()
		FROM product_variants v
		WHERE v.id=b.variant_id AND v.product_id=$1::uuid AND v.sku IN (
			SELECT sku FROM product_variants WHERE product_id=$1::uuid ORDER BY sku LIMIT 20)`, explainProductID)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 20 {
		t.Fatalf("low-change fixture updated %d balances, want 20", tag.RowsAffected())
	}
	// The event selector needs an outbox reason newer than the watermark. A Core version bump
	// alone is the missing-signal case exercised by recovery, not by event discovery.
	mustExec(t, h.db, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version,state)
		SELECT b.variant_id,v.sku,'adjusted','adjust','{}'::jsonb,'{}'::jsonb,b.version,'pending'
		FROM inventory_balances b JOIN product_variants v ON v.id=b.variant_id
		WHERE v.product_id=$1::uuid AND v.sku IN (
			SELECT sku FROM product_variants WHERE product_id=$1::uuid ORDER BY sku LIMIT 20)`, explainProductID)
	mustExec(t, h.db, `ANALYZE sync_events`)
	mustExec(t, h.db, `ANALYZE inventory_balances`)
	measurePerf("many_variants_low_change_rate", 1, 20, 1, 0)

	if out := os.Getenv("ALLOCATION_PERF_OUT"); out != "" {
		payload, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, append(payload, '\n'), 0o600); err != nil {
			t.Fatalf("write perf report: %v", err)
		}
		t.Logf("wrote %s", out)
	}
	t.Logf("\n%s", report.markdown())
}

type allocationPerfReport struct {
	GeneratedAt       string                `json:"generated_at"`
	Commit            string                `json:"commit"`
	PostgreSQL        string                `json:"postgresql"`
	Fixture           string                `json:"fixture"`
	HistoryRowsBefore int64                 `json:"history_rows_before"`
	HistoryRowsAfter  int64                 `json:"history_rows_after"`
	Scenarios         []allocationPerfLayer `json:"scenarios"`
}

type allocationPerfLayer struct {
	Name               string             `json:"name"`
	Limit              int                `json:"limit"`
	Runs               int                `json:"runs"`
	Rows               int                `json:"rows"`
	Latency            allocationPerfStat `json:"latency_ms"`
	ExplainExecutionMS float64            `json:"explain_execution_ms"`
	BuffersHit         int64              `json:"buffers_hit"`
	BuffersRead        int64              `json:"buffers_read"`
	IndexUsed          bool               `json:"index_used"`
	IndexScanDelta     int64              `json:"index_scan_delta"`
	DatabaseBufferHit  int64              `json:"database_buffer_hits_delta"`
	DatabaseBufferRead int64              `json:"database_buffer_reads_delta"`
}

type allocationPerfStat struct {
	P50MS float64 `json:"p50"`
	P95MS float64 `json:"p95"`
	MinMS float64 `json:"min"`
	MaxMS float64 `json:"max"`
}

func measureAllocationCandidateQuery(t *testing.T, ctx context.Context, h *harness, name string, limit, runs, wantRows int, wantLatest int64) allocationPerfLayer {
	t.Helper()
	layer := allocationPerfLayer{Name: name, Limit: limit, Runs: runs}
	dbHitBefore, dbReadBefore := databaseBufferStats(t, h)
	idxBefore := indexScanCount(t, h, "sync_events_variant_version")
	latencies := make([]time.Duration, 0, runs)
	for i := 0; i < runs; i++ {
		start := time.Now()
		candidates, err := queryEventCandidates(ctx, h.pool, limit)
		latencies = append(latencies, time.Since(start))
		if err != nil {
			t.Fatalf("%s run %d: %v", name, i, err)
		}
		if len(candidates) != wantRows {
			t.Fatalf("%s returned %d candidates, want %d", name, len(candidates), wantRows)
		}
		if wantLatest > 0 && candidates[0].LatestEventVersion != wantLatest {
			t.Fatalf("%s latest version = %d, want %d", name, candidates[0].LatestEventVersion, wantLatest)
		}
	}
	layer.Rows = wantRows
	layer.Latency = summariseAllocationPerf(latencies)
	dbHitAfter, dbReadAfter := databaseBufferStats(t, h)
	layer.DatabaseBufferHit = dbHitAfter - dbHitBefore
	layer.DatabaseBufferRead = dbReadAfter - dbReadBefore
	layer.IndexScanDelta = indexScanCount(t, h, "sync_events_variant_version") - idxBefore

	explain := explainAllocationQuery(t, h, coreEventCandidateSelect, limit)
	layer.ExplainExecutionMS = explain.ExecutionMS
	layer.BuffersHit = explain.BuffersHit
	layer.BuffersRead = explain.BuffersRead
	layer.IndexUsed = explain.IndexUsed
	return layer
}

func summariseAllocationPerf(durations []time.Duration) allocationPerfStat {
	if len(durations) == 0 {
		return allocationPerfStat{}
	}
	values := make([]float64, len(durations))
	for i, duration := range durations {
		values[i] = float64(duration) / float64(time.Millisecond)
	}
	sort.Float64s(values)
	at := func(percent float64) float64 {
		if len(values) == 0 {
			return 0
		}
		// Nearest-rank percentile: the p95 of ten samples is the maximum, not the ninth.
		index := int(math.Ceil(percent*float64(len(values)))) - 1
		if index < 0 {
			index = 0
		}
		if index >= len(values) {
			index = len(values) - 1
		}
		return values[index]
	}
	return allocationPerfStat{P50MS: at(0.50), P95MS: at(0.95), MinMS: values[0], MaxMS: values[len(values)-1]}
}

type allocationExplainStats struct {
	ExecutionMS float64
	BuffersHit  int64
	BuffersRead int64
	IndexUsed   bool
}

var (
	allocationExecutionTimePattern = regexp.MustCompile(`Execution Time: ([0-9.]+) ms`)
	allocationSharedHitPattern     = regexp.MustCompile(`shared hit=([0-9]+)`)
	allocationSharedReadPattern    = regexp.MustCompile(`shared read=([0-9]+)`)
)

func explainAllocationQuery(t *testing.T, h *harness, query string, limit int) allocationExplainStats {
	t.Helper()
	rows, err := h.pool.Query(context.Background(), "EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT) "+query, limit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line)
		plan.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	text := plan.String()
	stats := allocationExplainStats{IndexUsed: strings.Contains(text, "sync_events_variant_version")}
	if match := allocationExecutionTimePattern.FindStringSubmatch(text); len(match) == 2 {
		stats.ExecutionMS, _ = strconv.ParseFloat(match[1], 64)
	}
	// EXPLAIN reports cumulative buffers on every node. Sum them and each child page is
	// counted repeatedly; the first Buffers line belongs to the root Limit and is the query
	// total we want to compare.
	if match := allocationSharedHitPattern.FindStringSubmatch(text); len(match) == 2 {
		stats.BuffersHit, _ = strconv.ParseInt(match[1], 10, 64)
	}
	if match := allocationSharedReadPattern.FindStringSubmatch(text); len(match) == 2 {
		stats.BuffersRead, _ = strconv.ParseInt(match[1], 10, 64)
	}
	return stats
}

func databaseBufferStats(t *testing.T, h *harness) (hits, reads int64) {
	t.Helper()
	if err := h.pool.QueryRow(context.Background(), `SELECT blks_hit,blks_read FROM pg_stat_database
		WHERE datname=current_database()`).Scan(&hits, &reads); err != nil {
		t.Fatal(err)
	}
	return hits, reads
}

func indexScanCount(t *testing.T, h *harness, index string) int64 {
	t.Helper()
	var scans int64
	if err := h.pool.QueryRow(context.Background(), `SELECT COALESCE(idx_scan,0) FROM pg_stat_user_indexes
		WHERE schemaname=current_schema() AND indexrelname=$1`, index).Scan(&scans); err != nil {
		t.Fatal(err)
	}
	return scans
}

func (r allocationPerfReport) markdown() string {
	var out strings.Builder
	out.WriteString("| Scenario | Limit | Rows | p50 ms | p95 ms | Explain ms | Shared hit | Shared read | Index | idx_scan delta |\n")
	out.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---|---:|\n")
	for _, layer := range r.Scenarios {
		fmt.Fprintf(&out, "| %s | %d | %d | %.2f | %.2f | %.2f | %d | %d | %t | %d |\n",
			layer.Name, layer.Limit, layer.Rows, layer.Latency.P50MS, layer.Latency.P95MS,
			layer.ExplainExecutionMS, layer.BuffersHit, layer.BuffersRead, layer.IndexUsed, layer.IndexScanDelta)
	}
	return out.String()
}
