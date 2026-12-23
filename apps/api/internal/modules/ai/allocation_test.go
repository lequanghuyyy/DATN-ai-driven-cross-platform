package ai

import (
	"errors"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

var testNow = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)

func dayRows(now time.Time, units ...int64) []DayUnits {
	// units[0] is yesterday, units[1] the day before, ...
	out := make([]DayUnits, 0, len(units))
	for age, u := range units {
		if u > 0 {
			out = append(out, DayUnits{Date: now.Truncate(24*time.Hour).AddDate(0, 0, -(age + 1)), Units: u})
		}
	}
	return out
}

func allocChannel(code string, daily []DayUnits, state ChannelState, delay float64) AllocationChannel {
	return AllocationChannel{Code: code, ListingID: "listing-" + code, Daily: daily, State: state, DelayP95Seconds: delay}
}

func baseInput(channels ...AllocationChannel) AllocationInput {
	return AllocationInput{ATS: 100, HorizonDays: 7, ForecastUnits: 70, Channels: channels, Now: testNow}
}

func TestApportionMatchesTheQuotaPolicyTheCoreUses(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for trial := 0; trial < 200; trial++ {
		k := 1 + rng.Intn(5)
		weights := make(map[string]int64, k)
		listings := make([]syncing.AllocationListing, 0, k)
		for i := 0; i < k; i++ {
			code := string(rune('a' + i))
			weights[code] = 1 + rng.Int63n(900)
			listings = append(listings, syncing.AllocationListing{ID: "id-" + code, ChannelCode: code})
		}
		total := rng.Int63n(5000)
		policy, err := syncing.NewQuotaPolicy(weights)
		if err != nil {
			t.Fatal(err)
		}
		want, err := policy.Allocate(total, listings)
		if err != nil {
			t.Fatal(err)
		}
		got := Apportion(total, weights)
		var sum int64
		for _, l := range listings {
			if got[l.ChannelCode] != want[l.ID] {
				t.Fatalf("trial %d: channel %s got %d, core policy gives %d (weights %v, total %d)", trial, l.ChannelCode, got[l.ChannelCode], want[l.ID], weights, total)
			}
			sum += got[l.ChannelCode]
		}
		if sum != total {
			t.Fatalf("trial %d: parts sum to %d, not %d", trial, sum, total)
		}
	}
}

func TestFixedStrategyProposesNothingToApply(t *testing.T) {
	proposal, err := ProposeAllocation(AllocationFixed, baseInput(allocChannel("shopify", dayRows(testNow, 5, 5), ChannelOK, 10), allocChannel("lazada", nil, ChannelOK, 10)))
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Weights != nil {
		t.Fatalf("fixed carries weights %v; it must leave the configured policy alone", proposal.Weights)
	}
	for _, item := range proposal.Items {
		if item.Reason != "configured_policy" || item.Excluded {
			t.Fatalf("unexpected fixed item %+v", item)
		}
	}
}

func TestRecentShareFollowsSalesAndSumsToTheBudget(t *testing.T) {
	in := baseInput(
		allocChannel("lazada", dayRows(testNow, 10, 10, 10, 10), ChannelOK, 0),
		allocChannel("shopify", dayRows(testNow, 5, 5, 5, 5), ChannelOK, 0),
		allocChannel("ebay", nil, ChannelOK, 0),
	)
	proposal, err := ProposeAllocation(AllocationRecentShare, in)
	if err != nil {
		t.Fatal(err)
	}
	w := proposal.Weights
	if !(w["lazada"] > w["shopify"] && w["shopify"] > w["ebay"]) {
		t.Fatalf("weights %v should rank lazada > shopify > ebay", w)
	}
	if w["ebay"] < 1 {
		t.Fatalf("a channel with no sales must keep a minimum weight, got %v", w)
	}
	var sum int64
	for _, item := range proposal.Items {
		sum += item.ImpliedQuota
	}
	if sum != 100 || proposal.ReserveUnits != 0 {
		t.Fatalf("quotas sum to %d with reserve %d; want 100 and 0", sum, proposal.ReserveUnits)
	}
}

