//go:build integration

package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type temporarilyUnavailableReader struct {
	*allocationTestAdapter
	unavailable bool
}

func (r *temporarilyUnavailableReader) ReadStock(ctx context.Context, listingID string) (ChannelStockSnapshot, error) {
	if r.unavailable {
		return ChannelStockSnapshot{}, errors.New("temporary read failure")
	}
	return r.allocationTestAdapter.ReadStock(ctx, listingID)
}

func TestAutomaticCoreReadinessUsesFinalTarget(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		lazadaTarget, lazadaReported int64
		shopifyTarget, wantTarget    int64
		wantExecutable               bool
	}{
		{"final target increases despite preview decrease", 10, 10, 0, 11, false},
		{"final target does not increase despite preview increase", 1, 2, 9, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
			ctx := context.Background()
			mustExec(t, h.db, `UPDATE channels SET code='lazada' WHERE id=$1::uuid`, channelB)
			mustExec(t, h.db, `UPDATE channel_listings SET allocation_state='participating',
				target_quantity=$2,target_version=1,target_at=clock_timestamp(),reported_quantity=$3,reported_at=clock_timestamp()
				WHERE id=$1::uuid`, listings[channelB], tc.lazadaTarget, tc.lazadaReported)
			mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=$2,target_version=1,target_at=clock_timestamp(),reported_quantity=$2,
				reported_at=clock_timestamp() WHERE id=$1::uuid`, listings[channelA], tc.shopifyTarget)
			mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=10 WHERE variant_id=$1::uuid`, v41)
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			adjustStock(t, h, v41, sku41, 1, "stock receipt")
			orchestrator := newCoreSyncTestOrchestrator(h, adapter)
			if count, err := orchestrator.Step(ctx); err != nil || count != 1 {
				t.Fatalf("plan count=%d err=%v", count, err)
			}
			var target int64
			var executable bool
			if err := h.pool.QueryRow(ctx, `SELECT i.proposed_quantity,p.can_execute FROM allocation_plans p
				JOIN allocation_plan_items i ON i.plan_id=p.id WHERE p.variant_id=$1::uuid AND i.listing_id=$2::uuid
				ORDER BY p.created_at DESC LIMIT 1`, v41, listings[channelB]).Scan(&target, &executable); err != nil {
				t.Fatal(err)
			}
			if target != tc.wantTarget || executable != tc.wantExecutable {
				t.Fatalf("target=%d executable=%v, want %d and %v", target, executable, tc.wantTarget, tc.wantExecutable)
			}
		})
	}
}

