package syncing

import "testing"

func TestHubPublishesChangeSeparatelyFromDelivery(t *testing.T) {
	hub := NewHub()
	sub := hub.Subscribe()
	defer hub.Unsubscribe(sub)

	hub.PublishChange(Change{
		Entity: "inventory", Domains: []string{"inventory", "sync"}, SKU: "AO-01",
		VariantID: "variant-1", EventID: "event-1", Version: 7, At: "2026-10-22T00:00:00Z",
	})

	frame := <-sub
	if frame.Kind != FrameChange {
		t.Fatalf("kind = %v, want FrameChange", frame.Kind)
	}
	if frame.Change.Entity != "inventory" || frame.Change.SKU != "AO-01" || frame.Change.Version != 7 {
		t.Fatalf("change = %+v", frame.Change)
	}
	if len(frame.Change.Domains) != 2 || frame.Change.Domains[0] != "inventory" {
		t.Fatalf("domains = %v", frame.Change.Domains)
	}
}

func TestADropMarkerIsNotLostBehindANewerFrame(t *testing.T) {
	hub := NewHub()
	hub.Buffer = 1
	sub := hub.Subscribe()
	defer hub.Unsubscribe(sub)

	hub.PublishChange(Change{Entity: "inventory", Domains: []string{"inventory"}})
	hub.PublishChange(Change{Entity: "inventory", Domains: []string{"inventory"}})
	hub.PublishChange(Change{Entity: "inventory", Domains: []string{"inventory"}})

	first := <-sub
	if first.Kind != FrameChange {
		t.Fatalf("first frame = %+v", first)
	}
	hub.PublishChange(Change{Entity: "inventory", Domains: []string{"inventory"}})

	next := <-sub
	if next.Kind != FrameDropped || next.Count != 2 {
		t.Fatalf("next frame = %+v, want a dropped marker for two missed frames", next)
	}
}

func TestPublishStillUsesEventFrames(t *testing.T) {
	hub := NewHub()
	sub := hub.Subscribe()
	defer hub.Unsubscribe(sub)

	hub.Publish(Event{EventID: "event-1", SKU: "AO-01", State: StateDelivered})

	frame := <-sub
	if frame.Kind != FrameEvent || frame.Event.EventID != "event-1" {
		t.Fatalf("frame = %+v", frame)
	}
}
