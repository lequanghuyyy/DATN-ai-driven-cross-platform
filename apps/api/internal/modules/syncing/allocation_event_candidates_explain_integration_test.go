//go:build integration

package syncing

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// This fixture is a measurement, not a correctness test. It exists to answer one question
// with plans rather than intuition: does allocation candidate discovery need an index on
// sync_events(variant_id, version), and does the outbox-driven shape beat the balance scan?
//
// It is opt-in because 20k variants and ~240k historical events take longer than the normal
// suite. Run it on the same PostgreSQL the integration suite uses:
//
//	$env:ALLOCATION_EXPLAIN='1'
//	go test -tags integration -count=1 -run '^TestAllocationCandidateQueryPlans$' -v ./internal/modules/syncing/
const (
	explainProductID      = "10000000-0000-4000-8000-0000000000e1"
	explainVariantCount   = 20000
	explainChangedCount   = 2000
	explainHistoryPerSKU  = 12
	explainCandidateLimit = explainChangedCount + 100
)

// coreOutboxDrivenCandidateSelect is query A from the phase brief: start at the outbox and
// group its rows down to one candidate per variant. It is deliberately test-only. An
// outbox-driven selector cannot discover a membership event whose Core version is already at
// the allocation watermark; it ignores the independent membership revision. The production
// selector covers that signal without scanning the append-only event history for every variant.
const coreOutboxDrivenCandidateSelect = `SELECT b.variant_id::text,
		max(e.version)::bigint,
		b.version,
		COALESCE(s.core_version,0)::bigint,
		true
	FROM sync_events e
	JOIN inventory_balances b ON b.variant_id=e.variant_id
	JOIN product_variants v ON v.id=b.variant_id AND v.is_active
	JOIN products p ON p.id=v.product_id AND p.status='active'
	LEFT JOIN variant_allocation_state s ON s.variant_id=b.variant_id
	WHERE e.version > COALESCE(s.core_version,0)
	  AND e.operation <> 'resync'
	  AND ` + coreAllocationEligibility + `
	GROUP BY b.variant_id,b.version,s.core_version,b.updated_at
	ORDER BY b.updated_at,b.variant_id
	LIMIT $1`

