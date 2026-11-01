package syncing

import (
	"context"
	"errors"
	"testing"
	"time"
)

type routerLookupStub struct {
	channels map[string][2]string
	listings map[string][3]string
}

func (s routerLookupStub) LookupChannel(_ context.Context, id string) (string, string, error) {
	value, ok := s.channels[id]
	if !ok {
		return "", "", ErrNotFound
	}
	return value[0], value[1], nil
}

func (s routerLookupStub) LookupListing(_ context.Context, id string) (string, string, string, error) {
	value, ok := s.listings[id]
	if !ok {
		return "", "", "", ErrNotFound
	}
	return value[0], value[1], value[2], nil
}

type routerAdapterStub struct {
	name      string
	pushes    int
	reads     int
	lastPush  PushRequest
	pushError error
}

type routerRepairCapabilityStub struct{ enabled bool }

func (s routerRepairCapabilityStub) RepairEnabled(context.Context, string) bool { return s.enabled }

func (s *routerAdapterStub) Channel(context.Context, string) (string, error) { return s.name, nil }
func (s *routerAdapterStub) Push(_ context.Context, request PushRequest) (PushResult, error) {
	s.pushes++
	s.lastPush = request
	return PushResult{Accepted: true, Reported: request.Quantity}, s.pushError
}
func (s *routerAdapterStub) ReadStock(_ context.Context, listingID string) (ChannelStockSnapshot, error) {
	s.reads++
	return ChannelStockSnapshot{ListingID: listingID, Quantity: 4, ObservedAt: time.Now()}, nil
}

func TestAdapterRouterKeepsSimulatorSeparateAndFailsClosed(t *testing.T) {
	lookup := routerLookupStub{channels: map[string][2]string{
		"simulated-channel": {"shopee", "simulated"},
		"shopify-channel":   {"shopify", "sandbox"},
		"unknown-channel":   {"tiktok", "sandbox"},
	}, listings: map[string][3]string{"shopify-listing": {"shopify-channel", "shopify", "sandbox"}}}
	simulator := &routerAdapterStub{name: "shopee"}
	shopify := &routerAdapterStub{name: "shopify"}
	router := NewAdapterRouterWithLookup(lookup, simulator, simulator, map[string]AdapterPair{
		"shopify": {Environment: "sandbox", Deliverer: shopify, Reader: shopify},
	})

	if _, err := router.Push(context.Background(), PushRequest{ChannelID: "simulated-channel", Quantity: 3}); err != nil {
		t.Fatal(err)
	}
	if simulator.pushes != 1 || shopify.pushes != 0 {
		t.Fatalf("simulator/shopify pushes = %d/%d", simulator.pushes, shopify.pushes)
	}
	if _, err := router.Push(context.Background(), PushRequest{ChannelID: "shopify-channel", Quantity: 2}); err != nil {
		t.Fatal(err)
	}
	if shopify.pushes != 1 || simulator.pushes != 1 {
		t.Fatalf("shopify push routed incorrectly: simulator/shopify = %d/%d", simulator.pushes, shopify.pushes)
	}
	_, err := router.Push(context.Background(), PushRequest{ChannelID: "unknown-channel"})
	var refused *RefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("unconfigured live channel error = %v, want fail-closed RefusedError", err)
	}
	if simulator.pushes != 1 || shopify.pushes != 1 {
		t.Fatal("unconfigured channel fell back to another adapter")
	}
	if _, err := router.ReadStock(context.Background(), "shopify-listing"); err != nil {
		t.Fatal(err)
	}
	if shopify.reads != 1 || simulator.reads != 0 {
		t.Fatalf("stock reader routed incorrectly: simulator/shopify = %d/%d", simulator.reads, shopify.reads)
	}
}

func TestAdapterRouterInventoryWriteRequiresExplicitRuntimeAndAdapterGates(t *testing.T) {
	lookup := routerLookupStub{channels: map[string][2]string{
		"sim": {"internal", "simulated"}, "live": {"shopify", "sandbox"},
	}}
	simulator := &routerAdapterStub{name: "internal"}
	live := &routerAdapterStub{name: "shopify"}
	router := NewAdapterRouterWithWritePolicy(lookup, simulator, simulator, false, map[string]AdapterPair{
		"shopify": {Environment: "sandbox", Deliverer: live, InventoryWriteEnabled: true},
	})
	if router.InventoryWriteEnabled(context.Background(), "sim") {
		t.Fatal("simulator write was enabled without the explicit development gate")
	}
	if !router.InventoryWriteEnabled(context.Background(), "live") {
		t.Fatal("explicitly enabled adapter write gate was ignored")
	}
	denied := NewAdapterRouterWithWritePolicy(lookup, simulator, simulator, true, map[string]AdapterPair{
		"shopify": {Environment: "sandbox", Deliverer: live, InventoryWriteEnabled: true},
	})
	// A connector that exposes an independent repair policy can veto the process setting.
	guarded := NewAdapterRouterWithWritePolicy(lookup, simulator, simulator, true, map[string]AdapterPair{
		"shopify": {Environment: "sandbox", Deliverer: gatedRouterAdapter{routerAdapterStub: live, allowed: false}, InventoryWriteEnabled: true},
	})
	if !denied.InventoryWriteEnabled(context.Background(), "sim") || guarded.InventoryWriteEnabled(context.Background(), "live") {
		t.Fatal("simulator and connector-level gates were not applied independently")
	}
}

type gatedRouterAdapter struct {
	*routerAdapterStub
	allowed bool
}

func (g gatedRouterAdapter) RepairEnabled(context.Context, string) bool { return g.allowed }
