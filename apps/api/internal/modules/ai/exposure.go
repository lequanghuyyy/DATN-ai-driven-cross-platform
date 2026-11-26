package ai

import (
	"fmt"
	"math"
	"sort"
)

// Stale-stock exposure.
//
// When channels share one stock and each shows the number from its last sync, a channel can keep selling after the
// stock has gone, because it has not heard about the units the OTHER channels sold meanwhile. The units it cannot see
// are those sold elsewhere during its own sync delay. ExposureReserves sizes, for each channel, how many units to hold
// back from what it shows so that, with 90% probability, those unseen sales do not exceed the margin.
//
// It uses the same negative-binomial quantile as the dynamic buffer (buffer.go) but per channel, with the other
// channels' sales rate and this channel's own delay, instead of one number for everybody. Whether that is worth its
// lost sales is measured in docs/ai/allocation (EX-ALLOC-3); this file only computes the number.

// ExposureChannel is what the computation needs to know about one channel.
type ExposureChannel struct {
	Code string
	// RatePerSecond is the channel's recent sales rate in units per second.
	RatePerSecond float64
	// DelayP95Seconds is the measured p95 time for a stock change to reach this channel.
	DelayP95Seconds float64
}

func validExposure(channels []ExposureChannel) error {
	seen := make(map[string]bool, len(channels))
	for _, c := range channels {
		if c.Code == "" || seen[c.Code] {
			return fmt.Errorf("%w: channel codes must be unique and non-empty", ErrBadAllocation)
		}
		seen[c.Code] = true
		for _, v := range []float64{c.RatePerSecond, c.DelayP95Seconds} {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				return fmt.Errorf("%w: rate and delay must be finite and not negative", ErrBadAllocation)
			}
		}
	}
	return nil
}

func reserveFor(mean float64) int64 {
	n, ok := NBQuantile(reservePercentile, mean/unitsPerOrder, reserveDispersion)
	if !ok {
		return 0
	}
	return int64(math.Ceil(float64(n) * unitsPerOrder))
}

// ExposureReserves returns, per channel code, the units to hold back from what that channel shows.
func ExposureReserves(channels []ExposureChannel) (map[string]int64, error) {
	if err := validExposure(channels); err != nil {
		return nil, err
	}
	var total float64
	for _, c := range channels {
		total += c.RatePerSecond
	}
	sorted := append([]ExposureChannel(nil), channels...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Code < sorted[j].Code })
	out := make(map[string]int64, len(sorted))
	for _, c := range sorted {
		out[c.Code] = reserveFor((total - c.RatePerSecond) * c.DelayP95Seconds)
	}
	return out, nil
}

// GlobalReserve is the single number the existing dynamic buffer would give every channel: total sales rate times
// the slowest channel's delay. It is the comparison arm of EX-ALLOC-3.
func GlobalReserve(channels []ExposureChannel) (int64, error) {
	if err := validExposure(channels); err != nil {
		return 0, err
	}
	var total, slowest float64
	for _, c := range channels {
		total += c.RatePerSecond
		slowest = math.Max(slowest, c.DelayP95Seconds)
	}
	return reserveFor(total * slowest), nil
}
