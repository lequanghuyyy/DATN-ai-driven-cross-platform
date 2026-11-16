//go:build integration

package syncing

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRunUsesOutboxDiscoveryAndDoesNotRecoverMissingEvents(t *testing.T) {
	h, adapter, _ := prepareAllocationOrchestratorHarness(t, false)
	ctx := context.Background()
	markAllocationSynced(t, h, v41)
	markAllocationSynced(t, h, v42)
	version := bumpCoreVersion(t, h, v41)

	orchestrator := newCoreSyncTestOrchestrator(h, adapter)
	orchestrator.Interval = 10 * time.Millisecond
	runCtx, cancel := context.WithCancel(ctx)
	runDone := make(chan error, 1)
	go func() { runDone <- orchestrator.Run(runCtx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-runDone:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("Run did not stop after cancellation")
		}
	})

	// The ticker continues to poll sync_events, but a Core version without an outbox signal
	// must stay undiscovered after both startup and repeated idle passes.
	time.Sleep(100 * time.Millisecond)
	if count := countCorePlans(t, h, v41, ""); count != 0 {
		t.Fatalf("Run created %d automatic plans without an outbox event", count)
	}
	if pushes := adapter.pushes(); len(pushes) != 0 {
		t.Fatalf("Run wrote remotely without an outbox event: %v", pushes)
	}

	insertAllocationEvent(t, h, v41, sku41, "adjusted", "pending", version)
	deadline := time.Now().Add(2 * time.Second)
	for countCorePlans(t, h, v41, "") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("Run did not discover a newly committed outbox event")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if candidates, err := orchestrator.DiscoverEventCandidates(ctx, 10); err != nil {
		t.Fatal(err)
	} else if len(candidates) != 0 && candidates[0].VariantID != v41 {
		t.Fatalf("unexpected event candidates after planning began: %+v", candidates)
	}
}
