package ai

import (
	"math"
	"time"
)

// allowedMethods are the method names the local service reports. A method outside this list means the
// service changed under us; its numbers are refused rather than shown under a name nobody reviewed.
var allowedMethods = map[string]bool{
	"": true, "ses": true, "tsb": true, "ma91": true, "glm": true, "lgb": true, "ens": true, "ensemble": true,
	"prior": true, "v2": true, "lstm": true, "ses_fallback": true, "naive": true,
}

const (
	// A forecast above `ceilingRateMultiple` x the recent daily rate over the horizon, plus a flat
	// allowance for small SKUs, is treated as implausible. Real demand can jump, but a tenfold jump
	// from a model that was only shown history is far more likely an error than news.
	ceilingRateMultiple = 10.0
	ceilingAllowance    = 20.0
	ceilingWindowDays   = 91
)

// Guard checks every forecast against what the core observed and what the contract promises. It returns
// the forecasts that pass and the reason for each that does not; refused rows are reported, never dropped.
//
// It is the only gate between a provider's answer and a number a person may order stock against, so it
// does not trust the provider on anything it can check: the SKU must be one we asked about, the numbers
// must be finite and ordered, the horizon must match, and the level must be plausible for that SKU.
func Guard(observations []Observation, horizon int, asOf time.Time, forecasts []Forecast) (accepted []Forecast, rejected []Rejection) {
	bySKU := make(map[string]Observation, len(observations))
	for _, observation := range observations {
		bySKU[observation.SKU] = observation
	}
	seen := make(map[string]bool, len(forecasts))
	accepted = make([]Forecast, 0, len(forecasts))
	rejected = make([]Rejection, 0)
	refuse := func(sku, reason string) { rejected = append(rejected, Rejection{SKU: sku, Reason: reason}) }
	for _, f := range forecasts {
		observation, known := bySKU[f.SKU]
		switch {
		case !known:
			refuse(f.SKU, "unknown_sku")
		case seen[f.SKU]:
			refuse(f.SKU, "duplicate_sku")
		case !finite(f.Units, f.Lower, f.Upper, f.Q95, f.Confidence):
			refuse(f.SKU, "not_finite")
		case f.Lower < 0 || f.Units < 0 || f.Upper < 0 || f.Q95 < 0:
			refuse(f.SKU, "negative")
		case f.Lower > f.Units || f.Units > f.Upper:
			refuse(f.SKU, "band_inverted")
		case f.Q95 > 0 && f.Q95 < f.Upper:
			refuse(f.SKU, "q95_below_upper")
		case f.Confidence < 0 || f.Confidence > 1:
			refuse(f.SKU, "bad_confidence")
		case f.HorizonDays != horizon:
			refuse(f.SKU, "horizon_mismatch")
		case !allowedMethods[f.Method]:
			refuse(f.SKU, "unknown_method")
		case f.Units > plausibleCeiling(observation, horizon, asOf):
			refuse(f.SKU, "implausibly_high")
		default:
			seen[f.SKU] = true
			accepted = append(accepted, f)
			continue
		}
		seen[f.SKU] = true
	}
	return accepted, rejected
}

func finite(values ...float64) bool {
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// plausibleCeiling is the largest expected_units the guard accepts for one SKU: the faster of the 28-day
// and 91-day rates, over the horizon.
func plausibleCeiling(observation Observation, horizon int, asOf time.Time) float64 {
	rate := float64(observation.UnitsSold) / float64(windowDays)
	var recent int64
	from := asOf.AddDate(0, 0, -ceilingWindowDays)
	for _, day := range observation.Daily {
		if day.Date.After(from) && !day.Date.After(asOf) {
			recent += day.Units
		}
	}
	if long := float64(recent) / float64(ceilingWindowDays); long > rate {
		rate = long
	}
	return ceilingRateMultiple*rate*float64(horizon) + ceilingAllowance
}
