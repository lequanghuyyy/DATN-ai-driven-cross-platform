//go:build integration

package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

// Phase 04 compares the two production trigger modes on the same fixture and the same
// orchestrator. It measures processing latency, not the production tick interval: both modes
// run Step when this harness calls it, so the numbers answer "how much work does discovery and
// execution do after a commit?" while the 30s recovery cadence is measured separately in the
// recovery test. The report keeps detection latency and total remote latency separate.
//
// Run it opt-in:
//
//	$env:ALLOCATION_BENCHMARK='1'
//	$env:ALLOCATION_BENCH_OUT='..\..\evidence\allocation-outbox-phase04\scan-vs-event.json'
//	go test -tags integration -count=1 -timeout=60m -run '^TestAllocationScanVsEventBenchmark$' -v ./internal/modules/syncing/
const (
	benchmarkProductID   = "10000000-0000-4000-8000-0000000000e2"
	benchmarkVariantRows = 5000
	benchmarkActiveRows  = 20
)

type benchmarkMode string

const (
	benchmarkScan  benchmarkMode = "scan"
	benchmarkEvent benchmarkMode = "event"
)

type benchmarkSample struct {
	Scenario             string  `json:"scenario"`
	Mode                 string  `json:"mode"`
	Sample               int     `json:"sample"`
	CommitToDiscoveredMS float64 `json:"commit_to_discovered_ms"`
	CommitToStartedMS    float64 `json:"commit_to_started_ms"`
	CommitToVerifiedMS   float64 `json:"commit_to_remote_verification_ms"`
	StepMS               float64 `json:"step_wall_ms"`
	Queries              int64   `json:"queries"`
	QueryMS              float64 `json:"query_ms"`
	BufferHits           int64   `json:"buffer_hits"`
	BufferReads          int64   `json:"buffer_reads"`
	PlansCreated         int     `json:"plans_created"`
	PlansSuperseded      int     `json:"plans_superseded"`
	RemoteWrites         int     `json:"remote_api_writes"`
	Retries              int64   `json:"retry_attempts"`
	RecoveryMS           float64 `json:"recovery_ms"`
}

type benchmarkAggregate struct {
	Scenario             string             `json:"scenario"`
	Mode                 string             `json:"mode"`
	Samples              int                `json:"samples"`
	CommitToDiscoveredMS allocationPerfStat `json:"commit_to_discovered_ms"`
	CommitToStartedMS    allocationPerfStat `json:"commit_to_started_ms"`
	CommitToVerifiedMS   allocationPerfStat `json:"commit_to_remote_verification_ms"`
	StepMS               allocationPerfStat `json:"step_wall_ms"`
	RecoveryMS           allocationPerfStat `json:"recovery_ms"`
	Queries              int64              `json:"queries"`
	QueryMS              float64            `json:"query_ms"`
	BufferHits           int64              `json:"buffer_hits"`
	BufferReads          int64              `json:"buffer_reads"`
	PlansCreated         int                `json:"plans_created"`
	PlansSuperseded      int                `json:"plans_superseded"`
	RemoteWrites         int                `json:"remote_api_writes"`
	Retries              int64              `json:"retry_attempts"`
}

type benchmarkReport struct {
	GeneratedAt string               `json:"generated_at"`
	Dataset     string               `json:"dataset"`
	Note        string               `json:"note"`
	Scenarios   []benchmarkAggregate `json:"scenarios"`
}

