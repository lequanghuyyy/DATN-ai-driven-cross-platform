//go:build integration

package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/receiving"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
)

func currentBalanceVersion(t *testing.T, h *harness, variantID string) int64 {
	t.Helper()
	var ver int64
	if err := h.pool.QueryRow(context.Background(), `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	return ver
}

func adjustStock(t *testing.T, h *harness, variantID, sku string, delta int32, reason string) (inventory.Adjustment, int64) {
	t.Helper()
	ver := currentBalanceVersion(t, h, variantID)
	key := fmt.Sprintf("adj-%s-%d", sku, time.Now().UnixNano())
	adj, err := h.adjust.Adjust(context.Background(), key, inventory.AdjustRequest{
		SKU:             sku,
		Delta:           delta,
		Reason:          reason,
		ExpectedVersion: ver,
	})
	if err != nil {
		t.Fatalf("adjustStock failed: %v", err)
	}
	return adj, currentBalanceVersion(t, h, variantID)
}

func advancePlanToCompletion(t *testing.T, orchestrator *AllocationOrchestrator, planID string) AllocationExecution {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 35; i++ {
		_, err := orchestrator.Step(ctx)
		if err != nil {
			t.Fatalf("step %d failed: %v", i, err)
		}
		exec, err := orchestrator.GetAllocationExecution(ctx, planID)
		if err != nil {
			t.Fatal(err)
		}
		if exec.Status == "completed" {
			return exec
		}
		if exec.Status == "paused" || exec.Status == "blocked" || exec.Status == "superseded" {
			t.Fatalf("plan unexpectedly ended in status %s (phase %s, error %s)", exec.Status, exec.Phase, exec.LastError)
		}
	}
	t.Fatalf("plan %s did not complete within step limit", planID)
	return AllocationExecution{}
}

func findLatestCorePlan(t *testing.T, h *harness, variantID string) (id, status, phase, kind string, coreVersion, allocRevision int64, found bool) {
	t.Helper()
	err := h.pool.QueryRow(context.Background(), `SELECT id::text, status, execution_phase, plan_kind, core_version, allocation_revision
		FROM allocation_plans WHERE variant_id=$1::uuid ORDER BY created_at DESC, id DESC LIMIT 1`, variantID).
		Scan(&id, &status, &phase, &kind, &coreVersion, &allocRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", "", 0, 0, false
	}
	if err != nil {
		t.Fatalf("findLatestCorePlan failed: %v", err)
	}
	return id, status, phase, kind, coreVersion, allocRevision, true
}

func prepareSingleParticipantHarness(t *testing.T) (*harness, *allocationTestAdapter, map[string]string) {
	t.Helper()
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	mustExec(t, h.db, `UPDATE channel_listings SET listed=false,allocation_state='excluded',
		target_quantity=NULL,pushed_quantity=NULL,pushed_on_hand=NULL,reported_quantity=NULL,reported_on_hand=NULL,
		target_version=0,pushed_version=0,target_allocation_revision=0
		WHERE id=$1::uuid`, listings[channelB])
	return h, adapter, listings
}

type cancelAfterPushAdapter struct {
	*allocationTestAdapter
	cancel context.CancelFunc
}

func (a *cancelAfterPushAdapter) Push(ctx context.Context, request PushRequest) (PushResult, error) {
	result, err := a.allocationTestAdapter.Push(ctx, request)
	if err == nil && result.Accepted {
		a.cancel()
	}
	return result, err
}

// 1. Single event: an adjustment creates an outbox event, event mode plans it, activates it,
// executes to completion, updates remote stock and Core watermark, and the dispatcher delivers it.
func TestEventMode_SingleAdjustment_PlansAndExecutesToCompletion(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	_, newVer := adjustStock(t, h, v41, sku41, 3, "goods-in")

	// Step 1: Discover event candidate and create projected plan.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 1 plan: advanced=%d err=%v", advanced, err)
	}
	planID, status, _, kind, coreVer, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || kind != "core_sync" && kind != "core_reallocation" || coreVer != newVer {
		t.Fatalf("projected plan mismatch: found=%v status=%s kind=%s coreVer=%d wantVer=%d", found, status, kind, coreVer, newVer)
	}

	// Step 2: Activate projected plan.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 2 activate: advanced=%d err=%v", advanced, err)
	}
	exec, err := orchestrator.GetAllocationExecution(ctx, planID)
	if err != nil || exec.Status != "applying" {
		t.Fatalf("plan was not activated: status=%s err=%v", exec.Status, err)
	}

	// Steps 3+: Advance plan to completion.
	completed := advancePlanToCompletion(t, orchestrator, planID)
	if completed.Status != "completed" {
		t.Fatalf("plan did not complete: %+v", completed)
	}

	// Check Core watermark advanced.
	var watermark int64
	if err := h.pool.QueryRow(ctx, `SELECT core_version FROM variant_allocation_state WHERE variant_id=$1::uuid`, v41).Scan(&watermark); err != nil {
		t.Fatal(err)
	}
	if watermark != newVer {
		t.Fatalf("approved watermark = %d, want %d", watermark, newVer)
	}

	// Dispatcher delivers the outbox event without any channel push.
	claimed, err := h.dispatch.Step(ctx)
	if err != nil || claimed == 0 {
		t.Fatalf("dispatcher step: claimed=%d err=%v", claimed, err)
	}
	event := h.latest(t, sku41)
	if event.State != StateDelivered {
		t.Fatalf("event state = %s, want %s", event.State, StateDelivered)
	}

	// Orchestrator is now idle.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 0 {
		t.Fatalf("idle step: advanced=%d err=%v", advanced, err)
	}
}

// 2. Burst coalescing: multiple adjustments arrive in rapid succession; event mode coalesces
// them into a single plan for the latest version and never creates intermediate plans.
func TestEventMode_BurstCoalescing_CreatesSinglePlanForLatestVersion(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	adjustStock(t, h, v41, sku41, 1, "burst-1")
	adjustStock(t, h, v41, sku41, 2, "burst-2")
	_, finalVer := adjustStock(t, h, v41, sku41, -1, "burst-3") // on_hand = 7 + 1 + 2 - 1 = 9

	// Step 1: Creates exactly 1 projected plan at finalVer.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 1: advanced=%d err=%v", advanced, err)
	}
	planID, status, _, _, coreVer, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || coreVer != finalVer {
		t.Fatalf("burst coalescing plan mismatch: found=%v status=%s coreVer=%d wantVer=%d", found, status, coreVer, finalVer)
	}
	if count := countCorePlans(t, h, v41, ""); count != 1 {
		t.Fatalf("total Core plans = %d, want exactly 1 coalesced plan", count)
	}

	// Activate and complete the plan.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("activate: advanced=%d err=%v", advanced, err)
	}
	advancePlanToCompletion(t, orchestrator, planID)

	// All 3 events are delivered by the dispatcher.
	for i := 0; i < 5; i++ {
		mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE variant_id=$1::uuid AND state IN ('pending','failed')`, v41)
		n, err := h.dispatch.Step(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	var undelivered int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events WHERE variant_id=$1::uuid AND state<>'delivered'`, v41).Scan(&undelivered); err != nil {
		t.Fatal(err)
	}
	if undelivered != 0 {
		t.Fatalf("%d outbox events remain undelivered", undelivered)
	}
}

// 3. Core version change during preview / activation: a stale plan is marked superseded,
// does not execute, and the variant remains eligible to replan at the new version.
func TestEventMode_CoreVersionChangeDuringPreview_SupersedesAndReplans(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	// Adjustment 1 creates V1 outbox event.
	_, v1 := adjustStock(t, h, v41, sku41, 1, "first-change")

	// Event mode step 1 discovers V1 and creates projected plan at V1.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 1 plan: advanced=%d err=%v", advanced, err)
	}
	planID, status, _, _, coreVer, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || coreVer != v1 {
		t.Fatalf("plan mismatch: found=%v status=%s coreVer=%d wantVer=%d", found, status, coreVer, v1)
	}

	// Adjustment 2 changes Core to V2 before activation.
	_, v2 := adjustStock(t, h, v41, sku41, 2, "second-change")

	// Step attempts activation: liveCoreVersion (V2) != planCoreVersion (V1).
	// activateProjectedCoreSync detects conflict and marks plan superseded.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("activate stale preview: advanced=%d err=%v", advanced, err)
	}
	var staleStatus, stalePhase string
	if err := h.pool.QueryRow(ctx, `SELECT status, execution_phase FROM allocation_plans WHERE id=$1::uuid`, planID).Scan(&staleStatus, &stalePhase); err != nil {
		t.Fatal(err)
	}
	if staleStatus != "superseded" || stalePhase != "blocked" {
		t.Fatalf("stale plan state = %s/%s, want superseded/blocked", staleStatus, stalePhase)
	}

	// Crucial: The variant was NOT lost and remains eligible! Next step discovers it at V2.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("replan step: advanced=%d err=%v", advanced, err)
	}
	newPlanID, newStatus, _, _, newCoreVer, _, found := findLatestCorePlan(t, h, v41)
	if !found || newPlanID == planID || newStatus != "projected" || newCoreVer != v2 {
		t.Fatalf("replanned plan mismatch: found=%v id=%s newStatus=%s coreVer=%d wantVer=%d", found, newPlanID, newStatus, newCoreVer, v2)
	}

	// Activate and complete new plan at V2.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("activate new plan: advanced=%d err=%v", advanced, err)
	}
	advancePlanToCompletion(t, orchestrator, newPlanID)
}

// 4. Concurrent auto-preview: two workers attempting to plan the same event candidate concurrently
// serialize under the variant lease; exactly one projected plan is created.
func TestEventMode_ConcurrentPlanning_CreatesSingleProjectedPlan(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	adjustStock(t, h, v41, sku41, 2, "concurrent-trigger")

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
	plannedCount := 0
	for r := range results {
		if r {
			plannedCount++
		}
	}
	if plannedCount != 1 {
		t.Fatalf("concurrent planning reported %d created plans, want 1", plannedCount)
	}
	if count := countCorePlans(t, h, v41, "projected"); count != 1 {
		t.Fatalf("projected Core plans = %d, want 1", count)
	}
}

// 5. Projected activation with WithCoreSync(false): event mode must still activate projected
// Core plans even when automatic Core discovery is disabled, so explicit work is not stranded.
func TestEventMode_ProjectedActivationWithCoreSyncDisabled(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)

	// Seed a projected plan.
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
	mustExec(t, h.db, `UPDATE allocation_plans SET plan_kind='core_sync' WHERE id=$1::uuid`, preview.ID)

	orchestrator := newCoreSyncTestOrchestrator(h, adapter).WithCoreSync(false)

	// Step must activate the projected plan!
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("Step with WithCoreSync(false): advanced=%d err=%v", advanced, err)
	}
	exec, err := orchestrator.GetAllocationExecution(ctx, preview.ID)
	if err != nil || exec.Status != "applying" {
		t.Fatalf("plan was not activated with WithCoreSync(false): status=%s err=%v", exec.Status, err)
	}

	// Further steps continue applying plan execution.
	advancePlanToCompletion(t, orchestrator, preview.ID)
}

// 6. Projected and applying plans survive separate worker restarts.
func TestEventMode_ApplyingPlanRestart_ContinuesExecution(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator1 := newCoreSyncTestOrchestrator(h, adapter)

	adjustStock(t, h, v41, sku41, 3, "restart-trigger")
	if _, err := orchestrator1.Step(ctx); err != nil {
		t.Fatal(err)
	}
	orchestrator2 := newCoreSyncTestOrchestrator(h, adapter)
	if _, err := orchestrator2.Step(ctx); err != nil {
		t.Fatal(err)
	}
	planID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "applying" {
		t.Fatalf("initial orchestrator plan status = %s, want applying", status)
	}

	// Construct new orchestrator instance simulating restart.
	orchestrator3 := newCoreSyncTestOrchestrator(h, adapter)
	completed := advancePlanToCompletion(t, orchestrator3, planID)
	if completed.Status != "completed" {
		t.Fatalf("restarted plan did not complete: %+v", completed)
	}
}

func TestEventMode_NewEventWhileApplyingPausesStalePlan(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	adjustStock(t, h, v41, sku41, 1, "first-applying-event")
	for i := 0; i < 2; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	planID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "applying" {
		t.Fatalf("initial plan status=%q found=%t, want applying", status, found)
	}
	adjustStock(t, h, v41, sku41, 2, "second-applying-event")
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	execution, err := orchestrator.GetAllocationExecution(ctx, planID)
	if err != nil || execution.Status != "paused" || len(adapter.pushes()) != 0 {
		t.Fatalf("stale applying plan was not paused before remote write: execution=%+v pushes=%v err=%v", execution, adapter.pushes(), err)
	}
	var oldWatermark, liveVersion int64
	if err := h.pool.QueryRow(ctx, `SELECT s.core_version,b.version FROM variant_allocation_state s
		JOIN inventory_balances b ON b.variant_id=s.variant_id WHERE s.variant_id=$1::uuid`, v41).
		Scan(&oldWatermark, &liveVersion); err != nil {
		t.Fatal(err)
	}
	if oldWatermark >= liveVersion {
		t.Fatalf("stale plan advanced watermark %d to live version %d", oldWatermark, liveVersion)
	}
	candidates, err := orchestrator.DiscoverEventCandidates(ctx, 10)
	if err != nil || len(candidates) != 0 {
		t.Fatalf("paused plan did not guard new automatic planning: candidates=%+v err=%v", candidates, err)
	}
}

func TestEventMode_RestartAfterRemoteWriteBeforeReadBackDoesNotPushAgain(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	_, version := adjustStock(t, h, v41, sku41, 3, "write-before-restart")
	for i := 0; i < 2; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	planID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "applying" {
		t.Fatalf("plan status=%q found=%t, want applying", status, found)
	}

	pushCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	interrupted := NewAllocationOrchestrator(h.pool, &cancelAfterPushAdapter{adapter, cancel}, adapter, nil, nil)
	for i := 0; i < 20 && pushCtx.Err() == nil; i++ {
		if _, err := interrupted.Step(pushCtx); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if pushCtx.Err() == nil || len(adapter.pushes()) != 1 {
		t.Fatalf("remote write was not interrupted at read-back: canceled=%t pushes=%v", pushCtx.Err() != nil, adapter.pushes())
	}
	var target int64
	var stepStatus string
	if err := h.pool.QueryRow(ctx, `SELECT target_quantity,status FROM allocation_execution_steps
		WHERE plan_id=$1::uuid AND direction IN ('increase','decrease')`, planID).Scan(&target, &stepStatus); err != nil {
		t.Fatal(err)
	}
	if stepStatus != "in_progress" {
		t.Fatalf("interrupted step status=%q, want in_progress", stepStatus)
	}
	var observed ChannelStockSnapshot
	observed, err := adapter.ReadStock(ctx, listings[channelA])
	if err != nil || observed.Quantity != target {
		t.Fatalf("remote write did not land before restart: observed=%+v target=%d err=%v", observed, target, err)
	}
	if _, err := h.pool.Exec(ctx, `UPDATE allocation_execution_steps SET lease_until=clock_timestamp()-interval '1 second'
		WHERE plan_id=$1::uuid AND status='in_progress'`, planID); err != nil {
		t.Fatal(err)
	}
	restarted := newCoreSyncTestOrchestrator(h, adapter)
	completed := advancePlanToCompletion(t, restarted, planID)
	if completed.CoreVersion != version || len(adapter.pushes()) != 1 {
		t.Fatalf("restart repeated a remote write or lost the version: version=%d pushes=%v", completed.CoreVersion, adapter.pushes())
	}
}

// 7. Paused/blocked plan: variants with paused or blocked plans are excluded from event discovery
// and the dispatcher does not claim their outbox events. Once superseded, planning resumes.
func TestEventMode_PausedAndBlockedPlans_ExcludeVariantFromDiscoveryAndDispatch(t *testing.T) {
	for _, tc := range []struct{ status, phase string }{
		{"paused", "paused_data_changed"},
		{"blocked", "blocked"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			h, adapter, listings := prepareSingleParticipantHarness(t)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)

			preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
			mustExec(t, h.db, `UPDATE allocation_plans SET status=$2, execution_phase=$3 WHERE id=$1::uuid`,
				preview.ID, tc.status, tc.phase)

			// An event arrives for this variant.
			version := bumpCoreVersion(t, h, v41)
			insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)

			orchestrator := newCoreSyncTestOrchestrator(h, adapter)

			// Event mode Step must do nothing.
			advanced, err := orchestrator.Step(ctx)
			if err != nil || advanced != 0 {
				t.Fatalf("orchestrator planned with a %s plan: advanced=%d err=%v", tc.status, advanced, err)
			}

			// Dispatcher ClaimSyncEvents must skip this event because an open plan exists.
			claimed, err := h.dispatch.Step(ctx)
			if err != nil || claimed != 0 {
				t.Fatalf("dispatcher claimed event for variant with %s plan: claimed=%d err=%v", tc.status, claimed, err)
			}

			// Mark open plan superseded.
			mustExec(t, h.db, `UPDATE allocation_plans SET status='superseded' WHERE id=$1::uuid`, preview.ID)

			// Event mode now discovers candidate and creates plan!
			advanced, err = orchestrator.Step(ctx)
			if err != nil || advanced != 1 {
				t.Fatalf("orchestrator failed to plan after %s plan superseded: advanced=%d err=%v", tc.status, advanced, err)
			}
			_, newStatus, _, _, _, _, found := findLatestCorePlan(t, h, v41)
			if !found || newStatus != "projected" {
				t.Fatalf("new plan status = %s, want projected", newStatus)
			}
		})
	}
}

// 8. Shopify inbound sale: an order received via InboundService attributes the sold quantity
// to Shopify, updates the target, pushes a decrease to Shopify, and executes to completion.
func TestEventMode_ShopifyInboundSale_AttributesToChannelAndDecreasesRemote(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	// Baseline: on_hand=7, channelA has target 7, pushed 7, reported 7 at core_version=1.
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=7, target_version=1, target_allocation_revision=0, target_at=clock_timestamp(),
		pushed_quantity=7, pushed_version=1, pushed_allocation_revision=0, reported_quantity=7, reported_at=clock_timestamp()
		WHERE id=$1::uuid`, listings[channelA])
	mustExec(t, h.db, `INSERT INTO variant_allocation_state (variant_id, current_revision, next_revision, core_version)
		VALUES ($1::uuid, 0, 1, 1) ON CONFLICT (variant_id) DO UPDATE SET core_version=1, current_revision=0`, v41)

	// Inbound sale of 1 unit on channelA (Shopify).
	inboundSvc := orders.NewInboundService(h.pool).WithEvents(recorder)
	payload, err := json.Marshal(orders.CanonicalOrderEvent{
		ShopID:          shopID,
		ChannelID:       channelA,
		ExternalOrderID: "SHOP-INBOUND-SALE-01",
		EventID:         "EV-INBOUND-SALE-01",
		EventType:       orders.InboundCreated,
		ExternalStatus:  "paid",
		Source:          "simulator",
		EventTimestamp:  time.Now().UTC(),
		Currency:        "VND",
		Lines: []orders.CanonicalOrderLine{
			{ExternalListingID: sku41, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := inboundSvc.Receive(ctx, orders.SimulatorAdapter{}, payload)
	if err != nil || result.Status != orders.InboundProcessed {
		t.Fatalf("inbound sale failed: status=%s err=%v", result.Status, err)
	}

	// Verify on_hand dropped from 7 to 6.
	var onHand int64
	if err := h.pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != 6 {
		t.Fatalf("on_hand = %d, want 6", onHand)
	}

	// Step 1: Discover event candidate, attribute sale to Shopify, create projected plan.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 1: advanced=%d err=%v", advanced, err)
	}
	planID, status, _, _, coreVer, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || coreVer <= 1 {
		t.Fatalf("projected plan mismatch: found=%v status=%s coreVer=%d", found, status, coreVer)
	}

	// Check proposed target on Shopify item is 6.
	var proposedTarget int64
	if err := h.pool.QueryRow(ctx, `SELECT proposed_quantity FROM allocation_plan_items WHERE plan_id=$1::uuid AND listing_id=$2::uuid`,
		planID, listings[channelA]).Scan(&proposedTarget); err != nil {
		t.Fatal(err)
	}
	if proposedTarget != 6 {
		t.Fatalf("proposed target for Shopify = %d, want 6", proposedTarget)
	}

	// Activate and advance to completion.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("activate: advanced=%d err=%v", advanced, err)
	}
	advancePlanToCompletion(t, orchestrator, planID)

	// Verify remote write: adapter pushed the new target (6) to Shopify.
	pushes := adapter.pushes()
	if len(pushes) != 1 || pushes[0] != channelA {
		t.Fatalf("pushes = %v, want exactly 1 push to Shopify (%s)", pushes, channelA)
	}
}

// 9. POS dedicated checkout: when POS dedicated quota is consumed, online budget is unaffected.
// Event mode plans the event, recognizes no online change, and produces no remote pushes.
func TestEventMode_POSDedicatedCheckout_LeavesOnlineTargetUnchangedAndProducesNoPush(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	// ATS = 7. Dedicated quota = 3. Online budget = 4.
	mustExec(t, h.db, `INSERT INTO variant_pos_allocations
		(variant_id, mode, desired_mode, desired_quota, active_quota, remaining_quota, revision, transition_state)
		VALUES ($1::uuid, 'dedicated', 'dedicated', 3, 3, 3, 1, 'stable')
		ON CONFLICT (variant_id) DO UPDATE SET
		mode='dedicated', desired_mode='dedicated', desired_quota=3, active_quota=3, remaining_quota=3, revision=1, transition_state='stable'`, v41)

	// Set Shopify listing: target 4, reported 4, target_allocation_revision 0.
	if err := h.simulator.Report(ctx, channelA, sku41, 4); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=4, target_version=1, target_allocation_revision=0, target_at=clock_timestamp(),
		pushed_quantity=4, pushed_version=1, pushed_allocation_revision=0, reported_quantity=4, reported_at=clock_timestamp()
		WHERE id=$1::uuid`, listings[channelA])
	mustExec(t, h.db, `INSERT INTO variant_allocation_state (variant_id, current_revision, next_revision, core_version)
		VALUES ($1::uuid, 0, 1, 1) ON CONFLICT (variant_id) DO UPDATE SET core_version=1, current_revision=0`, v41)

	// POS sale of 1 unit.
	order, err := h.orders.Create(ctx, "pos-dedicated-checkout-01", orders.CreateRequest{
		Reference:   "pos-ref-001",
		ChannelCode: "pos",
		Lines: []orders.Line{
			{SKU: sku41, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("POS sale failed: %v", err)
	}
	if len(order.Items) != 1 {
		t.Fatalf("order items count = %d, want 1", len(order.Items))
	}

	// Verify on_hand dropped 7 -> 6, and POS remaining quota dropped 3 -> 2.
	var posRemaining int64
	if err := h.pool.QueryRow(ctx, `SELECT remaining_quota FROM variant_pos_allocations WHERE variant_id=$1::uuid`, v41).Scan(&posRemaining); err != nil {
		t.Fatal(err)
	}
	if posRemaining != 2 {
		t.Fatalf("pos remaining = %d, want 2", posRemaining)
	}

	// Step 1: Discovers candidate, plans Core sync.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 1: advanced=%d err=%v", advanced, err)
	}
	planID, status, _, kind, _, allocRev, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || kind != "core_sync" || allocRev != 0 {
		t.Fatalf("plan mismatch: found=%v status=%s kind=%s allocRev=%d", found, status, kind, allocRev)
	}

	// Activate and advance to completion.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("activate: advanced=%d err=%v", advanced, err)
	}
	advancePlanToCompletion(t, orchestrator, planID)

	// Assert: No remote writes!
	pushes := adapter.pushes()
	if len(pushes) != 0 {
		t.Fatalf("POS dedicated sale caused remote pushes to channels: %v", pushes)
	}
}

// 10. Receiving: goods inbound via receiving service increases on_hand, creates an outbox event,
// and event mode plans and executes the increase.
func TestEventMode_Receiving_PlansAndExecutesToCompletion(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
		VALUES ($1::uuid,'receiving-actor@example.com',repeat('x',32),'ADMIN') ON CONFLICT DO NOTHING`, coreSyncTestActor)
	ctx = auth.WithPrincipal(ctx, auth.Principal{
		User: auth.User{
			ID:    coreSyncTestActor,
			Email: "receiving-actor@example.com",
			Role:  "ADMIN",
		},
	})

	recSvc := receiving.NewService(h.pool).WithEvents(recorder)
	receipt, err := recSvc.Create(ctx, "rec-receipt-001", receiving.CreateReceiptRequest{
		SupplierName: "Acme Distribution",
		Items: []receiving.CreateItemInput{
			{SKU: sku41, ExpectedQuantity: 5},
		},
	})
	if err != nil {
		t.Fatalf("Create receipt: %v", err)
	}

	_, err = recSvc.Receive(ctx, receipt.ID, "rec-batch-001", receiving.ReceiveRequest{
		Items: []receiving.ReceiveItemInput{
			{SKU: sku41, AcceptedQuantity: 5},
		},
	})
	if err != nil {
		t.Fatalf("Receive goods: %v", err)
	}

	// Step 1: Plan event.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 1: advanced=%d err=%v", advanced, err)
	}
	planID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" {
		t.Fatalf("plan status = %s, want projected", status)
	}

	// Activate and complete plan.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("activate: advanced=%d err=%v", advanced, err)
	}
	advancePlanToCompletion(t, orchestrator, planID)

	// Verify remote quantity updated to 7 + 5 = 12.
	snapshot, err := adapter.ReadStock(ctx, listings[channelA])
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Quantity != 12 {
		t.Fatalf("remote stock = %d, want 12", snapshot.Quantity)
	}
}

