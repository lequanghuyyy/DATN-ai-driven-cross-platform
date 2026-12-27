package syncing

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

func TestCoreSyncPreservesUnaffectedListingsForAccountedSale(t *testing.T) {
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	current := []coreAllocationTarget{
		{listingID: "shopify-listing", channelID: "shopify", channelCode: "shopify", current: 3, currentValid: true},
		{listingID: "ebay-listing", channelID: "ebay", channelCode: "ebay", current: 2, currentValid: true},
		{listingID: "woo-listing", channelID: "woo", channelCode: "woocommerce", current: 2, currentValid: true},
	}
	got, changed, err := calculateCoreSyncTargets(6, current, map[string]int64{"shopify": 1}, policy)
	if err != nil || !changed {
		t.Fatalf("calculate targets = %v, changed=%t, err=%v", got, changed, err)
	}
	want := map[string]int64{"shopify-listing": 2, "ebay-listing": 2, "woo-listing": 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets=%v, want %v", got, want)
	}
	var total int64
	for _, quantity := range got {
		if quantity < 0 {
			t.Fatalf("negative target quantity in %v", got)
		}
		total += quantity
	}
	if total > 6 {
		t.Fatalf("targets total %d exceeds ATS 6", total)
	}
}

func TestCoreSyncAllocatesRestockAfterAccountingForSales(t *testing.T) {
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	current := []coreAllocationTarget{
		{listingID: "shopify-listing", channelID: "shopify", channelCode: "shopify", current: 3, currentValid: true},
		{listingID: "ebay-listing", channelID: "ebay", channelCode: "ebay", current: 2, currentValid: true},
		{listingID: "woo-listing", channelID: "woo", channelCode: "woocommerce", current: 2, currentValid: true},
	}
	got, changed, err := calculateCoreSyncTargets(8, current, map[string]int64{"shopify": 1}, policy)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v, want an updated plan", changed, err)
	}
	if got["shopify-listing"]+got["ebay-listing"]+got["woo-listing"] != 8 {
		t.Fatalf("restock allocation %+v totals less than ATS 8", got)
	}
	if got["shopify-listing"] != 3 {
		t.Fatalf("shopify target %d, want sale-adjusted 3 after allocating two new units", got["shopify-listing"])
	}
}

func TestCoreSyncAddsOnlyNewATSAndKeepsUnspecifiedWeightsZero(t *testing.T) {
	policy, err := NewQuotaPolicy(map[string]int64{"shopify": 1})
	if err != nil {
		t.Fatal(err)
	}
	current := []coreAllocationTarget{
		{listingID: "shopify-listing", channelID: "shopify", channelCode: "shopify", current: 1, currentValid: true},
		{listingID: "ebay-listing", channelID: "ebay", channelCode: "ebay", current: 1, currentValid: true},
	}
	got, changed, err := calculateCoreSyncTargets(6, current, nil, policy)
	if err != nil || !changed {
		t.Fatalf("calculate targets = %v, changed=%t, err=%v", got, changed, err)
	}
	if got["shopify-listing"] != 5 || got["ebay-listing"] != 1 {
		t.Fatalf("missing channel weight was not preserved as zero: %v", got)
	}
}

func TestCoreSyncShrinksUnsafeTargetsWithoutIncreasingAnyListing(t *testing.T) {
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	current := []coreAllocationTarget{
		{listingID: "shopify-listing", channelID: "shopify", channelCode: "shopify", current: 3, currentValid: true},
		{listingID: "ebay-listing", channelID: "ebay", channelCode: "ebay", current: 2, currentValid: true},
		{listingID: "woo-listing", channelID: "woo", channelCode: "woocommerce", current: 2, currentValid: true},
	}
	got, changed, err := calculateCoreSyncTargets(6, current, nil, policy)
	if err != nil || !changed {
		t.Fatalf("calculate targets = %v, changed=%t, err=%v", got, changed, err)
	}
	var total int64
	for _, item := range current {
		if got[item.listingID] > item.current {
			t.Fatalf("unsafe shrink increased listing %s from %d to %d", item.listingID, item.current, got[item.listingID])
		}
		total += got[item.listingID]
	}
	if total > 6 {
		t.Fatalf("targets total %d exceeds ATS 6", total)
	}
}

