package ai

import "math"

// Stock mode advice for one SKU and one 24-hour period (AI-01).
//
// The question: this morning, should every channel show the whole online stock of this SKU ("shared"), or should each
// channel hold its own part ("split")?
//
//   - Shared sells every unit wherever the buyer turns up, but while one channel's sale is still travelling to the
//     others, two channels can sell the same last unit (an oversell that has to be cancelled).
//   - Split can never oversell, but a unit parked on a slow channel is a sale lost on the busy one.
//
// The rule compares the two expected losses for the coming 24 hours and picks the smaller:
//
//	gap = coefficient * E[units oversold if shared] - E[units not sold if split]      gap > 0  =>  split
//
// Pure arithmetic: no database, no clock, no way to write stock. It is a line-for-line port of cost_gap (version 2)
// in the research simulator (ml-forecasting/ai01/may_mo_phong.py) and is checked against 369 cases produced by that
// simulator (testdata/stock_mode_golden.json). Results on held-out data: Docs/AI01_NGHIEN_CUU_KET_QUA.md.
const (
	StockModeStrategy = "stock_mode_cost_v2"

	StockModeShared = "shared"
	StockModeSplit  = "split"

	// stockModePeakFactor: orders are not spread evenly over the day; the busiest hours run at about twice the
	// daily average rate. Fixed in the research protocol, not tuned.
	stockModePeakFactor = 2.0
	// stockModeHysteresis keeps a SKU from flipping when the two losses are equal to within rounding.
	stockModeHysteresis = 1e-3
)

// Reasons a recommendation was reached without running the rule.
const (
	StockModeReasonRule         = "cost_rule"
	StockModeReasonNoHistory    = "insufficient_history" // demand unknown: preserve the current mode
	StockModeReasonNoStock      = "no_stock"             // nothing to protect or to strand: keep the current mode
	StockModeReasonSingle       = "single_listing"
	StockModeReasonTooMany      = "scope_too_large"
	StockModeReasonNoForecast   = "forecast_unavailable"
	StockModeReasonQuotaUnknown = "quota_unknown"
)

// StockModeInput is everything the rule looks at.
type StockModeInput struct {
	Stock       int64     // units the online channels may sell in total
	Mu          float64   // forecast of the SKU's total demand in the period
	Alpha       float64   // negative-binomial dispersion of that forecast: variance = mu + alpha*mu^2; 0 = Poisson
	Weights     []float64 // each channel's share of demand, summing to 1
	DelaySecs   float64   // how long one channel's sale takes to show on the others
	Coefficient float64   // how many lost sales one oversold unit is worth; tuned on validation data
	// AutoTransfer says whether split stock is moved to a channel that ran out during the day. The product does
	// not do that today, so the service passes false; the term is kept so the rule matches the study in both forms.
	AutoTransfer  bool
	PreviousSplit bool
}

// StockModeAdvice is the rule's answer with the numbers behind it.
type StockModeAdvice struct {
	Mode             string  `json:"mode"`
	Gap              float64 `json:"gap"`
	ExpectedOversold float64 `json:"expected_oversold"` // units, if shared
	ExpectedLost     float64 `json:"expected_lost"`     // units, if split
	SellOutChance    float64 `json:"sell_out_chance"`   // P(demand >= stock)
	ExpectedSold     float64 `json:"expected_sold"`     // E[min(demand, stock)]
	Quota            []int64 `json:"quota"`             // the parts a split would give, in Weights order
}

// demandTail returns P(D >= s) and E[min(D, s)] for D ~ Poisson(mu) when alpha is 0, otherwise NB2(mu, alpha).
// The sum runs outward from the mode so neither tail underflows; the series is cut where terms stop mattering.
func demandTail(mu, alpha float64, s int64) (pGE, eMin float64) {
	if s <= 0 {
		return 1, 0
	}
	if !(mu > 1e-12) {
		return 0, 0
	}
	sd := math.Sqrt(mu + alpha*mu*mu)
	hi := int64(mu + 12*sd + 10)
	if s > hi {
		return 0, mu
	}
	lo := int64(mu - 12*sd - 1)
	if lo < 0 {
		lo = 0
	}
	if s <= lo {
		return 1, float64(s)
	}
	k0 := int64(mu)
	if k0 < lo {
		k0 = lo
	}
	nb := alpha > 1e-9
	var r, q, lp float64
	if nb {
		r = 1 / alpha
		q = mu / (r + mu)
		lp = lgamma(float64(k0)+r) - lgamma(r) - lgamma(float64(k0)+1) + r*math.Log(r/(r+mu)) + float64(k0)*math.Log(q)
	} else {
		lp = float64(k0)*math.Log(mu) - mu - lgamma(float64(k0)+1)
	}
	p0 := math.Exp(lp)
	var below, kb, above float64
	p, k := p0, k0
	for k <= hi || (p > 1e-15 && k < hi+200000) {
		if k < s {
			below += p
			kb += float64(k) * p
		} else {
			above += p
		}
		k++
		if nb {
			p *= (float64(k-1) + r) / float64(k) * q
		} else {
			p *= mu / float64(k)
		}
		if p < 1e-300 {
			break
		}
	}
	p, k = p0, k0
	for k > lo {
		if nb {
			p *= float64(k) / ((float64(k-1) + r) * q)
		} else {
			p *= float64(k) / mu
		}
		k--
		if k < s {
			below += p
			kb += float64(k) * p
		} else {
			above += p
		}
		if p < 1e-300 {
			break
		}
	}
	total := below + above
	if total <= 0 {
		if float64(s) <= mu {
			return 1, float64(s)
		}
		return 0, mu
	}
	return above / total, (kb + float64(s)*above) / total
}