func TestEventMode_OrderCancellationAndReservationReleaseRemainTriggers(t *testing.T) {
	t.Run("order cancellation", func(t *testing.T) {
		h, adapter, _ := prepareSingleParticipantHarness(t)
		ctx := context.Background()
		markAllocationSynced(t, h, v41)
		markAllocationSynced(t, h, v42)
		order, err := h.orders.Create(ctx, "cancel-allocation-trigger", orders.CreateRequest{
			Reference: "cancel-trigger-01", ChannelCode: "pos",
			Lines: []orders.Line{{SKU: sku41, Quantity: 1}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.orders.Transition(ctx, order.ID, "cancel-allocation-trigger", orders.TransitionRequest{
			Status: "cancelled", Reason: "allocation trigger integration test",
		}); err != nil {
			t.Fatal(err)
		}
		var restored int
		if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events
			WHERE variant_id=$1::uuid AND operation='restored' AND correlation_id=$2::uuid`, v41, order.ID).Scan(&restored); err != nil {
			t.Fatal(err)
		}
		if restored != 1 {
			t.Fatalf("cancellation wrote %d restored events, want 1", restored)
		}
		if advanced, err := newCoreSyncTestOrchestrator(h, adapter).Step(ctx); err != nil || advanced != 1 {
			t.Fatalf("cancellation event was not planned: advanced=%d err=%v", advanced, err)
		}
		if count := countCorePlans(t, h, v41, "projected"); count != 1 {
			t.Fatalf("cancellation created %d projected plans, want 1", count)
		}
	})

	t.Run("reservation release", func(t *testing.T) {
		h, adapter, _ := prepareSingleParticipantHarness(t)
		ctx := context.Background()
		markAllocationSynced(t, h, v41)
		markAllocationSynced(t, h, v42)
		service := reservations.NewService(h.pool).WithEvents(recorder)
		hold, err := service.Reserve(ctx, "allocation-trigger-hold", reservations.ReserveRequest{
			SKU: sku41, OrderID: "50000000-0000-4000-8000-0000000000f2", Quantity: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Release(ctx, "allocation-trigger-release", reservations.LifecycleRequest{ReservationID: hold.ID}); err != nil {
			t.Fatal(err)
		}
		var released int
		if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events
			WHERE variant_id=$1::uuid AND operation='released' AND correlation_id=$2::uuid`, v41, hold.ID).Scan(&released); err != nil {
			t.Fatal(err)
		}
		if released != 1 {
			t.Fatalf("reservation release wrote %d released events, want 1", released)
		}
		if advanced, err := newCoreSyncTestOrchestrator(h, adapter).Step(ctx); err != nil || advanced != 1 {
			t.Fatalf("reservation release event was not planned: advanced=%d err=%v", advanced, err)
		}
		if count := countCorePlans(t, h, v41, "projected"); count != 1 {
			t.Fatalf("reservation release created %d projected plans, want 1", count)
		}
	})
}

// 11. Joining/Leaving membership: a listing transitioning to joining or leaving without any
// stock change is selected by event mode and planned as core_reallocation.
func TestEventMode_JoiningAndLeavingMembership_PlansReallocationWithoutStockChange(t *testing.T) {
	for _, state := range []string{"joining", "leaving"} {
		t.Run(state, func(t *testing.T) {
			h, adapter, listings := prepareSingleParticipantHarness(t)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)

			// Commit a membership signal without changing inventory_balances.version.
			recordAllocationMembershipChange(t, h, listings[channelA], channelA, v41, sku41, state, coreSyncTestActor)

			orchestrator := newCoreSyncTestOrchestrator(h, adapter)

			// Step must discover the membership candidate and create a projected plan!
			advanced, err := orchestrator.Step(ctx)
			if err != nil || advanced != 1 {
				t.Fatalf("step: advanced=%d err=%v", advanced, err)
			}
			planID, status, _, kind, _, _, found := findLatestCorePlan(t, h, v41)
			if !found || status != "projected" || kind != "core_reallocation" {
				t.Fatalf("membership plan mismatch: found=%v status=%s kind=%s", found, status, kind)
			}

			// Verify planned item reflects membership state.
			var plannedState string
			if err := h.pool.QueryRow(ctx, `SELECT planned_state FROM allocation_plan_items WHERE plan_id=$1::uuid AND listing_id=$2::uuid`,
				planID, listings[channelA]).Scan(&plannedState); err != nil {
				t.Fatal(err)
			}
			if plannedState != state {
				t.Fatalf("planned_state = %s, want %s", plannedState, state)
			}
			advancePlanToCompletion(t, orchestrator, planID)
			var requestedRevision, appliedRevision int64
			if err := h.pool.QueryRow(ctx, `SELECT membership_revision,membership_applied_revision
				FROM variant_allocation_state WHERE variant_id=$1::uuid`, v41).Scan(&requestedRevision, &appliedRevision); err != nil {
				t.Fatal(err)
			}
			if appliedRevision != requestedRevision || requestedRevision < 1 {
				t.Fatalf("membership watermark after final verification = %d/%d, want equal positive revisions", appliedRevision, requestedRevision)
			}
			candidates, err := orchestrator.DiscoverEventCandidates(ctx, 100)
			if err != nil {
				t.Fatal(err)
			}
			if len(candidates) != 0 {
				t.Fatalf("completed membership event remained a candidate: %+v", candidates)
			}
		})
	}
}

// 12. Manual allocation: interactive manual previews do not conflict with event mode.
func TestEventMode_ManualAllocationPreviewsRemainIndependent(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	service := NewInventoryResyncService(h.pool, adapter).WithAllocation(policy).WithAllocationReader(adapter)
	manualPreview, err := service.PreviewAllocation(ctx, AllocationPreviewRequest{
		VariantID:   v41,
		ListingIDs:  []string{listings[channelA]},
		Interactive: true,
	})
	if err != nil || !manualPreview.CanExecute {
		t.Fatalf("manual preview failed: canExecute=%v err=%v", manualPreview.CanExecute, err)
	}

	// Event mode step does not disturb manual preview.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 0 {
		t.Fatalf("event mode step touched manual preview: advanced=%d err=%v", advanced, err)
	}
}