func TestAllocationScanVsEventBenchmark(t *testing.T) {
	if os.Getenv("ALLOCATION_BENCHMARK") != "1" {
		t.Skip("set ALLOCATION_BENCHMARK=1 to compare scan and event trigger modes")
	}
	report := benchmarkReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Dataset: fmt.Sprintf("%d active benchmark variants, %d participating listings, POS quota and simulator shared",
			benchmarkVariantRows, benchmarkActiveRows),
		Note: "Latency is measured from the stock commit to the first plan creation/activation/completion in the same process. " +
			"Both modes are driven by the same Step calls, so this isolates discovery/execution work from the production tick interval. " +
			"Query counts come from the pgx tracer on the orchestrator pool; one plan-state metadata query per Step uses an uninstrumented pool and is excluded.",
	}

	scenarios := []struct {
		name string
		fn   func(*testing.T, benchmarkMode) []benchmarkSample
	}{
		{"idle_no_transactions", benchmarkIdle},
		{"single_sku_change", benchmarkSingleSKU},
		{"many_skus_change", benchmarkManySKUs},
		{"burst_same_sku", benchmarkBurstSameSKU},
		{"pos_dedicated_checkout", benchmarkPOSDedicated},
		{"marketplace_inbound_order", benchmarkMarketplaceInbound},
		{"adapter_timeout", benchmarkAdapterTimeout},
		{"worker_restart", benchmarkWorkerRestart},
		{"core_version_change_while_planning", benchmarkCoreChangeWhilePlanning},
		{"recovery_missing_event", benchmarkRecoveryMissingEvent},
	}
	for _, scenario := range scenarios {
		for _, mode := range []benchmarkMode{benchmarkScan, benchmarkEvent} {
			t.Run(scenario.name+"/"+string(mode), func(t *testing.T) {
				samples := scenario.fn(t, mode)
				report.Scenarios = append(report.Scenarios, aggregateBenchmarkSamples(scenario.name, string(mode), samples))
			})
		}
	}

	if out := os.Getenv("ALLOCATION_BENCH_OUT"); out != "" {
		payload, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, append(payload, '\n'), 0o600); err != nil {
			t.Fatalf("write benchmark report: %v", err)
		}
		t.Logf("wrote %s", out)
	}
	t.Logf("\n%s", report.markdown())
}

func benchmarkIdle(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 10)
	for i := 0; i < 10; i++ {
		dbHitBefore, dbReadBefore := databaseBufferStats(t, f.h)
		f.counter.reset()
		start := time.Now()
		advanced, err := f.orch.Step(ctx)
		stepMS := float64(time.Since(start)) / float64(time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if advanced != 0 {
			t.Fatalf("idle step advanced %d items", advanced)
		}
		queries, queryLatency := f.counter.snapshot()
		dbHitAfter, dbReadAfter := databaseBufferStats(t, f.h)
		samples = append(samples, benchmarkSample{
			Sample: i, StepMS: stepMS, Queries: queries,
			QueryMS:    float64(queryLatency) / float64(time.Millisecond),
			BufferHits: dbHitAfter - dbHitBefore, BufferReads: dbReadAfter - dbReadBefore,
		})
	}
	return samples
}

func benchmarkSingleSKU(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 10)
	for i := 0; i < 10; i++ {
		index := i % len(f.ids)
		baseline := f.snapshotPlans(t, f.ids)
		pushBefore := len(f.adapter.pushes())
		_ = f.adjustStock(t, index, 1, "benchmark-single")
		commit := time.Now()
		samples = append(samples, f.driveCycle(t, ctx, benchmarkDrive{
			variants: f.ids, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1,
		}, i))
	}
	return samples
}

func benchmarkManySKUs(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 5)
	for cycle := 0; cycle < 5; cycle++ {
		ids := f.ids[:10]
		baseline := f.snapshotPlans(t, ids)
		pushBefore := len(f.adapter.pushes())
		for index := 0; index < 10; index++ {
			_ = f.adjustStock(t, index, 1, "benchmark-many")
		}
		commit := time.Now()
		samples = append(samples, f.driveCycle(t, ctx, benchmarkDrive{
			variants: ids, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 10, wantCompleted: 10,
		}, cycle))
	}
	return samples
}

func benchmarkBurstSameSKU(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 5)
	for cycle := 0; cycle < 5; cycle++ {
		index := cycle % len(f.ids)
		baseline := f.snapshotPlans(t, f.ids)
		pushBefore := len(f.adapter.pushes())
		for n := 0; n < 100; n++ {
			_ = f.adjustStock(t, index, 1, "benchmark-burst")
		}
		commit := time.Now()
		samples = append(samples, f.driveCycle(t, ctx, benchmarkDrive{
			variants: f.ids, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1,
		}, cycle))
	}
	return samples
}

