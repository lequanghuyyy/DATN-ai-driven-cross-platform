package ai

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
)

type stockModeGolden struct {
	Source string `json:"source"`
	Cases  []struct {
		Stock          int64     `json:"stock"`
		Mu             float64   `json:"mu"`
		Alpha          float64   `json:"alpha"`
		Weights        []float64 `json:"weights"`
		DelayDays      float64   `json:"delay_days"`
		Coefficient    float64   `json:"coefficient"`
		Transfer       bool      `json:"transfer"`
		PreviousSplit  bool      `json:"previous_split"`
		PSellOut       float64   `json:"p_sell_out"`
		ExpectedServed float64   `json:"expected_served"`
		Gap            float64   `json:"gap"`
		Quota          []int64   `json:"quota"`
		Split          bool      `json:"split"`
	} `json:"cases"`
}

func closeTo(got, want float64) bool {
	return math.Abs(got-want) <= 1e-9+1e-7*math.Abs(want)
}

// The Go rule must give the research simulator's answer on every reference case: the same numbers, the same parts,
// and above all the same decision. The cases cover 2 to 4 channels, Poisson and negative-binomial demand, delays from
// 20 seconds to an hour, with and without automatic transfers.
func TestStockModeRuleMatchesTheResearchSimulator(t *testing.T) {
	raw, err := os.ReadFile("testdata/stock_mode_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden stockModeGolden
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	if len(golden.Cases) < 300 {
		t.Fatalf("only %d reference cases", len(golden.Cases))
	}
	splits := 0
	for i, c := range golden.Cases {
		pGE, eMin := demandTail(c.Mu, c.Alpha, c.Stock)
		if !closeTo(pGE, c.PSellOut) || !closeTo(eMin, c.ExpectedServed) {
			t.Fatalf("case %d: tail = (%v, %v), simulator (%v, %v)", i, pGE, eMin, c.PSellOut, c.ExpectedServed)
		}
		if got := SplitQuota(c.Stock, c.Weights); !reflect.DeepEqual(got, c.Quota) {
			t.Fatalf("case %d: parts = %v, simulator %v", i, got, c.Quota)
		}
		if c.Stock <= 0 {
			continue // the simulator keeps the previous mode without running the rule; so does the service
		}
		advice := AdviseStockMode(StockModeInput{Stock: c.Stock, Mu: c.Mu, Alpha: c.Alpha, Weights: c.Weights, DelaySecs: c.DelayDays * 86400,
			Coefficient: c.Coefficient, AutoTransfer: c.Transfer, PreviousSplit: c.PreviousSplit})
		if !closeTo(advice.Gap, c.Gap) {
			t.Fatalf("case %d: gap = %v, simulator %v (%+v)", i, advice.Gap, c.Gap, c)
		}
		if (advice.Mode == StockModeSplit) != c.Split {
			t.Fatalf("case %d: decided %q, simulator split=%t (gap %v)", i, advice.Mode, c.Split, c.Gap)
		}
		if c.Split {
			splits++
		}
	}
	if splits < 50 || splits > len(golden.Cases)-50 {
		t.Fatalf("%d of %d cases split: the reference set no longer exercises both answers", splits, len(golden.Cases))
	}
}

func TestDemandTailEdges(t *testing.T) {
	if p, e := demandTail(5, 0.3, 0); p != 1 || e != 0 {
		t.Fatalf("no stock: (%v, %v), want certain sell-out and nothing sold", p, e)
	}
	if p, e := demandTail(0, 0.3, 4); p != 0 || e != 0 {
		t.Fatalf("no demand: (%v, %v)", p, e)
	}
	// Far more stock than demand: never sells out, sells the whole demand.
	if p, e := demandTail(3, 0, 10000); p != 0 || e != 3 {
		t.Fatalf("ample stock: (%v, %v)", p, e)
	}
	// Poisson(2): P(D >= 1) = 1 - e^-2, E[min(D, 1)] = the same number.
	p, e := demandTail(2, 0, 1)
	if want := 1 - math.Exp(-2); !closeTo(p, want) || !closeTo(e, want) {
		t.Fatalf("Poisson(2) at 1 unit: (%v, %v), want %v", p, e, want)
	}
	// The same mean with more spread sells out one unit less often (more mass at zero) but empties big stock more often.
	pPois, _ := demandTail(4, 0, 12)
	pNB, _ := demandTail(4, 1.0, 12)
	if !(pNB > pPois) {
		t.Fatalf("a wider forecast should make a large stock more likely to run out: NB %v, Poisson %v", pNB, pPois)
	}
}

func TestSplitQuotaKeepsEveryUnitAndGivesEachChannelOne(t *testing.T) {
	for _, c := range []struct {
		stock   int64
		weights []float64
		want    []int64
	}{
		{10, []float64{0.7, 0.3}, []int64{7, 3}},
		{2, []float64{0.9, 0.1}, []int64{1, 1}}, // enough for one each: the small channel is not left empty
		{1, []float64{0.3, 0.7}, []int64{0, 1}}, // not enough for all: the busiest channel gets it
		{3, []float64{0.2, 0.3, 0.5}, []int64{1, 1, 1}},
		{0, []float64{0.5, 0.5}, []int64{0, 0}},
		{5, []float64{0.5, 0.5}, []int64{3, 2}}, // tie: the earlier channel takes the odd unit
		{9, []float64{0.25, 0.25, 0.25, 0.25}, []int64{3, 2, 2, 2}},
	} {
		got := SplitQuota(c.stock, c.weights)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitQuota(%d, %v) = %v, want %v", c.stock, c.weights, got, c.want)
		}
		var total int64
		for _, q := range got {
			total += q
		}
		if total != c.stock {
			t.Errorf("SplitQuota(%d, %v) hands out %d units", c.stock, c.weights, total)
		}
	}
}