// 13. Publication workflow: active publication workflows postpone automatic event planning
// until the workflow finishes.
func TestEventMode_PublicationWorkflow_PostponesAutomaticPlanning(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	// An adjustment creates an outbox event.
	version := bumpCoreVersion(t, h, v41)
	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)

	// Active publication workflow.
	mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
		VALUES ($1::uuid,'event-pub@example.com',repeat('x',32),'ADMIN')`, coreSyncTestActor)
	mustExec(t, h.db, `INSERT INTO channel_publication_workflows
		(product_id,product_version,state,request_key,fingerprint,actor_user_id,selected_variant_ids)
		VALUES ('10000000-0000-4000-8000-000000000001',1,'publishing','wf-event-test',repeat('0',64),$1::uuid,$2::jsonb)`,
		coreSyncTestActor, `["`+v41+`"]`)
	selectWorkflowVariant(t, h, v41, sku41)

	// Event mode must not plan while workflow is active.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 0 {
		t.Fatalf("orchestrator planned during active publication workflow: advanced=%d err=%v", advanced, err)
	}

	// Complete publication workflow.
	mustExec(t, h.db, `UPDATE channel_publication_workflows SET state='completed' WHERE request_key='wf-event-test'`)

	// Now event mode plans the variant.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("orchestrator failed to plan after workflow completed: advanced=%d err=%v", advanced, err)
	}
}

// 14. Manual resync event: resync events are excluded from Core planning, and the dispatcher
// pushes them directly to the specified listing.
func TestEventMode_ManualResyncEvent_IsExcludedFromCorePlanningAndPushedDirectly(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	// Listing has approved target at current core_version=1, current_revision=0.
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=7, target_version=1, target_allocation_revision=0, target_at=clock_timestamp(),
		pushed_quantity=7, pushed_version=1, pushed_allocation_revision=0, reported_quantity=7, reported_at=clock_timestamp()
		WHERE id=$1::uuid`, listings[channelA])
	mustExec(t, h.db, `INSERT INTO variant_allocation_state (variant_id, current_revision, next_revision, core_version)
		VALUES ($1::uuid, 0, 1, 1) ON CONFLICT (variant_id) DO UPDATE SET core_version=1, current_revision=0`, v41)

	// Insert resync event.
	mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
		VALUES ($1::uuid,'resync-actor@example.com',repeat('x',32),'ADMIN')`, coreSyncTestActor)
	snapshot := `{"on_hand":50,"reserved":0,"safety_buffer":0,"available_to_sell":50}`
	mustExec(t, h.db, `INSERT INTO sync_events(channel_id,variant_id,sku,operation,source,before,after,
		version,target_listing_id,idempotency_key,requested_by)
		VALUES($1::uuid,$2::uuid,$3,'resync','admin',$6::jsonb,$6::jsonb,1,$4,'resync-idem-01',$5::uuid)`,
		channelA, v41, sku41, listings[channelA], coreSyncTestActor, snapshot)

	// Event mode step must ignore the resync event (advanced == 0).
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 0 {
		t.Fatalf("event mode planned Core sync for resync event: advanced=%d err=%v", advanced, err)
	}

	// Dispatcher pushes resync directly and delivers it using the write-capable adapter.
	dispatch := NewDispatcher(h.pool, adapter, nil)
	dispatch.BaseBackoff = time.Millisecond
	claimed, err := dispatch.Step(ctx)
	if err != nil || claimed == 0 {
		t.Fatalf("dispatcher step for resync: claimed=%d err=%v", claimed, err)
	}
	var resyncState string
	if err := h.pool.QueryRow(ctx, `SELECT state FROM sync_events WHERE operation='resync' AND target_listing_id=$1::uuid`,
		listings[channelA]).Scan(&resyncState); err != nil {
		t.Fatal(err)
	}
	if resyncState != StateDelivered {
		t.Fatalf("resync event state = %s, want delivered", resyncState)
	}
}

// 15. No-op target plan: when an event changes the balance version without changing online targets,
// the plan direction is unchanged, no remote pushes are sent, and the watermark advances.
func TestEventMode_NoOpTarget_AdvancesWatermarkWithoutRemotePush(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	// Initial on_hand is 7. Target is 7.
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=7, target_version=1, target_allocation_revision=0, target_at=clock_timestamp(),
		pushed_quantity=7, pushed_version=1, pushed_allocation_revision=0, reported_quantity=7, reported_at=clock_timestamp()
		WHERE id=$1::uuid`, listings[channelA])

	// Adjust +1 then -1 (net 0 delta, but version bumped from 1 to 3).
	adjustStock(t, h, v41, sku41, 1, "temp-up")
	_, finalVer := adjustStock(t, h, v41, sku41, -1, "temp-down")

	// Event mode plans Core sync at finalVer.
	advanced, err := orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("step 1: advanced=%d err=%v", advanced, err)
	}
	planID, status, _, kind, coreVer, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || kind != "core_sync" || coreVer != finalVer {
		t.Fatalf("plan mismatch: found=%v status=%s kind=%s coreVer=%d", found, status, kind, coreVer)
	}

	// Activate and advance to completion.
	advanced, err = orchestrator.Step(ctx)
	if err != nil || advanced != 1 {
		t.Fatalf("activate: advanced=%d err=%v", advanced, err)
	}
	advancePlanToCompletion(t, orchestrator, planID)

	// No remote write was sent!
	pushes := adapter.pushes()
	if len(pushes) != 0 {
		t.Fatalf("no-op plan sent remote pushes: %v", pushes)
	}

	// Watermark advanced to finalVer.
	var watermark int64
	if err := h.pool.QueryRow(ctx, `SELECT core_version FROM variant_allocation_state WHERE variant_id=$1::uuid`, v41).Scan(&watermark); err != nil {
		t.Fatal(err)
	}
	if watermark != finalVer {
		t.Fatalf("watermark = %d, want %d", watermark, finalVer)
	}
}

