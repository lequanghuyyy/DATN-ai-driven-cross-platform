package ai

import "math"

// Each channel's part of split stock (AI-02).
//
// When a SKU is split, each channel can sell only its own part. The AI-02 study (docs/ai/listing-allocation/
// AI-02-NGHIEN-CUU.md) found that parts kept from day to day, as the allocation engine does on its own, strand units on
// slow channels until the next restock: a channel that sold its part stays at zero while another still holds stock.
// Dividing the stock again every morning removed almost all of that loss, and dividing it by the forecast did a little
// better than dividing it by the sales shares alone.
//
// ForecastSplit is that morning division. With enough stock every channel first gets one unit; every further unit goes
// to the channel most likely to sell it, that is the channel whose demand is most likely to reach its part plus one.
// For a forecast that is the same for every channel up to its share, this maximises the units the parts are expected
// to sell in the period. It is a line-for-line port of alloc_opt in the study's simulator
// (ml-forecasting/ai02/may_ai02.py), checked against cases produced by that simulator (testdata/stock_split_golden.json).

// forecastSplitTable is the size of the simulator's probability table: units beyond it follow the shares, as there.
const forecastSplitTable = 4096

// ForecastSplit divides stock between the channels for a day whose total demand is mu with NB2 dispersion alpha
// (0 = Poisson) and whose channel shares are weights (they should add up to 1, as sales shares do). Without a usable
// forecast or usable shares it falls back to SplitQuota. The parts always add up to stock.
func ForecastSplit(stock int64, mu, alpha float64, weights []float64) []int64 {
	c := len(weights)
	if c == 0 {
		return []int64{}
	}
	if !usableShares(weights) {
		weights = make([]float64, c) // no evidence at all: equal parts
		for i := range weights {
			weights[i] = 1 / float64(c)
		}
	} else if total := sumFloats(weights); math.Abs(total-1) > 1e-9 {
		scaled := make([]float64, c)
		for i, w := range weights {
			scaled[i] = w / total
		}
		weights = scaled
	}
	if stock <= 0 || !(mu > 0) || math.IsInf(mu, 0) || !(alpha >= 0) || math.IsInf(alpha, 0) {
		return SplitQuota(max(stock, 0), weights)
	}
	quota := make([]int64, c)
	left := stock
	if stock >= int64(c) {
		for i := range quota {
			quota[i] = 1
		}
		left = stock - int64(c)
	}
	size := stock + 1
	if size > forecastSplitTable {
		size = forecastSplitTable
	}
	tables := make([][]float64, c)
	tops := make([]int64, c)
	for i, w := range weights {
		tables[i], tops[i] = survivalTable(mu*w, alpha, size)
	}
	for left > 0 {
		best, gain := -1, 1e-12
		for i := 0; i < c; i++ {
			next := quota[i] + 1
			var v float64
			if next <= tops[i] {
				v = tables[i][next]
			}
			if v > gain || (best >= 0 && v == gain && weights[i] > weights[best]) {
				best, gain = i, v
			}
		}
		if best < 0 {
			// No channel is meaningfully likely to sell another unit: the rest follows the shares.
			for i, extra := range proportionalParts(left, weights) {
				quota[i] += extra
			}
			return quota
		}
		quota[best]++
		left--
	}
	return quota
}

// usableShares is true when no share is negative, infinite or not a number and at least one is positive.
func usableShares(weights []float64) bool {
	for _, w := range weights {
		if !(w >= 0) || math.IsInf(w, 0) {
			return false
		}
	}
	total := sumFloats(weights)
	return total > 0 && !math.IsInf(total, 0)
}

func sumFloats(values []float64) float64 {
	var total float64
	for _, v := range values {
		total += v
	}
	return total
}

// survivalTable returns out[k] = P(D >= k) for k = 0..size and the largest k still worth reading; D ~ Poisson(mu) when
// alpha is 0, otherwise NB2(mu, alpha). Same arithmetic, in the same order, as sf_tab in the simulator.
func survivalTable(mu, alpha float64, size int64) ([]float64, int64) {
	out := make([]float64, size+1)
	out[0] = 1
	if size <= 0 || !(mu > 1e-12) {
		return out, 0
	}
	nb := alpha > 1e-9
	var r, q, lp float64
	if nb {
		r = 1 / alpha
		q = mu / (r + mu)
		lp = r * math.Log(r/(r+mu))
	} else {
		lp = -mu
	}
	var cdf float64
	for k := int64(0); k < size; k++ {
		cdf += math.Exp(lp)
		v := 1 - cdf
		if v < 0 {
			v = 0
		}
		out[k+1] = v
		if nb {
			lp += math.Log((float64(k) + r) / (float64(k) + 1) * q)
		} else {
			lp += math.Log(mu / (float64(k) + 1))
		}
		if float64(k) > mu && v < 1e-13 {
			return out, k + 1
		}
	}
	return out, size
}

// proportionalParts divides n units by the weights, rounding by largest remainder with no minimum per channel; the
// same as QuotaPolicy.Allocate in the sync module and alloc_prop in the simulator. Ties go to the earlier channel.
func proportionalParts(n int64, weights []float64) []int64 {
	parts := make([]int64, len(weights))
	var total float64
	for _, w := range weights {
		total += w
	}
	if total <= 0 {
		return parts
	}
	frac := make([]float64, len(weights))
	var given int64
	for i, w := range weights {
		x := float64(n) * w / total
		parts[i] = int64(x)
		frac[i] = x - float64(parts[i])
		given += parts[i]
	}
	for left := n - given; left > 0; left-- {
		best := 0
		for i := 1; i < len(frac); i++ {
			if frac[i] > frac[best] {
				best = i
			}
		}
		parts[best]++
		frac[best] = -1
	}
	return parts
}