func benchmarkPOSDedicated(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 5)
	for cycle := 0; cycle < 5; cycle++ {
		resetPOSBenchmarkFixture(t, f.h)
		baseline := f.snapshotPlans(t, []string{v41})
		pushBefore := len(f.adapter.pushes())
		if _, err := f.h.orders.Create(ctx, fmt.Sprintf("benchmark-pos-%s-%d", mode, cycle), orders.CreateRequest{
			Reference:   fmt.Sprintf("benchmark-pos-ref-%d", cycle),
			ChannelCode: "pos",
			Lines:       []orders.Line{{SKU: sku41, Quantity: 1}},
		}); err != nil {
			t.Fatal(err)
		}
		commit := time.Now()
		sample := f.driveCycle(t, ctx, benchmarkDrive{
			variants: []string{v41}, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1,
		}, cycle)
		if sample.RemoteWrites != 0 {
			t.Fatalf("POS dedicated checkout caused %d remote writes", sample.RemoteWrites)
		}
		samples = append(samples, sample)
	}
	return samples
}

func benchmarkMarketplaceInbound(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	inbound := orders.NewInboundService(f.h.pool).WithEvents(recorder)
	samples := make([]benchmarkSample, 0, 5)
	for cycle := 0; cycle < 5; cycle++ {
		resetMarketplaceBenchmarkFixture(t, f.h)
		baseline := f.snapshotPlans(t, []string{v41})
		pushBefore := len(f.adapter.pushes())
		payload, err := json.Marshal(orders.CanonicalOrderEvent{
			ShopID:          shopID,
			ChannelID:       channelA,
			ExternalOrderID: fmt.Sprintf("BENCH-INBOUND-%s-%d", mode, cycle),
			EventID:         fmt.Sprintf("BENCH-EVENT-%s-%d", mode, cycle),
			EventType:       orders.InboundCreated,
			ExternalStatus:  "paid",
			Source:          "simulator",
			EventTimestamp:  time.Now().UTC(),
			Currency:        "VND",
			Lines:           []orders.CanonicalOrderLine{{ExternalListingID: sku41, Quantity: 1}},
		})
		if err != nil {
			t.Fatal(err)
		}
		result, err := inbound.Receive(ctx, orders.SimulatorAdapter{}, payload)
		if err != nil || result.Status != orders.InboundProcessed {
			t.Fatalf("inbound sale failed: status=%s err=%v", result.Status, err)
		}
		commit := time.Now()
		sample := f.driveCycle(t, ctx, benchmarkDrive{
			variants: []string{v41}, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1,
		}, cycle)
		if sample.RemoteWrites != 1 {
			t.Fatalf("marketplace inbound wrote %d remote updates, want 1", sample.RemoteWrites)
		}
		samples = append(samples, sample)
	}
	return samples
}

func benchmarkAdapterTimeout(t *testing.T, mode benchmarkMode) []benchmarkSample {
	var timeoutAdapter *benchmarkTimeoutAdapter
	f := newBenchmarkFixture(t, mode, func(base *allocationTestAdapter) (Deliverer, StockReader) {
		timeoutAdapter = &benchmarkTimeoutAdapter{allocationTestAdapter: base, remaining: 1}
		return timeoutAdapter, timeoutAdapter
	})
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 3)
	for cycle := 0; cycle < 3; cycle++ {
		atomic.StoreInt32(&timeoutAdapter.remaining, 1)
		index := cycle % len(f.ids)
		baseline := f.snapshotPlans(t, []string{f.ids[index]})
		pushBefore := len(f.adapter.pushes())
		_ = f.adjustStock(t, index, 1, "benchmark-timeout")
		commit := time.Now()
		sample := f.driveCycle(t, ctx, benchmarkDrive{
			variants: []string{f.ids[index]}, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1,
		}, cycle)
		if sample.Retries < 1 {
			t.Fatalf("adapter timeout did not record a retry: %+v", sample)
		}
		samples = append(samples, sample)
	}
	return samples
}

func benchmarkWorkerRestart(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 5)
	for cycle := 0; cycle < 5; cycle++ {
		index := cycle % len(f.ids)
		baseline := f.snapshotPlans(t, []string{f.ids[index]})
		pushBefore := len(f.adapter.pushes())
		_ = f.adjustStock(t, index, 1, "benchmark-restart")
		commit := time.Now()
		if _, err := f.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
		discovered := time.Since(commit)
		// A restart is a new orchestrator over the same durable state. No pointer, plan or
		// watermark is carried over in memory.
		f.orch = NewAllocationOrchestrator(f.pool, f.deliverer, f.reader, nil, nil).
			WithTriggerMode(string(mode)).WithRecoveryInterval(30 * time.Second)
		samples = append(samples, f.driveCycle(t, ctx, benchmarkDrive{
			variants: []string{f.ids[index]}, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1, discoveredBefore: discovered,
		}, cycle))
	}
	return samples
}

