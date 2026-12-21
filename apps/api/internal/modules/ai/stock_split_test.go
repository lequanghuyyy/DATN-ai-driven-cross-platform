package ai

import (
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"reflect"
	"testing"
)

type stockSplitGolden struct {
	Source string `json:"source"`
	Cases  []struct {
		Stock   int64     `json:"stock"`
		Mu      float64   `json:"mu"`
		Alpha   float64   `json:"alpha"`
		Weights []float64 `json:"weights"`
		Quota   []int64   `json:"quota"`
	} `json:"cases"`
}

// The Go split must give the study simulator's parts on every reference case. The cases cover 2 to 4 channels, equal
// shares (ties), a channel with no sales, Poisson and negative-binomial demand, no forecast, and stock around the size
// of the simulator's probability table.
func TestForecastSplitMatchesTheResearchSimulator(t *testing.T) {
	raw, err := os.ReadFile("testdata/stock_split_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden stockSplitGolden
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	if len(golden.Cases) < 500 {
		t.Fatalf("only %d reference cases", len(golden.Cases))
	}
	differ := 0
	for i, c := range golden.Cases {
		got := ForecastSplit(c.Stock, c.Mu, c.Alpha, c.Weights)
		if !reflect.DeepEqual(got, c.Quota) {
			t.Errorf("case %d (stock %d, mu %v, alpha %v, weights %v): got %v, simulator %v", i, c.Stock, c.Mu, c.Alpha, c.Weights, got, c.Quota)
		}
		if !reflect.DeepEqual(c.Quota, SplitQuota(c.Stock, c.Weights)) {
			differ++
		}
	}
	// If the forecast never changed a part, the reference set would not test what makes this split different.
	if differ < 100 {
		t.Fatalf("only %d of %d cases differ from the proportional split", differ, len(golden.Cases))
	}
}

// expectedSold is what the parts are expected to sell in the period when each channel sells only its own part.
func expectedSold(quota []int64, mu, alpha float64, weights []float64) float64 {
	var total float64
	for i, q := range quota {
		table, top := survivalTable(mu*weights[i], alpha, q+1)
		for k := int64(1); k <= q && k <= top; k++ {
			total += table[k]
		}
	}
	return total
}

// Against every possible division of small stock: no division that keeps one unit per channel sells more.
func TestForecastSplitSellsAtLeastAsMuchAsAnyOtherDivision(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for n := 0; n < 400; n++ {
		c := 2 + r.Intn(3)
		weights := make([]float64, c)
		var sum float64
		for i := range weights {
			weights[i] = r.ExpFloat64()
			sum += weights[i]
		}
		for i := range weights {
			weights[i] /= sum
		}
		stock := int64(r.Intn(11))
		mu := 0.2 + r.Float64()*float64(stock+3)
		alpha := []float64{0, 0.1, 0.8, 3}[r.Intn(4)]
		got := ForecastSplit(stock, mu, alpha, weights)
		best := math.Inf(-1)
		floor := int64(0)
		if stock >= int64(c) {
			floor = 1
		}
		var walk func(i int, left int64, q []int64)
		walk = func(i int, left int64, q []int64) {
			if i == c-1 {
				if left < floor {
					return
				}
				q[i] = left
				best = math.Max(best, expectedSold(q, mu, alpha, weights))
				return
			}
			for v := floor; v <= left; v++ {
				q[i] = v
				walk(i+1, left-v, q)
			}
		}
		walk(0, stock, make([]int64, c))
		if have := expectedSold(got, mu, alpha, weights); have < best-1e-9 {
			t.Fatalf("stock %d mu %v alpha %v weights %v: parts %v sell %v, another division sells %v", stock, mu, alpha, weights, got, have, best)
		}
	}
}

// Whatever the inputs, the parts add up to the stock and, with enough stock, every channel keeps at least one unit.
func TestForecastSplitKeepsEveryUnit(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	odd := []float64{0, -1, math.NaN(), math.Inf(1), 1e-300, 1e6}
	for n := 0; n < 3000; n++ {
		c := 1 + r.Intn(4)
		weights := make([]float64, c)
		for i := range weights {
			weights[i] = r.Float64()
			if r.Intn(8) == 0 {
				weights[i] = odd[r.Intn(len(odd))]
			}
		}
		stock := int64(r.Intn(60))
		if r.Intn(50) == 0 {
			stock = 4090 + int64(r.Intn(20))
		}
		mu, alpha := r.Float64()*30, r.Float64()*2
		if r.Intn(10) == 0 {
			mu = odd[r.Intn(len(odd))]
		}
		if r.Intn(10) == 0 {
			alpha = odd[r.Intn(len(odd))]
		}
		got := ForecastSplit(stock, mu, alpha, weights)
		var total int64
		for _, q := range got {
			total += q
			if q < 0 || (stock >= int64(c) && q < 1) {
				t.Fatalf("stock %d mu %v alpha %v weights %v: part %v in %v", stock, mu, alpha, weights, q, got)
			}
		}
		if total != stock || len(got) != c {
			t.Fatalf("stock %d mu %v alpha %v weights %v: parts %v add up to %d", stock, mu, alpha, weights, got, total)
		}
	}
}

// The example the docs use: 10 left, about 6 expected to sell, the first channel sells four times as much as the other.
// Shares alone give 7 and 3; the forecast sees that the slow channel (about 1.2 a day) rarely sells a 3rd unit, while
// the fast one (about 4.8) is more likely to sell an 8th.
func TestForecastSplitExample(t *testing.T) {
	weights := []float64{0.8, 0.2}
	if got := SplitQuota(10, weights); !reflect.DeepEqual(got, []int64{7, 3}) {
		t.Fatalf("shares alone: %v", got)
	}
	got := ForecastSplit(10, 6, 0.3, weights)
	if !reflect.DeepEqual(got, []int64{8, 2}) {
		t.Fatalf("forecast split %v, want [8 2]", got)
	}
	if expectedSold(got, 6, 0.3, weights) <= expectedSold([]int64{7, 3}, 6, 0.3, weights) {
		t.Fatalf("forecast split %v does not sell more than 7/3", got)
	}
	// Little demand: nothing to gain, so the parts stay those of the shares.
	if got := ForecastSplit(10, 3, 0.3, []float64{0.7, 0.3}); !reflect.DeepEqual(got, []int64{7, 3}) {
		t.Fatalf("low demand: %v", got)
	}
}
