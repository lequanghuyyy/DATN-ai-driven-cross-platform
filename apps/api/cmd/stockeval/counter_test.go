package main

import (
	"math/rand"
	"sort"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// The replay divides units exactly as a saved allocation policy does in the app.
func TestApportionIsTheAppsAllocation(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	listings := []syncing.AllocationListing{{ID: "1", ChannelCode: "lazada"}, {ID: "2", ChannelCode: "shopify"}}
	for range 20000 {
		w := trio{rng.Intn(9), rng.Intn(9)}
		if w[0]+w[1] == 0 {
			continue
		}
		units := rng.Intn(40)
		weights := map[string]int64{} // the app leaves a listing without a part out of the weights
		for c, code := range []string{"lazada", "shopify"} {
			if w[c] > 0 {
				weights[code] = int64(w[c])
			}
		}
		policy, err := syncing.NewQuotaPolicy(weights)
		if err != nil {
			t.Fatal(err)
		}
		want, err := policy.Allocate(int64(units), listings)
		if err != nil {
			t.Fatal(err)
		}
		if got := apportion(units, w, 2); int64(got[0]) != want["1"] || int64(got[1]) != want["2"] {
			t.Fatalf("%d units by %v: %v, want %v", units, w, got, want)
		}
	}
}

func randomDay(rng *rand.Rand, count int, sellers []int) []event {
	orders := make([]event, count)
	for i := range orders {
		orders[i] = event{at: rng.Float64() * 20000, c: sellers[rng.Intn(len(sellers))]}
	}
	sort.Slice(orders, func(i, j int) bool { return orders[i].at < orders[j].at })
	return orders
}

// Without counter orders the day engine is the published two-channel engine.
func TestCounterDayWithoutACounterIsTheTwoChannelDay(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for range 20000 {
		stock := 1 + rng.Intn(15)
		e := environment{half: []float64{0, 15, 150, 1800}[rng.Intn(4)], down: rng.Intn(3) - 1, start: 3600, end: 14400}
		orders := randomDay(rng, rng.Intn(40), []int{0, 1})
		p := plan{listings: 2}
		a := action{visible: pair{stock, stock}}
		if rng.Intn(2) == 0 {
			x := rng.Intn(stock + 1)
			p.split, p.own, p.part = true, true, trio{x, stock - x}
			a = action{split: true, visible: pair{x, stock - x}}
		}
		_, want := play(stock, a, [2]float64{.5, .5}, orders, e, nil)
		_, got := playCounter(stock, p, orders, e, nil)
		if got[kDelivered] != want[delivered] || got[kOver] != want[over] || got[kRequest] != want[request] {
			t.Fatalf("delivered %d over %d, want %d and %d", got[kDelivered], got[kOver], want[delivered], want[over])
		}
	}
}

func TestCounterDayProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	var overOld, overShared int64
	for range 20000 {
		stock := 1 + rng.Intn(15)
		orders := randomDay(rng, rng.Intn(50), []int{0, 1, till})
		e := environment{half: 900, down: -1}
		x := rng.Intn(stock + 1)
		y := rng.Intn(stock - x + 1)
		// Everyone has a part of the same stock: nothing can be sold twice, and nobody sells more than the part.
		sold, r := playCounter(stock, plan{listings: 2, split: true, own: true, part: trio{x, y}, quota: stock - x - y}, orders, e, nil)
		if r[kOver] != 0 || sold[0] > x || sold[1] > y || sold[till] > stock-x-y {
			t.Fatalf("own parts %d/%d/%d sold %v, over %d", x, y, stock-x-y, sold, r[kOver])
		}
		// The app before the change: the listings' parts add up to all the stock and the counter sells from it too.
		_, r = playCounter(stock, plan{listings: 2, split: true, part: trio{x, stock - x}}, orders, e, nil)
		overOld += r[kOver]
		_, r = playCounter(stock, plan{listings: 2}, orders, e, nil)
		overShared += r[kOver]
		// With no delay at all nothing is ever sold twice, whatever the arrangement.
		for _, p := range []plan{{listings: 2}, {listings: 2, split: true, part: trio{x, stock - x}}, {listings: 1}} {
			day := orders
			if p.listings == 1 {
				day = randomDay(rng, 20, []int{0, till})
			}
			if _, r := playCounter(stock, p, day, environment{down: -1}, nil); r[kOver] != 0 {
				t.Fatalf("no delay, %d oversold with %+v", r[kOver], p)
			}
		}
	}
	if overOld == 0 || overShared == 0 {
		t.Fatalf("a delay must be able to oversell: old split %d, shared %d", overOld, overShared)
	}
}
