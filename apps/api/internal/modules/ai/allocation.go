package ai

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Allocation proposal: how should one variant's sellable stock be split between its online channels?
//
// This file is pure arithmetic. It reads numbers it is handed and returns weights; it has no database, no clock
// of its own and no way to write stock. The weights are advice in the exact shape the existing allocation
// preview accepts (`weights` keyed by channel code), so a seller approves a proposal by previewing it through the
// same path as a hand-typed one.
//
// Three strategies, in order of how much they use:
//
//	fixed          no proposal: the configured policy stays. Included so the choice has a "do nothing" arm.
//	recent_share   split by each channel's units sold in the last 28 days.
//	recency_weighted  split by recency-weighted sales (half-life 7 days), play down a flaky channel.
//	forecast_risk     recency_weighted plus a reserve sized from each channel's measured sync delay. Evaluated in
//	                  EX-ALLOC and NOT offered: it prevented no overselling and cost sales. Kept so the results reproduce.
//
// These are statistical policies, not learned models: every step is a formula a reader can check. Whether they beat
// the others is measured in docs/ai/allocation, not assumed here.

const (
	// shareHorizon is how far back channel shares are read.
	shareHorizonDays = 28
	// shareHalfLifeDays makes a day's sales count half as much for every 7 days it is old (forecast_risk only).
	shareHalfLifeDays = 7.0
	// smoothingUnits keeps a channel with no recent sales from being given nothing for ever.
	smoothingRecent = 1.0
	smoothingEWMA   = 0.5
	// watchDiscount is the factor applied to a channel the monitor says is wobbling.
	watchDiscount = 0.5
	// reservePercentile / reserveDispersion mirror the dynamic buffer (EX03).
	reservePercentile = 0.90
	reserveDispersion = 4.0
	// reserveCapShare is the most of the online budget a reserve may hold back.
	reserveCapShare = 0.30
	// weightScale turns shares into the integer weights QuotaPolicy takes.
	weightScale = 1000
	// maxWeight is QuotaPolicy's own bound (maxAllocationWeight in the syncing package).
	maxWeight int64 = 1_000_000
)

var (
	// ErrProposalRejected is returned when a proposal fails its own guard. It carries the reasons; a rejected
	// proposal is reported to the caller and never stored or shown as advice.
	ErrProposalRejected = errors.New("allocation proposal rejected by the guard")
	ErrBadAllocation    = errors.New("invalid allocation input")
)

// AllocationChannel is one online channel that currently shares the variant's stock.
type AllocationChannel struct {
	Code      string
	ListingID string
	// Daily is this variant's sales through this channel (UTC days, units). Days without sales are absent.
	Daily []DayUnits
	// State is the channel's health from the channel_profile rules; empty means "unknown", treated as healthy.
	State ChannelState
	// DelayP95Seconds is the measured p95 sync delay of this channel; 0 means no trustworthy measurement.
	DelayP95Seconds float64
}

// AllocationInput is everything a proposal is computed from.
type AllocationInput struct {
	// ATS is on_hand - reserved - safety_buffer, never negative.
	ATS int64
	// POSDedicated is the POS quota carved out of ATS when POS is in dedicated mode (0 when shared).
	POSDedicated int64
	HeldOnline   int64
	// HorizonDays and ForecastUnits describe expected demand for the whole variant over the horizon.
	HorizonDays   int
	ForecastUnits float64
	Channels      []AllocationChannel
	Now           time.Time
}

// ProposalItem is one channel's line of a proposal.
type ProposalItem struct {
	Code         string       `json:"code"`
	ListingID    string       `json:"listing_id"`
	Weight       int64        `json:"weight"`
	Share        float64      `json:"share"`
	ImpliedQuota int64        `json:"implied_quota"`
	Units28      int64        `json:"units_28d"`
	State        ChannelState `json:"state,omitempty"`
	Excluded     bool         `json:"excluded"`
	// Reason is a code the screen translates: configured_policy, share_of_recent_sales, channel_alarm_excluded,
	// channel_watch_discounted, share_of_weighted_sales.
	Reason          string  `json:"reason"`
	DelayP95Seconds float64 `json:"delay_p95_seconds,omitempty"`
}

// AllocationProposal is the answer. Weights is nil for the fixed strategy: nothing to apply.
type AllocationProposal struct {
	Strategy     string           `json:"strategy"`
	Weights      map[string]int64 `json:"weights"`
	Items        []ProposalItem   `json:"items"`
	OnlineBudget int64            `json:"online_budget"`
	// ReserveUnits is a suggestion for safety_buffer, held back from the split. It is advice: nothing writes it.
	ReserveUnits int64    `json:"reserve_units"`
	Warnings     []string `json:"warnings"`
}

// ValidStrategy reports whether key is a strategy a seller may choose.
func ValidStrategy(key string) bool {
	switch key {
	case AllocationFixed, AllocationRecentShare, AllocationRecencyWeights:
		return true
	}
	return false
}

