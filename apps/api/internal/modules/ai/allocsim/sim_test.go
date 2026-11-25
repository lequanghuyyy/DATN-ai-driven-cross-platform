package allocsim

import (
	"math"
	"testing"
)

func cellOf(scenario, stock, latency string) Cell {
	for _, c := range Cells() {
		if c.Scenario.Name == scenario && c.StockName == stock && c.Latency.Name == latency {
			return c
		}
	}
	panic("no such cell")
}

func TestEveryRunConservesUnitsAndCustomers(t *testing.T) {
	params := DefaultParams()
	for _, cell := range []Cell{cellOf("skewed_live", "tight", "slow_one"), cellOf("shift", "ample", "medium"), cellOf("balanced", "tight", "fast")} {
		for _, policy := range append(append([]Policy{}, Policies...), RecencyWeighted) {
			for _, seed := range []int64{1, 2, 3} {
				r := Simulate(cell, policy, params, seed)
				if r.Sold+r.Idle != cell.StockUnits {
					t.Fatalf("%s/%s/%s %s seed %d: sold %d + idle %d != stock %d", cell.Scenario.Name, cell.StockName, cell.Latency.Name, policy, seed, r.Sold, r.Idle, cell.StockUnits)
				}
				if r.Demand != r.Sold+r.Oversold+r.LostWithStock+r.LostNoStock {
					t.Fatalf("customers vanished or appeared: %+v", r)
				}
				if r.Sold < 0 || r.Oversold < 0 || r.LostWithStock < 0 || r.Idle < 0 {
					t.Fatalf("negative count: %+v", r)
				}
			}
		}
	}
}

func TestSimulationIsDeterministicAndPoliciesFaceTheSameCustomers(t *testing.T) {
	params := DefaultParams()
	cell := cellOf("skewed", "tight", "medium")
	a, b := Simulate(cell, RecentShare, params, 7), Simulate(cell, RecentShare, params, 7)
	if a != b {
		t.Fatalf("same seed, different result: %+v vs %+v", a, b)
	}
	demand := Simulate(cell, Equal, params, 7).Demand
	for _, policy := range Policies {
		if got := Simulate(cell, policy, params, 7).Demand; got != demand {
			t.Fatalf("%s faced %d customers, equal faced %d: the experiment is not paired", policy, got, demand)
		}
	}
	if Simulate(cell, Equal, params, 8).Demand == demand && Simulate(cell, Equal, params, 9).Demand == demand {
		t.Fatal("different seeds should give different demand")
	}
}

func meanNet(cell Cell, policy Policy, penalty float64, seeds int) float64 {
	params := DefaultParams()
	var sum float64
	for _, seed := range Seeds(seeds) {
		sum += Simulate(cell, policy, params, seed).Net(penalty)
	}
	return sum / float64(seeds)
}

func TestKnowingTheDemandShareHelpsWhenDemandIsLopsidedAndStockIsScarce(t *testing.T) {
	cell := cellOf("skewed", "tight", "fast")
	equal, oracle := meanNet(cell, Equal, 3, 12), meanNet(cell, Oracle, 3, 12)
	if oracle <= equal {
		t.Fatalf("oracle %.1f should beat equal %.1f when 60%% of demand is on one channel and stock is tight", oracle, equal)
	}
}

func TestWhenDemandIsBalancedNobodyBeatsEqualByMuch(t *testing.T) {
	cell := cellOf("balanced", "tight", "fast")
	equal, share := meanNet(cell, Equal, 3, 12), meanNet(cell, RecentShare, 3, 12)
	if math.Abs(share-equal) > 0.03*equal {
		t.Fatalf("balanced demand: recent_share %.1f vs equal %.1f differ by more than 3%%", share, equal)
	}
}

func TestSlowSyncCreatesOverselling(t *testing.T) {
	params := DefaultParams()
	over := func(latency string) float64 {
		var sum float64
		for _, seed := range Seeds(10) {
			sum += float64(Simulate(cellOf("shift", "tight", latency), RecentShare, params, seed).Oversold)
		}
		return sum / 10
	}
	fast, slow := over("fast"), over("slow_one")
	if slow < fast {
		t.Fatalf("a one-hour channel should not oversell less than a 15-second one: fast %.2f, slow_one %.2f", fast, slow)
	}
}

func TestSummarizeAndJudge(t *testing.T) {
	iv := Summarize([]float64{1, 2, 3, 4, 5})
	if iv.Mean != 3 || iv.N != 5 || iv.Low >= 3 || iv.High <= 3 {
		t.Fatalf("interval = %+v", iv)
	}
	if Judge(Summarize([]float64{5, 6, 5, 7, 6})) != Win || Judge(Summarize([]float64{-5, -6, -5, -7, -6})) != Loss || Judge(Summarize([]float64{-5, 6, -5, 7, 0})) != Tie {
		t.Fatal("Judge disagrees with the protocol's rule")
	}
	if one := Summarize([]float64{4}); one.Low != 4 || one.High != 4 {
		t.Fatalf("a single value has no interval: %+v", one)
	}
}

func TestTheGridIsTheOneInTheProtocol(t *testing.T) {
	if n := len(Cells()); n != 24 {
		t.Fatalf("cells = %d, protocol says 4 x 2 x 3 = 24", n)
	}
	if len(Policies) != 4 || len(Seeds(30)) != 30 {
		t.Fatal("policies/seeds differ from the protocol")
	}
}