func lgamma(x float64) float64 {
	v, _ := math.Lgamma(x)
	return v
}

// SplitQuota divides stock into one part per channel: with enough stock every channel gets at least one unit and the
// rest follows the weights; the total is always exactly stock. Ties go to the earlier channel.
func SplitQuota(stock int64, weights []float64) []int64 {
	c := int64(len(weights))
	quota := make([]int64, c)
	frac := make([]float64, c)
	left := stock
	if stock >= c {
		rest := float64(stock - c)
		var given int64
		for i, w := range weights {
			x := rest * w
			quota[i] = 1 + int64(x)
			frac[i] = x - float64(int64(x))
			given += quota[i]
		}
		left = stock - given
	} else {
		copy(frac, weights)
	}
	for ; left > 0; left-- {
		best := 0
		for i := 1; i < len(frac); i++ {
			if frac[i] > frac[best] {
				best = i
			}
		}
		quota[best]++
		frac[best] = -1
	}
	return quota
}

// AdviseStockMode runs the rule. It assumes Stock > 0, Mu is a number and there are at least two weights; the caller
// decides what to recommend when that is not the case (see the reason codes).
func AdviseStockMode(in StockModeInput) StockModeAdvice {
	return adviseStockModeWithQuota(in, SplitQuota(in.Stock, in.Weights))
}

// AdviseForecastStockMode evaluates the exact parts proposed for the morning plan.
// Keep AdviseStockMode as the baseline for existing deployments and replay.
func AdviseForecastStockMode(in StockModeInput) StockModeAdvice {
	return adviseStockModeWithQuota(in, ForecastSplit(in.Stock, in.Mu, in.Alpha, in.Weights))
}

func adviseStockModeWithQuota(in StockModeInput, quota []int64) StockModeAdvice {
	delay := in.DelaySecs / 86400 // the rule works in days, like the forecast
	pGE, eMin := demandTail(in.Mu, in.Alpha, in.Stock)
	pGT, _ := demandTail(in.Mu, in.Alpha, in.Stock+1)

	// Shared: once the stock is gone, each channel keeps selling for one delay before it hears about it. The number
	// of such sales cannot exceed the demand that was left over.
	var window float64
	for _, w := range in.Weights {
		a := in.Mu * stockModePeakFactor * w * delay
		b := 1 + in.Mu*stockModePeakFactor*(1-w)*delay
		window += (1 - w) * math.Min(a, b)
	}
	oversold := math.Min(window*pGT, in.Mu-eMin)

	// Split: what the parts sell together, against what the same stock would sell undivided.
	var served, waiting float64
	for i, w := range in.Weights {
		pc, ec := demandTail(in.Mu*w, in.Alpha, quota[i])
		served += ec
		waiting += pc * math.Min(in.Mu*w*stockModePeakFactor*2*delay, in.Mu*w-ec)
	}
	lost := math.Max(eMin-served, 0)
	if in.AutoTransfer {
		// With automatic transfers a split loses only (a) the sales missed while a transfer is on its way and
		// (b) the very last unit when it sits on a channel nobody asks at again.
		nb := in.Alpha > 1e-9
		var r, q float64
		if nb {
			r = 1 / in.Alpha
			q = in.Mu / (r + in.Mu)
		}
		var lastUnit float64
		p := pGE - pGT
		for k, j := in.Stock, 0; p > 1e-12 && j < 200; j++ {
			var miss float64
			for _, w := range in.Weights {
				miss += w * math.Pow(1-w, float64(j+1))
			}
			lastUnit += p * miss
			k++
			if nb {
				p *= (float64(k-1) + r) / float64(k) * q
			} else {
				p *= in.Mu / float64(k)
			}
		}
		lost = math.Min(lost, (1-pGE)*waiting+lastUnit)
	}

	advice := StockModeAdvice{Gap: in.Coefficient*oversold - lost, ExpectedOversold: oversold, ExpectedLost: lost,
		SellOutChance: pGE, ExpectedSold: eMin, Quota: quota, Mode: StockModeShared}
	threshold := stockModeHysteresis
	if in.PreviousSplit {
		threshold = -stockModeHysteresis
	}
	if advice.Gap > threshold {
		advice.Mode = StockModeSplit
	}
	return advice
}
