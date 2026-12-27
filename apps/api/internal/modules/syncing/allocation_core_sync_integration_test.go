//go:build integration

package syncing

import (
	"context"
	"strings"
	"sync"
	"testing"
)

const coreSyncTestActor = "50000000-0000-4000-8000-0000000000f1"

// markAllocationSynced records the current Core version as already published for a variant.
// It isolates discovery tests from the second demo SKU without touching its listings.
// selectWorkflowVariant records which SKU the active publication workflow owns.
func selectWorkflowVariant(t *testing.T, h *harness, variantID, sku string) {
	t.Helper()
	mustExec(t, h.db, `INSERT INTO channel_publication_workflow_variants(workflow_id,variant_id,sku)
		SELECT id,$1::uuid,$2 FROM channel_publication_workflows`, variantID, sku)
}

func markAllocationSynced(t *testing.T, h *harness, variantID string) {
	t.Helper()
	mustExec(t, h.db, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		SELECT $1::uuid,0,1,b.version FROM inventory_balances b WHERE b.variant_id=$1::uuid
		ON CONFLICT(variant_id) DO UPDATE SET core_version=EXCLUDED.core_version,updated_at=clock_timestamp()`, variantID)
}

func newCoreSyncTestOrchestrator(h *harness, adapter *allocationTestAdapter) *AllocationOrchestrator {
	return NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
}

func countCorePlans(t *testing.T, h *harness, variantID, status string) int64 {
	t.Helper()
	var count int64
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM allocation_plans
		WHERE variant_id=$1::uuid AND plan_kind IN ('core_sync','core_reallocation')
		AND ($2='' OR status=$2)`, variantID, status).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func recordCoreSyncEvent(t *testing.T, h *harness, variantID, sku string) int64 {
	t.Helper()
	version := bumpCoreVersion(t, h, variantID)
	insertAllocationEvent(t, h, variantID, sku, "adjusted", "pending", version)
	return version
}

func TestCoreSyncDiscoveryFindsOnlyEventBackedVariant(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	recordCoreSyncEvent(t, h, v41, sku41)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	candidate, err := orchestrator.discoverCoreSyncEventCandidate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if candidate != v41 {
		t.Fatalf("candidate = %q, want the unsynced variant %q", candidate, v41)
	}

	markAllocationSynced(t, h, v41)
	candidate, err = orchestrator.discoverCoreSyncEventCandidate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if candidate != "" {
		t.Fatalf("approved variants remained candidates: %q", candidate)
	}
}

func TestCoreSyncDiscoverySkipsPublicationWorkflow(t *testing.T) {
	for _, state := range []string{"publishing", "allocating"} {
		t.Run(state, func(t *testing.T) {
			h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			recordCoreSyncEvent(t, h, v41, sku41)
			mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
				VALUES ($1::uuid,'core-sync-workflow@example.com',repeat('x',32),'ADMIN')`, coreSyncTestActor)
			mustExec(t, h.db, `INSERT INTO channel_publication_workflows
				(product_id,product_version,state,request_key,fingerprint,actor_user_id,selected_variant_ids)
				VALUES ('10000000-0000-4000-8000-000000000001',1,$3,$4,repeat('0',64),$1::uuid,$2::jsonb)`,
				coreSyncTestActor, `["`+v41+`"]`, state, "core-sync-workflow-"+state)
			selectWorkflowVariant(t, h, v41, sku41)
			orchestrator := newCoreSyncTestOrchestrator(h, adapter)

			candidate, err := orchestrator.discoverCoreSyncEventCandidate(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if candidate != "" {
				t.Fatalf("a variant owned by a %s publication workflow became an automatic candidate: %q", state, candidate)
			}
		})
	}
}

func TestCoreSyncPlanningCreatesProjectedPlan(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	recordCoreSyncEvent(t, h, v41, sku41)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	if planned, err := orchestrator.Step(ctx); err != nil || planned != 1 {
		t.Fatalf("automatic event discovery planned=%d err=%v", planned, err)
	}
	var planID, status string
	var coreVersion, liveVersion int64
	if err := h.pool.QueryRow(ctx, `SELECT p.id::text,p.status,p.core_version,b.version
		FROM allocation_plans p JOIN inventory_balances b ON b.variant_id=p.variant_id
		WHERE p.variant_id=$1::uuid AND p.plan_kind IN ('core_sync','core_reallocation')`, v41).
		Scan(&planID, &status, &coreVersion, &liveVersion); err != nil {
		t.Fatal(err)
	}
	if status != "projected" || coreVersion != liveVersion {
		t.Fatalf("projected plan = status %s core_version %d, live %d", status, coreVersion, liveVersion)
	}
	var items int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM allocation_plan_items WHERE plan_id=$1::uuid`, planID).Scan(&items); err != nil {
		t.Fatal(err)
	}
	if items != 1 {
		t.Fatalf("planned items = %d, want the one participating listing", items)
	}
	if items = countCorePlans(t, h, v41, "projected"); items != 1 {
		t.Fatalf("projected Core plans = %d, want 1", items)
	}
}

func TestCoreSyncConcurrentPlanningCreatesOneProjectedPlan(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	recordCoreSyncEvent(t, h, v41, sku41)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	start := make(chan struct{})
	results := make(chan bool, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			planned, err := orchestrator.planCoreSyncEventVariant(ctx, v41)
			results <- planned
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
	planned := 0
	for result := range results {
		if result {
			planned++
		}
	}
	if planned != 1 {
		t.Fatalf("concurrent planners reported %d created plans, want 1", planned)
	}
	if count := countCorePlans(t, h, v41, "projected"); count != 1 {
		t.Fatalf("projected Core plans = %d, want exactly one after concurrent planning", count)
	}
}

func TestCoreSyncProjectedPlanActivatesAndExecutesToCompletion(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	// The eBay listing is configured but excluded from allocation. POS verification counts
	// every listed channel, so an excluded listing must not remain listed with ATS quantities.
	mustExec(t, h.db, `UPDATE channel_listings SET listed=false,allocation_state='excluded',
		target_quantity=NULL,pushed_quantity=NULL,pushed_on_hand=NULL,reported_quantity=NULL,reported_on_hand=NULL
		WHERE id=$1::uuid`, listings[channelB])
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	recordCoreSyncEvent(t, h, v41, sku41)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	if planned, err := orchestrator.Step(ctx); err != nil || planned != 1 {
		t.Fatalf("plan Core sync: planned=%v err=%v", planned, err)
	}
	if activated, err := orchestrator.Step(ctx); err != nil || activated != 1 {
		t.Fatalf("activate projected Core plan: activated=%d err=%v", activated, err)
	}
	var planID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM allocation_plans
		WHERE variant_id=$1::uuid AND plan_kind IN ('core_sync','core_reallocation')`, v41).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	execution, err := orchestrator.GetAllocationExecution(ctx, planID)
	if err != nil {
		t.Fatal(err)
	}
	if execution.Status != "applying" || execution.Phase != "checking_conditions" {
		t.Fatalf("projected plan was not activated: %+v", execution)
	}
	for i := 0; i < 30; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatalf("execution step %d: %v", i, err)
		}
		execution, err = orchestrator.GetAllocationExecution(ctx, planID)
		if err != nil {
			t.Fatal(err)
		}
		if execution.Status == "completed" {
			break
		}
	}
	if execution.Status != "completed" || execution.Phase != "completed" {
		t.Fatalf("automatic Core plan did not complete: %+v", execution)
	}
	var approvedCoreVersion int64
	if err := h.pool.QueryRow(ctx, `SELECT core_version FROM variant_allocation_state WHERE variant_id=$1::uuid`, v41).Scan(&approvedCoreVersion); err != nil {
		t.Fatal(err)
	}
	if approvedCoreVersion != execution.CoreVersion {
		t.Fatalf("approved Core version = %d, plan version = %d", approvedCoreVersion, execution.CoreVersion)
	}
	candidate, err := orchestrator.discoverCoreSyncEventCandidate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if candidate == v41 {
		t.Fatal("a completed Core plan left the variant eligible for another automatic plan")
	}
}

func TestCoreSyncPlanningSkipsOpenPlan(t *testing.T) {
	for _, tc := range []struct{ status, phase string }{
		{"paused", "paused_data_changed"},
		{"blocked", "blocked"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			recordCoreSyncEvent(t, h, v41, sku41)
			preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
			mustExec(t, h.db, `UPDATE allocation_plans SET status=$2,execution_phase=$3 WHERE id=$1::uuid`,
				preview.ID, tc.status, tc.phase)
			orchestrator := newCoreSyncTestOrchestrator(h, adapter)

			candidate, err := orchestrator.discoverCoreSyncEventCandidate(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if candidate != "" {
				t.Fatalf("a %s plan did not remove the variant from discovery: %q", tc.status, candidate)
			}
			planned, err := orchestrator.planCoreSyncEventVariant(ctx, v41)
			if err != nil {
				t.Fatal(err)
			}
			if planned {
				t.Fatalf("a %s plan allowed another automatic Core plan", tc.status)
			}
			if count := countCorePlans(t, h, v41, ""); count != 0 {
				t.Fatalf("automatic Core plans created beside a %s plan: %d", tc.status, count)
			}
		})
	}
}

func TestCoreSyncPlanningHandlesJoiningAndLeaving(t *testing.T) {
	for _, state := range []string{"joining", "leaving"} {
		t.Run(state, func(t *testing.T) {
			h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			recordAllocationMembershipChange(t, h, listings[channelA], channelA, v41, sku41, state, coreSyncTestActor)
			orchestrator := newCoreSyncTestOrchestrator(h, adapter)

			candidate, err := orchestrator.discoverCoreSyncEventCandidate(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if candidate != v41 {
				t.Fatalf("a %s listing did not become a candidate: %q", state, candidate)
			}
			planned, err := orchestrator.planCoreSyncEventVariant(ctx, v41)
			if err != nil || !planned {
				t.Fatalf("plan %s membership: planned=%v err=%v", state, planned, err)
			}
			var planKind, plannedState string
			if err := h.pool.QueryRow(ctx, `SELECT p.plan_kind,i.planned_state
				FROM allocation_plans p JOIN allocation_plan_items i ON i.plan_id=p.id
				WHERE p.variant_id=$1::uuid AND i.listing_id=$2::uuid`, v41, listings[channelA]).
				Scan(&planKind, &plannedState); err != nil {
				t.Fatal(err)
			}
			if planKind != "core_reallocation" || plannedState != state {
				t.Fatalf("%s membership planned as kind=%s state=%s", state, planKind, plannedState)
			}
		})
	}
}

func TestCoreSyncPreviewSupersedesStaleCoreVersion(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
	mustExec(t, h.db, `UPDATE inventory_balances SET version=version+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid`, v41)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	if err := orchestrator.prepareCoreSyncPreview(ctx, preview); err != nil {
		t.Fatal(err)
	}
	var status, lastError string
	if err := h.pool.QueryRow(ctx, `SELECT status,COALESCE(last_error,'') FROM allocation_plans WHERE id=$1::uuid`, preview.ID).
		Scan(&status, &lastError); err != nil {
		t.Fatal(err)
	}
	if status != "superseded" || !strings.Contains(lastError, "Core or allocation state changed") {
		t.Fatalf("stale Core preview = status %s error %q", status, lastError)
	}
}

func TestCoreSyncPreviewSupersedesStalePOSRevision(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
	mustExec(t, h.db, `UPDATE variant_pos_allocations SET revision=revision+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid`, v41)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	if err := orchestrator.prepareCoreSyncPreview(ctx, preview); err != nil {
		t.Fatal(err)
	}
	var status, lastError string
	if err := h.pool.QueryRow(ctx, `SELECT status,COALESCE(last_error,'') FROM allocation_plans WHERE id=$1::uuid`, preview.ID).
		Scan(&status, &lastError); err != nil {
		t.Fatal(err)
	}
	if status != "superseded" || !strings.Contains(lastError, "POS quota changed") {
		t.Fatalf("stale POS preview = status %s error %q", status, lastError)
	}
}

func TestDisabledCoreSyncStillExecutesApplyingPlan(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).WithCoreSync(false)

	advanced, err := orchestrator.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if advanced != 0 || countCorePlans(t, h, v41, "") != 0 {
		t.Fatalf("disabled Core Sync started automatic work: advanced=%d plans=%d", advanced, countCorePlans(t, h, v41, ""))
	}
	if _, err := orchestrator.StartAllocation(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	advanced, err = orchestrator.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if advanced != 1 {
		t.Fatalf("explicit applying plan did not advance with Core Sync disabled: %d", advanced)
	}
	execution, err := orchestrator.GetAllocationExecution(ctx, preview.ID)
	if err != nil {
		t.Fatal(err)
	}
	if execution.Status != "applying" || len(execution.Steps) == 0 {
		t.Fatalf("explicit plan stopped when Core Sync was disabled: %+v", execution)
	}
}

func TestManualAllocationPreviewsRemainIndependent(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	service := NewInventoryResyncService(h.pool, adapter).WithAllocation(policy).WithAllocationReader(adapter)
	preview := func() AllocationPlanPreview {
		plan, err := service.PreviewAllocation(context.Background(), AllocationPreviewRequest{
			VariantID: v41, ListingIDs: []string{listings[channelA]}, Interactive: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !plan.CanExecute {
			t.Fatalf("manual preview is not executable: %+v", plan.Issues)
		}
		return plan
	}
	first, second := preview(), preview()
	if first.AllocationRevision == second.AllocationRevision {
		t.Fatalf("manual previews reused allocation revision %d", first.AllocationRevision)
	}
	var projected int64
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM allocation_plans
		WHERE variant_id=$1::uuid AND status='projected'`, v41).Scan(&projected); err != nil {
		t.Fatal(err)
	}
	if projected != 2 {
		t.Fatalf("manual previews = %d projected plans, want 2 independent plans", projected)
	}
}
