package allocsim

import (
	"math"
	"math/rand"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai"
)

// EX-ALLOC-3: one stock shared by every channel. Each channel shows the stock it last heard about, so after the stock
// runs out a slow channel can still sell. See docs/ai/allocation/PROTOCOL_3.md.

const (
	// PoolOpen is today's behaviour: every channel shows everything it knows.
	PoolOpen Policy = "pool"
	// PoolGlobalBuffer subtracts the existing dynamic buffer's single reserve from every channel.
	PoolGlobalBuffer Policy = "global_buffer"
	// PoolAICap subtracts a per-channel reserve from ai.ExposureReserves.
	PoolAICap Policy = "ai_cap"
	// Partition is the EX-ALLOC-2 recency_weighted quota policy, as a reference.
	Partition Policy = "partition"
)

// PoliciesThree lists the arms of protocol 3.
var PoliciesThree = []Policy{PoolOpen, PoolGlobalBuffer, PoolAICap, Partition}

// PoolCell is one condition of protocol 3.
type PoolCell struct {
	Scenario   Scenario
	Volume     float64 // units per day, all channels
	StockUnits int
	Latency    Latency
}

// Name is for reports.
func (c PoolCell) Name() (scenario, stock, latency string) {
	return c.Scenario.Name, volumeLabel(c.Volume), c.Latency.Name
}

func volumeLabel(v float64) string {
	switch v {
	case 60:
		return "60/ngày"
	case 600:
		return "600/ngày"
	case 6000:
		return "6000/ngày"
	}
	return "tuỳ chọn"
}

// PoolCells builds the 3 x 3 x 3 grid of the protocol.
func PoolCells() []PoolCell {
	var cells []PoolCell
	scenarios := []Scenario{}
	for _, s := range Scenarios() {
		if s.Name == "balanced" || s.Name == "skewed" || s.Name == "skewed_live" {
			scenarios = append(scenarios, s)
		}
	}
	for _, s := range scenarios {
		for _, volume := range []float64{60, 600, 6000} {
			for _, l := range Latencies() {
				cells = append(cells, PoolCell{Scenario: s, Volume: volume, StockUnits: int(math.Round(0.95 * 14 * volume)), Latency: l})
			}
		}
	}
	return cells
}

// SimulatePool plays one fortnight with one stock shared by the three channels.
func SimulatePool(cell PoolCell, policy Policy, params Params, seed int64) Run {
	params.DailyDemand = cell.Volume
	if policy == Partition {
		c := Cell{Scenario: cell.Scenario, StockName: "pool", StockUnits: cell.StockUnits, Latency: cell.Latency}
		return Simulate(c, RecencyWeighted, params, seed)
	}
	step := params.StepSeconds
	stepsPerDay := 86400 / step
	totalSteps := params.Days * stepsPerDay
	demandRNG := rand.New(rand.NewSource(seed))
	delayRNG := rand.New(rand.NewSource(seed + 1_000_000))
	histRNG := rand.New(rand.NewSource(seed + 2_000_000))

	total := params.Days + params.HistDays
	daily := make([][]int, channelCount)
	for c := 0; c < channelCount; c++ {
		daily[c] = make([]int, total)
		for d := 0; d < params.HistDays; d++ {
			daily[c][d] = poisson(histRNG, params.DailyDemand*cell.Scenario.Hist[c])
		}
	}
	medians := [channelCount]float64{}
	for c := 0; c < channelCount; c++ {
		medians[c] = cell.Latency.P95Seconds[c] / math.Exp(1.645*params.Sigma)
	}

	coreHist := make([]int, totalSteps+1)
	cum := make([][]int, channelCount) // attempts at each channel up to the start of each step
	for c := range cum {
		cum[c] = make([]int, totalSteps+1)
	}
	core := cell.StockUnits
	coreHist[0] = core
	var run Run
	reserve := [channelCount]int{}

	for s := 0; s < totalSteps; s++ {
		if s%stepsPerDay == 0 {
			reserve = poolReserves(cell, policy, params, daily, params.HistDays+s/stepsPerDay)
		}
		day := params.HistDays + s/stepsPerDay
		live := liveNow(cell.Scenario.Live, s, step, params)
		for c := 0; c < channelCount; c++ {
			delay := medians[c] * math.Exp(params.Sigma*delayRNG.NormFloat64())
			back := int(math.Ceil(delay / float64(step)))
			at := s - back
			if at < 0 {
				at = 0
			}
			shown := coreHist[at] - (cum[c][s] - cum[c][at]) - reserve[c]
			if shown < 0 {
				shown = 0
			}
			rate := params.DailyDemand * cell.Scenario.Future[c]
			if live && c == 0 {
				rate *= params.LiveMultiplier
			}
			n := poisson(demandRNG, rate*float64(step)/86400)
			run.Demand += n
			attempts := 0
			for i := 0; i < n; i++ {
				switch {
				case shown > 0:
					shown--
					attempts++
					if core > 0 {
						core--
						run.Sold++
						daily[c][day]++
					} else {
						run.Oversold++
					}
				case core > 0:
					run.LostWithStock++
				default:
					run.LostNoStock++
				}
			}
			cum[c][s+1] = cum[c][s] + attempts
		}
		coreHist[s+1] = core
	}
	run.Idle = core
	return run
}

func liveNow(live bool, stepIndex, step int, params Params) bool {
	if !live {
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

// poolReserves computes each channel's hold-back for the coming day from the last seven days of sales.
func poolReserves(cell PoolCell, policy Policy, params Params, daily [][]int, today int) [channelCount]int {
	var out [channelCount]int
	if policy == PoolOpen {
		return out
	}
	channels := make([]ai.ExposureChannel, channelCount)
	for c := 0; c < channelCount; c++ {
		var units int
		for age := 1; age <= 7 && today-age >= 0; age++ {
			units += daily[c][today-age]
		}
		channels[c] = ai.ExposureChannel{Code: channelCodes[c], RatePerSecond: float64(units) / (7 * 86400), DelayP95Seconds: cell.Latency.P95Seconds[c]}
	}
	switch policy {
	case PoolGlobalBuffer:
		r, err := ai.GlobalReserve(channels)
		if err != nil {
			panic("allocsim: " + err.Error())
		}
		for c := range out {
			out[c] = int(r)
		}
	case PoolAICap:
		rs, err := ai.ExposureReserves(channels)
		if err != nil {
			panic("allocsim: " + err.Error())
		}
		for c := range out {
			out[c] = int(rs[channelCodes[c]])
		}
	}
	return out
}
