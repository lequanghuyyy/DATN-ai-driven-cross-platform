//go:build integration

package syncing

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"testing"
	"time"
)

const allocationScalingProductID = "10000000-0000-4000-8000-0000000000e4"

type allocationScalingStat struct {
	Runs        int     `json:"runs"`
	Rows        int     `json:"rows"`
	P50MS       float64 `json:"p50_ms"`
	P95MS       float64 `json:"p95_ms"`
	ExplainMS   float64 `json:"explain_execution_ms"`
	BufferHits  int64   `json:"root_shared_buffer_hits"`
	BufferReads int64   `json:"root_shared_buffer_reads"`
	IndexUsed   bool    `json:"variant_version_index_used"`
}

type allocationScalingScenario struct {
	Variants        int                   `json:"variants"`
	HistoryRows     int                   `json:"history_rows"`
	ChangedVariants int                   `json:"changed_variants"`
	EventIdle       allocationScalingStat `json:"event_idle"`
	LegacyIdle      allocationScalingStat `json:"legacy_idle"`
	EventChanged    allocationScalingStat `json:"event_changed"`
	LegacyChanged   allocationScalingStat `json:"legacy_changed"`
}

type allocationScalingReport struct {
	GeneratedAt string                      `json:"generated_at"`
	Commit      string                      `json:"commit"`
	PostgreSQL  string                      `json:"postgresql"`
	Fixture     string                      `json:"fixture"`
	Note        string                      `json:"note"`
	Scenarios   []allocationScalingScenario `json:"scenarios"`
}

// TestAllocationCandidateQueryScaling compares the current event selector with the legacy
// Core query at 5k, 20k and 100k variants using the real production LIMIT 1. It is opt-in
// because the 100k fixture takes longer than the normal integration suite.
func TestAllocationCandidateQueryScaling(t *testing.T) {
	if os.Getenv("ALLOCATION_SCALE_BENCHMARK") != "1" {
		t.Skip("set ALLOCATION_SCALE_BENCHMARK=1 to profile selectors at 5k/20k/100k variants")
	}
	report := allocationScalingReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Commit:      os.Getenv("ALLOCATION_BENCHMARK_COMMIT"),
		PostgreSQL:  os.Getenv("ALLOCATION_BENCHMARK_POSTGRES"),
		Fixture:     "1% Core changes with one delivered history event per variant; each changed variant has one version-2 pending event",
		Note:        "LIMIT 1 matches production discovery. Percentiles use 20 samples and are descriptive; buffer counts come only from the root EXPLAIN node. The test-only base fixture adds two demo variants.",
	}
	for _, variantCount := range []int{5000, 20000, 100000} {
		t.Run(fmt.Sprintf("variants_%d", variantCount), func(t *testing.T) {
			report.Scenarios = append(report.Scenarios, measureAllocationCandidateScale(t, variantCount))
		})
	}
	if output := os.Getenv("ALLOCATION_SCALE_OUT"); output != "" {
		payload, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(output, append(payload, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", output)
	}
	for _, scenario := range report.Scenarios {
		t.Logf("variants=%d history=%d changed=%d event idle %.2fms/%d hits legacy idle %.2fms/%d hits event changed %.2fms/%d hits legacy changed %.2fms/%d hits",
			scenario.Variants, scenario.HistoryRows, scenario.ChangedVariants,
			scenario.EventIdle.P50MS, scenario.EventIdle.BufferHits,
			scenario.LegacyIdle.P50MS, scenario.LegacyIdle.BufferHits,
			scenario.EventChanged.P50MS, scenario.EventChanged.BufferHits,
			scenario.LegacyChanged.P50MS, scenario.LegacyChanged.BufferHits)
	}
}

func measureAllocationCandidateScale(t *testing.T, variants int) allocationScalingScenario {
	t.Helper()
	h := newHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	changed := variants / 100
	if changed < 1 {
		changed = 1
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO products(id,name,category,is_active)
		VALUES($1::uuid,'Allocation candidate scale fixture','FOOTWEAR',true)`, allocationScalingProductID)
	exec(`INSERT INTO product_variants(id,product_id,sku,color,size,price_minor,is_active)
		SELECT ('40000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,$1::uuid,
			'SCALE-'||lpad(i::text,6,'0'),'BLACK',i::text,1000,true
		FROM generate_series(1,$2::int) AS i`, allocationScalingProductID, variants)
	exec(`INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version,updated_at)
		SELECT id,10,0,0,1,clock_timestamp()-(substring(sku from 7)::int%1000)*interval '1 millisecond'
		FROM product_variants WHERE product_id=$1::uuid`, allocationScalingProductID)
	exec(`INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		SELECT id,0,1,1 FROM product_variants WHERE product_id=$1::uuid`, allocationScalingProductID)
	exec(`INSERT INTO channel_listings(channel_id,variant_id,external_sku,listed,quantity_basis,allocation_state)
		SELECT $1::uuid,id,sku,true,'ats','participating'
		FROM product_variants WHERE product_id=$2::uuid`, channelA, allocationScalingProductID)
	exec(`INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version,state,delivered_at,occurred_at)
		SELECT id,sku,'adjusted','adjust','{}'::jsonb,'{}'::jsonb,1,'delivered',
			clock_timestamp(),clock_timestamp() FROM product_variants WHERE product_id=$1::uuid`, allocationScalingProductID)
	if _, err := tx.Exec(ctx, `UPDATE inventory_balances b SET version=2,updated_at=clock_timestamp()
		FROM product_variants v WHERE v.id=b.variant_id AND v.product_id=$1::uuid
		AND substring(v.sku from 7)::int <= $2`, allocationScalingProductID, changed); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version,state)
		SELECT b.variant_id,v.sku,'adjusted','adjust','{}'::jsonb,'{}'::jsonb,2,'pending'
		FROM inventory_balances b JOIN product_variants v ON v.id=b.variant_id
		WHERE v.product_id=$1::uuid AND substring(v.sku from 7)::int <= $2`, allocationScalingProductID, changed); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `CREATE INDEX IF NOT EXISTS sync_events_variant_version ON sync_events(variant_id,version)`)
	for _, table := range []string{"sync_events", "inventory_balances", "variant_allocation_state", "channel_listings"} {
		mustExec(t, h.db, "ANALYZE "+table)
	}

	scenario := allocationScalingScenario{Variants: variants, HistoryRows: variants + changed, ChangedVariants: changed}
	// First compare an idle state where all outbox versions are at or below the watermark.
	mustExec(t, h.db, `UPDATE variant_allocation_state s SET core_version=b.version
		FROM inventory_balances b WHERE b.variant_id=s.variant_id AND b.variant_id IN (
			SELECT id FROM product_variants WHERE product_id=$1::uuid)`, allocationScalingProductID)
	scenario.EventIdle = measureCandidateScaleQuery(t, h, false, 20, 0, false)
	scenario.LegacyIdle = measureCandidateScaleQuery(t, h, true, 20, 0, false)
	// Restore a 1% version gap and its matching outbox row.
	mustExec(t, h.db, `UPDATE variant_allocation_state s SET core_version=1
		FROM product_variants v WHERE v.id=s.variant_id AND v.product_id=$1::uuid
		AND substring(v.sku from 7)::int <= $2`, allocationScalingProductID, changed)
	scenario.EventChanged = measureCandidateScaleQuery(t, h, false, 20, 1, true)
	scenario.LegacyChanged = measureCandidateScaleQuery(t, h, true, 20, 1, true)
	return scenario
}