// 16. Dispatcher allocation-wait accounting: waiting for an allocation plan does NOT consume
// retry budget (retry_attempts remains 0), never marks the event dead, creates no sync_jobs,
// survives dispatcher restart, and delivers after the plan completes.
func TestDispatcher_AllocationWait_DoesNotConsumeRetryBudget(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	// Seed outbox event at version 10 while watermark is 1.
	mustExec(t, h.db, `INSERT INTO variant_allocation_state(variant_id, current_revision, next_revision, core_version)
		VALUES ($1::uuid, 0, 1, 1) ON CONFLICT (variant_id) DO UPDATE SET core_version=1`, v41)
	eventID := insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", 10)

	// Claim and defer more than MaxAttempts (8) times.
	for i := 0; i < 12; i++ {
		mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE id=$1`, eventID)
		claimed, err := h.dispatch.Step(ctx)
		if err != nil {
			t.Fatalf("dispatch step %d: %v", i, err)
		}
		if claimed == 0 {
			t.Fatalf("step %d claimed 0 events", i)
		}
	}

	// Verify retry accounting.
	var attempts, retryAttempts int32
	var state string
	if err := h.pool.QueryRow(ctx, `SELECT attempts, retry_attempts, state FROM sync_events WHERE id=$1`, eventID).
		Scan(&attempts, &retryAttempts, &state); err != nil {
		t.Fatal(err)
	}
	if attempts != 12 {
		t.Fatalf("attempts = %d, want 12", attempts)
	}
	if retryAttempts != 0 {
		t.Fatalf("retry_attempts = %d, want 0 (allocation wait must not consume budget)", retryAttempts)
	}
	if state != "failed" {
		t.Fatalf("state = %s, want failed (never dead)", state)
	}

	// Verify no sync_jobs were created.
	var jobsCount int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_jobs WHERE event_id=(SELECT event_id FROM sync_events WHERE id=$1)`, eventID).Scan(&jobsCount); err != nil {
		t.Fatal(err)
	}
	if jobsCount != 0 {
		t.Fatalf("sync_jobs count = %d, want 0 during allocation wait", jobsCount)
	}

	// Survives dispatcher restart.
	newDispatcher := NewDispatcher(h.pool, h.simulator, nil)
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE id=$1`, eventID)
	claimed, err := newDispatcher.Step(ctx)
	if err != nil || claimed == 0 {
		t.Fatalf("restarted dispatcher failed to claim: claimed=%d err=%v", claimed, err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT state FROM sync_events WHERE id=$1`, eventID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "failed" {
		t.Fatalf("restarted state = %s, want failed", state)
	}

	// Watermark advances -> next dispatcher step delivers the event!
	mustExec(t, h.db, `UPDATE variant_allocation_state SET core_version=10 WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE id=$1`, eventID)
	claimed, err = h.dispatch.Step(ctx)
	if err != nil || claimed == 0 {
		t.Fatalf("final dispatch step: claimed=%d err=%v", claimed, err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT state FROM sync_events WHERE id=$1`, eventID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != StateDelivered {
		t.Fatalf("event state = %s, want delivered", state)
	}
}

// 17. Manual retry stays queued through allocation wait and recovers after watermark catches up.
func TestDispatcher_ManualRetry_StaysQueuedThroughAllocationWait(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	mustExec(t, h.db, `INSERT INTO variant_allocation_state(variant_id, current_revision, next_revision, core_version)
		VALUES ($1::uuid, 0, 1, 1) ON CONFLICT (variant_id) DO UPDATE SET core_version=1`, v41)

	// Seed a dead event with dead job.
	eventID := insertAllocationEvent(t, h, v41, sku41, "adjusted", "dead", 5)
	var eventUUID string
	if err := h.pool.QueryRow(ctx, `SELECT event_id::text FROM sync_events WHERE id=$1`, eventID).Scan(&eventUUID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE sync_events SET retry_attempts=8, attempts=8 WHERE id=$1`, eventID)
	mustExec(t, h.db, `INSERT INTO sync_jobs (channel_id, event_id, kind, status, attempts, retry_attempts)
		VALUES ($1::uuid, $2::uuid, 'push_event', 'dead', 8, 8)`, channelA, eventUUID)

	// Request manual retry.
	const testActor = "50000000-0000-4000-8000-0000000000f1"
	mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
		VALUES ($1::uuid,'retry-user@example.com',repeat('x',32),'ADMIN') ON CONFLICT DO NOTHING`, testActor)
	retryReq, err := h.repo.RequestRetry(ctx, eventUUID, "manual-retry-idem-1", testActor, "operator retry", "corr-1")
	if err != nil {
		t.Fatalf("RequestRetry failed: %v", err)
	}
	if retryReq.Status != "queued" {
		t.Fatalf("retry request status = %s, want queued", retryReq.Status)
	}

	// core_version is 1 < 5 -> dispatcher defers on allocation wait.
	claimed, err := h.dispatch.Step(ctx)
	if err != nil || claimed == 0 {
		t.Fatalf("dispatch step: claimed=%d err=%v", claimed, err)
	}

	// Check manual retry request is still queued!
	var reqStatus string
	if err := h.pool.QueryRow(ctx, `SELECT status FROM sync_manual_retry_requests WHERE id=$1::uuid`, retryReq.ID).Scan(&reqStatus); err != nil {
		t.Fatal(err)
	}
	if reqStatus != "queued" {
		t.Fatalf("manual retry request status = %s, want queued", reqStatus)
	}

	// Watermark catches up -> event delivers, retry request becomes recovered!
	mustExec(t, h.db, `UPDATE variant_allocation_state SET core_version=5 WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE id=$1`, eventID)

	claimed, err = h.dispatch.Step(ctx)
	if err != nil || claimed == 0 {
		t.Fatalf("dispatch step: claimed=%d err=%v", claimed, err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT status FROM sync_manual_retry_requests WHERE id=$1::uuid`, retryReq.ID).Scan(&reqStatus); err != nil {
		t.Fatal(err)
	}
	if reqStatus != "recovered" {
		t.Fatalf("manual retry request status = %s, want recovered", reqStatus)
	}
}