// knownStrategy also admits forecast_risk, which only the experiment uses.
func knownStrategy(key string) bool { return ValidStrategy(key) || key == AllocationForecastRisk }

// ProposeAllocation computes a proposal and runs it through GuardProposal. It never returns a proposal that failed
// the guard.
func ProposeAllocation(strategy string, in AllocationInput) (AllocationProposal, error) {
	proposal, err := buildProposal(strategy, in)
	if err != nil {
		return AllocationProposal{}, err
	}
	if violations := GuardProposal(proposal, in); len(violations) > 0 {
		return AllocationProposal{}, fmt.Errorf("%w: %s", ErrProposalRejected, strings.Join(violations, "; "))
	}
	return proposal, nil
}

func buildProposal(strategy string, in AllocationInput) (AllocationProposal, error) {
	if !knownStrategy(strategy) {
		return AllocationProposal{}, ErrUnknownOption
	}
	if in.ATS < 0 || in.POSDedicated < 0 || in.HeldOnline < 0 || in.HorizonDays < 1 || in.ForecastUnits < 0 || math.IsNaN(in.ForecastUnits) || math.IsInf(in.ForecastUnits, 0) {
		return AllocationProposal{}, ErrBadAllocation
	}
	channels := append([]AllocationChannel(nil), in.Channels...)
	sort.Slice(channels, func(i, j int) bool { return channels[i].Code < channels[j].Code })
	for i, channel := range channels {
		if channel.Code == "" || (i > 0 && channels[i-1].Code == channel.Code) {
			return AllocationProposal{}, ErrBadAllocation
		}
	}
	budget := in.ATS - in.POSDedicated - in.HeldOnline
	if budget < 0 {
		budget = 0
	}
	proposal := AllocationProposal{Strategy: strategy, OnlineBudget: budget, Items: make([]ProposalItem, 0, len(channels)), Warnings: []string{}}
	today := in.Now.UTC().Truncate(24 * time.Hour)
	for _, channel := range channels {
		item := ProposalItem{Code: channel.Code, ListingID: channel.ListingID, State: channel.State, DelayP95Seconds: channel.DelayP95Seconds}
		for _, day := range channel.Daily {
			age := today.Sub(day.Date.UTC().Truncate(24*time.Hour)).Hours() / 24
			if age >= 0 && age < shareHorizonDays {
				item.Units28 += day.Units
			}
		}
		proposal.Items = append(proposal.Items, item)
	}

	if strategy == AllocationFixed {
		for i := range proposal.Items {
			proposal.Items[i].Reason = "configured_policy"
		}
		return proposal, nil
	}

	// Who may receive stock. A channel the rules call alarmed gets nothing: a quota there may never arrive.
	scores := make(map[string]float64, len(channels))
	var total float64
	for i := range proposal.Items {
		item := &proposal.Items[i]
		if item.State == ChannelAlarm {
			item.Excluded, item.Reason = true, "channel_alarm_excluded"
			continue
		}
		var score float64
		switch strategy {
		case AllocationRecentShare:
			score = float64(item.Units28) + smoothingRecent
			item.Reason = "share_of_recent_sales"
		default: // recency_weighted and forecast_risk
			score = weightedUnits(channels[i].Daily, today) + smoothingEWMA
			item.Reason = "share_of_weighted_sales"
			if item.State == ChannelWatch {
				score *= watchDiscount
				item.Reason = "channel_watch_discounted"
			}
		}
		scores[item.Code] = score
		total += score
	}
	proposal.Weights = map[string]int64{}
	if total <= 0 {
		proposal.Warnings = append(proposal.Warnings, "no_eligible_channel")
		return proposal, nil
	}
	for i := range proposal.Items {
		item := &proposal.Items[i]
		if item.Excluded {
			continue
		}
		item.Share = scores[item.Code] / total
		item.Weight = int64(math.Round(item.Share * weightScale))
		if item.Weight < 1 {
			item.Weight = 1
		}
		proposal.Weights[item.Code] = item.Weight
	}

	if strategy == AllocationForecastRisk {
		proposal.ReserveUnits = reserveUnits(proposal, in, &proposal.Warnings)
	}
	quotas := Apportion(budget-proposal.ReserveUnits, proposal.Weights)
	for i := range proposal.Items {
		proposal.Items[i].ImpliedQuota = quotas[proposal.Items[i].Code]
	}
	return proposal, nil
}

// weightedUnits is a channel's units with a half-life: yesterday counts fully, a week ago half, two weeks a quarter.
func weightedUnits(daily []DayUnits, today time.Time) float64 {
	var sum float64
	for _, day := range daily {
		age := today.Sub(day.Date.UTC().Truncate(24*time.Hour)).Hours() / 24
		if age < 0 || age >= shareHorizonDays {
			continue
		}
		sum += float64(day.Units) * math.Pow(0.5, age/shareHalfLifeDays)
	}
	return sum
}