// The behaviour a seller can check by hand: plenty of stock stays shared, the last units are split when the sync is
// slow, and a faster sync needs less splitting.
func TestStockModeAdviceFollowsStockAndDelay(t *testing.T) {
	base := StockModeInput{Mu: 4, Alpha: 0.4, Weights: []float64{0.7, 0.3}, DelaySecs: 300, Coefficient: 20}
	plenty := base
	plenty.Stock = 60
	if got := AdviseStockMode(plenty); got.Mode != StockModeShared || got.SellOutChance > 0.001 {
		t.Fatalf("60 units against about 4 a day: %+v, want shared", got)
	}
	// Three units against about four a day. With a 5-minute delay the chance of two channels selling the same last
	// unit is too small to be worth parking stock on the slow channel; with a 60-minute delay it is not.
	tight := base
	tight.Stock = 3
	fast := AdviseStockMode(tight)
	if fast.Mode != StockModeShared || fast.ExpectedOversold <= 0 || fast.ExpectedLost <= 0 {
		t.Fatalf("3 units, 5-minute delay: %+v, want shared with both costs above zero", fast)
	}
	tight.DelaySecs = 3600
	slow := AdviseStockMode(tight)
	if slow.Mode != StockModeSplit || !(slow.ExpectedOversold > fast.ExpectedOversold) {
		t.Fatalf("3 units, 60-minute delay: %+v, want split with more expected oversell than at 5 minutes", slow)
	}
	if slow.Quota[0]+slow.Quota[1] != 3 || slow.Quota[0] != 2 {
		t.Fatalf("split parts %v, want 2 for the busy channel and 1 for the other", slow.Quota)
	}
	if slow.ExpectedLost != fast.ExpectedLost {
		t.Fatalf("what a split loses does not depend on the delay without transfers: %v vs %v", slow.ExpectedLost, fast.ExpectedLost)
	}

	// The largest stock that is still split shrinks with the delay.
	threshold := func(delay float64) int64 {
		in := base
		in.DelaySecs = delay
		var last int64
		for s := int64(1); s <= 80; s++ {
			in.Stock = s
			if AdviseStockMode(in).Mode == StockModeSplit {
				last = s
			}
		}
		return last
	}
	hour, minutes, seconds := threshold(3600), threshold(300), threshold(30)
	if !(hour >= minutes && minutes >= seconds) || hour == seconds {
		t.Fatalf("largest split stock at 60 min / 5 min / 30 s = %d / %d / %d, want it to shrink with the delay", hour, minutes, seconds)
	}
}

// A heavier penalty for overselling splits more: the coefficient is the seller's dial.
func TestStockModeCoefficientMovesTheThreshold(t *testing.T) {
	in := StockModeInput{Stock: 3, Mu: 4, Alpha: 0.4, Weights: []float64{0.7, 0.3}, DelaySecs: 300}
	in.Coefficient = 20
	low := AdviseStockMode(in)
	in.Coefficient = 160
	high := AdviseStockMode(in)
	if low.Mode != StockModeShared || high.Mode != StockModeSplit {
		t.Fatalf("coefficient 20 -> %s, 160 -> %s; want shared then split", low.Mode, high.Mode)
	}
	if low.ExpectedOversold != high.ExpectedOversold || low.ExpectedLost != high.ExpectedLost {
		t.Fatal("the coefficient must change the comparison, not the two estimates")
	}
}

func TestStockModeHysteresisKeepsTheCurrentModeOnATie(t *testing.T) {
	// With no delay nothing can be oversold and with one unit per channel nothing is stranded: the gap is exactly 0.
	in := StockModeInput{Stock: 400, Mu: 2, Alpha: 0, Weights: []float64{0.5, 0.5}, DelaySecs: 0, Coefficient: 20}
	if got := AdviseStockMode(in); got.Mode != StockModeShared || math.Abs(got.Gap) > 1e-9 {
		t.Fatalf("from shared on a tie: %+v", got)
	}
	in.PreviousSplit = true
	if got := AdviseStockMode(in); got.Mode != StockModeSplit {
		t.Fatalf("from split on a tie: %+v, want it to stay split", got)
	}
}
