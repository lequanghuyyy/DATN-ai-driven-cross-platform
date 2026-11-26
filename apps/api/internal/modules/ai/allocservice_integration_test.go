//go:build integration

package ai

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const allocSKU = flowSKU

// listChannel connects a channel and lists the variant on it so it takes part in the variant's allocation.
func listChannel(t *testing.T, d *testdb.Database, code string) string {
	t.Helper()
	id := channel(t, d, code)
	_, err := d.Pool.Exec(context.Background(), `
INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, allocation_state)
SELECT $1::uuid, pv.id, pv.sku || '-' || $2::text, true, 'participating' FROM product_variants pv WHERE pv.sku = $3`, id, code, allocSKU)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// sellOn records historical sales of the SKU through a named sales channel.
func sellOn(t *testing.T, d *testdb.Database, code string, daysAgo, qty int) {
	t.Helper()
	placed := flowNow.AddDate(0, 0, -daysAgo).Truncate(24 * time.Hour).Add(11 * time.Hour)
	ref := fmt.Sprintf("alloc-%s-%d-%d", code, daysAgo, qty)
	_, err := d.Pool.Exec(context.Background(), `
WITH o AS (
  INSERT INTO orders (reference, channel_code, status, item_count, total_minor, placed_at, updated_at)
  VALUES ($1, $2, 'delivered', $3, $4, $5, $5) RETURNING id)
INSERT INTO order_items (order_id, variant_id, reservation_id, sku, name, quantity, unit_price_minor, created_at)
SELECT o.id, pv.id, gen_random_uuid(), pv.sku, 'history', $3, 100000, $5 FROM o, product_variants pv WHERE pv.sku = $6`,
		ref, code, qty, int64(qty)*100000, placed, allocSKU)
	if err != nil {
		t.Fatal(err)
	}
}

func setStock(t *testing.T, d *testdb.Database, onHand int) string {
	t.Helper()
	var id string
	if err := d.Pool.QueryRow(context.Background(), `
UPDATE inventory_balances SET on_hand=$1, reserved=0, safety_buffer=0 WHERE variant_id=(SELECT id FROM product_variants WHERE sku=$2) RETURNING variant_id::text`, onHand, allocSKU).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// untouched asserts the proposal moved nothing: balances, plans and channel targets are as they were.
func untouched(t *testing.T, d *testdb.Database, before string, plans, targets int) {
	t.Helper()
	if after := balances(t, d); after != before {
		t.Fatalf("a proposal changed inventory balances:\nbefore %s\nafter  %s", before, after)
	}
	if n := count(t, d, `SELECT count(*) FROM allocation_plans`); n != plans {
		t.Fatalf("allocation_plans went from %d to %d; a proposal must not create plans", plans, n)
	}
	if n := count(t, d, `SELECT count(*) FROM channel_listings WHERE target_quantity IS NOT NULL`); n != targets {
		t.Fatalf("channel targets went from %d to %d; a proposal must not push quantities", targets, n)
	}
}

func TestRecentShareProposalFollowsSalesAndChangesNothing(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 100)
	listChannel(t, d, "lazada")
	listChannel(t, d, "shopify")
	for i := 1; i <= 10; i++ {
		sellOn(t, d, "lazada", i, 3)
		sellOn(t, d, "shopify", i, 1)
	}
	sellOn(t, d, "pos", 2, 40) // a POS counter sale is not an online channel's demand
	before := balances(t, d)
	plans := count(t, d, `SELECT count(*) FROM allocation_plans`)
	targets := count(t, d, `SELECT count(*) FROM channel_listings WHERE target_quantity IS NOT NULL`)

	result, err := service(d, nil).ProposeAllocation(context.Background(), variant, AllocationRecentShare, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Strategy != AllocationRecentShare || result.AvailableToSell != 100 || result.OnlineBudget != 100 || result.DemandSource != "observed" {
		t.Fatalf("result = %v (budget %d, source %s)", result, result.OnlineBudget, result.DemandSource)
	}
	if result.Weights["lazada"] <= result.Weights["shopify"] || len(result.Weights) != 2 {
		t.Fatalf("weights %v should favour the channel that sells three times as much", result.Weights)
	}
	var quotas int64
	for _, item := range result.Items {
		quotas += item.ImpliedQuota
		if item.Code == "lazada" && item.Units28 != 30 {
			t.Fatalf("lazada units_28d = %d, want 30 (POS must not count)", item.Units28)
		}
	}
	if quotas != 100 {
		t.Fatalf("quotas sum to %d, want the whole budget", quotas)
	}
	if result.PreviewHint == nil || len(result.PreviewHint.ListingIDs) != 2 || result.PreviewHint.VariantID != variant || result.PreviewHint.Weights["lazada"] != result.Weights["lazada"] {
		t.Fatalf("preview hint must carry both listings and the weights: %+v", result.PreviewHint)
	}
	if result.ID == "" || result.Advisory == "" {
		t.Fatalf("a stored proposal has an id and the advisory sentence: %+v", result)
	}
	if n := count(t, d, `SELECT count(*) FROM ai_allocation_proposals WHERE id=$1::uuid AND strategy='recent_share' AND available_to_sell=100`, result.ID); n != 1 {
		t.Fatal("the audit row was not written")
	}
	untouched(t, d, before, plans, targets)
}

func TestAProposalNeverSendsStockToAFailingOrErroredChannel(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 60)
	listChannel(t, d, "lazada")
	listChannel(t, d, "shopify")
	flaky := listChannel(t, d, "ebay")
	for i := 1; i <= 10; i++ {
		sellOn(t, d, "ebay", i, 9) // the best seller, and the one that is failing
		sellOn(t, d, "lazada", i, 2)
		sellOn(t, d, "shopify", i, 2)
		delivered(t, d, flaky, float64(i), "failed", 0)
	}
	// shopify is reported as errored by the platform itself, whatever its delivery log says
	if _, err := d.Pool.Exec(context.Background(), `UPDATE channels SET status='error', last_error='token expired' WHERE code='shopify'`); err != nil {
		t.Fatal(err)
	}
	before := balances(t, d)
	for _, strategy := range []string{AllocationRecentShare, AllocationRecencyWeights} {
		result, err := service(d, nil).ProposeAllocation(context.Background(), variant, strategy, "")
		if err != nil {
			t.Fatalf("%s: %v", strategy, err)
		}
		if len(result.Weights) != 1 || result.Weights["lazada"] < 1 {
			t.Fatalf("%s: only the healthy channel may receive stock, got %v", strategy, result.Weights)
		}
		excluded := map[string]string{}
		for _, item := range result.Items {
			if item.Excluded {
				excluded[item.Code] = item.Reason
				if item.ImpliedQuota != 0 {
					t.Fatalf("%s: excluded channel %s was given %d", strategy, item.Code, item.ImpliedQuota)
				}
			}
		}
		if excluded["ebay"] != "channel_alarm_excluded" || excluded["shopify"] != "channel_alarm_excluded" || !hasString(result.Warnings, "channel_unavailable:shopify") {
			t.Fatalf("%s: excluded=%v warnings=%v", strategy, excluded, result.Warnings)
		}
		if len(result.PreviewHint.ListingIDs) != 3 {
			t.Fatalf("%s: the preview must still list every participating listing so none is dropped from the plan", strategy)
		}
	}
	if balances(t, d) != before {
		t.Fatal("balances changed")
	}
}

func TestFixedProposalLeavesTheConfiguredPolicyAlone(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 40)
	listChannel(t, d, "lazada")
	listChannel(t, d, "shopify")
	for i := 1; i <= 5; i++ {
		sellOn(t, d, "lazada", i, 4)
	}
	result, err := service(d, nil).ProposeAllocation(context.Background(), variant, AllocationFixed, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Weights) != 0 || result.PreviewHint == nil || result.PreviewHint.Weights != nil || len(result.PreviewHint.ListingIDs) != 2 {
		t.Fatalf("fixed must propose no weights: %+v", result)
	}
	// It proposes nothing, but it must still tell the truth about each channel: sales and health come from the data,
	// not from a default of zero.
	for _, item := range result.Items {
		if item.Reason != "configured_policy" || item.Excluded {
			t.Fatalf("unexpected fixed line %+v", item)
		}
		if item.Code == "lazada" && item.Units28 != 20 {
			t.Fatalf("lazada sold 20 units and the fixed line says %d", item.Units28)
		}
	}
}

