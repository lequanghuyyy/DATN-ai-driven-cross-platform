//go:build integration

package syncing

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func insertAllocationEvent(t *testing.T, h *harness, variantID, sku, operation, state string, version int64) int64 {
	t.Helper()
	id, err := insertAllocationEventValue(context.Background(), h.pool, variantID, sku, operation, state, version)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type eventExecer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func insertAllocationEventValue(ctx context.Context, q eventExecer, variantID, sku, operation, state string, version int64) (int64, error) {
	var id int64
	snapshot := `{"on_hand":50,"reserved":0,"safety_buffer":0,"available_to_sell":50}`
	err := q.QueryRow(ctx, `INSERT INTO sync_events
		(variant_id,sku,operation,source,before,after,version,state,delivered_at)
		VALUES($1::uuid,$2,$3,'adjust',$6::jsonb,$6::jsonb,$4,$5::varchar,
			CASE WHEN $5::varchar='delivered' THEN clock_timestamp() ELSE NULL END)
		RETURNING id`, variantID, sku, operation, version, state, snapshot).Scan(&id)
	return id, err
}

func insertAllocationEventWith(t *testing.T, q eventExecer, variantID, sku, operation, state string, version int64) int64 {
	t.Helper()
	id, err := insertAllocationEventValue(context.Background(), q, variantID, sku, operation, state, version)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func bumpCoreVersion(t *testing.T, h *harness, variantID string) int64 {
	t.Helper()
	version, err := bumpCoreVersionValue(context.Background(), h.pool, variantID)
	if err != nil {
		t.Fatal(err)
	}
	return version
}

type coreVersionExecer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func bumpCoreVersionValue(ctx context.Context, q coreVersionExecer, variantID string) (int64, error) {
	var version int64
	err := q.QueryRow(ctx, `UPDATE inventory_balances
		SET version=version+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid RETURNING version`, variantID).Scan(&version)
	return version, err
}

func bumpCoreVersionTx(t *testing.T, tx pgx.Tx, variantID string) int64 {
	t.Helper()
	version, err := bumpCoreVersionValue(context.Background(), tx, variantID)
	if err != nil {
		t.Fatal(err)
	}
	return version
}

func candidateIDs(candidates []AllocationCandidate) []string {
	ids := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.VariantID)
	}
	sort.Strings(ids)
	return ids
}

func TestEventCandidateDiscoveryFindsNewEvent(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerShadow)
	version := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "delivered", version)

	candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].VariantID != v41 {
		t.Fatalf("candidates = %+v, want one for %s", candidates, v41)
	}
	candidate := candidates[0]
	if candidate.LatestEventVersion != version || candidate.CoreVersion != version ||
		candidate.WatermarkVersion != version-1 || !candidate.EventTriggered {
		t.Fatalf("candidate did not carry the latest event and watermark: %+v", candidate)
	}
}

func TestEventCandidateDiscoveryCoalescesMultipleEvents(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	var latest int64
	for i := 0; i < 3; i++ {
		latest = bumpCoreVersion(t, h, v41)
		insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", latest)
	}

	candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].VariantID != v41 || candidates[0].LatestEventVersion != latest {
		t.Fatalf("multiple events were not coalesced to one latest candidate: %+v", candidates)
	}
}

func TestEventCandidateDiscoveryFindsMultipleVariants(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	for _, fixture := range []struct{ variantID, sku string }{{v41, sku41}, {v42, sku42}} {
		version := bumpCoreVersion(t, h, fixture.variantID)
		insertAllocationEvent(t, h, fixture.variantID, fixture.sku, "adjusted", "pending", version)
	}

	candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := candidateIDs(candidates), []string{v41, v42}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}

func TestEventCandidateDiscoveryDeduplicatesSameVersion(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	version := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "delivered", version)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)

	candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].LatestEventVersion != version {
		t.Fatalf("duplicate events became duplicate candidates: %+v", candidates)
	}
}

func TestEventCandidateDiscoveryKeepsNewestVersionWhenOlderArrivesLater(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	older := bumpCoreVersion(t, h, v41)
	newer := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", newer)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", older)

	candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].LatestEventVersion != newer {
		t.Fatalf("an older event inserted later displaced the newest version: %+v", candidates)
	}
}