func benchmarkCoreChangeWhilePlanning(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 5)
	for cycle := 0; cycle < 5; cycle++ {
		index := cycle % len(f.ids)
		_ = f.adjustStock(t, index, 1, "benchmark-core-change-1")
		if _, err := f.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
		// The first projected plan is now part of the baseline. The second change makes it
		// stale; only the replacement plan counts as new work.
		baseline := f.snapshotPlans(t, []string{f.ids[index]})
		pushBefore := len(f.adapter.pushes())
		_ = f.adjustStock(t, index, 1, "benchmark-core-change-2")
		commit := time.Now()
		sample := f.driveCycle(t, ctx, benchmarkDrive{
			variants: []string{f.ids[index]}, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1,
		}, cycle)
		if sample.PlansSuperseded < 1 {
			t.Fatalf("stale projected plan was not superseded: %+v", sample)
		}
		samples = append(samples, sample)
	}
	return samples
}

func benchmarkRecoveryMissingEvent(t *testing.T, mode benchmarkMode) []benchmarkSample {
	f := newBenchmarkFixture(t, mode, nil)
	ctx := context.Background()
	samples := make([]benchmarkSample, 0, 5)
	for cycle := 0; cycle < 5; cycle++ {
		index := cycle % len(f.ids)
		baseline := f.snapshotPlans(t, []string{f.ids[index]})
		pushBefore := len(f.adapter.pushes())
		// No outbox row: only the Core watermark scan can find this change.
		bumpCoreVersion(t, f.h, f.ids[index])
		commit := time.Now()
		// Each sample measures one recovery pass. Reset the cadence so the next cycle is due
		// instead of waiting the production 30 seconds.
		f.orch.recoveryMu.Lock()
		f.orch.lastRecovery = time.Time{}
		f.orch.recoveryMu.Unlock()
		samples = append(samples, f.driveCycle(t, ctx, benchmarkDrive{
			variants: []string{f.ids[index]}, commit: commit, baseline: baseline, pushBaseline: pushBefore,
			wantCreated: 1, wantCompleted: 1, useRecovery: mode == benchmarkEvent,
		}, cycle))
	}
	return samples
}

type benchmarkFixture struct {
	h         *harness
	adapter   *allocationTestAdapter
	deliverer Deliverer
	reader    StockReader
	pool      *pgxpool.Pool
	counter   *queryCounter
	orch      *AllocationOrchestrator
	mode      benchmarkMode
	ids       []string
	skus      []string
}

func newBenchmarkFixture(t *testing.T, mode benchmarkMode, wrap func(*allocationTestAdapter) (Deliverer, StockReader)) *benchmarkFixture {
	t.Helper()
	h, adapter, _ := prepareSingleParticipantHarness(t)
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	seedBenchmarkDataset(t, h)
	counter := &queryCounter{}
	pool := newCountedPool(t, h, counter)
	var deliverer Deliverer = adapter
	var reader StockReader = adapter
	if wrap != nil {
		deliverer, reader = wrap(adapter)
	}
	orch := NewAllocationOrchestrator(pool, deliverer, reader, nil, nil).
		WithTriggerMode(string(mode)).
		WithRecoveryInterval(30 * time.Second)
	ids, skus := benchmarkVariantIDs(t, h)
	return &benchmarkFixture{
		h: h, adapter: adapter, deliverer: deliverer, reader: reader,
		pool: pool, counter: counter, orch: orch, mode: mode, ids: ids, skus: skus,
	}
}

