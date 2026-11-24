// Package allocsim is the simulation behind docs/ai/allocation/PROTOCOL.md.
//
// It plays one variant's stock being sold on three channels for 14 days at 10-second resolution and measures what an
// allocation policy does to sales and to overselling. The policies are not re-implemented here: recent_share and
// forecast_risk call ai.ProposeAllocation, the function the application runs, so a change to that function changes
// this experiment.
//
// What it models, and what it does not, is written in the protocol (section 3 and 7). In short: Poisson demand,
// independent channels, a hard sync delay between the core's decision and the number a channel shows, no failed
// pushes, no cancellations.
package allocsim

import (
	"math"
	"math/rand"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai"
)

// Policy is an allocation policy under test.
type Policy string

const (
	Equal        Policy = "equal"
	RecentShare  Policy = "recent_share"
	ForecastRisk Policy = "forecast_risk"
	// RecencyWeighted is ForecastRisk without the reserve (EX-ALLOC-2).
	RecencyWeighted Policy = "recency_weighted"
	// Oracle splits by the true future demand shares. It is a ceiling for the others, not a usable method.
	Oracle Policy = "oracle"
)

// Policies lists the policies of EX-ALLOC (protocol 1) in reporting order.
var Policies = []Policy{Equal, RecentShare, ForecastRisk, Oracle}

// PoliciesTwo lists the policies of EX-ALLOC-2 (protocol 2).
var PoliciesTwo = []Policy{Equal, RecentShare, RecencyWeighted, Oracle}

// Channels are fixed at three, as the protocol says.
const channelCount = 3

var channelCodes = [channelCount]string{"a", "b", "c"}

// Scenario describes demand: history shares, future shares and whether a livestream hits channel a.
type Scenario struct {
	Name   string
	Hist   [channelCount]float64
	Future [channelCount]float64
	Live   bool
}

// Latency is the p95 push delay of each channel, in seconds.
type Latency struct {
	Name       string
	P95Seconds [channelCount]float64
}

// Cell is one experimental condition.
type Cell struct {
	Scenario   Scenario
	StockName  string
	StockUnits int
	Latency    Latency
}

// Params are the constants of the protocol.
type Params struct {
	Days             int
	HistDays         int
	DailyDemand      float64
	RebalanceHours   int
	StepSeconds      int
	Sigma            float64 // log-normal sigma of the push delay
	LiveMultiplier   float64
	LiveMinutes      int
	LiveDays         []int
	LiveStartMinutes int // minutes after midnight
}

// DefaultParams are the values fixed in the protocol.
func DefaultParams() Params {
	return Params{Days: 14, HistDays: 28, DailyDemand: 60, RebalanceHours: 24, StepSeconds: 10, Sigma: 0.8,
		LiveMultiplier: 6, LiveMinutes: 90, LiveDays: []int{3, 9}, LiveStartMinutes: 20 * 60}
}

// Scenarios are the four demand scenarios of the protocol.
func Scenarios() []Scenario {
	return []Scenario{
		{Name: "balanced", Hist: [3]float64{.34, .33, .33}, Future: [3]float64{.34, .33, .33}},
		{Name: "skewed", Hist: [3]float64{.60, .30, .10}, Future: [3]float64{.60, .30, .10}},
		{Name: "shift", Hist: [3]float64{.34, .33, .33}, Future: [3]float64{.60, .30, .10}},
		{Name: "skewed_live", Hist: [3]float64{.60, .30, .10}, Future: [3]float64{.60, .30, .10}, Live: true},
	}
}

// Latencies are the three sync regimes of the protocol.
func Latencies() []Latency {
	return []Latency{
		{Name: "fast", P95Seconds: [3]float64{15, 15, 15}},
		{Name: "medium", P95Seconds: [3]float64{300, 300, 300}},
		{Name: "slow_one", P95Seconds: [3]float64{15, 15, 3600}},
	}
}