func TestNoParticipatingListingsIsReportedAndNotStored(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 40)
	result, err := service(d, nil).ProposeAllocation(context.Background(), variant, AllocationRecentShare, "")
	if err != nil {
		t.Fatal(err)
	}
	if !hasString(result.Warnings, "no_participating_listings") || len(result.Weights) != 0 || result.PreviewHint != nil || result.ID != "" {
		t.Fatalf("result = %+v", result)
	}
	if n := count(t, d, `SELECT count(*) FROM ai_allocation_proposals`); n != 0 {
		t.Fatalf("%d proposals stored for a variant nothing is listed on", n)
	}
}

func TestDedicatedPOSStockIsTakenOutOfTheOnlineBudget(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 100)
	listChannel(t, d, "lazada")
	listChannel(t, d, "shopify")
	if _, err := d.Pool.Exec(context.Background(), `
INSERT INTO variant_pos_allocations (variant_id, mode, desired_mode, desired_quota, active_quota, remaining_quota)
VALUES ($1::uuid, 'dedicated', 'dedicated', 30, 30, 30)
ON CONFLICT (variant_id) DO UPDATE SET mode='dedicated', desired_mode='dedicated', desired_quota=30, active_quota=30, remaining_quota=30`, variant); err != nil {
		t.Fatal(err)
	}
	result, err := service(d, nil).ProposeAllocation(context.Background(), variant, AllocationRecentShare, "")
	if err != nil {
		t.Fatal(err)
	}
	var quotas int64
	for _, item := range result.Items {
		quotas += item.ImpliedQuota
	}
	if result.POSDedicated != 30 || result.OnlineBudget != 70 || quotas != 70 {
		t.Fatalf("pos=%d budget=%d quotas=%d; the 30 kept for POS must not be given to online channels", result.POSDedicated, result.OnlineBudget, quotas)
	}
}

