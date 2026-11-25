package ai

import (
	"testing"
	"time"
)

func TestNBQuantileMatchesPython(t *testing.T) {
	for _, v := range nbVectors {
		got, ok := NBQuantile(v.p, v.mean, v.k)
		if !ok || got != v.want {
			t.Fatalf("NBQuantile(%v,%v,%v) = %d (ok=%v), python says %d", v.p, v.mean, v.k, got, ok, v.want)
		}
	}
}

func TestSuggestBufferMatchesPython(t *testing.T) {
	now := time.Unix(1000, 0)
	for i, v := range proposeVectors {
		config := DefaultBufferConfig()
		config.SyncDelay = time.Duration(v.syncSeconds * float64(time.Second))
		config.PenaltyRatio = v.penalty
		forecast := &Forecast{Units: v.units, HorizonDays: int(v.horizon), Method: "ses"}
		got := SuggestBuffer(v.onHand, v.reserved, forecast, time.Hour, now, config)
		if got.Units != v.buffer || got.CapUnits != v.capUnits || got.Source != v.source {
			t.Fatalf("vector %d %+v: got units=%d cap=%d source=%s", i, v, got.Units, got.CapUnits, got.Source)
		}
	}
}

func TestBufferDefaultsToZeroAndNeverExceedsAvailable(t *testing.T) {
	now := time.Unix(0, 0)
	forecast := &Forecast{Units: 700, HorizonDays: 7, Method: "ses"}
	if got := SuggestBuffer(100, 0, forecast, 0, now, DefaultBufferConfig()); got.Units != 0 || got.Source != "disabled" {
		t.Fatalf("default policy must be disabled, got %+v", got)
	}
	config := DefaultBufferConfig()
	config.SyncDelay, config.PenaltyRatio = 2*time.Hour, 30
	hot := &Forecast{Units: 100000, HorizonDays: 7, Method: "ses"}
	got := SuggestBuffer(5, 0, hot, 0, now, config)
	if got.Units < 0 || got.Units > 5 || got.Source != "dynamic" {
		t.Fatalf("buffer must stay within available stock, got %+v", got)
	}
}

func TestBufferGuardsBadInputsAndStaleForecasts(t *testing.T) {
	now := time.Unix(0, 0)
	config := DefaultBufferConfig()
	config.SyncDelay, config.PenaltyRatio = 2*time.Hour, 30
	ok := &Forecast{Units: 70, HorizonDays: 7, Method: "ses"}
	cases := []struct {
		name     string
		onHand   int64
		reserved int64
		forecast *Forecast
		age      time.Duration
		want     string
	}{
		{"negative stock", -1, 0, ok, 0, "bad_input"},
		{"no stock", 5, 5, ok, 0, "no_stock"},
		{"no forecast", 10, 0, nil, 0, "no_forecast"},
		{"stale", 10, 0, ok, 72 * time.Hour, "forecast_stale"},
		{"bad method", 10, 0, &Forecast{Units: 70, HorizonDays: 7, Method: "magic"}, 0, "forecast_invalid"},
		{"negative units", 10, 0, &Forecast{Units: -1, HorizonDays: 7, Method: "ses"}, 0, "forecast_invalid"},
		{"zero horizon", 10, 0, &Forecast{Units: 5, HorizonDays: 0, Method: "ses"}, 0, "forecast_invalid"},
	}
	for _, c := range cases {
		if got := SuggestBuffer(c.onHand, c.reserved, c.forecast, c.age, now, config); got.Source != c.want || got.Units != 0 {
			t.Errorf("%s: got %+v, want source %s and 0 units", c.name, got, c.want)
		}
	}
}

func TestExpiredSuggestionIsNotApplied(t *testing.T) {
	now := time.Unix(1000, 0)
	config := DefaultBufferConfig()
	config.SyncDelay, config.PenaltyRatio = 2*time.Hour, 30
	s := SuggestBuffer(100, 0, &Forecast{Units: 7000, HorizonDays: 7, Method: "ses"}, 0, now, config)
	if s.Units == 0 {
		t.Fatal("expected a positive suggestion for a hot SKU")
	}
	if ApplyBuffer(s, now.Add(time.Minute)) != s.Units || ApplyBuffer(s, s.ValidUntil) != 0 || ApplyBuffer(s, s.ValidUntil.Add(time.Second)) != 0 {
		t.Fatal("suggestion must apply only before ValidUntil")
	}
}
