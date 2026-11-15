//go:build integration

package syncing

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type blockingAllocationPushAdapter struct {
	*allocationTestAdapter
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (a *blockingAllocationPushAdapter) Push(ctx context.Context, request PushRequest) (PushResult, error) {
	blocked := false
	a.once.Do(func() {
		blocked = true
		close(a.entered)
	})
	if blocked {
		select {
		case <-a.release:
			return PushResult{}, errors.New("simulated marketplace timeout")
		case <-ctx.Done():
			return PushResult{}, ctx.Err()
		}
	}
	return a.allocationTestAdapter.Push(ctx, request)
}

// configureAllocationVariantForChannelA gives a second demo variant the same mapping and
// participating listing shape the allocation harness gives v41. The existing v42 listing is a
// plain polling listing; allocation planning needs verified mapping, ATS basis and a reported
// remote quantity, exactly like the v41 fixture.
func configureAllocationVariantForChannelA(t *testing.T, h *harness, variantID, sku string, remote int64) {
	t.Helper()
	mustExec(t, h.db, `UPDATE channel_listings SET external_sku=$2,external_product_id='allocation-product',
		external_variant_id='allocation-variant-' || $3::uuid::text,external_verified_at=clock_timestamp(),
		quantity_basis='ats',listed=true,allocation_state='participating',
		external_inventory_item_id='gid://shopify/InventoryItem/102',
		external_location_id='gid://shopify/Location/202',inventory_tracking_enabled=true,
		target_quantity=NULL,target_at=NULL,target_version=0,
		pushed_quantity=NULL,pushed_version=0,target_allocation_revision=0,
		pushed_allocation_revision=0,reported_quantity=NULL,reported_at=NULL
		WHERE channel_id=$1::uuid AND variant_id=$3::uuid`, channelA, sku, variantID)
	if err := h.simulator.Report(context.Background(), channelA, sku, remote); err != nil {
		t.Fatal(err)
	}
}

func latestPlanIDForVariant(t *testing.T, h *harness, variantID string) string {
	t.Helper()
	id, _, _, _, _, _, found := findLatestCorePlan(t, h, variantID)
	if !found {
		t.Fatalf("no Core plan found for variant %s", variantID)
	}
	return id
}

// 1. A Core version change with no outbox row is invisible to the event selector but must be
// found by the recovery scan, which reuses the legacy Core predicate and the normal planner.
func TestRecoveryScanFindsCoreChangeWithoutOutboxEvent(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(30 * time.Second)

	version := bumpCoreVersion(t, h, v41)
	if candidate, err := orchestrator.discoverCoreSyncEventCandidate(ctx); err != nil || candidate != "" {
		t.Fatalf("event selector saw a candidate without an outbox row: id=%q err=%v", candidate, err)
	}

	if planned := orchestrator.recoveryIfDue(ctx, time.Now()); planned != 1 {
		t.Fatalf("recovery planned %d variants, want 1", planned)
	}
	planID, status, _, kind, coreVersion, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || kind != "core_sync" && kind != "core_reallocation" || coreVersion != version {
		t.Fatalf("recovery plan mismatch: found=%v id=%s status=%s kind=%s coreVersion=%d want=%d",
			found, planID, status, kind, coreVersion, version)
	}
	// Recovery is discovery only: it must not activate, execute or write to a channel.
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("recovery wrote to a channel before activation: %v", pushes)
	}
}