func TestRecencyWeightedProposalReadsTheAuditedForecastForCoverAndNeverCallsTheModel(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 200)
	slow := listChannel(t, d, "lazada")
	listChannel(t, d, "shopify")
	for i := 1; i <= 30; i++ {
		sellOn(t, d, "lazada", i, 12)
		sellOn(t, d, "shopify", i, 6)
		delivered(t, d, slow, 40+float64(i), "succeeded", 3*3600*1000) // a 3-hour sync must NOT create a reserve here
	}
	ctx := context.Background()
	// 1) no forecast exists yet: observed sales are used, and the result says so
	s := service(d, nil)
	observed, err := s.ProposeAllocation(ctx, variant, AllocationRecencyWeights, "")
	if err != nil {
		t.Fatal(err)
	}
	if observed.DemandSource != "observed" || !hasString(observed.Warnings, "no_recent_forecast_used_observed_sales") || observed.CoverDays == nil {
		t.Fatalf("source=%s warnings=%v cover=%v", observed.DemandSource, observed.Warnings, observed.CoverDays)
	}
	// 2) an audited forecast exists: the proposal reads it and does not call the model again
	provider := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"},
		result: SeriesResult{Forecasts: []Forecast{goodForecast(70)}, ModelVersion: "v"}}
	withForecast := service(d, provider)
	if _, err := withForecast.Recommend(ctx, Filter{Horizon: 7}); err != nil {
		t.Fatal(err)
	}
	calls := provider.histCall
	result, err := withForecast.ProposeAllocation(ctx, variant, AllocationRecencyWeights, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.DemandSource != "forecast" || result.ForecastUnits != 70 || provider.histCall != calls {
		t.Fatalf("source=%s units=%v, model calls %d -> %d", result.DemandSource, result.ForecastUnits, calls, provider.histCall)
	}
	if result.CoverDays == nil || *result.CoverDays < 19.9 || *result.CoverDays > 20.1 {
		t.Fatalf("200 units at 10 a day should cover 20 days, got %v", result.CoverDays)
	}
	// EX-ALLOC found the delay reserve prevents nothing and costs sales, so a proposal never holds stock back.
	var quotas int64
	for _, item := range result.Items {
		quotas += item.ImpliedQuota
	}
	if quotas != result.OnlineBudget || result.OnlineBudget != 200 {
		t.Fatalf("quotas %d, budget %d: the whole budget must be split, nothing reserved", quotas, result.OnlineBudget)
	}
	if hasString(result.Warnings, "delay_not_measured:shopify") {
		t.Fatalf("delay no longer enters the split, so there is nothing to warn about: %v", result.Warnings)
	}
	// 3) the policy the experiment rejected is not available through the service
	if _, err := s.ProposeAllocation(ctx, variant, AllocationForecastRisk, ""); !errors.Is(err, ErrUnknownOption) {
		t.Fatalf("forecast_risk must be refused, got %v", err)
	}
}

func TestAProposalWithoutAStrategyUsesTheSavedChoice(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 50)
	listChannel(t, d, "lazada")
	s := service(d, nil)
	ctx := context.Background()
	first, err := s.ProposeAllocation(ctx, variant, "", "")
	if err != nil || first.Strategy != AllocationFixed {
		t.Fatalf("default strategy = %v (%v)", first.Strategy, err)
	}
	if _, err := s.SetSelection(ctx, FeatureAllocation, AllocationRecentShare, nil, ""); err != nil {
		t.Fatal(err)
	}
	second, err := s.ProposeAllocation(ctx, variant, "", "")
	if err != nil || second.Strategy != AllocationRecentShare || second.RequestedStrategy != AllocationRecentShare {
		t.Fatalf("saved strategy = %v (%v)", second.Strategy, err)
	}
}

func TestProposalInputsAreValidated(t *testing.T) {
	d := fixture(t)
	s := service(d, nil)
	ctx := context.Background()
	if _, err := s.ProposeAllocation(ctx, "not-a-uuid", AllocationFixed, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad id: %v", err)
	}
	if _, err := s.ProposeAllocation(ctx, "30000000-0000-4000-8000-0000000000ff", AllocationFixed, ""); !errors.Is(err, ErrVariantNotFound) {
		t.Fatalf("unknown variant: %v", err)
	}
	variant := setStock(t, d, 5)
	if _, err := s.ProposeAllocation(ctx, variant, "clairvoyant", ""); !errors.Is(err, ErrUnknownOption) {
		t.Fatalf("unknown strategy: %v", err)
	}
}
