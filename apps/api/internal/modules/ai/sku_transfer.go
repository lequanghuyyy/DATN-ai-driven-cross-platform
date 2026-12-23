package ai

import (
	"math"
	"sort"
)

// One-SKU, one-period (24 hours) transfer advice (AI-02).
//
// Pure arithmetic, no database and no way to write stock. Mirrors apps/ai/forecast/sku24h/allocate.py; both are
// checked against the same fixtures (sku_transfer_test.go, tests/test_sku24h.py).
//
// Assumption, stated in the task: the SKU's total demand for the period is Poisson(mu) and each unit goes to a
// channel with a fixed share, so channel demand D_i ~ Poisson(mu * w_i). It is an assumption to test, not a fact.

const (
	SKUTransferStrategy = "sku_rw_24h_v1"

	skuHalfLifeDays = 7.0
	skuSmoothing    = 0.5
	skuLookback     = 28
	skuMinCommon    = 7
	// SKUMinPeriodsForTransfer: below this many usable periods the forecast is shown but never proposes a move.
	// Basis: the new-SKU study on H&M (apps/ai/results/sku24h/report.json) - log score about 4.0 in the first
	// 7-27 days against about 1.3 from day 28. Exploratory threshold.
	SKUMinPeriodsForTransfer = 28
	skuGainTol               = 1e-10
)

// Reason codes for "no transfer".
const (
	SKUKeepBelowThreshold   = "keep_below_threshold"
	SKUKeepNoFeasiblePair   = "keep_no_feasible_pair"
	SKUBlockSingleListing   = "single_listing"
	SKUBlockNoBudget        = "no_budget"
	SKUBlockInsufficient    = "insufficient_history"
	SKUBlockNoSalesEvidence = "no_sales_evidence"
	SKUBlockUnhealthy       = "channel_alarm"
	SKUBlockNewSKU          = "new_sku_reference_only"
	SKUBlockForecast        = "forecast_unavailable"
	SKUBlockScope           = "scope_too_large"
	// SKUBlockSharedStock: the SKU is in shared-stock mode, where no listing owns a part that could be moved.
	SKUBlockSharedStock = "shared_stock_mode"
	// SKUMaxListings: the first version moves quota among 2-4 listings and never drops one to fit.
	SKUMaxListings = 4
)

// SKUChannel is one listing that takes part. Daily is nil when the channel's history is unknown.
type SKUChannel struct {
	ID      string
	Quota   int64
	Daily   []float64 // last <=28 periods, oldest first
	Healthy bool
	Cap     *int64
}

type SKULimits struct {
	MaxUnits      int64
	MinKeepSource int64
	Threshold     float64
}

func DefaultSKULimits() SKULimits { return SKULimits{MaxUnits: 2, MinKeepSource: 1, Threshold: 0.25} }

type SKUDecision struct {
	Action      string             `json:"action"` // transfer | keep_current | blocked
	Reason      string             `json:"reason,omitempty"`
	Strategy    string             `json:"strategy"`
	Mu          float64            `json:"mu"`
	Weights     map[string]float64 `json:"weights,omitempty"`
	Lambda      map[string]float64 `json:"lambda,omitempty"`
	Source      string             `json:"source,omitempty"`
	Dest        string             `json:"dest,omitempty"`
	Units       int64              `json:"units"`
	Gain        float64            `json:"gain"`
	BestGain    float64            `json:"best_gain"`
	Threshold   float64            `json:"threshold"`
	RiskBefore  map[string]float64 `json:"risk_before,omitempty"`
	RiskAfter   map[string]float64 `json:"risk_after,omitempty"`
	PeriodsUsed int                `json:"periods_used"`
}

// poissonPMF is computed through the log-gamma function so a large mean does not underflow e^-lambda.
func poissonPMF(lambda float64, k int64) float64 {
	if lambda <= 0 {
		if k == 0 {
			return 1
		}
		return 0
	}
	lg, _ := math.Lgamma(float64(k) + 1)
	return math.Exp(-lambda + float64(k)*math.Log(lambda) - lg)
}

// poissonSF returns P(D > q).
func poissonSF(lambda float64, q int64) float64 {
	if q < 0 {
		return 1
	}
	var cdf float64
	for i := int64(0); i <= q; i++ {
		cdf += poissonPMF(lambda, i)
	}
	return math.Max(0, 1-cdf)
}

// SKUServed is E[min(D, q)] = sum_{k=1..q} P(D >= k).
func SKUServed(lambda float64, q int64) float64 {
	if q <= 0 {
		return 0
	}
	var total float64
	for k := int64(1); k <= q; k++ {
		total += poissonSF(lambda, k-1)
	}
	return total
}

// SKUShortRisk is P(D > q): the chance of being short by at least one unit.
func SKUShortRisk(lambda float64, q int64) float64 { return poissonSF(lambda, q) }

