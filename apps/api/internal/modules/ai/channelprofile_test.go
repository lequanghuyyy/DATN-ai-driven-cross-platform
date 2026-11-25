package ai

import "testing"

func f64p(v float64) *float64 { return &v }

func prof(attempts, failed, samples int64, p95 *float64) ChannelProfile {
	profile := ChannelProfile{Code: "x", Attempts: attempts, Failed: failed, LatencySamples: samples, LatencyP95Ms: p95}
	if attempts > 0 {
		profile.FailRate = float64(failed) / float64(attempts)
	}
	return profile
}

func TestClassifyChannelAgainstItsOwnBaseline(t *testing.T) {
	baseline := prof(1000, 10, 900, f64p(2000))
	cases := []struct {
		name   string
		recent ChannelProfile
		want   ChannelState
		reason string
	}{
		{"too few attempts is idle, never ok", prof(3, 3, 3, f64p(99999)), ChannelIdle, ""},
		{"quiet and normal", prof(40, 0, 40, f64p(2100)), ChannelOK, ""},
		{"half the attempts fail", prof(40, 20, 20, f64p(2000)), ChannelAlarm, "fail_rate_high"},
		{"a fifth fail", prof(40, 8, 32, f64p(2000)), ChannelWatch, "fail_rate_elevated"},
		{"latency five times its own normal", prof(40, 0, 40, f64p(11000)), ChannelAlarm, "latency_far_above_baseline"},
		{"latency three times its own normal", prof(40, 0, 40, f64p(6500)), ChannelWatch, "latency_above_baseline"},
		{"slow but within its normal", prof(40, 0, 40, f64p(2500)), ChannelOK, ""},
		{"high ratio but tiny absolute latency is not an alarm", prof(40, 0, 40, f64p(900)), ChannelOK, ""},
	}
	for _, c := range cases {
		state, reasons := ClassifyChannel(c.recent, baseline)
		if state != c.want {
			t.Errorf("%s: got %s, want %s", c.name, state, c.want)
		}
		if c.reason != "" && !hasString(reasons, c.reason) {
			t.Errorf("%s: reasons %v miss %s", c.name, reasons, c.reason)
		}
	}
}

func TestLatencyWithoutEnoughSamplesIsNotJudged(t *testing.T) {
	baseline := prof(1000, 0, 900, f64p(2000))
	recent := prof(40, 0, 5, nil) // five latency samples: no p95
	if state, _ := ClassifyChannel(recent, baseline); state != ChannelOK {
		t.Fatalf("with no usable latency and no failures the channel is ok, got %s", state)
	}
	if recent.Measured() {
		t.Fatal("five samples must not count as a measurement")
	}
}

func TestSlowestMeasuredDelayIgnoresUnmeasuredChannels(t *testing.T) {
	profiles := map[string]ChannelProfile{
		"a": {Code: "a", LatencySamples: 100, LatencyP95Ms: f64p(3000)},
		"b": {Code: "b", LatencySamples: 100, LatencyP95Ms: f64p(90000)},
		"c": {Code: "c", LatencySamples: 3, LatencyP95Ms: nil}, // not enough
	}
	seconds, channel, ok := SlowestMeasuredDelay(profiles)
	if !ok || channel != "b" || seconds != 90 {
		t.Fatalf("got %v %s %v, want 90s from b", seconds, channel, ok)
	}
	if _, _, ok := SlowestMeasuredDelay(map[string]ChannelProfile{"c": profiles["c"]}); ok {
		t.Fatal("no measurement must not be reported as a delay of zero")
	}
}
