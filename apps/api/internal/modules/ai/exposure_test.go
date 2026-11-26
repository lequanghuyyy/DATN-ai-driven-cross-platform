package ai

import (
	"errors"
	"math"
	"testing"
)

func TestExposureReserveIsTheOtherChannelsSalesDuringMyDelay(t *testing.T) {
	channels := []ExposureChannel{
		{Code: "a", RatePerSecond: 0.02, DelayP95Seconds: 15},
		{Code: "b", RatePerSecond: 0.01, DelayP95Seconds: 3600},
		{Code: "c", RatePerSecond: 0.005, DelayP95Seconds: 300},
	}
	got, err := ExposureReserves(channels)
	if err != nil {
		t.Fatal(err)
	}
	// b hears about the others' sales an hour late, a hears almost at once: b must hold back far more than a.
	if !(got["b"] > got["c"] && got["c"] > got["a"]) {
		t.Fatalf("reserves %v should rank b > c > a", got)
	}
	if got["b"] < 100 {
		t.Fatalf("one hour of other channels' sales at 0.025/s is about 90 units; reserve %d is too small", got["b"])
	}
}

func TestExposureReserveIsZeroWhenThereIsNothingToHideFrom(t *testing.T) {
	got, err := ExposureReserves([]ExposureChannel{{Code: "a", RatePerSecond: 0.5, DelayP95Seconds: 0}, {Code: "b", RatePerSecond: 0, DelayP95Seconds: 600}})
	if err != nil {
		t.Fatal(err)
	}
	if got["a"] != 0 {
		t.Fatalf("an instantly updated channel needs no reserve, got %d", got["a"])
	}
	if got["b"] == 0 {
		t.Fatalf("b is slow and a sells 0.5 units a second: it needs a reserve")
	}
	one, _ := ExposureReserves([]ExposureChannel{{Code: "only", RatePerSecond: 1, DelayP95Seconds: 3600}})
	if one["only"] != 0 {
		t.Fatalf("a channel alone has nobody else's sales to be blind to, got %d", one["only"])
	}
}

func TestGlobalReserveUsesTheSlowestDelayForEveryone(t *testing.T) {
	channels := []ExposureChannel{{Code: "a", RatePerSecond: 0.01, DelayP95Seconds: 15}, {Code: "b", RatePerSecond: 0.01, DelayP95Seconds: 1800}}
	global, err := GlobalReserve(channels)
	if err != nil {
		t.Fatal(err)
	}
	per, _ := ExposureReserves(channels)
	if global < per["b"] || global == 0 {
		t.Fatalf("global %d should be at least the slow channel's own reserve %d", global, per["b"])
	}
	if per["a"] >= global {
		t.Fatalf("the fast channel's own reserve %d should be far below the blanket %d", per["a"], global)
	}
}

func TestExposureRefusesNonsense(t *testing.T) {
	bad := [][]ExposureChannel{
		{{Code: "", RatePerSecond: 1}},
		{{Code: "a"}, {Code: "a"}},
		{{Code: "a", RatePerSecond: -1}},
		{{Code: "a", DelayP95Seconds: math.NaN()}},
		{{Code: "a", RatePerSecond: math.Inf(1)}},
	}
	for i, channels := range bad {
		if _, err := ExposureReserves(channels); !errors.Is(err, ErrBadAllocation) {
			t.Fatalf("case %d: %v", i, err)
		}
		if _, err := GlobalReserve(channels); !errors.Is(err, ErrBadAllocation) {
			t.Fatalf("case %d (global): %v", i, err)
		}
	}
}
