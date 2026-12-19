package syncing

import (
	"reflect"
	"testing"
)

func sharedModeListings() []AllocationListing {
	return []AllocationListing{{ID: "l-shopify", ChannelCode: "shopify"}, {ID: "l-ebay", ChannelCode: "ebay"}, {ID: "l-woo", ChannelCode: "woocommerce"}}
}

func TestSharedPolicyShowsTheWholeBudgetOnEveryListing(t *testing.T) {
	base, err := NewQuotaPolicy(map[string]int64{"shopify": 3, "ebay": 1})
	if err != nil {
		t.Fatal(err)
	}
	shared := base.WithShared(true)
	got, err := shared.Allocate(9, sharedModeListings())
	if err != nil {
		t.Fatal(err)
	}
	// WooCommerce has no weight: split it gets nothing, shared it still shows the stock.
	want := map[string]int64{"l-shopify": 9, "l-ebay": 9, "l-woo": 9}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shared targets = %v, want %v", got, want)
	}
	if shared.Type() != "shared" || !shared.Shared() {
		t.Fatalf("policy type = %q shared=%t", shared.Type(), shared.Shared())
	}
	if base.Shared() || base.Type() != "weighted" {
		t.Fatal("WithShared must not change the policy it was called on")
	}
}

func TestSharedPolicyKeepsTheWeightsForTheDayItIsSplitAgain(t *testing.T) {
	base, _ := NewQuotaPolicy(map[string]int64{"shopify": 3, "ebay": 1})
	back := base.WithShared(true).WithShared(false)
	got, err := back.Allocate(8, sharedModeListings())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"l-shopify": 6, "l-ebay": 2, "l-woo": 0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets after returning to split = %v, want %v", got, want)
	}
	if back.Type() != "weighted" {
		t.Fatalf("policy type = %q, want weighted", back.Type())
	}
}

func TestPolicyTypeNamesTheThreeKinds(t *testing.T) {
	equal, _ := NewQuotaPolicy(nil)
	weighted, _ := NewQuotaPolicy(map[string]int64{"shopify": 1})
	var missing *QuotaPolicy
	for name, c := range map[string]struct {
		policy *QuotaPolicy
		want   string
	}{"equal": {equal, "equal"}, "weighted": {weighted, "weighted"}, "shared": {equal.WithShared(true), "shared"}, "nil": {missing, "equal"}} {
		if got := c.policy.Type(); got != c.want {
			t.Errorf("%s: type = %q, want %q", name, got, c.want)
		}
	}
	if missing.Shared() {
		t.Error("a nil policy must not be shared")
	}
}

func TestPolicyFromSnapshotRestoresTheMode(t *testing.T) {
	policy, err := policyFromSnapshot(AllocationPolicySnapshot{Type: "shared", Weights: map[string]int64{"ebay": 2}})
	if err != nil || !policy.Shared() || policy.Weights()["ebay"] != 2 {
		t.Fatalf("policy = %+v, err = %v", policy, err)
	}
	policy, err = policyFromSnapshot(AllocationPolicySnapshot{Type: "weighted", Weights: map[string]int64{"ebay": 2}})
	if err != nil || policy.Shared() {
		t.Fatalf("a weighted snapshot became shared: %+v, %v", policy, err)
	}
	if _, err := policyFromSnapshot(AllocationPolicySnapshot{Type: "shared", Weights: map[string]int64{"Bad Code": 1}}); err == nil {
		t.Fatal("an invalid weight map was accepted")
	}
}

func TestCommittedOnlineAddsPartsButCountsSharedStockOnce(t *testing.T) {
	targets := map[string]int64{"a": 7, "b": 7, "c": 5}
	if got := committedOnline(false, targets); got != 19 {
		t.Fatalf("split commitment = %d, want the sum 19", got)
	}
	if got := committedOnline(true, targets); got != 7 {
		t.Fatalf("shared commitment = %d, want the largest listing 7", got)
	}
	if committedOnline(true, nil) != 0 || committedOnline(false, nil) != 0 {
		t.Fatal("no listings commit nothing")
	}
}