// reserveUnits sizes the stock to hold back so that updates still in flight cannot push a channel past the stock
// that exists. Each channel is expected to sell, while its quantity is stale, (its share of demand) x (its measured
// sync delay); the reserve is the 90th percentile of the total, as the dynamic buffer does, capped at 30% of the
// budget. A channel with no measured delay contributes nothing and is named in a warning, because saying "no
// reserve needed" about a channel nobody measured would be a claim without evidence.
func reserveUnits(p AllocationProposal, in AllocationInput, warnings *[]string) int64 {
	if in.ForecastUnits <= 0 || in.HorizonDays < 1 {
		return 0
	}
	perSecond := in.ForecastUnits / float64(in.HorizonDays) / 86400
	var mean float64
	for _, item := range p.Items {
		if item.Excluded || item.Share <= 0 {
			continue
		}
		if item.DelayP95Seconds <= 0 {
			*warnings = append(*warnings, "delay_not_measured:"+item.Code)
			continue
		}
		mean += perSecond * item.Share * item.DelayP95Seconds
	}
	n, ok := NBQuantile(reservePercentile, mean/unitsPerOrder, reserveDispersion)
	if !ok {
		return 0
	}
	units := int64(math.Ceil(float64(n) * unitsPerOrder))
	if limit := int64(math.Floor(float64(p.OnlineBudget) * reserveCapShare)); units > limit {
		units = limit
	}
	if units < 0 {
		units = 0
	}
	return units
}

// Apportion splits total by weights with the largest-remainder method, so the parts always sum to total.
// It matches syncing.QuotaPolicy.Allocate (a test compares them); it is repeated here so this package does not
// import the channel connectors.
func Apportion(total int64, weights map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(weights))
	if total <= 0 || len(weights) == 0 {
		for code := range weights {
			out[code] = 0
		}
		return out
	}
	type share struct {
		code      string
		weight    int64
		remainder int64
	}
	shares := make([]share, 0, len(weights))
	var sum int64
	for code, w := range weights {
		if w < 0 {
			w = 0
		}
		shares = append(shares, share{code: code, weight: w})
		sum += w
	}
	if sum == 0 {
		for code := range weights {
			out[code] = 0
		}
		return out
	}
	whole, residual := total/sum, total%sum
	var allocated int64
	for i := range shares {
		base := whole*shares[i].weight + residual*shares[i].weight/sum
		shares[i].remainder = residual * shares[i].weight % sum
		out[shares[i].code] = base
		allocated += base
	}
	sort.Slice(shares, func(i, j int) bool {
		if shares[i].remainder != shares[j].remainder {
			return shares[i].remainder > shares[j].remainder
		}
		return shares[i].code < shares[j].code
	})
	for left, i := total-allocated, 0; left > 0 && len(shares) > 0; i++ {
		if shares[i%len(shares)].weight == 0 {
			continue
		}
		out[shares[i%len(shares)].code]++
		left--
	}
	return out
}

// GuardProposal is the check between the policy and the person. It returns every rule the proposal breaks; an
// empty slice means it may be shown. The rules are the ones the supervisor's report asks of AI output: stay inside
// what the core says is sellable, never touch what POS was given, and never send stock to a channel known to be
// failing.
func GuardProposal(p AllocationProposal, in AllocationInput) []string {
	var violations []string
	known := make(map[string]AllocationChannel, len(in.Channels))
	for _, channel := range in.Channels {
		known[channel.Code] = channel
	}
	if p.ReserveUnits < 0 || p.ReserveUnits > p.OnlineBudget {
		violations = append(violations, "reserve_outside_budget")
	}
	if p.OnlineBudget > max(0, in.ATS-in.POSDedicated-in.HeldOnline) {
		violations = append(violations, "budget_exceeds_ats_minus_pos")
	}
	if p.Strategy == AllocationFixed {
		if p.Weights != nil {
			violations = append(violations, "fixed_must_not_carry_weights")
		}
		return violations
	}
	if len(p.Weights) == 0 {
		return append(violations, "no_weights")
	}
	var implied int64
	for code, weight := range p.Weights {
		channel, ok := known[code]
		switch {
		case !ok:
			violations = append(violations, "unknown_channel:"+code)
		case channel.State == ChannelAlarm:
			violations = append(violations, "alarmed_channel_receives_stock:"+code)
		}
		if weight < 1 || weight > maxWeight {
			violations = append(violations, "weight_out_of_range:"+code)
		}
	}
	for _, item := range p.Items {
		if item.ImpliedQuota < 0 {
			violations = append(violations, "negative_quota:"+item.Code)
		}
		implied += item.ImpliedQuota
	}
	if implied > p.OnlineBudget-p.ReserveUnits {
		violations = append(violations, "quotas_exceed_online_budget")
	}
	sort.Strings(violations)
	return violations
}