func TestEventCandidateDiscoveryIncludesDeliveredAndDeadEvents(t *testing.T) {
	for _, state := range []string{"delivered", "dead"} {
		t.Run(state, func(t *testing.T) {
			h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			version := bumpCoreVersion(t, h, v41)
			insertAllocationEvent(t, h, v41, sku41, "adjusted", state, version)

			candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
			if err != nil {
				t.Fatal(err)
			}
			if len(candidates) != 1 || candidates[0].LatestEventVersion != version {
				t.Fatalf("a %s event was hidden from allocation: %+v", state, candidates)
			}
		})
	}
}

func TestEventCandidateDiscoveryIgnoresHistoricalVersionZeroAudit(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v42)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "delivered", 0)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("version-0 audit rows triggered allocation: %+v", candidates)
	}
	legacy, err := queryLegacyCandidates(ctx, h.pool, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy) != 1 || legacy[0] != v41 {
		t.Fatalf("fixture no longer demonstrates the legacy/event difference: %v", legacy)
	}
}

func TestEventCandidateDiscoveryRequiresNewerVersion(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("variants without a new event became candidates: %+v", candidates)
	}

	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", 1)
	candidates, err = orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("an event at the watermark became a candidate: %+v", candidates)
	}
}

func TestEventCandidateDiscoveryRequiresParticipatingListing(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	version := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)
	mustExec(t, h.db, `UPDATE channel_listings SET allocation_state='excluded' WHERE variant_id=$1::uuid`, v41)

	candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("a variant without a participating listing became a candidate: %+v", candidates)
	}
}

func TestEventCandidateDiscoveryIncludesJoiningAndLeavingMembership(t *testing.T) {
	for _, state := range []string{"joining", "leaving"} {
		t.Run(state, func(t *testing.T) {
			h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			mustExec(t, h.db, `UPDATE channel_listings SET allocation_state=$2 WHERE id=$1::uuid`,
				listings[channelA], state)

			candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
			if err != nil {
				t.Fatal(err)
			}
			if len(candidates) != 1 || candidates[0].VariantID != v41 ||
				candidates[0].EventTriggered || candidates[0].LatestEventVersion != 0 {
				t.Fatalf("a %s listing was not discovered as membership work: %+v", state, candidates)
			}
		})
	}
}

func TestEventCandidateDiscoverySkipsOpenPlans(t *testing.T) {
	for _, tc := range []struct{ status, phase string }{
		{"applying", "checking_conditions"},
		{"paused", "paused_data_changed"},
		{"blocked", "blocked"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			version := bumpCoreVersion(t, h, v41)
			insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)
			preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
			mustExec(t, h.db, `UPDATE allocation_plans SET status=$2,execution_phase=$3 WHERE id=$1::uuid`,
				preview.ID, tc.status, tc.phase)

			candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
			if err != nil {
				t.Fatal(err)
			}
			if len(candidates) != 0 {
				t.Fatalf("a %s plan left the variant in event discovery: %+v", tc.status, candidates)
			}
		})
	}
}

func TestEventCandidateDiscoverySkipsProjectedCorePlan(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	version := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
	mustExec(t, h.db, `UPDATE allocation_plans SET plan_kind='core_sync' WHERE id=$1::uuid`, preview.ID)

	candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("a projected Core plan left the variant in event discovery: %+v", candidates)
	}
}

func TestEventCandidateDiscoverySkipsActivePublicationWorkflowAndInactiveCatalog(t *testing.T) {
	t.Run("publication workflow", func(t *testing.T) {
		h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
		ctx := context.Background()
		markAllocationSynced(t, h, v41)
		markAllocationSynced(t, h, v42)
		version := bumpCoreVersion(t, h, v41)
		insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)
		mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
			VALUES ($1::uuid,'event-discovery-workflow@example.com',repeat('x',32),'ADMIN')`, coreSyncTestActor)
		mustExec(t, h.db, `INSERT INTO channel_publication_workflows
			(product_id,product_version,state,request_key,fingerprint,actor_user_id,selected_variant_ids)
			VALUES ('10000000-0000-4000-8000-000000000001',1,'publishing','event-discovery-workflow',repeat('0',64),$1::uuid,$2::jsonb)`,
			coreSyncTestActor, `["`+v41+`"]`)

		candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		if len(candidates) != 0 {
			t.Fatalf("a publishing workflow left the variant in event discovery: %+v", candidates)
		}
	})
	t.Run("inactive variant", func(t *testing.T) {
		h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
		ctx := context.Background()
		markAllocationSynced(t, h, v41)
		markAllocationSynced(t, h, v42)
		version := bumpCoreVersion(t, h, v41)
		insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)
		mustExec(t, h.db, `UPDATE product_variants SET is_active=false WHERE id=$1::uuid`, v41)

		candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		if len(candidates) != 0 {
			t.Fatalf("an inactive variant became an event candidate: %+v", candidates)
		}
	})
}

func TestEventCandidateDiscoveryExcludesResyncEvents(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	version := bumpCoreVersion(t, h, v41)
	mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
		VALUES ($1::uuid,'event-resync@example.com',repeat('x',32),'ADMIN')`, coreSyncTestActor)
	mustExec(t, h.db, `INSERT INTO sync_events(channel_id,variant_id,sku,operation,source,before,after,
		version,target_listing_id,idempotency_key,requested_by)
		VALUES($1::uuid,$2::uuid,$3,'resync','admin','{}'::jsonb,'{}'::jsonb,$4,$5,'event-resync-key',$6::uuid)`,
		channelA, v41, sku41, version, listings[channelA], coreSyncTestActor)

	candidates, err := newCoreSyncTestOrchestrator(h, adapter).DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("a channel-local resync event triggered Core allocation: %+v", candidates)
	}
	legacy, err := queryLegacyCandidates(ctx, h.pool, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy) != 1 || legacy[0] != v41 {
		t.Fatalf("fixture no longer demonstrates a legacy-only Core change: %v", legacy)
	}
}