func sharedModeCurrent(a, b, c int64) []coreAllocationTarget {
	return []coreAllocationTarget{
		{listingID: "l-shopify", channelID: "c-shopify", channelCode: "shopify", current: a, currentValid: true},
		{listingID: "l-ebay", channelID: "c-ebay", channelCode: "ebay", current: b, currentValid: true},
		{listingID: "l-woo", channelID: "c-woo", channelCode: "woocommerce", current: c, currentValid: true},
	}
}

// The reason shared mode exists: one sale anywhere must lower the number on every channel, not only on the one
// that sold. Split mode leaves the other channels alone (TestCoreSyncPreservesUnaffectedListingsForAccountedSale).
func TestSharedCoreSyncLowersEveryListingAfterASaleOnOneChannel(t *testing.T) {
	equal, _ := NewQuotaPolicy(nil)
	got, changed, err := calculateCoreSyncTargets(8, sharedModeCurrent(10, 10, 10), map[string]int64{"c-shopify": 2}, equal.WithShared(true))
	if err != nil || !changed {
		t.Fatalf("targets = %v, changed = %t, err = %v", got, changed, err)
	}
	want := map[string]int64{"l-shopify": 8, "l-ebay": 8, "l-woo": 8}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
}

func TestSharedCoreSyncRaisesEveryListingAfterRestock(t *testing.T) {
	equal, _ := NewQuotaPolicy(nil)
	got, changed, err := calculateCoreSyncTargets(25, sharedModeCurrent(8, 8, 8), nil, equal.WithShared(true))
	if err != nil || !changed {
		t.Fatalf("targets = %v, changed = %t, err = %v", got, changed, err)
	}
	for id, quantity := range got {
		if quantity != 25 {
			t.Fatalf("listing %s shows %d after restock, want 25", id, quantity)
		}
	}
}

func TestSharedCoreSyncReportsNoChangeWhenEveryListingAlreadyShowsTheBudget(t *testing.T) {
	equal, _ := NewQuotaPolicy(nil)
	_, changed, err := calculateCoreSyncTargets(8, sharedModeCurrent(8, 8, 8), nil, equal.WithShared(true))
	if err != nil || changed {
		t.Fatalf("changed = %t, err = %v; nothing moved so nothing should be written", changed, err)
	}
	// A listing that has never been given a target still needs its first write.
	current := sharedModeCurrent(8, 8, 8)
	current[2].currentValid = false
	_, changed, err = calculateCoreSyncTargets(8, current, nil, equal.WithShared(true))
	if err != nil || !changed {
		t.Fatalf("changed = %t, err = %v; a listing without a target must be written", changed, err)
	}
}

func TestSharedCoreSyncWithNothingLeftShowsZeroEverywhere(t *testing.T) {
	equal, _ := NewQuotaPolicy(nil)
	got, changed, err := calculateCoreSyncTargets(0, sharedModeCurrent(1, 1, 1), map[string]int64{"c-ebay": 1}, equal.WithShared(true))
	if err != nil || !changed {
		t.Fatalf("targets = %v, changed = %t, err = %v", got, changed, err)
	}
	for id, quantity := range got {
		if quantity != 0 {
			t.Fatalf("listing %s still shows %d with no stock left", id, quantity)
		}
	}
}

// Split mode must behave exactly as before this mode existed.
func TestSplitCoreSyncIsUnchangedByTheSharedMode(t *testing.T) {
	equal, _ := NewQuotaPolicy(nil)
	got, _, err := calculateCoreSyncTargets(8, sharedModeCurrent(4, 3, 3), map[string]int64{"c-shopify": 2}, equal.WithShared(false))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"l-shopify": 2, "l-ebay": 3, "l-woo": 3}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("split targets = %v, want %v", got, want)
	}
	var total int64
	for _, quantity := range got {
		total += quantity
	}
	if total > 8 {
		t.Fatalf("split targets add up to %d, more than the budget 8", total)
	}
}