func measureCandidateScaleQuery(t *testing.T, h *harness, legacy bool, runs, wantRows int, expectIndex bool) allocationScalingStat {
	t.Helper()
	result := allocationScalingStat{Runs: runs, Rows: wantRows}
	latencies := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		start := time.Now()
		if legacy {
			rows, err := queryLegacyCandidates(context.Background(), h.pool, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != wantRows {
				t.Fatalf("legacy selector returned %d rows, want %d", len(rows), wantRows)
			}
		} else {
			rows, err := queryEventCandidates(context.Background(), h.pool, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != wantRows {
				t.Fatalf("event selector returned %d rows, want %d", len(rows), wantRows)
			}
		}
		latencies = append(latencies, float64(time.Since(start))/float64(time.Millisecond))
	}
	sort.Float64s(latencies)
	middle := len(latencies) / 2
	result.P50MS = (latencies[middle-1] + latencies[middle]) / 2
	result.P95MS = latencies[int(math.Ceil(0.95*float64(len(latencies))))-1]
	query := coreEventCandidateSelect
	if legacy {
		query = coreLegacyCandidateSelect
	}
	plan := explainAllocationQuery(t, h, query, 1)
	result.ExplainMS, result.BufferHits, result.BufferReads = plan.ExecutionMS, plan.BuffersHit, plan.BuffersRead
	result.IndexUsed = plan.IndexUsed
	if !legacy && expectIndex && !plan.IndexUsed {
		t.Fatal("event selector plan did not use sync_events_variant_version")
	}
	return result
}