func TestAnAlarmedChannelReceivesNothingUnderEveryStrategy(t *testing.T) {
	for _, strategy := range []string{AllocationRecentShare, AllocationForecastRisk} {
		in := baseInput(
			allocChannel("lazada", dayRows(testNow, 50, 50, 50), ChannelAlarm, 0), // best seller, but failing
			allocChannel("shopify", dayRows(testNow, 1, 1), ChannelOK, 0),
		)
		proposal, err := ProposeAllocation(strategy, in)
		if err != nil {
			t.Fatal(err)
		}
		if _, has := proposal.Weights["lazada"]; has {
			t.Fatalf("%s sent stock to an alarmed channel: %v", strategy, proposal.Weights)
		}
		for _, item := range proposal.Items {
			if item.Code == "lazada" && (!item.Excluded || item.Reason != "channel_alarm_excluded" || item.ImpliedQuota != 0) {
				t.Fatalf("%s: alarmed channel line is %+v", strategy, item)
			}
		}
	}
}

func TestAllChannelsAlarmedIsReportedNotInvented(t *testing.T) {
	in := baseInput(allocChannel("a", nil, ChannelAlarm, 0), allocChannel("b", nil, ChannelAlarm, 0))
	_, err := ProposeAllocation(AllocationRecentShare, in)
	if !errors.Is(err, ErrProposalRejected) || !strings.Contains(err.Error(), "no_weights") {
		t.Fatalf("want a guard rejection naming no_weights, got %v", err)
	}
}

func TestPOSQuotaIsNeverGivenToOnlineChannels(t *testing.T) {
	in := baseInput(allocChannel("lazada", dayRows(testNow, 4), ChannelOK, 0), allocChannel("shopify", dayRows(testNow, 4), ChannelOK, 0))
	in.POSDedicated = 30
	proposal, err := ProposeAllocation(AllocationRecentShare, in)
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, item := range proposal.Items {
		sum += item.ImpliedQuota
	}
	if proposal.OnlineBudget != 70 || sum != 70 {
		t.Fatalf("online budget %d, quotas %d; the 30 dedicated to POS must stay out", proposal.OnlineBudget, sum)
	}
	in.HeldOnline = 15
	proposal, err = ProposeAllocation(AllocationRecentShare, in)
	if err != nil || proposal.OnlineBudget != 55 {
		t.Fatalf("held online units returned to the budget: %+v %v", proposal, err)
	}
	in.POSDedicated = 500 // more than ATS
	proposal, err = ProposeAllocation(AllocationRecentShare, in)
	if err != nil {
		t.Fatal(err)
	}
	if proposal.OnlineBudget != 0 {
		t.Fatalf("POS larger than ATS must leave a zero budget, got %d", proposal.OnlineBudget)
	}
}

func TestForecastRiskUsesRecencyAndDiscountsAFlakyChannel(t *testing.T) {
	// Same 28-day totals, but lazada's sales are old and shopify's are recent.
	old := make([]int64, 28)
	recent := make([]int64, 28)
	for i := 0; i < 14; i++ {
		recent[i] = 4
		old[26-i] = 4
	}
	in := baseInput(allocChannel("lazada", dayRows(testNow, old...), ChannelOK, 0), allocChannel("shopify", dayRows(testNow, recent...), ChannelOK, 0))
	flat, _ := ProposeAllocation(AllocationRecentShare, in)
	if flat.Weights["lazada"] != flat.Weights["shopify"] {
		t.Fatalf("recent_share should see equal 28-day totals: %v", flat.Weights)
	}
	weighted, err := ProposeAllocation(AllocationForecastRisk, in)
	if err != nil {
		t.Fatal(err)
	}
	if weighted.Weights["shopify"] <= weighted.Weights["lazada"] {
		t.Fatalf("forecast_risk should favour the channel selling lately: %v", weighted.Weights)
	}

	watched := baseInput(allocChannel("lazada", dayRows(testNow, 5, 5, 5), ChannelWatch, 0), allocChannel("shopify", dayRows(testNow, 5, 5, 5), ChannelOK, 0))
	proposal, _ := ProposeAllocation(AllocationForecastRisk, watched)
	if proposal.Weights["lazada"] >= proposal.Weights["shopify"] {
		t.Fatalf("a channel on watch should get less than an identical healthy one: %v", proposal.Weights)
	}
}