// Cells builds the 4 x 2 x 3 grid of the protocol.
func Cells() []Cell {
	var cells []Cell
	for _, scenario := range Scenarios() {
		for _, stock := range []struct {
			name  string
			units int
		}{{"tight", 800}, {"ample", 1000}} {
			for _, latency := range Latencies() {
				cells = append(cells, Cell{Scenario: scenario, StockName: stock.name, StockUnits: stock.units, Latency: latency})
			}
		}
	}
	return cells
}

// Run is the outcome of one simulated fortnight.
type Run struct {
	Demand        int `json:"demand"`
	Sold          int `json:"sold"`
	Oversold      int `json:"oversold"`
	LostWithStock int `json:"lost_with_stock"`
	LostNoStock   int `json:"lost_no_stock"`
	Idle          int `json:"idle"`
}

// Efficiency is sold / min(initial stock, demand): how much of what could have been sold was.
func (r Run) Efficiency(stock int) float64 {
	best := float64(stock)
	if float64(r.Demand) < best {
		best = float64(r.Demand)
	}
	if best <= 0 {
		return 1
	}
	return float64(r.Sold) / best
}

// Net is sold minus penalty times oversold.
func (r Run) Net(penalty float64) float64 { return float64(r.Sold) - penalty*float64(r.Oversold) }

type push struct {
	channel  int
	arriveAt int
	target   int
	attempts int // attempts at the channel when the plan was issued
}

// Simulate plays one fortnight. The demand and delay streams depend only on seed, never on the policy, so every
// policy of a cell faces exactly the same customers and the same delays.
func Simulate(cell Cell, policy Policy, params Params, seed int64) Run {
	step := params.StepSeconds
	stepsPerDay := 86400 / step
	totalSteps := params.Days * stepsPerDay
	rebalanceEvery := params.RebalanceHours * 3600 / step
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	demandRNG := rand.New(rand.NewSource(seed))
	delayRNG := rand.New(rand.NewSource(seed + 1_000_000))
	histRNG := rand.New(rand.NewSource(seed + 2_000_000))

	// 28 days of history per channel, generated from the history shares.
	total := params.Days + params.HistDays
	daily := make([][]int, channelCount) // daily[c][d]: index 0 is HistDays days before the start
	for c := 0; c < channelCount; c++ {
		daily[c] = make([]int, total)
		for d := 0; d < params.HistDays; d++ {
			daily[c][d] = poisson(histRNG, params.DailyDemand*cell.Scenario.Hist[c])
		}
	}

	coreStock := cell.StockUnits
	shown := make([]int, channelCount)
	attempts := make([]int, channelCount)
	var pending []push
	var run Run

	medians := [channelCount]float64{}
	for c := 0; c < channelCount; c++ {
		medians[c] = cell.Latency.P95Seconds[c] / math.Exp(1.645*params.Sigma)
	}

	plan := func(now int) (quotas [channelCount]int) {
		return planQuotas(cell, policy, params, base, now, step, coreStock, daily)
	}
	// Initial allocation takes effect immediately: nothing is stale before the first decision.
	initial := plan(0)
	for c := 0; c < channelCount; c++ {
		shown[c] = initial[c]
	}

	livePerStep := func(stepIndex int) bool {
		if !cell.Scenario.Live {
			return false
		}
		minute := stepIndex * step / 60
		dayIndex := minute / 1440
		inDay := minute % 1440
		for _, d := range params.LiveDays {
			if dayIndex == d && inDay >= params.LiveStartMinutes && inDay < params.LiveStartMinutes+params.LiveMinutes {
				return true
			}
		}
		return false
	}

	for s := 0; s < totalSteps; s++ {
		// 1. pushes that arrive now
		kept := pending[:0]
		for _, p := range pending {
			if p.arriveAt <= s {
				v := p.target - (attempts[p.channel] - p.attempts)
				if v < 0 {
					v = 0
				}
				shown[p.channel] = v
			} else {
				kept = append(kept, p)
			}
		}
		pending = kept

		// 2. a new decision: quotas from the stock that is left, delivered after each channel's delay
		if s > 0 && s%rebalanceEvery == 0 {
			quotas := plan(s)
			for c := 0; c < channelCount; c++ {
				delay := medians[c] * math.Exp(params.Sigma*delayRNG.NormFloat64())
				arrive := s + int(math.Ceil(delay/float64(step)))
				if arrive <= s {
					arrive = s + 1
				}
				pending = append(pending, push{channel: c, arriveAt: arrive, target: quotas[c], attempts: attempts[c]})
			}
		}

		// 3. customers. Every channel draws every step, whatever the policy did, so demand is identical across policies.
		live := livePerStep(s)
		dayIndex := params.HistDays + s/stepsPerDay
		for c := 0; c < channelCount; c++ {
			rate := params.DailyDemand * cell.Scenario.Future[c]
			if live && c == 0 {
				rate *= params.LiveMultiplier
			}
			n := poisson(demandRNG, rate*float64(step)/86400)
			run.Demand += n
			for i := 0; i < n; i++ {
				switch {
				case shown[c] > 0:
					shown[c]--
					attempts[c]++
					if coreStock > 0 {
						coreStock--
						run.Sold++
						daily[c][dayIndex]++
					} else {
						run.Oversold++
					}
				case coreStock > 0:
					run.LostWithStock++
				default:
					run.LostNoStock++
				}
			}
		}
	}
	run.Idle = coreStock
	return run
}