func seedBenchmarkDataset(t *testing.T, h *harness) {
	t.Helper()
	ctx := context.Background()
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
		VALUES($1::uuid,'Allocation benchmark fixture','FOOTWEAR',true)`, benchmarkProductID)
	exec(`INSERT INTO product_variants(id,product_id,sku,color,size,price_minor,is_active)
		SELECT ('40000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,$1::uuid,
			'BENCH-'||lpad(i::text,5,'0'),'BLACK',i::text,1000,true
		FROM generate_series(1,$2::int) AS i`, benchmarkProductID, benchmarkVariantRows)
	exec(`INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version,updated_at)
		SELECT v.id,20,0,0,1,clock_timestamp()-(substring(v.sku from 7)::int%1000)*interval '1 millisecond'
		FROM product_variants v WHERE v.product_id=$1::uuid`, benchmarkProductID)
	exec(`INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		SELECT id,0,1,1 FROM product_variants WHERE product_id=$1::uuid`, benchmarkProductID)
	exec(`INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,
		external_variant_id,external_inventory_item_id,external_location_id,inventory_tracking_enabled,
		external_verified_at,quantity_basis,listed,allocation_state)
		SELECT $1::uuid,id,sku,'benchmark-product',
			'benchmark-variant-'||substring(sku from 7),
			'gid://shopify/InventoryItem/'||(1000+substring(sku from 7)::int),
			'gid://shopify/Location/'||(2000+substring(sku from 7)::int),true,
			clock_timestamp(),'ats',true,'participating'
		FROM product_variants WHERE product_id=$2::uuid
		AND substring(sku from 7)::int <= $3::int`, channelA, benchmarkProductID, benchmarkActiveRows)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= benchmarkActiveRows; i++ {
		if err := h.simulator.Report(ctx, channelA, fmt.Sprintf("BENCH-%05d", i), 20); err != nil {
			t.Fatal(err)
		}
	}
}

func benchmarkVariantIDs(t *testing.T, h *harness) ([]string, []string) {
	t.Helper()
	rows, err := h.pool.Query(context.Background(), `SELECT id::text,sku FROM product_variants
		WHERE product_id=$1::uuid ORDER BY sku LIMIT $2::int`, benchmarkProductID, benchmarkActiveRows)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ids := make([]string, 0, benchmarkActiveRows)
	skus := make([]string, 0, benchmarkActiveRows)
	for rows.Next() {
		var id, sku string
		if err := rows.Scan(&id, &sku); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		skus = append(skus, sku)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ids) != benchmarkActiveRows {
		t.Fatalf("benchmark active variants = %d, want %d", len(ids), benchmarkActiveRows)
	}
	return ids, skus
}

func (f *benchmarkFixture) adjustStock(t *testing.T, index int, delta int32, reason string) int64 {
	t.Helper()
	version := currentBalanceVersion(t, f.h, f.ids[index])
	key := fmt.Sprintf("benchmark-%s-%d-%d-%s", f.mode, index, time.Now().UnixNano(), reason)
	if _, err := f.h.adjust.Adjust(context.Background(), key, inventory.AdjustRequest{
		SKU: f.skus[index], Delta: delta, Reason: reason, ExpectedVersion: version,
	}); err != nil {
		t.Fatalf("benchmark adjustment failed: %v", err)
	}
	return currentBalanceVersion(t, f.h, f.ids[index])
}

type benchmarkPlanRow struct {
	Status  string
	Started bool
}

func (f *benchmarkFixture) snapshotPlans(t *testing.T, variants []string) map[string]benchmarkPlanRow {
	t.Helper()
	rows, err := f.h.pool.Query(context.Background(), `SELECT id::text,status,(started_at IS NOT NULL)
		FROM allocation_plans WHERE variant_id::text = ANY($1::text[])`, variants)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	snapshot := map[string]benchmarkPlanRow{}
	for rows.Next() {
		var id string
		var row benchmarkPlanRow
		if err := rows.Scan(&id, &row.Status, &row.Started); err != nil {
			t.Fatal(err)
		}
		snapshot[id] = row
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

type benchmarkDrive struct {
	variants         []string
	commit           time.Time
	baseline         map[string]benchmarkPlanRow
	pushBaseline     int
	wantCreated      int
	wantCompleted    int
	discoveredBefore time.Duration
	useRecovery      bool
}

func (f *benchmarkFixture) driveCycle(t *testing.T, ctx context.Context, drive benchmarkDrive, sampleIndex int) benchmarkSample {
	t.Helper()
	sample := benchmarkSample{
		Mode: string(f.mode), Sample: sampleIndex,
		CommitToDiscoveredMS: float64(drive.discoveredBefore) / float64(time.Millisecond),
	}
	if drive.useRecovery {
		start := time.Now()
		if planned := f.orch.recoveryIfDue(ctx, time.Now()); planned != 1 {
			t.Fatalf("recovery planned %d variants, want 1", planned)
		}
		sample.RecoveryMS = float64(time.Since(start)) / float64(time.Millisecond)
	}
	dbHitBefore, dbReadBefore := databaseBufferStats(t, f.h)
	f.counter.reset()
	deadline := time.Now().Add(30 * time.Second)
	var stepWall time.Duration
	for steps := 0; steps < 500; steps++ {
		if time.Now().After(deadline) {
			t.Fatalf("benchmark cycle did not finish within 30s: %+v", sample)
		}
		stepStart := time.Now()
		advanced, err := f.orch.Step(ctx)
		stepWall += time.Since(stepStart)
		if err != nil {
			t.Fatalf("orchestrator step: %v", err)
		}
		stats := f.currentPlanStats(t, drive.variants, drive.baseline)
		now := time.Now()
		if sample.CommitToDiscoveredMS == 0 && stats.created > 0 {
			sample.CommitToDiscoveredMS = float64(now.Sub(drive.commit)) / float64(time.Millisecond)
		}
		if sample.CommitToStartedMS == 0 && stats.started > 0 {
			sample.CommitToStartedMS = float64(now.Sub(drive.commit)) / float64(time.Millisecond)
		}
		if stats.paused+stats.blocked > 0 {
			t.Fatalf("benchmark plan stopped: paused=%d blocked=%d detail=%s", stats.paused, stats.blocked, stats.stopDetail)
		}
		if stats.open == 0 && stats.created >= drive.wantCreated && stats.completed >= drive.wantCompleted {
			sample.CommitToVerifiedMS = float64(now.Sub(drive.commit)) / float64(time.Millisecond)
			sample.PlansCreated = stats.created
			sample.PlansSuperseded = stats.superseded
			break
		}
		if advanced == 0 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if sample.CommitToVerifiedMS == 0 {
		t.Fatalf("benchmark cycle did not reach remote verification: %+v", sample)
	}
	sample.StepMS = float64(stepWall) / float64(time.Millisecond)
	sample.Queries, sample.QueryMS = func() (int64, float64) {
		count, latency := f.counter.snapshot()
		return count, float64(latency) / float64(time.Millisecond)
	}()
	dbHitAfter, dbReadAfter := databaseBufferStats(t, f.h)
	sample.BufferHits = dbHitAfter - dbHitBefore
	sample.BufferReads = dbReadAfter - dbReadBefore
	sample.RemoteWrites = len(f.adapter.pushes()) - drive.pushBaseline
	sample.Retries = f.retryCount(t, drive.variants, drive.baseline)
	return sample
}

type benchmarkPlanStats struct {
	created    int
	started    int
	completed  int
	superseded int
	open       int
	paused     int
	blocked    int
	stopDetail string
}

func (f *benchmarkFixture) currentPlanStats(t *testing.T, variants []string, baseline map[string]benchmarkPlanRow) benchmarkPlanStats {
	t.Helper()
	rows, err := f.h.pool.Query(context.Background(), `SELECT id::text,status,(started_at IS NOT NULL),COALESCE(last_error,''),issues::text
		FROM allocation_plans WHERE variant_id::text = ANY($1::text[])`, variants)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stats := benchmarkPlanStats{}
	for rows.Next() {
		var id, status, lastError, issues string
		var started bool
		if err := rows.Scan(&id, &status, &started, &lastError, &issues); err != nil {
			t.Fatal(err)
		}
		if lastError != "" && (status == "paused" || status == "blocked") {
			stats.stopDetail = stats.stopDetail + id + ":" + status + ":" + lastError + ":" + issues + "; "
		}
		if _, isBaseline := baseline[id]; !isBaseline {
			stats.created++
			if started {
				stats.started++
			}
			switch status {
			case "completed":
				stats.completed++
			case "superseded":
				stats.superseded++
			}
		} else if status == "superseded" && baseline[id].Status != "superseded" {
			// The stale projected plan that the cycle superseded is part of the baseline, but
			// its transition is still work caused by the cycle and must be reported.
			stats.superseded++
		}
		switch status {
		case "projected", "applying":
			stats.open++
		case "paused":
			stats.paused++
		case "blocked":
			stats.blocked++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return stats
}

func (f *benchmarkFixture) retryCount(t *testing.T, variants []string, baseline map[string]benchmarkPlanRow) int64 {
	t.Helper()
	newIDs := make([]string, 0)
	rows, err := f.h.pool.Query(context.Background(), `SELECT id::text FROM allocation_plans
		WHERE variant_id::text = ANY($1::text[])`, variants)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if _, isBaseline := baseline[id]; !isBaseline {
			newIDs = append(newIDs, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(newIDs) == 0 {
		return 0
	}
	var retries int64
	if err := f.h.pool.QueryRow(context.Background(), `SELECT COALESCE(sum(GREATEST(attempt_count-1,0)),0)
		FROM allocation_execution_steps WHERE plan_id::text = ANY($1::text[])`, newIDs).Scan(&retries); err != nil {
		t.Fatal(err)
	}
	return retries
}

func resetPOSBenchmarkFixture(t *testing.T, h *harness) {
	t.Helper()
	// Benchmark cycles reuse one variant and reset Core to version 1. Remove the plans from
	// earlier cycles first, otherwise the snapshot-revision uniqueness constraint correctly
	// rejects a second plan for the same Core snapshot.
	mustExec(t, h.db, `DELETE FROM allocation_plans WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `DELETE FROM simulated_channel_inventory WHERE listing_id=(
		SELECT id FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid)`, channelA, v41)
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=7,reserved=0,safety_buffer=0,version=1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `INSERT INTO variant_pos_allocations
		(variant_id,mode,desired_mode,desired_quota,active_quota,remaining_quota,revision,transition_state)
		VALUES ($1::uuid,'dedicated','dedicated',3,3,3,1,'stable')
		ON CONFLICT (variant_id) DO UPDATE SET mode='dedicated',desired_mode='dedicated',
		desired_quota=3,active_quota=3,remaining_quota=3,revision=1,transition_state='stable'`, v41)
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=4,target_version=1,target_allocation_revision=0,
		target_at=clock_timestamp(),pushed_quantity=4,pushed_version=1,pushed_allocation_revision=0,
		reported_quantity=4,reported_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41)
	mustExec(t, h.db, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		VALUES($1::uuid,0,1,1) ON CONFLICT(variant_id) DO UPDATE SET core_version=1,current_revision=0`, v41)
	if err := h.simulator.Report(context.Background(), channelA, sku41, 4); err != nil {
		t.Fatal(err)
	}
}

func resetMarketplaceBenchmarkFixture(t *testing.T, h *harness) {
	t.Helper()
	mustExec(t, h.db, `DELETE FROM allocation_plans WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `DELETE FROM simulated_channel_inventory WHERE listing_id=(
		SELECT id FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid)`, channelA, v41)
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=7,reserved=0,safety_buffer=0,version=1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=7,target_version=1,target_allocation_revision=0,
		target_at=clock_timestamp(),pushed_quantity=7,pushed_version=1,pushed_allocation_revision=0,
		reported_quantity=7,reported_at=clock_timestamp()
		WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41)
	mustExec(t, h.db, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		VALUES($1::uuid,0,1,1) ON CONFLICT(variant_id) DO UPDATE SET core_version=1,current_revision=0`, v41)
	// POS quota is part of every preview; the shared default is the fixture's normal state.
	mustExec(t, h.db, `INSERT INTO variant_pos_allocations
		(variant_id,mode,desired_mode,desired_quota,active_quota,remaining_quota,revision,transition_state)
		VALUES ($1::uuid,'shared','shared',0,0,0,1,'stable')
		ON CONFLICT (variant_id) DO UPDATE SET mode='shared',desired_mode='shared',
		desired_quota=0,active_quota=0,remaining_quota=0,revision=1,transition_state='stable'`, v41)
	if err := h.simulator.Report(context.Background(), channelA, sku41, 7); err != nil {
		t.Fatal(err)
	}
}

type benchmarkTimeoutAdapter struct {
	*allocationTestAdapter
	remaining int32
}

func (a *benchmarkTimeoutAdapter) Push(ctx context.Context, request PushRequest) (PushResult, error) {
	if atomic.AddInt32(&a.remaining, -1) >= 0 {
		a.mu.Lock()
		a.pushed = append(a.pushed, request.ChannelID)
		a.mu.Unlock()
		return PushResult{}, errors.New("simulated adapter timeout")
	}
	return a.allocationTestAdapter.Push(ctx, request)
}

type queryCounter struct {
	mu      sync.Mutex
	count   int64
	latency time.Duration
}

type queryCounterKey struct{}

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryCounterKey{}, time.Now())
}

func (c *queryCounter) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	start, ok := ctx.Value(queryCounterKey{}).(time.Time)
	if !ok {
		return
	}
	c.mu.Lock()
	c.count++
	c.latency += time.Since(start)
	c.mu.Unlock()
}

func (c *queryCounter) reset() {
	c.mu.Lock()
	c.count = 0
	c.latency = 0
	c.mu.Unlock()
}

func (c *queryCounter) snapshot() (int64, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count, c.latency
}

func newCountedPool(t *testing.T, h *harness, counter *queryCounter) *pgxpool.Pool {
	t.Helper()
	config := h.pool.Config()
	config.ConnConfig = config.ConnConfig.Copy()
	config.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func aggregateBenchmarkSamples(scenario, mode string, samples []benchmarkSample) benchmarkAggregate {
	aggregate := benchmarkAggregate{Scenario: scenario, Mode: mode, Samples: len(samples)}
	discovered := make([]time.Duration, 0, len(samples))
	started := make([]time.Duration, 0, len(samples))
	verified := make([]time.Duration, 0, len(samples))
	step := make([]time.Duration, 0, len(samples))
	recovery := make([]time.Duration, 0, len(samples))
	for _, sample := range samples {
		if sample.CommitToDiscoveredMS > 0 {
			discovered = append(discovered, time.Duration(sample.CommitToDiscoveredMS*float64(time.Millisecond)))
		}
		if sample.CommitToStartedMS > 0 {
			started = append(started, time.Duration(sample.CommitToStartedMS*float64(time.Millisecond)))
		}
		if sample.CommitToVerifiedMS > 0 {
			verified = append(verified, time.Duration(sample.CommitToVerifiedMS*float64(time.Millisecond)))
		}
		step = append(step, time.Duration(sample.StepMS*float64(time.Millisecond)))
		if sample.RecoveryMS > 0 {
			recovery = append(recovery, time.Duration(sample.RecoveryMS*float64(time.Millisecond)))
		}
		aggregate.Queries += sample.Queries
		aggregate.QueryMS += sample.QueryMS
		aggregate.BufferHits += sample.BufferHits
		aggregate.BufferReads += sample.BufferReads
		aggregate.PlansCreated += sample.PlansCreated
		aggregate.PlansSuperseded += sample.PlansSuperseded
		aggregate.RemoteWrites += sample.RemoteWrites
		aggregate.Retries += sample.Retries
	}
	aggregate.CommitToDiscoveredMS = summariseAllocationPerf(discovered)
	aggregate.CommitToStartedMS = summariseAllocationPerf(started)
	aggregate.CommitToVerifiedMS = summariseAllocationPerf(verified)
	aggregate.StepMS = summariseAllocationPerf(step)
	aggregate.RecoveryMS = summariseAllocationPerf(recovery)
	return aggregate
}

func (r benchmarkReport) markdown() string {
	var out strings.Builder
	out.WriteString("| Scenario | Mode | Samples | Discover p50/p95 ms | Start p50/p95 ms | Verify p50/p95 ms | Step ms | Queries | Query ms | Buffers hit/read | Plans | Superseded | Remote writes | Retries | Recovery ms |\n")
	out.WriteString("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, item := range r.Scenarios {
		fmt.Fprintf(&out, "| %s | %s | %d | %.2f / %.2f | %.2f / %.2f | %.2f / %.2f | %.2f | %d | %.1f | %d / %d | %d | %d | %d | %d | %.2f |\n",
			item.Scenario, item.Mode, item.Samples,
			item.CommitToDiscoveredMS.P50MS, item.CommitToDiscoveredMS.P95MS,
			item.CommitToStartedMS.P50MS, item.CommitToStartedMS.P95MS,
			item.CommitToVerifiedMS.P50MS, item.CommitToVerifiedMS.P95MS,
			item.StepMS.P50MS, item.Queries, item.QueryMS,
			item.BufferHits, item.BufferReads,
			item.PlansCreated, item.PlansSuperseded, item.RemoteWrites, item.Retries,
			item.RecoveryMS.P50MS)
	}
	return out.String()
}
