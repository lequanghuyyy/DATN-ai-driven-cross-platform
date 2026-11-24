package allocsim

import (
	"math"
	"sort"
)

// tCritical975 is the two-sided 95% critical value of Student's t for 1..30 degrees of freedom.
var tCritical975 = [...]float64{12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262, 2.228,
	2.201, 2.179, 2.160, 2.145, 2.131, 2.120, 2.110, 2.101, 2.093, 2.086,
	2.080, 2.074, 2.069, 2.064, 2.060, 2.056, 2.052, 2.048, 2.045, 2.042}

// Interval is a mean with a 95% confidence interval.
type Interval struct {
	Mean float64 `json:"mean"`
	SD   float64 `json:"sd"`
	Low  float64 `json:"low"`
	High float64 `json:"high"`
	N    int     `json:"n"`
}

// Summarize returns the mean, standard deviation and 95% t-interval of values.
func Summarize(values []float64) Interval {
	n := len(values)
	if n == 0 {
		return Interval{}
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(n)
	if n == 1 {
		return Interval{Mean: mean, Low: mean, High: mean, N: 1}
	}
	var ss float64
	for _, v := range values {
		ss += (v - mean) * (v - mean)
	}
	sd := math.Sqrt(ss / float64(n-1))
	t := 1.96
	if df := n - 1; df >= 1 && df <= len(tCritical975) {
		t = tCritical975[df-1]
	}
	half := t * sd / math.Sqrt(float64(n))
	return Interval{Mean: mean, SD: sd, Low: mean - half, High: mean + half, N: n}
}

// Verdict is how one policy compares with another in one cell, by the rule fixed in the protocol: a win needs a
// positive mean difference whose 95% interval excludes zero.
type Verdict string

const (
	Win  Verdict = "win"
	Loss Verdict = "loss"
	Tie  Verdict = "tie"
)

// Judge applies the protocol's rule to a paired difference (policy minus reference).
func Judge(diff Interval) Verdict {
	switch {
	case diff.Low > 0:
		return Win
	case diff.High < 0:
		return Loss
	default:
		return Tie
	}
}

// Diff is a paired difference of one measure between two policies.
type Diff struct {
	Interval
	Verdict Verdict `json:"verdict"`
}

// PolicyResult is one policy's results in one cell, over all seeds.
type PolicyResult struct {
	Policy        Policy   `json:"policy"`
	Sold          Interval `json:"sold"`
	Oversold      Interval `json:"oversold"`
	LostWithStock Interval `json:"lost_with_stock"`
	Idle          Interval `json:"idle"`
	Efficiency    Interval `json:"efficiency"`
	Net3          Interval `json:"net_r3"`
	Net25         Interval `json:"net_r25"`
	// Against maps a reference policy to the paired differences (this minus reference) of net_r3, net_r25,
	// oversold and sold.
	Against map[Policy]Comparison `json:"against"`
}

// Comparison collects the paired differences against one reference policy.
type Comparison struct {
	Net3     Diff `json:"net_r3"`
	Net25    Diff `json:"net_r25"`
	Oversold Diff `json:"oversold"`
	Sold     Diff `json:"sold"`
}

// CellResult is every policy in one cell.
type CellResult struct {
	Scenario string         `json:"scenario"`
	Stock    string         `json:"stock"`
	Latency  string         `json:"latency"`
	Policies []PolicyResult `json:"policies"`
}

// Evaluate runs every policy for every seed in one cell and summarises. Runs are paired by seed.
func Evaluate(cell Cell, params Params, seeds []int64, policies []Policy) CellResult {
	return evaluate(cell.Scenario.Name, cell.StockName, cell.Latency.Name, cell.StockUnits, seeds, policies,
		func(p Policy, seed int64) Run { return Simulate(cell, p, params, seed) })
}

// EvaluatePool is Evaluate for the shared-stock grid of protocol 3.
func EvaluatePool(cell PoolCell, params Params, seeds []int64, policies []Policy) CellResult {
	scenario, volume, latency := cell.Name()
	return evaluate(scenario, volume, latency, cell.StockUnits, seeds, policies,
		func(p Policy, seed int64) Run { return SimulatePool(cell, p, params, seed) })
}

func evaluate(scenario, stockName, latency string, stock int, seeds []int64, policies []Policy, simulate func(Policy, int64) Run) CellResult {
	runs := make(map[Policy][]Run, len(policies))
	for _, policy := range policies {
		for _, seed := range seeds {
			runs[policy] = append(runs[policy], simulate(policy, seed))
		}
	}
	column := func(policy Policy, f func(Run) float64) []float64 {
		out := make([]float64, len(runs[policy]))
		for i, r := range runs[policy] {
			out[i] = f(r)
		}
		return out
	}
	paired := func(a, b Policy, f func(Run) float64) Diff {
		x, y := column(a, f), column(b, f)
		d := make([]float64, len(x))
		for i := range x {
			d[i] = x[i] - y[i]
		}
		iv := Summarize(d)
		return Diff{Interval: iv, Verdict: Judge(iv)}
	}
	net3 := func(r Run) float64 { return r.Net(3) }
	net25 := func(r Run) float64 { return r.Net(25) }
	sold := func(r Run) float64 { return float64(r.Sold) }
	over := func(r Run) float64 { return float64(r.Oversold) }
	result := CellResult{Scenario: scenario, Stock: stockName, Latency: latency}
	for _, policy := range policies {
		pr := PolicyResult{Policy: policy,
			Sold:          Summarize(column(policy, sold)),
			Oversold:      Summarize(column(policy, over)),
			LostWithStock: Summarize(column(policy, func(r Run) float64 { return float64(r.LostWithStock) })),
			Idle:          Summarize(column(policy, func(r Run) float64 { return float64(r.Idle) })),
			Efficiency:    Summarize(column(policy, func(r Run) float64 { return r.Efficiency(stock) })),
			Net3:          Summarize(column(policy, net3)),
			Net25:         Summarize(column(policy, net25)),
			Against:       map[Policy]Comparison{},
		}
		for _, ref := range policies {
			if ref == policy {
				continue
			}
			pr.Against[ref] = Comparison{Net3: paired(policy, ref, net3), Net25: paired(policy, ref, net25),
				Oversold: paired(policy, ref, over), Sold: paired(policy, ref, sold)}
		}
		result.Policies = append(result.Policies, pr)
	}
	return result
}

// Seeds returns 1..n.
func Seeds(n int) []int64 { return SeedsFrom(1, n) }

// SeedsFrom returns start..start+n-1.
func SeedsFrom(start int64, n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = start + int64(i)
	}
	return out
}

// SortedPolicies is for stable output.
func SortedPolicies(m map[Policy]Comparison) []Policy {
	keys := make([]Policy, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}