func TestAutomaticCancellationRecognizesOnlyMatchingRemoteRestock(t *testing.T) {
	for _, tc := range []struct {
		name       string
		remote     int64
		wantStatus string
		manual     bool
	}{
		{"matching restock", 7, "completed", false},
		{"unexplained extra stock", 8, "paused", false},
		{"manual matching restock", 7, "completed", true},
		{"manual unexplained extra stock", 8, "paused", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, adapter, listings := prepareSingleParticipantHarness(t)
			ctx := context.Background()
			markAllocationSynced(t, h, v41)
			markAllocationSynced(t, h, v42)
			mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=7,target_version=1,target_at=clock_timestamp(),
				pushed_quantity=7,pushed_version=1,reported_quantity=7,reported_at=clock_timestamp() WHERE id=$1::uuid`, listings[channelA])
			inbound := orders.NewInboundService(h.pool).WithEvents(recorder)
			receive := func(event orders.CanonicalOrderEvent) {
				t.Helper()
				data, err := json.Marshal(event)
				if err != nil {
					t.Fatal(err)
				}
				result, err := inbound.Receive(ctx, orders.SimulatorAdapter{}, data)
				if err != nil || result.Status != orders.InboundProcessed {
					t.Fatalf("inbound status=%s err=%v", result.Status, err)
				}
			}
			event := orders.CanonicalOrderEvent{ShopID: shopID, ChannelID: channelA, ExternalOrderID: "RESTOCK-1",
				EventID: "CREATE-1", EventType: orders.InboundCreated, ExternalStatus: "paid", Source: "simulator",
				EventTimestamp: time.Now().UTC(), Currency: "VND", Lines: []orders.CanonicalOrderLine{{ExternalListingID: sku41, Quantity: 1}}}
			receive(event)
			orchestrator := newCoreSyncTestOrchestrator(h, adapter)
			if _, err := orchestrator.Step(ctx); err != nil {
				t.Fatal(err)
			}
			salePlan, _, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
			if _, err := orchestrator.Step(ctx); err != nil {
				t.Fatal(err)
			}
			advancePlanToCompletion(t, orchestrator, salePlan)
			event.EventID, event.EventType, event.Reason, event.Lines = "CANCEL-1", orders.InboundCancelled, "customer cancelled", nil
			event.EventTimestamp = time.Now().UTC()
			receive(event)
			mustExec(t, h.db, `UPDATE simulated_channel_inventory SET actual_quantity=$2 WHERE listing_id=$1::uuid`, listings[channelA], tc.remote)
			var planID string
			if tc.manual {
				preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
				orchestrator = NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
				if _, err := orchestrator.StartAllocation(ctx, preview.ID); err != nil {
					t.Fatal(err)
				}
				planID = preview.ID
			} else {
				if _, err := orchestrator.Step(ctx); err != nil {
					t.Fatal(err)
				}
				planID, _, _, _, _, _, _ = findLatestCorePlan(t, h, v41)
			}
			if _, err := orchestrator.Step(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.wantStatus == "completed" {
				advancePlanToCompletion(t, orchestrator, planID)
				if pushes := adapter.pushes(); len(pushes) != 1 {
					t.Fatalf("cancellation sent an extra inventory write: %v", pushes)
				}
			} else {
				if _, err := orchestrator.Step(ctx); err != nil {
					t.Fatal(err)
				}
				execution, err := orchestrator.GetAllocationExecution(ctx, planID)
				if err != nil || execution.Status != tc.wantStatus {
					t.Fatalf("unexplained restock status=%s error=%v", execution.Status, err)
				}
			}
		})
	}
}

func TestAutomaticCorePlanRecoversAfterReadinessIsRestored(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=7,reported_quantity=7,
		target_version=1,target_at=clock_timestamp(),pushed_version=1,pushed_quantity=7 WHERE id=$1::uuid`, listings[channelA])
	mustExec(t, h.db, `UPDATE channels SET status='disconnected' WHERE id=$1::uuid`, channelA)
	adjustStock(t, h, v41, sku41, 1, "stock receipt")
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	for i := 0; i < 2; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	planID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || status != "blocked" {
		t.Fatalf("expected blocked unstarted plan, found=%v status=%s", found, status)
	}
	rows, err := NewInventoryResyncService(h.pool, adapter).ProductInventory(ctx, channelA, "10000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	foundIssue := false
	for _, row := range rows {
		if row.SKU == sku41 && row.AllocationPlanKind == "core_reallocation" {
			for _, issue := range row.AllocationPlanIssues {
				foundIssue = foundIssue || issue == "CHANNEL_UNAVAILABLE"
			}
		}
	}
	if !foundIssue {
		t.Fatalf("product inventory did not expose the blocked channel issue: %+v", rows)
	}
	mustExec(t, h.db, `UPDATE allocation_plans SET updated_at=clock_timestamp()-interval '2 minutes' WHERE id=$1::uuid`, planID)
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM allocation_plans WHERE variant_id=$1::uuid`, v41).Scan(&count); err != nil || count != 1 {
		t.Fatalf("still-blocked probe created another plan: count=%d err=%v", count, err)
	}
	mustExec(t, h.db, `UPDATE channels SET status='connected' WHERE id=$1::uuid`, channelA)
	probe, err := NewInventoryResyncService(h.pool, adapter).WithAllocationCapability(adapter).PreviewAllocation(ctx,
		AllocationPreviewRequest{VariantID: v41, ListingIDs: []string{listings[channelA]}, automaticCore: true, checkOnly: true})
	if err != nil || !probe.CanExecute {
		t.Fatalf("recovered preview issues=%v err=%v", probe.Issues, err)
	}
	mustExec(t, h.db, `UPDATE allocation_plans SET updated_at=clock_timestamp()-interval '2 minutes' WHERE id=$1::uuid`, planID)
	if count, err := orchestrator.Step(ctx); err != nil || count != 1 {
		t.Fatalf("recover count=%d err=%v", count, err)
	}
	if count, err := orchestrator.Step(ctx); err != nil || count != 1 {
		t.Fatalf("replan count=%d err=%v", count, err)
	}
	newID, status, _, _, _, _, found := findLatestCorePlan(t, h, v41)
	if !found || newID == planID || status != "projected" {
		t.Fatalf("expected fresh plan, id=%s status=%s", newID, status)
	}
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	advancePlanToCompletion(t, orchestrator, newID)
}

func TestAutomaticCorePlanResumesAfterLazadaOrderPollRecovers(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE channels SET code='lazada' WHERE id=$1::uuid`, channelB)
	mustExec(t, h.db, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status)
		VALUES($1::uuid,$2::uuid,'seller','vn','connected')`, channelB, shopID)
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=10 WHERE variant_id=$1::uuid`, v41)
	for channelID, quantity := range map[string]int64{channelA: 0, channelB: 10} {
		mustExec(t, h.db, `UPDATE channel_listings SET allocation_state='participating',target_quantity=$2,target_version=1,
			target_at=clock_timestamp(),pushed_quantity=$2,pushed_version=1,reported_quantity=$2,reported_at=clock_timestamp()
			WHERE id=$1::uuid`, listings[channelID], quantity)
		if err := h.simulator.Report(ctx, channelID, sku41, quantity); err != nil {
			t.Fatal(err)
		}
	}
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	adjustStock(t, h, v41, sku41, 1, "goods receipt")
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	for i := 0; i < 2; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	planID, status, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	if status != "blocked" {
		t.Fatalf("status=%s, want blocked while Lazada polling is unavailable", status)
	}
	mustExec(t, h.db, `INSERT INTO lazada_order_poll_checkpoints(channel_id,cursor_at,last_success_at)
		VALUES($1::uuid,clock_timestamp(),clock_timestamp())`, channelB)
	mustExec(t, h.db, `UPDATE allocation_plans SET updated_at=clock_timestamp()-interval '2 minutes' WHERE id=$1::uuid`, planID)
	for i := 0; i < 3; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	newPlan, _, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	advancePlanToCompletion(t, orchestrator, newPlan)
	snapshot, err := adapter.ReadStock(ctx, listings[channelB])
	if err != nil || snapshot.Quantity != 11 {
		t.Fatalf("Lazada quantity=%d err=%v, want 11 after poll recovery", snapshot.Quantity, err)
	}
}