// Recovery uses the same planner as scan/event allocation, so a missing event must still honor
// a dedicated POS quota when calculating the online target and must not mutate the quota row.
func TestRecoveryScanPreservesPOSQuotaAndOnlineBudget(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	mustExec(t, h.db, `INSERT INTO variant_pos_allocations
		(variant_id,mode,desired_mode,desired_quota,active_quota,remaining_quota,revision,transition_state)
		VALUES ($1::uuid,'dedicated','dedicated',3,3,3,1,'stable')
		ON CONFLICT (variant_id) DO UPDATE SET mode='dedicated',desired_mode='dedicated',
		desired_quota=3,active_quota=3,remaining_quota=3,revision=1,transition_state='stable'`, v41)
	if err := h.simulator.Report(ctx, channelA, sku41, 4); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=4,target_version=1,
		target_allocation_revision=0,target_at=clock_timestamp(),pushed_quantity=4,pushed_version=1,
		pushed_allocation_revision=0,reported_quantity=4,reported_at=clock_timestamp()
		WHERE id=$1::uuid`, listings[channelA])
	bumpCoreVersion(t, h, v41) // Core change with no Outbox row.

	orchestrator := newCoreSyncTestOrchestrator(h, adapter).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(30 * time.Second)
	if planned := orchestrator.recoveryIfDue(ctx, time.Now()); planned != 1 {
		t.Fatalf("recovery planned %d variants, want 1", planned)
	}
	planID := latestPlanIDForVariant(t, h, v41)
	var target int64
	if err := h.pool.QueryRow(ctx, `SELECT proposed_quantity FROM allocation_plan_items
		WHERE plan_id=$1::uuid AND listing_id=$2::uuid`, planID, listings[channelA]).Scan(&target); err != nil {
		t.Fatal(err)
	}
	if target != 4 {
		t.Fatalf("recovery proposed online target %d, want ATS minus dedicated quota = 4", target)
	}
	var mode, desiredMode, transition string
	var desiredQuota, activeQuota, remaining, revision int64
	if err := h.pool.QueryRow(ctx, `SELECT mode,desired_mode,desired_quota,active_quota,remaining_quota,revision,transition_state
		FROM variant_pos_allocations WHERE variant_id=$1::uuid`, v41).
		Scan(&mode, &desiredMode, &desiredQuota, &activeQuota, &remaining, &revision, &transition); err != nil {
		t.Fatal(err)
	}
	if mode != "dedicated" || desiredMode != "dedicated" || desiredQuota != 3 || activeQuota != 3 ||
		remaining != 3 || revision != 1 || transition != "stable" {
		t.Fatalf("recovery changed POS quota: mode=%s desired=%s/%d active=%d remaining=%d revision=%d transition=%s",
			mode, desiredMode, desiredQuota, activeQuota, remaining, revision, transition)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("recovery wrote to a channel before plan activation: %v", pushes)
	}
}

// 2. Recovery runs on its own cadence. A due recovery plans one missed change; a second call
// before the interval is a no-op even when more work exists, and the next due instant plans it.
func TestRecoveryScanHonorsIndependentCadence(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(30 * time.Second)

	t0 := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	bumpCoreVersion(t, h, v41)
	if planned := orchestrator.recoveryIfDue(ctx, t0); planned != 1 {
		t.Fatalf("first recovery planned %d, want 1", planned)
	}
	advancePlanToCompletion(t, orchestrator, latestPlanIDForVariant(t, h, v41))

	// New missed work after the first plan completed.
	bumpCoreVersion(t, h, v41)
	if planned := orchestrator.recoveryIfDue(ctx, t0.Add(10*time.Second)); planned != 0 {
		t.Fatalf("recovery ran before the cadence elapsed: planned=%d", planned)
	}
	if planned := orchestrator.recoveryIfDue(ctx, t0.Add(29*time.Second)); planned != 0 {
		t.Fatalf("recovery ran just before the cadence: planned=%d", planned)
	}
	if planned := orchestrator.recoveryIfDue(ctx, t0.Add(30*time.Second)); planned != 1 {
		t.Fatalf("recovery did not run at the cadence boundary: planned=%d", planned)
	}
}

// 3. Continuous event work must not starve recovery. Here the selector has a real event
// candidate while a different variant is only discoverable through the Core watermark scan.
// Recovery must still plan its variant in the same tick cadence.
func TestRecoveryScanNotStarvedByContinuousEventWork(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	configureAllocationVariantForChannelA(t, h, v42, sku42, 50)
	orchestrator := newCoreSyncTestOrchestrator(h, adapter).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(30 * time.Second)

	// v41 changes without an outbox row (the missed signal).
	bumpCoreVersion(t, h, v41)
	// v42 changes with a normal outbox row (the continuous event path).
	eventVersion := bumpCoreVersion(t, h, v42)
	insertAllocationEvent(t, h, v42, sku42, "adjusted", "pending", eventVersion)

	candidate, err := orchestrator.discoverCoreSyncEventCandidate(ctx)
	if err != nil || candidate != v42 {
		t.Fatalf("event selector candidate = %q err=%v, want %s", candidate, err, v42)
	}
	if planned := orchestrator.recoveryIfDue(ctx, time.Now()); planned != 1 {
		t.Fatalf("recovery planned %d while an event candidate existed, want 1", planned)
	}
	if count := countCorePlans(t, h, v41, "projected"); count != 1 {
		t.Fatalf("recovery did not plan the missed variant: projected plans=%d", count)
	}
	if count := countCorePlans(t, h, v42, ""); count != 0 {
		t.Fatalf("recovery planned the event-backed variant: plans=%d", count)
	}
}

// 4. Recovery obeys the same eligibility rules as planning: projected, paused, blocked and
// publication-workflow variants are not a second source of work.
func TestRecoveryScanObeysPlanAndWorkflowExclusions(t *testing.T) {
	t.Run("projected", func(t *testing.T) {
		h, adapter, _ := prepareSingleParticipantHarness(t)
		ctx := context.Background()
		markAllocationSynced(t, h, v41)
		markAllocationSynced(t, h, v42)
		orchestrator := newCoreSyncTestOrchestrator(h, adapter).
			WithTriggerMode(AllocationTriggerEvent).
			WithRecoveryInterval(30 * time.Second)
		adjustStock(t, h, v41, sku41, 1, "projected-recovery")
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
		bumpCoreVersion(t, h, v41)
		if planned := orchestrator.recoveryIfDue(ctx, time.Now()); planned != 0 {
			t.Fatalf("recovery planned behind a projected Core plan: %d", planned)
		}
		if count := countCorePlans(t, h, v41, "projected"); count != 1 {
			t.Fatalf("projected Core plans = %d, want 1", count)
		}
	})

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
			mustExec(t, h.db, `UPDATE allocation_plans SET status=$2,execution_phase=$3 WHERE id=$1::uuid`,
				preview.ID, tc.status, tc.phase)
			bumpCoreVersion(t, h, v41)
			orchestrator := newCoreSyncTestOrchestrator(h, adapter).
				WithTriggerMode(AllocationTriggerEvent).
				WithRecoveryInterval(30 * time.Second)
			if planned := orchestrator.recoveryIfDue(ctx, time.Now()); planned != 0 {
				t.Fatalf("recovery planned behind a %s plan: %d", tc.status, planned)
			}
		})
	}

	t.Run("publication workflow", func(t *testing.T) {
		h, adapter, _ := prepareSingleParticipantHarness(t)
		ctx := context.Background()
		markAllocationSynced(t, h, v41)
		markAllocationSynced(t, h, v42)
		mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
			VALUES ($1::uuid,'recovery-pub@example.com',repeat('x',32),'ADMIN')`, coreSyncTestActor)
		mustExec(t, h.db, `INSERT INTO channel_publication_workflows
			(product_id,product_version,state,request_key,fingerprint,actor_user_id,selected_variant_ids)
			VALUES ('10000000-0000-4000-8000-000000000001',1,'publishing','wf-recovery-test',repeat('0',64),$1::uuid,$2::jsonb)`,
			coreSyncTestActor, `["`+v41+`"]`)
		bumpCoreVersion(t, h, v41)
		orchestrator := newCoreSyncTestOrchestrator(h, adapter).
			WithTriggerMode(AllocationTriggerEvent).
			WithRecoveryInterval(30 * time.Second)
		if planned := orchestrator.recoveryIfDue(ctx, time.Now()); planned != 0 {
			t.Fatalf("recovery planned during an active publication workflow: %d", planned)
		}
	})
}

