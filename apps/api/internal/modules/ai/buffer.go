package ai

import (
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// BufferConfig is the Dynamic Safety Buffer policy. It is a Go port of apps/ai/buffer/policy.py; the
// golden vectors in buffer_test.go were generated from that file, so the two cannot drift apart silently.
//
// The default is OFF (buffer 0). EX03 (docs/ai/buffer/RESULTS.md) found overselling from sync delay rare
// enough that a buffer costs more lost sales than it saves, except when sync is slow AND an oversell is
// very expensive. The policy only suggests; nothing in this package writes stock or safety_buffer.
type BufferConfig struct {
	SyncDelay         time.Duration // zero means "not configured": the policy is disabled
	PenaltyRatio      float64       // cost of an oversell relative to a lost sale
	Percentile        float64
	WindowMultiple    float64
	Dispersion        float64
	OutOfChannelShare float64
	MinSyncDelay      time.Duration
	MinPenaltyRatio   float64
	ForecastMaxAge    time.Duration
	Validity          time.Duration
}

const unitsPerOrder = 1.1

// DefaultBufferConfig returns the EX03 parameters with the policy disabled.
func DefaultBufferConfig() BufferConfig {
	return BufferConfig{PenaltyRatio: 3, Percentile: 0.90, WindowMultiple: 1.0, Dispersion: 4.0, OutOfChannelShare: 0.30,
		MinSyncDelay: time.Hour, MinPenaltyRatio: 25, ForecastMaxAge: 48 * time.Hour, Validity: time.Hour}
}

// BufferConfigFromEnv reads AI_SYNC_DELAY_SECONDS and AI_OVERSELL_PENALTY_RATIO. Anything missing or
// malformed leaves the policy at its safe default (disabled).
func BufferConfigFromEnv() BufferConfig {
	config := DefaultBufferConfig()
	if raw := strings.TrimSpace(os.Getenv("AI_SYNC_DELAY_SECONDS")); raw != "" {
		if seconds, err := strconv.ParseFloat(raw, 64); err == nil && seconds > 0 && !math.IsInf(seconds, 0) {
			config.SyncDelay = time.Duration(seconds * float64(time.Second))
		}
	}
	if raw := strings.TrimSpace(os.Getenv("AI_OVERSELL_PENALTY_RATIO")); raw != "" {
		if ratio, err := strconv.ParseFloat(raw, 64); err == nil && ratio > 0 && !math.IsInf(ratio, 0) {
			config.PenaltyRatio = ratio
		}
	}
	return config
}

// BufferSuggestion is advice for a person. ValidUntil is when it stops applying; after that it must be
// recomputed (Apply returns 0).
type BufferSuggestion struct {
	Units      int64     `json:"units"`
	CapUnits   int64     `json:"cap_units"`
	Source     string    `json:"source"`
	Reason     string    `json:"reason"`
	ValidUntil time.Time `json:"valid_until"`
	// DelaySeconds / DelaySource say which sync delay the policy was given and where it came from:
	// "measured:<channel>" (p95 of delivered updates), "configured" (AI_SYNC_DELAY_SECONDS, used only when
	// nothing could be measured), "off" (the seller turned the buffer off) or "none".
	DelaySeconds float64 `json:"delay_seconds,omitempty"`
	DelaySource  string  `json:"delay_source,omitempty"`
}

// NBQuantile is the smallest n whose negative-binomial CDF reaches p, for the given mean and dispersion k.
func NBQuantile(p, mean, k float64) (int64, bool) {
	if !(p > 0 && p < 1) || math.IsNaN(mean) || math.IsInf(mean, 0) || mean < 0 || !(k > 0) {
		return 0, false
	}
	if mean < 1e-12 {
		return 0, true
	}
	q := mean / (k + mean)
	pmf := math.Pow(k/(k+mean), k)
	cdf := pmf
	var n int64
	for cdf < p && n < 100000 {
		pmf *= (float64(n) + k) / (float64(n) + 1) * q
		n++
		cdf += pmf
	}
	return n, true
}

// SuggestBuffer is Python's propose(): the sources match its names exactly.
func SuggestBuffer(onHand, reserved int64, forecast *Forecast, forecastAge time.Duration, now time.Time, config BufferConfig) BufferSuggestion {
	until := now.Add(config.Validity)
	if onHand < 0 || reserved < 0 {
		return BufferSuggestion{Source: "bad_input", Reason: "on_hand/reserved must be non-negative integers", ValidUntil: until}
	}
	capUnits := onHand - reserved
	if capUnits <= 0 {
		return BufferSuggestion{Source: "no_stock", Reason: "no available stock", ValidUntil: until}
	}
	if forecast == nil {
		return BufferSuggestion{CapUnits: capUnits, Source: "no_forecast", Reason: "no forecast for this SKU", ValidUntil: until}
	}
	horizon := float64(forecast.HorizonDays)
	if !finite(forecast.Units, horizon) || forecast.Units < 0 || horizon <= 0 || forecastAge < 0 || !allowedMethods[forecast.Method] {
		return BufferSuggestion{CapUnits: capUnits, Source: "forecast_invalid", Reason: "invalid forecast", ValidUntil: until}
	}
	if forecastAge > config.ForecastMaxAge {
		return BufferSuggestion{CapUnits: capUnits, Source: "forecast_stale", Reason: "forecast too old", ValidUntil: until}
	}
	delay := config.SyncDelay
	if delay <= 0 || delay < config.MinSyncDelay || config.PenaltyRatio < config.MinPenaltyRatio {
		return BufferSuggestion{CapUnits: capUnits, Source: "disabled", Reason: "EX03: fast sync or low oversell penalty, a buffer only loses orders; default 0", ValidUntil: until}
	}
	window := config.WindowMultiple * delay.Seconds()
	mean := forecast.Units / horizon / 86400.0 * config.OutOfChannelShare * window
	n, ok := NBQuantile(config.Percentile, mean/unitsPerOrder, config.Dispersion)
	if !ok {
		return BufferSuggestion{CapUnits: capUnits, Source: "forecast_invalid", Reason: "invalid forecast", ValidUntil: until}
	}
	units := int64(math.Ceil(float64(n) * unitsPerOrder))
	if units > capUnits {
		units = capUnits
	}
	if units < 0 {
		units = 0
	}
	return BufferSuggestion{Units: units, CapUnits: capUnits, Source: "dynamic", ValidUntil: until,
		Reason: strconv.FormatFloat(config.Percentile*100, 'f', 0, 64) + "th percentile of out-of-channel demand over " + strconv.FormatFloat(window/60, 'f', 0, 64) + " minutes"}
}

// ApplyBuffer is the value that would actually apply at `now`: an expired suggestion is 0.
func ApplyBuffer(suggestion BufferSuggestion, now time.Time) int64 {
	if now.Before(suggestion.ValidUntil) {
		return suggestion.Units
	}
	return 0
}
