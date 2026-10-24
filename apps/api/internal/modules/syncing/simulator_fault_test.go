package syncing

import "testing"

func TestFaultScopeMatchesOnlySelectedDelivery(t *testing.T) {
	const channelA = "11111111-1111-4111-8111-111111111111"
	const channelB = "22222222-2222-4222-8222-222222222222"
	req := PushRequest{ChannelID: channelA, SKU: "SHOE-BLK-41"}

	for _, test := range []struct {
		name    string
		channel string
		sku     string
		want    bool
	}{
		{name: "unscoped", want: true},
		{name: "channel and sku match", channel: channelA, sku: "SHOE-BLK-41", want: true},
		{name: "channel differs", channel: channelB, sku: "SHOE-BLK-41", want: false},
		{name: "sku differs", channel: channelA, sku: "SHOE-RED-41", want: false},
		{name: "channel only", channel: channelA, want: true},
		{name: "sku only", sku: "SHOE-BLK-41", want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := faultScopeMatches(test.channel, test.sku, req); got != test.want {
				t.Fatalf("faultScopeMatches(%q, %q) = %t, want %t", test.channel, test.sku, got, test.want)
			}
		})
	}
}

func TestConfigureFaultReplacesPendingState(t *testing.T) {
	simulator := NewSimulator(nil)
	simulator.ConfigureFault(3, 2, "channel", "sku", "first")
	simulator.ConfigureFault(0, 1, "next-channel", "next-sku", "")

	simulator.mu.RLock()
	defer simulator.mu.RUnlock()
	if simulator.failNext != 0 || simulator.refuseNext != 1 {
		t.Fatalf("pending faults = (%d fail, %d refuse), want (0, 1)", simulator.failNext, simulator.refuseNext)
	}
	if simulator.faultChannelID != "next-channel" || simulator.faultSKU != "next-sku" {
		t.Fatalf("scope = (%q, %q), want replacement scope", simulator.faultChannelID, simulator.faultSKU)
	}
	if simulator.lastError != "listing is archived on this channel" {
		t.Fatalf("message was not reset: %q", simulator.lastError)
	}
}