// 5. Recovery only exists for event mode and only while automatic Core work is enabled.
func TestRecoveryScanIsScopedToEnabledEventMode(t *testing.T) {
	cases := []struct {
		name            string
		trigger         string
		coreSync        bool
		recovery        time.Duration
		wantPlan        int64
		wantRecoveryHit int
	}{
		{name: "scan mode", trigger: AllocationTriggerScan, coreSync: true, recovery: 30 * time.Second, wantPlan: 0, wantRecoveryHit: 0},
		{name: "shadow mode", trigger: AllocationTriggerShadow, coreSync: true, recovery: 30 * time.Second, wantPlan: 0, wantRecoveryHit: 0},
		{name: "event core sync disabled", trigger: AllocationTriggerEvent, coreSync: false, recovery: 30 * time.Second, wantPlan: 0, wantRecoveryHit: 0},
		{name: "event recovery disabled", trigger: AllocationTriggerEvent, coreSync: true, recovery: 0, wantPlan: 0, wantRecoveryHit: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, adapter, _ := prepareSingleParticipantHarness(t)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			bumpCoreVersion(t, h, v41)
			orchestrator := newCoreSyncTestOrchestrator(h, adapter).
				WithTriggerMode(tc.trigger).
				WithCoreSync(tc.coreSync).
				WithRecoveryInterval(tc.recovery)
			if planned := orchestrator.recoveryIfDue(ctx, time.Now()); planned != tc.wantRecoveryHit {
				t.Fatalf("recovery planned %d, want %d", planned, tc.wantRecoveryHit)
			}
			if count := countCorePlans(t, h, v41, ""); count != tc.wantPlan {
				t.Fatalf("plans after recovery = %d, want %d", count, tc.wantPlan)
			}
		})
	}
}