func TestRecencyWeightedIsForecastRiskWithoutTheReserve(t *testing.T) {
	in := baseInput(allocChannel("lazada", dayRows(testNow, 9, 7, 9, 2), ChannelOK, 3600), allocChannel("shopify", dayRows(testNow, 2, 3, 1, 8), ChannelWatch, 3600))
	in.ForecastUnits = 400
	risk, err := ProposeAllocation(AllocationForecastRisk, in)
	if err != nil {
		t.Fatal(err)
	}
	recency, err := ProposeAllocation(AllocationRecencyWeights, in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(risk.Weights, recency.Weights) {
		t.Fatalf("same shares expected: %v vs %v", risk.Weights, recency.Weights)
	}
	if recency.ReserveUnits != 0 || risk.ReserveUnits == 0 {
		t.Fatalf("recency_weighted must reserve nothing (got %d) while forecast_risk does (got %d)", recency.ReserveUnits, risk.ReserveUnits)
	}
	var quotas int64
	for _, item := range recency.Items {
		quotas += item.ImpliedQuota
	}
	if quotas != recency.OnlineBudget {
		t.Fatalf("the whole budget must be split: %d of %d", quotas, recency.OnlineBudget)
	}
}

func TestOnlyTheStrategiesASellerMayChooseAreOffered(t *testing.T) {
	for _, key := range []string{AllocationFixed, AllocationRecentShare, AllocationRecencyWeights} {
		if !ValidStrategy(key) {
			t.Fatalf("%s should be offered", key)
		}
	}
	if ValidStrategy(AllocationForecastRisk) || ValidStrategy("") || ValidStrategy("clairvoyant") {
		t.Fatal("forecast_risk was evaluated and rejected; it must not be offered")
	}
	feature, _ := findFeature(FeatureAllocation)
	if feature.has(AllocationForecastRisk) || !feature.has(AllocationRecencyWeights) {
		t.Fatalf("the catalogue must list recency_weighted and not forecast_risk: %+v", feature.options)
	}
}

func TestReserveGrowsWithTheMeasuredDelayAndIsCapped(t *testing.T) {
	mk := func(delay float64) AllocationProposal {
		in := baseInput(allocChannel("lazada", dayRows(testNow, 20, 20, 20), ChannelOK, delay), allocChannel("shopify", dayRows(testNow, 20, 20, 20), ChannelOK, delay))
		in.ForecastUnits = 400
		p, err := ProposeAllocation(AllocationForecastRisk, in)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	fast, slow, glacial := mk(15), mk(3600), mk(40000)
	if !(fast.ReserveUnits <= slow.ReserveUnits && slow.ReserveUnits <= glacial.ReserveUnits) {
		t.Fatalf("reserve should not shrink as delay grows: %d %d %d", fast.ReserveUnits, slow.ReserveUnits, glacial.ReserveUnits)
	}
	if slow.ReserveUnits == 0 {
		t.Fatalf("a one-hour delay with strong demand should hold something back")
	}
	if limit := int64(float64(glacial.OnlineBudget) * reserveCapShare); glacial.ReserveUnits > limit {
		t.Fatalf("reserve %d is above the %d cap", glacial.ReserveUnits, limit)
	}
	var quotas int64
	for _, item := range glacial.Items {
		quotas += item.ImpliedQuota
	}
	if quotas+glacial.ReserveUnits != glacial.OnlineBudget {
		t.Fatalf("quotas %d + reserve %d != budget %d", quotas, glacial.ReserveUnits, glacial.OnlineBudget)
	}
}

func TestAChannelWithoutAMeasuredDelayIsNamedNotAssumedFast(t *testing.T) {
	in := baseInput(allocChannel("lazada", dayRows(testNow, 9, 9), ChannelOK, 0), allocChannel("shopify", dayRows(testNow, 9, 9), ChannelOK, 600))
	proposal, err := ProposeAllocation(AllocationForecastRisk, in)
	if err != nil {
		t.Fatal(err)
	}
	if !hasString(proposal.Warnings, "delay_not_measured:lazada") || hasString(proposal.Warnings, "delay_not_measured:shopify") {
		t.Fatalf("warnings %v should name only the unmeasured channel", proposal.Warnings)
	}
}

func TestProposalIsDeterministicUnderInputReordering(t *testing.T) {
	a := allocChannel("lazada", dayRows(testNow, 7, 3, 9), ChannelOK, 120)
	b := allocChannel("shopify", dayRows(testNow, 2, 8, 1), ChannelWatch, 300)
	c := allocChannel("ebay", dayRows(testNow, 4), ChannelOK, 60)
	one, _ := ProposeAllocation(AllocationForecastRisk, baseInput(a, b, c))
	two, _ := ProposeAllocation(AllocationForecastRisk, baseInput(c, a, b))
	if !reflect.DeepEqual(one, two) {
		t.Fatalf("order changed the proposal:\n%+v\n%+v", one, two)
	}
}

func TestBadInputsAreRefused(t *testing.T) {
	good := allocChannel("a", nil, ChannelOK, 0)
	cases := map[string]AllocationInput{
		"negative ATS":      {ATS: -1, HorizonDays: 7, Channels: []AllocationChannel{good}, Now: testNow},
		"zero horizon":      {ATS: 10, HorizonDays: 0, Channels: []AllocationChannel{good}, Now: testNow},
		"negative forecast": {ATS: 10, HorizonDays: 7, ForecastUnits: -1, Channels: []AllocationChannel{good}, Now: testNow},
		"duplicate channel": {ATS: 10, HorizonDays: 7, Channels: []AllocationChannel{good, good}, Now: testNow},
		"empty code":        {ATS: 10, HorizonDays: 7, Channels: []AllocationChannel{{Code: ""}}, Now: testNow},
	}
	for name, in := range cases {
		if _, err := ProposeAllocation(AllocationRecentShare, in); !errors.Is(err, ErrBadAllocation) {
			t.Fatalf("%s: want ErrBadAllocation, got %v", name, err)
		}
	}
	if _, err := ProposeAllocation("clairvoyant", baseInput(good)); !errors.Is(err, ErrUnknownOption) {
		t.Fatalf("unknown strategy must be refused, got %v", err)
	}
}

func TestGuardCatchesEachRuleItEnforces(t *testing.T) {
	in := baseInput(allocChannel("a", nil, ChannelOK, 0), allocChannel("b", nil, ChannelAlarm, 0))
	good := AllocationProposal{Strategy: AllocationRecentShare, OnlineBudget: 100, Weights: map[string]int64{"a": 10},
		Items: []ProposalItem{{Code: "a", ImpliedQuota: 100}}}
	if v := GuardProposal(good, in); len(v) != 0 {
		t.Fatalf("a valid proposal was refused: %v", v)
	}
	bad := map[string]func(p *AllocationProposal){
		"alarmed_channel_receives_stock:b": func(p *AllocationProposal) { p.Weights["b"] = 5 },
		"unknown_channel:zzz":              func(p *AllocationProposal) { p.Weights["zzz"] = 5 },
		"weight_out_of_range:a":            func(p *AllocationProposal) { p.Weights["a"] = 0 },
		"quotas_exceed_online_budget":      func(p *AllocationProposal) { p.Items[0].ImpliedQuota = 101 },
		"reserve_outside_budget":           func(p *AllocationProposal) { p.ReserveUnits = 101 },
		"no_weights":                       func(p *AllocationProposal) { p.Weights = nil },
	}
	names := make([]string, 0, len(bad))
	for name := range bad {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := AllocationProposal{Strategy: good.Strategy, OnlineBudget: good.OnlineBudget, Weights: map[string]int64{"a": 10}, Items: []ProposalItem{{Code: "a", ImpliedQuota: 100}}}
		bad[name](&p)
		if v := GuardProposal(p, in); !hasString(v, name) {
			t.Fatalf("guard missed %q, reported %v", name, v)
		}
	}
	fixedWithWeights := AllocationProposal{Strategy: AllocationFixed, Weights: map[string]int64{"a": 1}}
	if v := GuardProposal(fixedWithWeights, in); !hasString(v, "fixed_must_not_carry_weights") {
		t.Fatalf("guard let a fixed proposal carry weights: %v", v)
	}
}

func hasString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
