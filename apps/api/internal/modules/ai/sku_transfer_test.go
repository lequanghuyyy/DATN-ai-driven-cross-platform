package ai

import (
	"math"
	"math/rand"
	"testing"
)

var skuIDs = []string{"L1", "L2", "L3", "L4"} // Shopify, WooCommerce, Lazada, Tiki
var skuW = []float64{0.5, 0.1, 0.3, 0.1}

func skuLambda(mu float64) map[string]float64 {
	m := map[string]float64{}
	for i, id := range skuIDs {
		m[id] = mu * skuW[i]
	}
	return m
}

func quotas(q int64) map[string]int64 {
	m := map[string]int64{}
	for _, id := range skuIDs {
		m[id] = q
	}
	return m
}

func TestSKUFixtureTotal4Keeps(t *testing.T) {
	m := skuBestTransfer(quotas(3), skuLambda(4), nil, DefaultSKULimits())
	if math.Abs(m.gain-0.135) > 1e-3 || m.gain >= 0.25 {
		t.Fatalf("gain %.4f, want about 0.135 and below the 0.25 threshold", m.gain)
	}
}

func TestSKUFixtureTotal12MovesTwoFromWooToShopify(t *testing.T) {
	m := skuBestTransfer(quotas(3), skuLambda(12), nil, DefaultSKULimits())
	if m.a != "L2" || m.b != "L1" || m.n != 2 || math.Abs(m.gain-1.106) > 1e-3 {
		t.Fatalf("got %+v", m)
	}
}

func flat(w []float64, periods int) []SKUChannel {
	out := make([]SKUChannel, len(skuIDs))
	for i, id := range skuIDs {
		d := make([]float64, periods)
		for j := range d {
			d[j] = w[i] * 10
		}
		out[i] = SKUChannel{ID: id, Quota: 3, Daily: d, Healthy: true}
	}
	return out
}

func TestDecideSKUTransferDependsOnForecast(t *testing.T) {
	low := DecideSKUTransfer(4, flat(skuW, 28), 12, DefaultSKULimits())
	high := DecideSKUTransfer(12, flat(skuW, 28), 12, DefaultSKULimits())
	if low.Action != "keep_current" || low.Reason != SKUKeepBelowThreshold {
		t.Fatalf("low: %+v", low)
	}
	if high.Action != "transfer" || high.Units < 1 || high.Source == high.Dest {
		t.Fatalf("high: %+v", high)
	}
	var sum float64
	for _, v := range high.Lambda {
		sum += v
	}
	if math.Abs(sum-12) > 1e-9 {
		t.Fatalf("lambda sum %.6f, want 12", sum)
	}
}

func TestDecideSKUTransferReasons(t *testing.T) {
	cases := map[string]struct {
		mutate func([]SKUChannel) []SKUChannel
		budget int64
		reason string
	}{
		"single listing": {func(c []SKUChannel) []SKUChannel { return c[:1] }, 12, SKUBlockSingleListing},
		"five listings": {func(c []SKUChannel) []SKUChannel {
			return append(c, SKUChannel{ID: "L5", Quota: 3, Daily: c[0].Daily, Healthy: true})
		}, 12, SKUBlockScope},
		"no budget":     {func(c []SKUChannel) []SKUChannel { return c }, 0, SKUBlockNoBudget},
		"alarm":         {func(c []SKUChannel) []SKUChannel { c[2].Healthy = false; return c }, 12, SKUBlockUnhealthy},
		"short history": {func(c []SKUChannel) []SKUChannel { return flat(skuW, 5) }, 12, SKUBlockInsufficient},
		"unknown":       {func(c []SKUChannel) []SKUChannel { c[1].Daily = nil; return c }, 12, SKUBlockInsufficient},
		"all zero":      {func(c []SKUChannel) []SKUChannel { return flat([]float64{0, 0, 0, 0}, 28) }, 12, SKUBlockNoSalesEvidence},
		"new sku":       {func(c []SKUChannel) []SKUChannel { return flat(skuW, 14) }, 12, SKUBlockNewSKU},
	}
	for name, tc := range cases {
		d := DecideSKUTransfer(12, tc.mutate(flat(skuW, 28)), tc.budget, DefaultSKULimits())
		if d.Action == "transfer" || d.Reason != tc.reason {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

// Independent exhaustive search: every quota vector that differs from the current one in exactly two channels.
func bruteForce(q map[string]int64, lam map[string]float64, caps map[string]*int64, lim SKULimits) (float64, bool) {
	best, found := 0.0, false
	for a := range q {
		for b := range q {
			if a == b {
				continue
			}
			for n := int64(1); n <= lim.MaxUnits; n++ {
				if q[a]-n < lim.MinKeepSource || (caps[b] != nil && q[b]+n > *caps[b]) {
					continue
				}
				g := SKUServed(lam[a], q[a]-n) + SKUServed(lam[b], q[b]+n) - SKUServed(lam[a], q[a]) - SKUServed(lam[b], q[b])
				if !found || g > best {
					best, found = g, true
				}
			}
		}
	}
	return best, found
}

func TestSKUOptimizerMatchesBruteForce(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 300; i++ {
		k := 2 + r.Intn(3)
		q, lam, caps := map[string]int64{}, map[string]float64{}, map[string]*int64{}
		for j := 0; j < k; j++ {
			id := string(rune('A' + j))
			q[id], lam[id] = int64(r.Intn(8)), 0.05+r.Float64()*9
			if r.Float64() < 0.3 {
				c := q[id] + int64(r.Intn(4))
				caps[id] = &c
			}
		}
		lim := SKULimits{MaxUnits: int64(1 + r.Intn(3)), MinKeepSource: int64(r.Intn(3)), Threshold: 0.25}
		got, ref := skuBestTransfer(q, lam, caps, lim), func() (float64, bool) { return bruteForce(q, lam, caps, lim) }
		g, ok := ref()
		if got.solved != ok || (ok && math.Abs(got.gain-g) > 1e-9) {
			t.Fatalf("case %d: got %+v brute %.9f/%v", i, got, g, ok)
		}
	}
}

func TestSKUDecisionNeverCreatesQuota(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 100; i++ {
		ch := make([]SKUChannel, 4)
		var total int64
		for j := range ch {
			d := make([]float64, 28)
			rate := 0.2 + r.Float64()*5
			for x := range d {
				d[x] = float64(r.Intn(1 + int(rate*2)))
			}
			ch[j] = SKUChannel{ID: skuIDs[j], Quota: int64(r.Intn(10)), Daily: d, Healthy: true}
			total += ch[j].Quota
		}
		d := DecideSKUTransfer(0.5+r.Float64()*30, ch, total+2, DefaultSKULimits())
		if d.Action == "transfer" && (d.Units > 2 || d.Gain <= d.Threshold) {
			t.Fatalf("bad transfer %+v", d)
		}
	}
}