// 6. The production Run loop performs recovery before its event step, so a missing event is
// caught without waiting for the event selector to become idle.
func TestRecoveryRunLoopCatchesMissingEvent(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	bumpCoreVersion(t, h, v41)

	orchestrator := newCoreSyncTestOrchestrator(h, adapter).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(10 * time.Millisecond)
	orchestrator.Interval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := orchestrator.Run(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("Run returned %v", err)
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if countCorePlans(t, h, v41, "") > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("Run did not create a recovery plan for a missing event")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

// The execution loop may be waiting on a remote write when recovery is due. Recovery planning
// must keep running in its own in-process loop and only create a projected plan; it cannot
// write to the marketplace itself.
func TestRecoveryRunsWhileExecutionStepIsBlockedOnRemoteWrite(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	configureAllocationVariantForChannelA(t, h, v42, sku42, 50)
	adjustStock(t, h, v41, sku41, 3, "recovery-remote-timeout")

	blocked := &blockingAllocationPushAdapter{allocationTestAdapter: adapter,
		entered: make(chan struct{}), release: make(chan struct{})}
	orchestrator := NewAllocationOrchestrator(h.pool, blocked, blocked, nil, nil).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(30 * time.Millisecond)
	orchestrator.Interval = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		err := orchestrator.Run(ctx)
		done <- err
		close(done)
	}()
	var releaseOnce sync.Once
	defer func() {
		releaseOnce.Do(func() { close(blocked.release) })
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("orchestrator did not stop after cancellation")
		}
	}()

	select {
	case <-blocked.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("execution did not reach the simulated remote write")
	}
	// This change has no outbox row. The recovery cadence must still discover it while v41's
	// execution Step is blocked inside Push.
	bumpCoreVersion(t, h, v42)
	deadline := time.Now().Add(2 * time.Second)
	for countCorePlans(t, h, v42, "projected") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("recovery did not create a projected plan while a remote write was blocked")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("recovery performed a remote write: %v", pushes)
	}

	releaseOnce.Do(func() { close(blocked.release) })
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v, want context cancellation", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("orchestrator did not stop after the blocked write was released")
	}
}

// Each API process runs its own recovery cadence. The shared variant session lease and locked
// eligibility recheck must leave only one projected plan when two processes recover together.
func TestRecoveryAcrossOrchestratorInstancesCreatesOnePlan(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	bumpCoreVersion(t, h, v41)

	workers := []*AllocationOrchestrator{
		newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerEvent).WithRecoveryInterval(time.Second),
		newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerEvent).WithRecoveryInterval(time.Second),
	}
	start := make(chan struct{})
	results := make(chan int, len(workers))
	var wg sync.WaitGroup
	now := time.Now()
	for _, worker := range workers {
		wg.Add(1)
		go func(worker *AllocationOrchestrator) {
			defer wg.Done()
			<-start
			results <- worker.recoveryIfDue(context.Background(), now)
		}(worker)
	}
	close(start)
	wg.Wait()
	close(results)
	planned := 0
	for count := range results {
		planned += count
	}
	if planned != 1 || countCorePlans(t, h, v41, "projected") != 1 {
		t.Fatalf("concurrent recovery created %d plans; projected plans=%d, want one", planned,
			countCorePlans(t, h, v41, "projected"))
	}
}