// 18. No remote stale overwrite: if remote inventory changed externally, the plan pauses
// and does not overwrite remote inventory.
func TestEventMode_NoRemoteStaleOverwrite_PausesWhenRemoteChangedExternally(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)

	// An adjustment triggers planning.
	adjustStock(t, h, v41, sku41, 1, "stale-overwrite-trigger")

	// Plan is created and activated.
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	planID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "applying" {
		t.Fatalf("plan status = %s, want applying", status)
	}

	// External remote change occurs on Shopify: quantity jumps to 20.
	if err := h.simulator.Report(ctx, channelA, sku41, 20); err != nil {
		t.Fatal(err)
	}

	// Next step must pause the plan rather than blindly pushing!
	advanced, err := orchestrator.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if advanced != 1 {
		t.Fatalf("step advanced = %d, want 1", advanced)
	}

	var planStatus, planPhase string
	if err := h.pool.QueryRow(ctx, `SELECT status, execution_phase FROM allocation_plans WHERE id=$1::uuid`, planID).Scan(&planStatus, &planPhase); err != nil {
		t.Fatal(err)
	}
	if planStatus != "paused" {
		t.Fatalf("plan status = %s, want paused (stale remote overwrite prevented)", planStatus)
	}

	// Assert no push with target 8 overwrote the remote 20!
	pushes := adapter.pushes()
	if len(pushes) != 0 {
		t.Fatalf("pushes were made despite remote mismatch: %v", pushes)
	}
}
