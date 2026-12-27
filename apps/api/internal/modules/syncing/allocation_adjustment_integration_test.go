//go:build integration

package syncing

import (
	"context"
	"testing"
)

func TestManualAllocationAdjustmentAndHeldStock(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, true)
	ctx := context.Background()
	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	ids := []string{listings[channelA], listings[channelB]}
	initial := previewAllocationOrFail(t, h, adapter, ids)
	if _, err := orchestrator.StartAllocation(ctx, initial.ID); err != nil {
		t.Fatal(err)
	}
	advancePlanToCompletion(t, orchestrator, initial.ID)
	service := NewInventoryResyncService(h.pool, adapter).WithAllocationCapability(adapter).WithAllocationReader(adapter)
	apply := func(adjustment AllocationAdjustment, expectedHeld int64) {
		t.Helper()
		plan, err := service.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: v41, ListingIDs: append(append([]string{}, ids...), listings[channelC]), Adjustment: &adjustment, Interactive: true})
		if err != nil || !plan.CanExecute || plan.HeldOnline != expectedHeld {
			t.Fatalf("preview=%+v err=%v", plan, err)
		}
		if len(plan.Items) != 2 {
			t.Fatalf("unrelated excluded listing included: %+v", plan.Items)
		}
		if _, err = orchestrator.StartAllocation(ctx, plan.ID); err != nil {
			t.Fatal(err)
		}
		for n := 0; n < 35; n++ {
			if _, err := orchestrator.Step(ctx); err != nil {
				t.Fatal(err)
			}
			execution, err := orchestrator.GetAllocationExecution(ctx, plan.ID)
			if err != nil {
				t.Fatal(err)
			}
			if execution.Status == "completed" {
				break
			}
			if n == 34 {
				t.Fatalf("plan did not complete: %+v", execution)
			}
		}
		var held int64
		if err := h.pool.QueryRow(ctx, `SELECT held_online FROM variant_allocation_state WHERE variant_id=$1::uuid`, v41).Scan(&held); err != nil || held != expectedHeld {
			t.Fatalf("held=%d err=%v", held, err)
		}
	}
	apply(AllocationAdjustment{Type: "transfer", SourceListingID: ids[0], DestinationListingID: ids[1], Quantity: 1}, 0)
	apply(AllocationAdjustment{Type: "withdraw", SourceListingID: ids[0], Quantity: 2}, 2)
	currentPolicy, err := service.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: v41, ListingIDs: ids, Interactive: true})
	if err != nil || currentPolicy.HeldOnline != 2 {
		t.Fatalf("current policy must preserve held stock: %+v, %v", currentPolicy, err)
	}
	apply(AllocationAdjustment{Type: "add", DestinationListingID: ids[1], Quantity: 1}, 1)
	if _, err := service.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: v41, ListingIDs: ids, Adjustment: &AllocationAdjustment{Type: "add", DestinationListingID: ids[1], Quantity: 2}, Interactive: true}); err == nil {
		t.Fatal("allowed allocation exceeding unallocated stock")
	}
	markAllocationSynced(t, h, v42)
	adjustStock(t, h, v41, sku41, 2, "stock receipt")
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	auto, _, _, _, _, _, _ := findLatestCorePlan(t, h, v41)
	advancePlanToCompletion(t, orchestrator, auto)
	var held, total int64
	if err := h.pool.QueryRow(ctx, `SELECT s.held_online,COALESCE(sum(l.target_quantity),0) FROM variant_allocation_state s JOIN channel_listings l ON l.variant_id=s.variant_id AND l.allocation_state='participating' WHERE s.variant_id=$1::uuid GROUP BY s.held_online`, v41).Scan(&held, &total); err != nil || held != 1 || total != 8 {
		t.Fatalf("after receipt held=%d targets=%d err=%v", held, total, err)
	}
}
