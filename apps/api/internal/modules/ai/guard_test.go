package ai

import (
	"math"
	"testing"
	"time"
)

var asOf = time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)

func obs(sku string, perDay int64, days int) Observation {
	o := Observation{VariantID: "v-" + sku, SKU: sku, UnitsSold: perDay * windowDays}
	for i := 0; i < days; i++ {
		o.Daily = append(o.Daily, DayUnits{Date: asOf.AddDate(0, 0, -i), Units: perDay, Orders: 1})
	}
	return o
}

func good(sku string) Forecast {
	return Forecast{SKU: sku, HorizonDays: 7, Units: 14, Lower: 8, Upper: 20, Q95: 26, Confidence: 0.8, Method: "ses"}
}

func TestGuardAcceptsAWellFormedForecast(t *testing.T) {
	accepted, rejected := Guard([]Observation{obs("A", 2, 60)}, 7, asOf, []Forecast{good("A")})
	if len(accepted) != 1 || len(rejected) != 0 {
		t.Fatalf("accepted=%v rejected=%v", accepted, rejected)
	}
}

func TestGuardRefusesEveryKindOfBadForecastAndSaysWhy(t *testing.T) {
	observations := []Observation{obs("A", 2, 60)}
	mutate := func(f func(*Forecast)) Forecast {
		forecast := good("A")
		f(&forecast)
		return forecast
	}
	cases := []struct {
		name string
		f    Forecast
		want string
	}{
		{"unknown sku", good("ZZZ"), "unknown_sku"},
		{"nan", mutate(func(f *Forecast) { f.Units = math.NaN() }), "not_finite"},
		{"inf", mutate(func(f *Forecast) { f.Upper = math.Inf(1) }), "not_finite"},
		{"negative", mutate(func(f *Forecast) { f.Lower = -1 }), "negative"},
		{"inverted band", mutate(func(f *Forecast) { f.Lower, f.Upper = 12, 10 }), "band_inverted"},
		{"expected above upper", mutate(func(f *Forecast) { f.Units = 25 }), "band_inverted"},
		{"q95 below upper", mutate(func(f *Forecast) { f.Q95 = 15 }), "q95_below_upper"},
		{"confidence", mutate(func(f *Forecast) { f.Confidence = 1.5 }), "bad_confidence"},
		{"horizon", mutate(func(f *Forecast) { f.HorizonDays = 14 }), "horizon_mismatch"},
		{"method", mutate(func(f *Forecast) { f.Method = "oracle" }), "unknown_method"},
		{"too high", mutate(func(f *Forecast) { f.Units, f.Upper, f.Q95 = 5000, 5100, 5200 }), "implausibly_high"},
	}
	for _, c := range cases {
		accepted, rejected := Guard(observations, 7, asOf, []Forecast{c.f})
		if len(accepted) != 0 || len(rejected) != 1 || rejected[0].Reason != c.want {
			t.Errorf("%s: accepted=%v rejected=%v, want reason %s", c.name, accepted, rejected, c.want)
		}
	}
}

func TestGuardKeepsTheFirstOfADuplicateAndReportsTheRest(t *testing.T) {
	second := good("A")
	second.Units, second.Upper, second.Q95 = 15, 21, 27
	accepted, rejected := Guard([]Observation{obs("A", 2, 60)}, 7, asOf, []Forecast{good("A"), second})
	if len(accepted) != 1 || accepted[0].Units != 14 || len(rejected) != 1 || rejected[0].Reason != "duplicate_sku" {
		t.Fatalf("accepted=%v rejected=%v", accepted, rejected)
	}
}

func TestGuardCeilingFollowsTheSkusOwnRate(t *testing.T) {
	slow := []Observation{obs("S", 0, 0)} // never sold
	fast := []Observation{obs("F", 10, 90)}
	big := good("S")
	big.Units, big.Upper, big.Q95 = 40, 50, 60
	if accepted, _ := Guard(slow, 7, asOf, []Forecast{big}); len(accepted) != 0 {
		t.Fatal("a never-sold SKU must not be allowed a 40-unit forecast")
	}
	big.SKU = "F"
	big.Units, big.Upper, big.Q95 = 70, 90, 100
	if accepted, _ := Guard(fast, 7, asOf, []Forecast{big}); len(accepted) != 1 {
		t.Fatal("a fast SKU's own-rate forecast must pass")
	}
}

func TestGuardIsOptionalAboutQ95(t *testing.T) {
	f := good("A")
	f.Q95 = 0 // providers that give no q95
	if accepted, rejected := Guard([]Observation{obs("A", 2, 60)}, 7, asOf, []Forecast{f}); len(accepted) != 1 || len(rejected) != 0 {
		t.Fatalf("accepted=%v rejected=%v", accepted, rejected)
	}
}