func TestCoreSyncUsesOnlineBudgetAndKeepsSalesWithTheirChannel(t *testing.T) {
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	current := []coreAllocationTarget{
		{listingID: "shopify-listing", channelID: "shopify", channelCode: "shopify", current: 10, currentValid: true},
		{listingID: "woo-listing", channelID: "woo", channelCode: "woocommerce", current: 6, currentValid: true},
	}

	// Core ATS 18 after a two-unit POS sale, with POS remaining reduced by two.
	// Online budget stays 16, so Core Sync must not publish those POS units.
	got, changed, err := calculateCoreSyncTargets(16, current, nil, policy)
	if err != nil || changed || got["shopify-listing"] != 10 || got["woo-listing"] != 6 {
		t.Fatalf("POS sale targets=%v changed=%t err=%v, want unchanged 10/6", got, changed, err)
	}

	// A three-unit Shopify sale lowers online budget to 13 and is removed from Shopify first.
	got, changed, err = calculateCoreSyncTargets(13, current, map[string]int64{"shopify": 3}, policy)
	if err != nil || !changed || got["shopify-listing"] != 7 || got["woo-listing"] != 6 {
		t.Fatalf("Shopify sale targets=%v changed=%t err=%v, want 7/6", got, changed, err)
	}
}

func TestQuotaAllocationExampleAndInputOrder(t *testing.T) {
	policy, err := NewQuotaPolicy(map[string]int64{"shopee": 35, "tiktok": 25, "pos-web": 20})
	if err != nil {
		t.Fatal(err)
	}
	listings := []AllocationListing{
		{ID: "tiktok-listing", ChannelCode: "tiktok"},
		{ID: "pos-listing", ChannelCode: "pos-web"},
		{ID: "shopee-listing", ChannelCode: "shopee"},
	}
	targets, err := policy.Allocate(80, listings)
	if err != nil {
		t.Fatal(err)
	}
	if targets["shopee-listing"] != 35 || targets["tiktok-listing"] != 25 || targets["pos-listing"] != 20 {
		t.Fatalf("100/10/10 example allocated %+v, want 35/25/20", targets)
	}
	var total int64
	for _, target := range targets {
		if target < 0 {
			t.Fatalf("negative quota: %+v", targets)
		}
		total += target
	}
	if total > 80 {
		t.Fatalf("quota total %d exceeds global ATS 80", total)
	}
}

func TestSafetyBufferIsSubtractedOnceBeforeAllocation(t *testing.T) {
	policy, err := NewQuotaPolicy(map[string]int64{"a": 1, "b": 1, "c": 1})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		onHand   int64
		reserved int64
		buffer   int64
		wantATS  int64
	}{
		{name: "example", onHand: 100, reserved: 10, buffer: 10, wantATS: 80},
		{name: "buffer consumes remainder", onHand: 100, reserved: 10, buffer: 90, wantATS: 0},
		{name: "all buffer", onHand: 10, reserved: 0, buffer: 10, wantATS: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ats, err := snapshotATS(dbgen.ListPollingCandidatesRow{
				OnHand: tc.onHand, Reserved: tc.reserved, SafetyBuffer: tc.buffer, Version: 1,
			})
			if err != nil || ats != tc.wantATS {
				t.Fatalf("ATS=%d err=%v, want %d", ats, err, tc.wantATS)
			}
			targets, err := policy.Allocate(ats, []AllocationListing{
				{ID: "a", ChannelCode: "a"}, {ID: "b", ChannelCode: "b"}, {ID: "c", ChannelCode: "c"},
			})
			if err != nil {
				t.Fatal(err)
			}
			var total int64
			for _, target := range targets {
				total += target
			}
			if total > ats {
				t.Fatalf("targets %+v subtract the shared buffer more than once or exceed ATS %d", targets, ats)
			}
		})
	}
	if _, err := snapshotATS(dbgen.ListPollingCandidatesRow{OnHand: 10, Reserved: 1, SafetyBuffer: 10, Version: 1}); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("over-budget snapshot accepted: %v", err)
	}
}

func TestPollingRunnerUsesIntervalAndStops(t *testing.T) {
	var calls atomic.Int64
	reached := make(chan struct{})
	step := func(context.Context) (int, error) {
		if calls.Add(1) == 3 {
			close(reached)
		}
		return 1, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	go func() { done <- runPolling(ctx, 10*time.Millisecond, logger, step) }()
	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("polling did not run on the configured interval")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("runner stopped with %v", err)
	}
	stoppedAt := calls.Load()
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != stoppedAt {
		t.Fatalf("polling made requests after shutdown: %d -> %d", stoppedAt, calls.Load())
	}
}

func TestPollingRunnerContinuesAfterStepFailure(t *testing.T) {
	var calls atomic.Int64
	recovered := make(chan struct{})
	step := func(context.Context) (int, error) {
		if calls.Add(1) == 1 {
			return 0, errors.New("temporary database failure")
		}
		select {
		case <-recovered:
		default:
			close(recovered)
		}
		return 1, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runPolling(ctx, 5*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)), step)
	}()
	select {
	case <-recovered:
	case <-time.After(time.Second):
		t.Fatal("runner did not recover after a failed step")
	}
	cancel()
	<-done
}