func TestEventCandidateDiscoverySurvivesOutOfOrderCommits(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	first, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(context.Background()) }()
	firstVersion := bumpCoreVersionTx(t, first, v41)
	firstID := insertAllocationEventWith(t, first, v41, sku41, "adjusted", "pending", firstVersion)

	second, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	secondVersion := bumpCoreVersionTx(t, second, v42)
	secondID := insertAllocationEventWith(t, second, v42, sku42, "adjusted", "pending", secondVersion)
	if err := second.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidateIDs(candidates); len(got) != 1 || got[0] != v42 {
		t.Fatalf("reader saw %v while the lower-id transaction was uncommitted, want only %s", got, v42)
	}
	if secondID <= firstID {
		t.Fatalf("identity order was not exercised: first id=%d second id=%d", firstID, secondID)
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	candidates, err = orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidateIDs(candidates); len(got) != 2 || got[0] != v41 || got[1] != v42 {
		t.Fatalf("the late-committing lower-id transaction was missed: %v", got)
	}
}

func TestEventCandidateDiscoverySerializesSameVariantVersions(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	first, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(context.Background()) }()
	firstVersion := bumpCoreVersionTx(t, first, v41)
	insertAllocationEventWith(t, first, v41, sku41, "adjusted", "pending", firstVersion)

	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		second, err := h.pool.Begin(context.Background())
		if err != nil {
			finished <- err
			return
		}
		defer func() { _ = second.Rollback(context.Background()) }()
		close(started)
		secondVersion, err := bumpCoreVersionValue(context.Background(), second, v41)
		if err != nil {
			finished <- err
			return
		}
		if _, err := insertAllocationEventValue(context.Background(), second, v41, sku41, "adjusted", "pending", secondVersion); err != nil {
			finished <- err
			return
		}
		finished <- second.Commit(context.Background())
	}()
	<-started
	select {
	case err := <-finished:
		t.Fatalf("the second writer did not wait for the first variant lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the second writer did not finish after the first committed")
	}

	candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].LatestEventVersion != firstVersion+1 ||
		candidates[0].CoreVersion != firstVersion+1 {
		t.Fatalf("same-variant serialization produced %+v, want one candidate at version %d", candidates, firstVersion+1)
	}
}

func TestEventCandidateDiscoverySupportsConcurrentReaders(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	version := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "delivered", version)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	const readers = 8
	start := make(chan struct{})
	results := make(chan []AllocationCandidate, readers)
	errs := make(chan error, readers)
	var wg sync.WaitGroup
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
			results <- candidates
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for candidates := range results {
		if got := candidateIDs(candidates); len(got) != 1 || got[0] != v41 {
			t.Fatalf("a concurrent reader saw %v, want only %s", got, v41)
		}
	}
}

