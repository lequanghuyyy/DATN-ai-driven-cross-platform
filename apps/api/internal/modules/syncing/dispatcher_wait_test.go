package syncing

import (
	"testing"
	"time"
)

func TestAllocationWaitBacksOffInsteadOfSpinning(t *testing.T) {
	base := 2 * time.Second
	if got := allocationWaitDelay(base, 0); got != base {
		t.Fatalf("first claim waits %v, want the base %v so a healthy wait stays quick", got, base)
	}
	if got := allocationWaitDelay(base, 2); got != base {
		t.Fatalf("claim 2 waits %v, want %v", got, base)
	}
	if got := allocationWaitDelay(base, 3); got != 2*base {
		t.Fatalf("claim 3 waits %v, want %v", got, 2*base)
	}
	previous := time.Duration(0)
	for attempts := int32(0); attempts < 500; attempts++ {
		got := allocationWaitDelay(5*time.Second, attempts)
		if got < previous {
			t.Fatalf("delay shrank from %v to %v at claim %d", previous, got, attempts)
		}
		if got > allocationWaitMax {
			t.Fatalf("delay %v exceeds the ceiling %v at claim %d", got, allocationWaitMax, attempts)
		}
		previous = got
	}
	if previous != allocationWaitMax {
		t.Fatalf("a stuck event settles at %v, want the ceiling %v", previous, allocationWaitMax)
	}
	if got := allocationWaitDelay(base, -5); got != base {
		t.Fatalf("negative claim count gave %v, want %v", got, base)
	}
}

func TestHubRefusesStreamsBeyondItsCap(t *testing.T) {
	hub := NewHub()
	hub.MaxSubscribers = 2
	var opened []<-chan Frame
	for i := 0; i < 2; i++ {
		ch, ok := hub.TrySubscribe()
		if !ok {
			t.Fatalf("stream %d was refused below the cap", i+1)
		}
		opened = append(opened, ch)
	}
	if _, ok := hub.TrySubscribe(); ok {
		t.Fatal("a third stream was admitted past a cap of two")
	}
	if hub.Subscribers() != 2 {
		t.Fatalf("subscribers = %d after a refusal, want 2 (a refused client must not be counted)", hub.Subscribers())
	}
	hub.Unsubscribe(opened[0])
	if _, ok := hub.TrySubscribe(); !ok {
		t.Fatal("closing a stream did not free its slot")
	}
}