// planQuotas asks the policy how to split the stock that is left, at simulated step `now`.
func planQuotas(cell Cell, policy Policy, params Params, base time.Time, now, step, coreStock int, daily [][]int) [channelCount]int {
	var out [channelCount]int
	switch policy {
	case Equal:
		weights := map[string]int64{"a": 1, "b": 1, "c": 1}
		for code, q := range ai.Apportion(int64(coreStock), weights) {
			out[codeIndex(code)] = int(q)
		}
		return out
	case Oracle:
		weights := map[string]int64{}
		for c := 0; c < channelCount; c++ {
			weights[channelCodes[c]] = int64(math.Round(cell.Scenario.Future[c] * 1000))
		}
		for code, q := range ai.Apportion(int64(coreStock), weights) {
			out[codeIndex(code)] = int(q)
		}
		return out
	}

	nowTime := base.Add(time.Duration(now*step) * time.Second)
	today := params.HistDays + now*step/86400 // index of the current day in daily[c]
	channels := make([]ai.AllocationChannel, 0, channelCount)
	var lastWeek int64
	for c := 0; c < channelCount; c++ {
		rows := make([]ai.DayUnits, 0, 28)
		for age := 0; age < 28 && today-age >= 0; age++ {
			units := daily[c][today-age]
			if units > 0 {
				date := nowTime.Truncate(24*time.Hour).AddDate(0, 0, -age)
				rows = append(rows, ai.DayUnits{Date: date, Units: int64(units)})
			}
			if age >= 1 && age <= 7 {
				lastWeek += int64(units)
			}
		}
		channels = append(channels, ai.AllocationChannel{Code: channelCodes[c], ListingID: "l-" + channelCodes[c], Daily: rows,
			State: ai.ChannelOK, DelayP95Seconds: cell.Latency.P95Seconds[c]})
	}
	proposal, err := ai.ProposeAllocation(string(policy), ai.AllocationInput{ATS: int64(coreStock), HorizonDays: 7, ForecastUnits: float64(lastWeek), Channels: channels, Now: nowTime})
	if err != nil {
		panic("allocsim: the proposal was refused by its own guard: " + err.Error())
	}
	for _, item := range proposal.Items {
		out[codeIndex(item.Code)] = int(item.ImpliedQuota)
	}
	return out
}

func codeIndex(code string) int {
	for i, c := range channelCodes {
		if c == code {
			return i
		}
	}
	panic("allocsim: unknown channel " + code)
}

// poisson draws from Poisson(lambda) by Knuth's method; lambda here is always small (a fraction of a unit per step).
func poisson(rng *rand.Rand, lambda float64) int {
	if lambda <= 0 {
		return 0
	}
	limit := math.Exp(-lambda)
	k, p := 0, 1.0
	for {
		p *= rng.Float64()
		if p <= limit {
			return k
		}
		k++
	}
}