func TestAllocationCandidateQueryPlans(t *testing.T) {
	if os.Getenv("ALLOCATION_EXPLAIN") != "1" {
		t.Skip("set ALLOCATION_EXPLAIN=1 to build the large fixture and print EXPLAIN plans")
	}
	h := newHarness(t)
	ctx := context.Background()
	// Keep the two demo variants out of the measurement. They have no outbox events and are
	// recorded as already published, so both selectors exclude them.
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	seedAllocationExplainFixture(t, h, ctx)

	// The migration may already carry the candidate index. Drop it here so the first
	// measurement is genuinely the no-index shape; this schema is disposable.
	mustExec(t, h.db, `DROP INDEX IF EXISTS sync_events_variant_version`)
	mustExec(t, h.db, `ANALYZE sync_events`)
	mustExec(t, h.db, `ANALYZE inventory_balances`)
	mustExec(t, h.db, `ANALYZE variant_allocation_state`)
	mustExec(t, h.db, `ANALYZE channel_listings`)

	legacy, err := queryLegacyCandidates(ctx, h.pool, explainCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	events, err := queryEventCandidates(ctx, h.pool, explainCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	outbox, err := queryExplainCandidates(ctx, h.pool, coreOutboxDrivenCandidateSelect, explainCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy) != explainChangedCount || len(events) != explainChangedCount || len(outbox) != explainChangedCount {
		t.Fatalf("fixture does not exercise the same candidate set: legacy=%d event=%d outbox=%d want=%d",
			len(legacy), len(events), len(outbox), explainChangedCount)
	}

	var eventRows, variantRows int64
	var eventSize string
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events`).Scan(&eventRows); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE product_id=$1::uuid`,
		explainProductID).Scan(&variantRows); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT pg_size_pretty(pg_total_relation_size('sync_events'))`).Scan(&eventSize); err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture: %d variants, %d sync_events rows, sync_events total size %s, %d candidates",
		variantRows, eventRows, eventSize, explainChangedCount)

	// Warm the shared buffers first. The worker polls continuously, so the steady-state
	// measurement is the warm one; a cold first run would measure the fixture, not the query.
	for _, query := range []string{coreOutboxDrivenCandidateSelect, coreEventCandidateSelect, coreLegacyCandidateSelect} {
		_ = explainCandidateQuery(t, h.pool, query, explainCandidateLimit)
	}
	t.Logf("without sync_events_variant_version\nquery A (outbox-driven):\n%s\nquery B (Core watermark, lateral):\n%s\nlegacy balance scan:\n%s",
		explainCandidateQuery(t, h.pool, coreOutboxDrivenCandidateSelect, explainCandidateLimit),
		explainCandidateQuery(t, h.pool, coreEventCandidateSelect, explainCandidateLimit),
		explainCandidateQuery(t, h.pool, coreLegacyCandidateSelect, explainCandidateLimit))

	mustExec(t, h.db, `CREATE INDEX sync_events_variant_version ON sync_events(variant_id,version)`)
	mustExec(t, h.db, `ANALYZE sync_events`)

	legacy, err = queryLegacyCandidates(ctx, h.pool, explainCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	events, err = queryEventCandidates(ctx, h.pool, explainCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	outbox, err = queryExplainCandidates(ctx, h.pool, coreOutboxDrivenCandidateSelect, explainCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy) != explainChangedCount || len(events) != explainChangedCount || len(outbox) != explainChangedCount {
		t.Fatalf("the index changed the answer: legacy=%d event=%d outbox=%d want=%d",
			len(legacy), len(events), len(outbox), explainChangedCount)
	}
	for _, query := range []string{coreOutboxDrivenCandidateSelect, coreEventCandidateSelect, coreLegacyCandidateSelect} {
		_ = explainCandidateQuery(t, h.pool, query, explainCandidateLimit)
	}
	var indexSize string
	if err := h.pool.QueryRow(ctx, `SELECT pg_size_pretty(pg_relation_size('sync_events_variant_version'))`).Scan(&indexSize); err != nil {
		t.Fatal(err)
	}
	t.Logf("with sync_events_variant_version (index size %s)\nquery A (outbox-driven):\n%s\nquery B (Core watermark, lateral):\n%s\nlegacy balance scan:\n%s",
		indexSize,
		explainCandidateQuery(t, h.pool, coreOutboxDrivenCandidateSelect, explainCandidateLimit),
		explainCandidateQuery(t, h.pool, coreEventCandidateSelect, explainCandidateLimit),
		explainCandidateQuery(t, h.pool, coreLegacyCandidateSelect, explainCandidateLimit))
	// Production discovers one variant per Step. The larger limit above makes the candidate
	// sets comparable, while this second sample records the actual LIMIT 1 shape and whether the
	// updated_at ordering can stop work early in the idle/low-change case.
	t.Logf("with sync_events_variant_version, production LIMIT 1\nquery A (outbox-driven):\n%s\nquery B (Core watermark, lateral):\n%s\nlegacy balance scan:\n%s",
		explainCandidateQuery(t, h.pool, coreOutboxDrivenCandidateSelect, 1),
		explainCandidateQuery(t, h.pool, coreEventCandidateSelect, 1),
		explainCandidateQuery(t, h.pool, coreLegacyCandidateSelect, 1))
}

func seedAllocationExplainFixture(t *testing.T, h *harness, ctx context.Context) {
	t.Helper()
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
	changedSKU := fmt.Sprintf("EXPLAIN-%06d", explainChangedCount)
	exec(`INSERT INTO products(id,name,category,is_active)
		VALUES($1::uuid,'Allocation explain fixture','FOOTWEAR',true)`, explainProductID)
	exec(`INSERT INTO product_variants(id,product_id,sku,color,size,price_minor,is_active)
		SELECT ('40000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,$1::uuid,
			'EXPLAIN-'||lpad(i::text,6,'0'),'BLACK',i::text,1000,true
		FROM generate_series(1,$2::int) AS i`, explainProductID, explainVariantCount)
	exec(`INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version,updated_at)
		SELECT v.id,10,0,0,1,clock_timestamp()-(substring(v.sku from 9)::int%1000)*interval '1 millisecond'
		FROM product_variants v WHERE v.product_id=$1::uuid`, explainProductID)
	// The first explainChangedCount variants moved on: a Core version bump and one new event.
	// Every other variant has only delivered history at its current watermark.
	exec(`UPDATE inventory_balances b
		SET version=2,updated_at=clock_timestamp()
		FROM product_variants v
		WHERE v.id=b.variant_id AND v.product_id=$1::uuid AND v.sku <= $2`,
		explainProductID, changedSKU)
	exec(`INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		SELECT id,0,1,1 FROM product_variants WHERE product_id=$1::uuid`, explainProductID)
	exec(`INSERT INTO channel_listings(channel_id,variant_id,external_sku,listed,quantity_basis,allocation_state)
		SELECT $1::uuid,id,'EXPLAIN-EXT-'||lpad(substring(sku from 9)::int::text,6,'0'),true,'ats','participating'
		FROM product_variants WHERE product_id=$2::uuid`, channelA, explainProductID)
	exec(`INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version,state,delivered_at,occurred_at)
		SELECT v.id,v.sku,'adjusted','adjust','{}'::jsonb,'{}'::jsonb,1,'delivered',
			clock_timestamp(),clock_timestamp()-(g||' minutes')::interval
		FROM product_variants v CROSS JOIN generate_series(1,$2::int) AS g
		WHERE v.product_id=$1::uuid`, explainProductID, explainHistoryPerSKU)
	exec(`INSERT INTO sync_events(variant_id,sku,operation,source,before,after,version,state)
		SELECT v.id,v.sku,'adjusted','adjust','{}'::jsonb,'{}'::jsonb,2,'pending'
		FROM product_variants v WHERE v.product_id=$1::uuid AND v.sku <= $2`,
		explainProductID, changedSKU)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func queryExplainCandidates(ctx context.Context, q allocationCandidateQuerier, query string, limit int) ([]AllocationCandidate, error) {
	rows, err := q.Query(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := []AllocationCandidate{}
	for rows.Next() {
		var candidate AllocationCandidate
		if err := rows.Scan(&candidate.VariantID, &candidate.LatestEventVersion, &candidate.CoreVersion,
			&candidate.WatermarkVersion, &candidate.EventTriggered); err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

func explainCandidateQuery(t *testing.T, pool *pgxpool.Pool, query string, limit int) string {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		"EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT) "+query, limit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}