// A recovery pass blocked on a variant lease must observe cancellation, release its database
// connection, and leave the missing Core change discoverable by the restarted process.
func TestRecoveryLoopShutdownAndRestartWhileWaitingForLease(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)

	orchestrator := newCoreSyncTestOrchestrator(h, adapter).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(40 * time.Millisecond)
	orchestrator.Interval = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() {
		runDone <- orchestrator.Run(ctx)
		close(runDone)
	}()
	locked := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	leaseDone := make(chan error, 1)
	defer func() {
		releaseOnce.Do(func() { close(release) })
		cancel()
		select {
		case <-runDone:
		case <-time.After(2 * time.Second):
			t.Error("Run did not stop after cancellation")
		}
		select {
		case err := <-leaseDone:
			if err != nil {
				t.Errorf("test lease owner returned %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("test lease owner did not stop")
		}
	}()

	time.Sleep(20 * time.Millisecond) // allow Run's startup pass to finish before the fault
	go func() {
		leaseDone <- withAllocationVariantLease(context.Background(), h.pool, v41, func(func(context.Context) error) error {
			close(locked)
			<-release
			return nil
		})
		close(leaseDone)
	}()
	select {
	case <-locked:
	case <-time.After(2 * time.Second):
		t.Fatal("test could not acquire variant lease")
	}
	bumpCoreVersion(t, h, v41)

	// Wait until the recovery goroutine is blocked inside pg_advisory_lock before shutdown.
	deadline := time.Now().Add(2 * time.Second)
	for {
		var waiting int
		if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database() AND wait_event_type='Lock' AND wait_event='advisory'
			  AND query LIKE '%inventory-allocation-variant:%'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("recovery did not wait on the held variant lease")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-runDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v after shutdown, want context cancellation", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run leaked while recovery waited on a lease")
	}
	releaseOnce.Do(func() { close(release) })
	if err := <-leaseDone; err != nil {
		t.Fatal(err)
	}

	restarted := newCoreSyncTestOrchestrator(h, adapter).
		WithTriggerMode(AllocationTriggerEvent).
		WithRecoveryInterval(time.Second)
	if planned := restarted.recoveryIfDue(context.Background(), time.Now()); planned != 1 {
		t.Fatalf("restarted recovery planned %d variants, want 1", planned)
	}
	if count := countCorePlans(t, h, v41, "projected"); count != 1 {
		t.Fatalf("restart produced %d projected plans, want one", count)
	}
}

// 7. Config rollback: switch from event to scan while a projected plan exists. The scan worker
// must activate and finish the existing plan, not create a competing one for the same snapshot.
func TestModeRollbackEventToScanContinuesProjectedPlan(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	eventWorker := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerEvent)

	_, version := adjustStock(t, h, v41, sku41, 3, "rollback-projected")
	if _, err := eventWorker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	planID, status, _, _, planVersion, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "projected" || planVersion != version {
		t.Fatalf("event plan = found=%v id=%s status=%s version=%d want=%d", found, planID, status, planVersion, version)
	}

	scanWorker := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerScan)
	if advanced, err := scanWorker.Step(ctx); err != nil || advanced != 1 {
		t.Fatalf("scan worker did not activate event projected plan: advanced=%d err=%v", advanced, err)
	}
	if exec, err := scanWorker.GetAllocationExecution(ctx, planID); err != nil || exec.Status != "applying" {
		t.Fatalf("plan after rollback activation: status=%s err=%v", exec.Status, err)
	}
	completed := advancePlanToCompletion(t, scanWorker, planID)
	if completed.Status != "completed" {
		t.Fatalf("rollback plan did not complete: %+v", completed)
	}
	if count := countCorePlans(t, h, v41, ""); count != 1 {
		t.Fatalf("rollback created a competing plan: total Core plans=%d", count)
	}
}

