package main

import (
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai"
	"math"
)

const alpha = 0.24253659839174654
const (
	s0 = iota
	s1
	s2
	r1
	r2
	r3
	m0
	m1
	g0
	g1
	legacy
	gt
	mt
	r5
	r2one
	r3one
	r2g
	r3g
	arms
)

var names = [arms]string{"S0", "S1", "S2", "R1", "R2", "R3", "M0", "M1", "G0", "G1", "V", "GT", "MT", "R5pct", "R2unit", "R3unit", "R2G", "R3G"}

type reserveKey struct {
	arm, delay int
	rate       [2]float64
}

func reserve(k reserveKey) pair {
	if k.arm == r2one || k.arm == r3one {
		var out pair
		for c := range out {
			y := k.rate[0] + k.rate[1]
			if k.arm == r3one {
				y = k.rate[1-c]
			}
			n, ok := ai.NBQuantile(.90, y*float64(k.delay), 4)
			if !ok {
				panic("invalid NB")
			}
			out[c] = int(n)
		}
		return out
	}
	x := []ai.ExposureChannel{
		{Code: "a", RatePerSecond: k.rate[0], DelayP95Seconds: float64(k.delay)},
		{Code: "b", RatePerSecond: k.rate[1], DelayP95Seconds: float64(k.delay)},
	}
	if k.arm == r2 || k.arm == r2g {
		n, err := ai.GlobalReserve(x)
		check(err)
		return pair{int(n), int(n)}
	}
	q, err := ai.ExposureReserves(x)
	check(err)
	return pair{int(q["a"]), int(q["b"])}
}

type state struct {
	h     history
	stock int
	split bool
}
type key struct {
	id, stock, delay          int
	mean, prev, transfer, old bool
}
type cache struct {
	rules     map[key]action
	buffers   map[reserveKey]pair
	forecasts map[window]float64
	ids       map[history]int
	values    []stats
}

func (b *cache) reset() {
	clear(b.rules)
	clear(b.forecasts)
	clear(b.ids)
	b.values = b.values[:0]
	if len(b.buffers) > 8192 {
		clear(b.buffers)
	}
}

func (b *cache) decide(arm, id, stock, delay int, prev bool) action {
	f := &b.values[id]
	a := action{visible: pair{stock, stock}}
	switch arm {
	case s0:
		return a
	case s1, s2:
		a.split = true
	case r1, r2, r3, r5, r2one, r3one, r2g, r3g:
		if stock == 0 {
			return a
		}
		hold := pair{1, 1}
		if arm == r5 {
			n := int(math.Ceil(float64(stock) / 20))
			hold = pair{n, n}
		} else if arm != r1 {
			k := reserveKey{arm: arm, delay: delay}
			for c := range k.rate {
				k.rate[c] = float64(f.week[c]) / 604800
				if arm == r2g || arm == r3g {
					k.rate[c] = f.weights[c] * f.mu / 86400
				}
			}
			var ok bool
			hold, ok = b.buffers[k]
			if !ok {
				hold = reserve(k)
				b.buffers[k] = hold
			}
		}
		for c := range hold {
			a.visible[c] = max(0, stock-hold[c])
		}
		return a
	default:
		a.split = prev
	}
	if stock == 0 {
		return a
	}
	w := f.weights[:]
	if arm == s2 || f.sales == 0 {
		if a.split {
			q := ai.SplitQuota(int64(stock), w)
			a.visible = pair{int(q[0]), int(q[1])}
			a.transfer = arm == s2 || arm == gt || arm == mt
		}
		return a
	}
	if arm == m0 || arm == g0 {
		delay = 300
	}
	k := key{id, stock, delay, arm == m0 || arm == m1 || arm == mt, prev, arm == gt || arm == mt, arm == legacy}
	if arm == s1 {
		k.delay = -1
	}
	if found, ok := b.rules[k]; ok {
		return found
	}
	var parts []int64
	if arm == s1 {
		parts = ai.ForecastSplit(int64(stock), f.mu, alpha, w)
	} else {
		in := ai.StockModeInput{Stock: int64(stock), Mu: f.mu, Alpha: alpha, Weights: w, DelaySecs: float64(delay), Coefficient: 5, PreviousSplit: prev, AutoTransfer: k.transfer}
		if k.mean {
			in.Mu = (float64(f.week[0]+f.week[1]) + .5) / 7
		}
		var advice ai.StockModeAdvice
		if k.old {
			advice = ai.AdviseStockMode(in)
			if advice.Mode == ai.StockModeSplit {
				parts = ai.ForecastSplit(in.Stock, in.Mu, alpha, w)
			}
		} else {
			advice = ai.AdviseForecastStockMode(in)
			parts = advice.Quota
			if !k.mean && !k.transfer {
				a.flip = ai.AdviseStockMode(in).Mode != advice.Mode
			}
		}
		a.eligible = true
		a.split = advice.Mode == ai.StockModeSplit
		a.transfer = k.transfer && a.split
	}
	if a.split {
		a.visible = pair{int(parts[0]), int(parts[1])}
	}
	b.rules[k] = a
	return a
}