func TestShadowObservationCreatesNoPlansOrRemoteWrites(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	version := bumpCoreVersion(t, h, v41)
	eventID := insertAllocationEvent(t, h, v41, sku41, "adjusted", "delivered", version)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerShadow)

	comparison, err := orchestrator.ObserveAllocationCandidates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if comparison.LegacyCount != 1 || comparison.EventCount != 1 || comparison.MatchedCount != 1 {
		t.Fatalf("shadow comparison did not see the same candidate: %+v", comparison)
	}
	if count := countCorePlans(t, h, v41, ""); count != 0 {
		t.Fatalf("shadow observation created %d Core plans", count)
	}
	var allPlans, syncJobs, watermark int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM allocation_plans WHERE variant_id=$1::uuid`, v41).Scan(&allPlans); err != nil {
		t.Fatal(err)
	}
	if allPlans != 0 {
		t.Fatalf("shadow observation created %d allocation plans of any kind", allPlans)
	}
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_jobs`).Scan(&syncJobs); err != nil {
		t.Fatal(err)
	}
	if syncJobs != 0 {
		t.Fatalf("shadow observation persisted %d delivery jobs", syncJobs)
	}
	if err := h.pool.QueryRow(ctx, `SELECT core_version FROM variant_allocation_state WHERE variant_id=$1::uuid`, v41).
		Scan(&watermark); err != nil {
		t.Fatal(err)
	}
	if watermark != version-1 {
		t.Fatalf("shadow observation advanced the Core watermark from %d to %d", version-1, watermark)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("shadow observation wrote to channels: %v", pushes)
	}
	var state string
	var attempts int
	var leaseSet bool
	if err := h.pool.QueryRow(ctx, `SELECT state,attempts,lease_until IS NOT NULL FROM sync_events WHERE id=$1`, eventID).
		Scan(&state, &attempts, &leaseSet); err != nil {
		t.Fatal(err)
	}
	if state != "delivered" || attempts != 0 || leaseSet {
		t.Fatalf("shadow observation changed delivery state: state=%s attempts=%d lease=%v", state, attempts, leaseSet)
	}
	last, runs := orchestrator.LastAllocationCandidateComparison()
	if runs != 1 || last.LegacyCount != 1 || last.EventCount != 1 {
		t.Fatalf("shadow observation was not recorded: runs=%d comparison=%+v", runs, last)
	}
}

func TestShadowModeKeepsLegacyPlanningAsPlanSource(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerShadow)

	advanced, err := orchestrator.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if advanced != 1 {
		t.Fatalf("shadow mode did not advance the legacy scan: %d", advanced)
	}
	if count := countCorePlans(t, h, v41, "projected"); count != 1 {
		t.Fatalf("legacy scan created %d projected Core plans, want 1", count)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("shadow planning wrote to a channel: %v", pushes)
	}
	last, runs := orchestrator.LastAllocationCandidateComparison()
	if runs != 1 || last.LegacyCount != 1 || last.EventCount != 0 || len(last.LegacyOnly) != 1 || last.LegacyOnly[0] != v41 {
		t.Fatalf("shadow did not record the legacy-only candidate: runs=%d comparison=%+v", runs, last)
	}
}

func TestScanModeDoesNotObserveCandidates(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	advanced, err := orchestrator.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if advanced != 1 {
		t.Fatalf("scan mode did not advance the legacy scan: %d", advanced)
	}
	if _, runs := orchestrator.LastAllocationCandidateComparison(); runs != 0 {
		t.Fatalf("scan mode ran %d shadow observations", runs)
	}
}

func TestEventTriggerModePlansFromOutbox(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v42)
	// A Core version bump without an outbox event is not an event-mode reason to plan.
	bumpCoreVersion(t, h, v41)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerEvent)

	if advanced, err := orchestrator.Step(ctx); err != nil || advanced != 0 {
		t.Fatalf("event mode planned without an outbox event: advanced=%d err=%v", advanced, err)
	}
	if count := countCorePlans(t, h, v41, ""); count != 0 {
		t.Fatalf("event mode created %d plans without an event", count)
	}

	version := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)
	if advanced, err := orchestrator.Step(ctx); err != nil || advanced != 1 {
		t.Fatalf("event mode did not plan the outbox candidate: advanced=%d err=%v", advanced, err)
	}
	if count := countCorePlans(t, h, v41, "projected"); count != 1 {
		t.Fatalf("event mode projected Core plans = %d, want 1", count)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("planning wrote to a channel before activation: %v", pushes)
	}
}

func TestUnknownTriggerModeIsRejectedWithoutPlanning(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode("bogus")

	if _, err := orchestrator.Step(ctx); !errors.Is(err, ErrAllocationTriggerModeInvalid) {
		t.Fatalf("Step error = %v, want %v", err, ErrAllocationTriggerModeInvalid)
	}
	if count := countCorePlans(t, h, v41, ""); count != 0 {
		t.Fatalf("unknown mode created %d plans", count)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("unknown mode wrote to a channel: %v", pushes)
	}
	if _, runs := orchestrator.LastAllocationCandidateComparison(); runs != 0 {
		t.Fatalf("unknown mode ran %d observations", runs)
	}
}
