package tiki

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

func TestInventoryContractCannotBeBypassed(t *testing.T) {
	ctx := context.Background()
	adapter := NewInventoryAdapter(nil)
	for _, repair := range []bool{false, true} {
		for _, quantity := range []int64{-1, 0, 1, 100} {
			result, err := adapter.Push(ctx, syncing.PushRequest{
				Quantity: quantity, Version: 99, Repair: repair, ExpectedRemoteRevision: 99,
			})
			var refused *syncing.RefusedError
			if !errors.As(err, &refused) || refused.Channel != "tiki" || refused.Reason != inventoryWriteBlockReason {
				t.Fatalf("missing explicit refusal: %v", err)
			}
			if result.Accepted || result.MutationAcknowledged || result.RemoteBeforeKnown || result.RemoteAfterKnown ||
				!result.VerifiedAt.IsZero() || !result.EvidenceAvailable || result.VerificationStatus != "BLOCKED" ||
				result.EvidenceErrorCode != inventoryWriteBlockReason {
				t.Fatalf("invented inventory evidence: %+v", result)
			}
		}
	}
	snapshot, err := adapter.ReadStock(ctx, "unverified-listing")
	var refused *syncing.RefusedError
	if !errors.As(err, &refused) || refused.Reason != inventoryReadBlockReason || !snapshot.ObservedAt.IsZero() {
		t.Fatalf("unverified warehouses became a scalar observation: %+v %v", snapshot, err)
	}
	if adapter.RepairEnabled(ctx, "channel") {
		t.Fatal("repair bypassed unsupported inventory contract")
	}
	if _, err := adapter.Channel(ctx, "invalid"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("invalid connection accepted: %v", err)
	}
	for _, c := range []*Connection{nil, {Status: "connected"}} {
		caps := capabilities(c)
		if caps["inventory_read"].State != "unsupported" || caps["inventory_read"].Reason != inventoryReadBlockReason ||
			caps["inventory_write"].State != "unsupported" || caps["inventory_write"].Reason != inventoryWriteBlockReason {
			t.Fatal("capability and worker gates disagree")
		}
	}
}

type inventoryRouterLookup struct{}

func (inventoryRouterLookup) LookupChannel(_ context.Context, id string) (string, string, error) {
	switch id {
	case "tiki":
		return "tiki", "production", nil
	case "wrong-environment":
		return "tiki", "sandbox", nil
	default:
		return "other", "production", nil
	}
}

func (l inventoryRouterLookup) LookupListing(ctx context.Context, id string) (string, string, string, error) {
	code, environment, err := l.LookupChannel(ctx, id)
	return id, code, environment, err
}

// Only connection lookup is stubbed; the actual Tiki delivery/read/repair gates run.
type connectedInventoryAdapter struct{ *InventoryAdapter }

func (connectedInventoryAdapter) Channel(context.Context, string) (string, error) {
	return "tiki", nil
}

type siblingInventoryAdapter struct{ calls int }

func (*siblingInventoryAdapter) Channel(context.Context, string) (string, error) {
	return "other", nil
}
func (a *siblingInventoryAdapter) Push(context.Context, syncing.PushRequest) (syncing.PushResult, error) {
	a.calls++
	return syncing.PushResult{Accepted: true}, nil
}

func TestInventoryRouterKeepsTikiBlockedAndSiblingIndependent(t *testing.T) {
	ctx := context.Background()
	tiki := connectedInventoryAdapter{NewInventoryAdapter(nil)}
	sibling := &siblingInventoryAdapter{}
	router := syncing.NewAdapterRouterWithWritePolicy(inventoryRouterLookup{}, nil, nil, false, map[string]syncing.AdapterPair{
		// Even an accidentally enabled registry entry cannot open the adapter's own gate.
		"tiki":  {Environment: "production", Deliverer: tiki, Reader: tiki, InventoryWriteEnabled: true},
		"other": {Environment: "production", Deliverer: sibling, InventoryWriteEnabled: true},
	})
	if router.InventoryWriteEnabled(ctx, "tiki") || router.RepairEnabled(ctx, "tiki") {
		t.Fatal("router enabled Tiki writes or repair")
	}
	if enabled, required := router.RepairPolicy(ctx, "tiki"); enabled || !required {
		t.Fatal("reconciliation does not require the closed adapter gate")
	}
	result, err := router.Push(ctx, syncing.PushRequest{ChannelID: "tiki", Quantity: 10, Repair: true})
	if err == nil || result.Accepted || result.VerificationStatus != "BLOCKED" ||
		result.EvidenceErrorCode != inventoryWriteBlockReason {
		t.Fatalf("router lost refusal evidence: %+v %v", result, err)
	}
	if _, err = router.ReadStock(ctx, "tiki"); err == nil {
		t.Fatal("router accepted unverified scalar stock")
	}
	if _, err = router.Push(ctx, syncing.PushRequest{ChannelID: "wrong-environment"}); err == nil {
		t.Fatal("production adapter accepted sandbox channel")
	}
	result, err = router.Push(ctx, syncing.PushRequest{ChannelID: "other"})
	if err != nil || !result.Accepted || sibling.calls != 1 || !router.InventoryWriteEnabled(ctx, "other") {
		t.Fatalf("Tiki refusal affected sibling routing: %+v %v", result, err)
	}
}
