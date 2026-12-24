package ai

import (
	"math"
	"slices"
	"testing"
)

func TestStockModeForecastQuotaDecision(t *testing.T) {
	in := StockModeInput{Stock: 4, Mu: 11, Alpha: stockModeReleaseAlpha, Weights: []float64{.7, .3}, DelaySecs: 300, Coefficient: 5}
	old, trial := AdviseStockMode(in), AdviseForecastStockMode(in)
	if !slices.Equal(old.Quota, []int64{2, 2}) || !slices.Equal(trial.Quota, []int64{3, 1}) ||
		old.Mode != StockModeShared || trial.Mode != StockModeSplit ||
		math.Abs(old.ExpectedLost-.24736) > 1e-5 || math.Abs(trial.ExpectedLost-.10261) > 1e-5 ||
		math.Abs(5*trial.ExpectedOversold-.13880) > 1e-5 {
		t.Fatal(old, trial)
	}
	for _, prev := range []bool{false, true} {
		in.PreviousSplit = prev
		in.Coefficient = trial.ExpectedLost / trial.ExpectedOversold
		if got := AdviseForecastStockMode(in); (got.Mode == StockModeSplit) != prev {
			t.Fatal(got)
		}
	}
}

func TestStockModeForecastQuotaExhaustive(t *testing.T) {
	for _, w := range [][]float64{{.7, .3}, {0, 1}, {.5, .5}, {.6, 0, .4}, {.4, .3, .2, .1}, {0, .5, .5, 0}} {
		for stock := int64(0); stock <= 12; stock++ {
			floor := int64(0)
			if stock >= int64(len(w)) {
				floor = 1
			}
			for _, mu := range []float64{.5, 4, 11} {
				in := StockModeInput{Stock: stock, Mu: mu, Alpha: stockModeReleaseAlpha, Weights: w, DelaySecs: 300, Coefficient: 5}
				a := AdviseForecastStockMode(in)
				var total int64
				for _, n := range a.Quota {
					if n < floor {
						t.Fatal(a)
					}
					total += n
				}
				if total != stock || len(a.Quota) != len(w) {
					t.Fatal(a)
				}
				best := 0.
				q := make([]int64, len(w))
				var walk func(int, int64)
				walk = func(i int, remaining int64) {
					if i == len(q) {
						if remaining == 0 {
							best = max(best, expectedSold(q, mu, in.Alpha, w))
						}
						return
					}
					for v := floor; v <= remaining; v++ {
						q[i] = v
						walk(i+1, remaining-v)
					}
				}
				walk(0, stock)
				if math.Abs(a.ExpectedLost-max(0, a.ExpectedSold-best)) > 1e-9 ||
					math.Abs(expectedSold(a.Quota, mu, in.Alpha, w)-best) > 1e-9 {
					t.Fatal(in, a, best)
				}
			}
		}
	}
}

func TestStockModeForecastQuotaService(t *testing.T) {
	env := modeDefaults
	env.forecastQuota = true
	in := modeWorld(4, StockModeShared)
	row := modeForecast(in, modeShadow)
	_, reason, d := buildStockModeAdvice(in, row, env, false)
	if !d.ForecastQuota || reason != StockModeReasonRule {
		t.Fatal(reason, d)
	}
	parts := stockModeWeights(in, d)
	for _, ch := range d.Channels {
		if ch.QuotaIfSplit == nil || parts[ch.Channel] != *ch.QuotaIfSplit {
			t.Fatal(parts, d)
		}
	}
	for _, test := range []struct {
		n   int64
		why string
	}{{0, StockModeReasonNoStock}, {4, SKUBlockNoSalesEvidence}} {
		in.budget = test.n
		for _, v := range in.perChannel {
			clear(v)
		}
		mode, reason, _ := buildStockModeAdvice(in, row, env, false)
		if mode != StockModeShared || reason != test.why {
			t.Fatal(mode, reason)
		}
	}
}