// 8. Config rollback while a plan is applying: the scan worker resumes the durable execution
// state and never re-derives a second plan.
func TestModeRollbackEventToScanResumesApplyingPlan(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	eventWorker := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerEvent)

	adjustStock(t, h, v41, sku41, 3, "rollback-applying")
	if _, err := eventWorker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := eventWorker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	planID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "applying" {
		t.Fatalf("event plan status = %s, want applying", status)
	}

	scanWorker := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerScan)
	completed := advancePlanToCompletion(t, scanWorker, planID)
	if completed.Status != "completed" {
		t.Fatalf("scan worker did not resume applying plan: %+v", completed)
	}
	if count := countCorePlans(t, h, v41, ""); count != 1 {
		t.Fatalf("rollback while applying created %d Core plans, want 1", count)
	}
}

// 9. Rollback must preserve sync_events exactly and must not replay delivered or dead history
// as remote writes. Old rows remain for audit; the scan only reacts to the current watermark.
func TestModeRollbackDoesNotReplayDeliveredOrDeadEvents(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	deliveredID := insertAllocationEvent(t, h, v41, sku41, "adjusted", "delivered", 1)
	deadID := insertAllocationEvent(t, h, v41, sku41, "adjusted", "dead", 1)

	scanWorker := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerScan)
	if advanced, err := scanWorker.Step(ctx); err != nil || advanced != 0 {
		t.Fatalf("scan worker replayed historical events: advanced=%d err=%v", advanced, err)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("rollback replayed remote writes: %v", pushes)
	}
	var state string
	if err := h.pool.QueryRow(ctx, `SELECT state FROM sync_events WHERE id=$1`, deliveredID).Scan(&state); err != nil || state != "delivered" {
		t.Fatalf("delivered event state = %s err=%v", state, err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT state FROM sync_events WHERE id=$1`, deadID).Scan(&state); err != nil || state != "dead" {
		t.Fatalf("dead event state = %s err=%v", state, err)
	}
	var events int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events < 2 {
		t.Fatalf("rollback lost sync_events: %d rows", events)
	}
}

// 10. Rollback must not corrupt POS quota state. Event and scan plans over the same dedicated
// grant leave the quota row at its original revision and amounts.
func TestModeRollbackPreservesPOSQuota(t *testing.T) {
	h, adapter, _ := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	mustExec(t, h.db, `INSERT INTO variant_pos_allocations
		(variant_id,mode,desired_mode,desired_quota,active_quota,remaining_quota,revision,transition_state)
		VALUES ($1::uuid,'dedicated','dedicated',3,3,3,1,'stable')
		ON CONFLICT (variant_id) DO UPDATE SET mode='dedicated',desired_mode='dedicated',
		desired_quota=3,active_quota=3,remaining_quota=3,revision=1,transition_state='stable'`, v41)

	eventWorker := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerEvent)
	adjustStock(t, h, v41, sku41, 1, "rollback-pos-event")
	if _, err := eventWorker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	eventPlan := latestPlanIDForVariant(t, h, v41)
	advancePlanToCompletion(t, eventWorker, eventPlan)

	scanWorker := newCoreSyncTestOrchestrator(h, adapter).WithTriggerMode(AllocationTriggerScan)
	adjustStock(t, h, v41, sku41, 1, "rollback-pos-scan")
	if _, err := scanWorker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	scanPlan := latestPlanIDForVariant(t, h, v41)
	advancePlanToCompletion(t, scanWorker, scanPlan)

	var mode, desiredMode, transition string
	var desiredQuota, activeQuota, remaining, revision int64
	if err := h.pool.QueryRow(ctx, `SELECT mode,desired_mode,desired_quota,active_quota,remaining_quota,revision,transition_state
		FROM variant_pos_allocations WHERE variant_id=$1::uuid`, v41).
		Scan(&mode, &desiredMode, &desiredQuota, &activeQuota, &remaining, &revision, &transition); err != nil {
		t.Fatal(err)
	}
	if mode != "dedicated" || desiredMode != "dedicated" || desiredQuota != 3 || activeQuota != 3 ||
		remaining != 3 || revision != 1 || transition != "stable" {
		t.Fatalf("POS quota changed across rollback: mode=%s desired=%s/%d active=%d remaining=%d revision=%d transition=%s",
			mode, desiredMode, desiredQuota, activeQuota, remaining, revision, transition)
	}
}