// skuSalesShares is the recency-weighted share per channel, before any health adjustment. It returns a reason when
// shares cannot be computed; zeros everywhere is not evidence, the smoothing term alone must not decide a split.
func skuSalesShares(channels []SKUChannel) (map[string]float64, int, string) {
	n := -1
	for _, c := range channels {
		if c.Daily == nil {
			return nil, 0, SKUBlockInsufficient
		}
		l := len(c.Daily)
		if l > skuLookback {
			l = skuLookback
		}
		if n < 0 || l < n {
			n = l
		}
	}
	if n < skuMinCommon {
		return nil, n, SKUBlockInsufficient
	}
	scores := make([]float64, len(channels))
	var sold, sum float64
	for i, c := range channels {
		d := c.Daily[len(c.Daily)-n:]
		s := skuSmoothing
		for j, units := range d {
			age := float64(n - 1 - j)
			s += units * math.Pow(2, -age/skuHalfLifeDays)
			sold += units
		}
		scores[i], sum = s, sum+s
	}
	if sold == 0 {
		return nil, n, SKUBlockNoSalesEvidence
	}
	w := make(map[string]float64, len(channels))
	for i, c := range channels {
		w[c.ID] = scores[i] / sum
	}
	return w, n, ""
}

type skuMove struct {
	gain   float64
	a, b   string
	n      int64
	solved bool
}

func skuBestTransfer(quota map[string]int64, lambda map[string]float64, caps map[string]*int64, lim SKULimits) skuMove {
	ids := make([]string, 0, len(quota))
	for id := range quota {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var best skuMove
	for _, a := range ids {
		for _, b := range ids {
			if a == b {
				continue
			}
			nmax := minInt64(lim.MaxUnits, quota[a]-lim.MinKeepSource)
			if c := caps[b]; c != nil {
				nmax = minInt64(nmax, *c-quota[b])
			}
			for n := int64(1); n <= nmax; n++ {
				g := SKUServed(lambda[a], quota[a]-n) + SKUServed(lambda[b], quota[b]+n) - SKUServed(lambda[a], quota[a]) - SKUServed(lambda[b], quota[b])
				// Ties (within 1e-10): fewer units first, then source id, then destination id, all ascending.
				better := !best.solved || g > best.gain+skuGainTol ||
					(math.Abs(g-best.gain) <= skuGainTol && (n < best.n || (n == best.n && (a < best.a || (a == best.a && b < best.b)))))
				if better {
					best = skuMove{gain: g, a: a, b: b, n: n, solved: true}
				}
			}
		}
	}
	return best
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// DecideSKUTransfer returns exactly one outcome for one SKU and one period: move units between one pair, keep the
// current quotas, or blocked with a reason. It never creates quota: the sum of quotas is unchanged by a transfer.
func DecideSKUTransfer(mu float64, channels []SKUChannel, onlineBudget int64, lim SKULimits) SKUDecision {
	d := SKUDecision{Action: "blocked", Strategy: SKUTransferStrategy, Mu: mu, Threshold: lim.Threshold}
	if len(channels) < 2 {
		d.Reason = SKUBlockSingleListing
		return d
	}
	if len(channels) > SKUMaxListings {
		d.Reason = SKUBlockScope
		return d
	}
	var total int64
	for _, c := range channels {
		total += c.Quota
	}
	if onlineBudget <= 0 || total <= 0 {
		d.Reason = SKUBlockNoBudget
		return d
	}
	for _, c := range channels {
		if !c.Healthy {
			d.Reason = SKUBlockUnhealthy // never drop a channel to make the rest eligible
			return d
		}
	}
	w, used, why := skuSalesShares(channels)
	d.PeriodsUsed = used
	if why != "" {
		d.Reason = why
		return d
	}
	d.Weights = w
	d.Lambda = make(map[string]float64, len(w))
	for k, v := range w {
		d.Lambda[k] = mu * v
	}
	if used < SKUMinPeriodsForTransfer {
		d.Action, d.Reason = "keep_current", SKUBlockNewSKU
		return d
	}
	quota := make(map[string]int64, len(channels))
	caps := make(map[string]*int64, len(channels))
	for _, c := range channels {
		quota[c.ID], caps[c.ID] = c.Quota, c.Cap
	}
	d.RiskBefore = make(map[string]float64, len(quota))
	for k, q := range quota {
		d.RiskBefore[k] = SKUShortRisk(d.Lambda[k], q)
	}
	m := skuBestTransfer(quota, d.Lambda, caps, lim)
	if !m.solved {
		d.Action, d.Reason = "keep_current", SKUKeepNoFeasiblePair
		return d
	}
	d.BestGain = m.gain
	if m.gain > lim.Threshold+skuGainTol {
		d.Action, d.Source, d.Dest, d.Units, d.Gain = "transfer", m.a, m.b, m.n, m.gain
		after := make(map[string]int64, len(quota))
		for k, v := range quota {
			after[k] = v
		}
		after[m.a] -= m.n
		after[m.b] += m.n
		d.RiskAfter = make(map[string]float64, len(after))
		for k, q := range after {
			d.RiskAfter[k] = SKUShortRisk(d.Lambda[k], q)
		}
		return d
	}
	d.Action, d.Reason = "keep_current", SKUKeepBelowThreshold
	return d
}