func TestAutomaticCorePlanRetriesPreflightReadWithoutUserAction(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=7,target_version=1,target_at=clock_timestamp(),
		pushed_quantity=7,pushed_version=1,reported_quantity=7,reported_at=clock_timestamp() WHERE id=$1::uuid`, listings[channelA])
	adjustStock(t, h, v41, sku41, 1, "stock receipt")
	reader := &temporarilyUnavailableReader{allocationTestAdapter: adapter, unavailable: true}
	orchestrator := NewAllocationOrchestrator(h.pool, adapter, reader, nil, nil)
	for i := 0; i < 3; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	planID, status, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	if status != "paused" || len(adapter.pushes()) != 0 {
		t.Fatalf("expected paused read and no writes: status=%s pushes=%v", status, adapter.pushes())
	}
	adjustStock(t, h, v41, sku41, 2, "additional stock receipt")
	reader.unavailable = false
	mustExec(t, h.db, `UPDATE allocation_plans SET updated_at=clock_timestamp()-interval '2 minutes' WHERE id=$1::uuid`, planID)
	if count, err := orchestrator.Step(ctx); err != nil || count != 1 {
		t.Fatalf("recover paused plan count=%d err=%v", count, err)
	}
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	newPlan, _, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	if newPlan == planID {
		t.Fatal("did not create a fresh plan")
	}
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	advancePlanToCompletion(t, orchestrator, newPlan)
	snapshot, err := adapter.ReadStock(ctx, listings[channelA])
	if err != nil || snapshot.Quantity != 10 {
		t.Fatalf("recovered remote quantity=%d err=%v, want the latest Core quantity 10", snapshot.Quantity, err)
	}
}

func TestAutomaticRecoveryDoesNotReplacePlanWithExecutionSteps(t *testing.T) {
	h, adapter, listings := prepareSingleParticipantHarness(t)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	adjustStock(t, h, v41, sku41, 1, "stock receipt")
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
	mustExec(t, h.db, `UPDATE allocation_plans SET plan_kind='core_reallocation',status='paused',
		execution_phase='paused_data_changed',started_at=clock_timestamp()-interval '3 minutes',
		updated_at=clock_timestamp()-interval '2 minutes',last_error='REMOTE_READ_UNVERIFIED: timeout' WHERE id=$1::uuid`, preview.ID)
	mustExec(t, h.db, `INSERT INTO allocation_execution_steps(plan_id,listing_id,direction,before_quantity,target_quantity)
		VALUES($1::uuid,$2::uuid,'decrease',7,6)`, preview.ID, listings[channelA])
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	if count, err := orchestrator.Step(ctx); err != nil || count != 0 {
		t.Fatalf("recovery advanced a plan with possible writes: count=%d err=%v", count, err)
	}
	var status string
	if err := h.pool.QueryRow(ctx, `SELECT status FROM allocation_plans WHERE id=$1::uuid`, preview.ID).Scan(&status); err != nil || status != "paused" {
		t.Fatalf("plan status=%q err=%v, want paused", status, err)
	}
}

func TestStocktakeDecreaseAutomaticallyRespectsPOSAndReducesChannels(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, true)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE channel_listings SET listed=false,allocation_state='excluded',
		target_quantity=NULL,pushed_quantity=NULL,pushed_on_hand=NULL,reported_quantity=NULL,reported_on_hand=NULL
		WHERE id=$1::uuid`, listings[channelB])
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=10,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `UPDATE variant_pos_allocations SET mode='dedicated',desired_mode='dedicated',desired_quota=2,
		active_quota=2,remaining_quota=2 WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `UPDATE channel_listings SET allocation_state='participating',target_quantity=$2,target_version=1,
		target_at=clock_timestamp(),pushed_quantity=$2,pushed_version=1,reported_quantity=$2,reported_at=clock_timestamp()
		WHERE id=$1::uuid`, listings[channelA], 5)
	mustExec(t, h.db, `UPDATE channel_listings SET allocation_state='participating',target_quantity=$2,target_version=1,
		target_at=clock_timestamp(),pushed_quantity=$2,pushed_version=1,reported_quantity=$2,reported_at=clock_timestamp()
		WHERE id=$1::uuid`, listings[channelC], 3)
	if err := h.simulator.Report(ctx, channelA, sku41, 5); err != nil {
		t.Fatal(err)
	}
	if err := h.simulator.Report(ctx, channelC, sku41, 3); err != nil {
		t.Fatal(err)
	}
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	adjustStock(t, h, v41, sku41, -2, "stocktake")
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	planID, status, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	if status != "projected" {
		t.Fatalf("stocktake plan status=%q", status)
	}
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	advancePlanToCompletion(t, orchestrator, planID)
	for _, listingID := range []string{listings[channelA], listings[channelC]} {
		snapshot, err := adapter.ReadStock(ctx, listingID)
		if err != nil || snapshot.Quantity != 3 {
			t.Fatalf("listing=%s remote=%d err=%v, want 3", listingID, snapshot.Quantity, err)
		}
	}
	var posRemaining, coreOnHand int64
	if err := h.pool.QueryRow(ctx, `SELECT p.remaining_quota,b.on_hand FROM variant_pos_allocations p
		JOIN inventory_balances b ON b.variant_id=p.variant_id WHERE p.variant_id=$1::uuid`, v41).Scan(&posRemaining, &coreOnHand); err != nil {
		t.Fatal(err)
	}
	if posRemaining != 2 || coreOnHand != 8 {
		t.Fatalf("POS remaining=%d Core on hand=%d, want 2 and 8", posRemaining, coreOnHand)
	}
}

// Cancelled units go back to the channel that sold them, so the other channel is not written.
func TestChannelCancellationKeepsRestockOnItsOwnChannel(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, true)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE channel_listings SET listed=false,allocation_state='excluded',
		target_quantity=NULL,pushed_quantity=NULL,pushed_on_hand=NULL,reported_quantity=NULL,reported_on_hand=NULL
		WHERE id=$1::uuid`, listings[channelB])
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=10,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, v41)
	for _, listingID := range []string{listings[channelA], listings[channelC]} {
		mustExec(t, h.db, `UPDATE channel_listings SET allocation_state='participating',target_quantity=5,target_version=1,
			target_at=clock_timestamp(),pushed_quantity=5,pushed_version=1,reported_quantity=5,reported_at=clock_timestamp()
			WHERE id=$1::uuid`, listingID)
	}
	for _, channelID := range []string{channelA, channelC} {
		if err := h.simulator.Report(ctx, channelID, sku41, 5); err != nil {
			t.Fatal(err)
		}
	}
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	inbound := orders.NewInboundService(h.pool).WithEvents(recorder)
	event := orders.CanonicalOrderEvent{ShopID: shopID, ChannelID: channelC, ExternalOrderID: "WOO-RESTOCK",
		EventID: "CREATE-WOO", EventType: orders.InboundCreated, ExternalStatus: "processing", Source: "simulator",
		EventTimestamp: time.Now().UTC(), Currency: "VND", Lines: []orders.CanonicalOrderLine{{ExternalListingID: sku41, Quantity: 2}}}
	receive := func() {
		t.Helper()
		payload, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		result, err := inbound.Receive(ctx, orders.SimulatorAdapter{}, payload)
		if err != nil || result.Status != orders.InboundProcessed {
			t.Fatalf("inbound status=%s err=%v", result.Status, err)
		}
	}
	receive()
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	for i := 0; i < 2; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	salePlan, _, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	advancePlanToCompletion(t, orchestrator, salePlan)
	event.EventID, event.EventType, event.Reason, event.Lines = "CANCEL-WOO", orders.InboundCancelled, "customer cancelled", nil
	event.EventTimestamp = time.Now().UTC()
	receive()
	mustExec(t, h.db, `UPDATE simulated_channel_inventory SET actual_quantity=5 WHERE listing_id=$1::uuid`, listings[channelC])
	for i := 0; i < 2; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	cancelPlan, _, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	advancePlanToCompletion(t, orchestrator, cancelPlan)
	for channelID, want := range map[string]int64{channelA: 5, channelC: 5} {
		snapshot, err := adapter.ReadStock(ctx, listings[channelID])
		if err != nil || snapshot.Quantity != want {
			t.Fatalf("channel=%s remote=%d err=%v, want %d", channelID, snapshot.Quantity, err, want)
		}
	}
	pushes := adapter.pushes()
	if len(pushes) != 1 || pushes[0] != channelC {
		t.Fatalf("expected one write, for the sale on the selling channel, got %v", pushes)
	}
}
