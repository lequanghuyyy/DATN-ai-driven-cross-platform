package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// LocalProvider calls the Python forecast service (apps/ai, `uvicorn forecast.serve:app`).
//
// Python only serves the model; this package chooses to call it, checks what comes back (guard.go)
// and applies policy. The service has no credentials and no write access to anything: it receives
// sales history and returns numbers.
type LocalProvider struct {
	BaseURL string
	Client  *http.Client
	// HistoryWindow is how many days of daily sales are sent. The model needs >= 56 days per SKU to
	// pick a learned model and >= 14 for the safe fallback, and the service refuses spans over 1100.
	HistoryWindow int

	mu    sync.Mutex
	model string
}

const (
	// localHistoryDays is long enough for the 13-week LSTM window plus a year-ago comparison, and
	// well inside the service's own 1100-day bound.
	localHistoryDays = 400
	// localMaxSeries mirrors the service's request bound (1000 series).
	localMaxSeries  = 1000
	localMaxRows    = 300_000
	localMaxReplyKB = 8 << 10
)

// NewLocalProviderFromEnv returns nil unless AI_LOCAL_URL is set.
func NewLocalProviderFromEnv() *LocalProvider {
	base := strings.TrimSpace(os.Getenv("AI_LOCAL_URL"))
	if base == "" {
		return nil
	}
	return &LocalProvider{BaseURL: strings.TrimRight(base, "/"), HistoryWindow: localHistoryDays, model: "octoflow-shop-forecast",
		Client: &http.Client{Timeout: 30 * time.Second}}
}

func (p *LocalProvider) Name() string {
	if p == nil {
		return ""
	}
	return "octoflow-local"
}

// Model is the model id the service reported on its last answer (a constant before the first one).
func (p *LocalProvider) Model() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.model
}

// Methods asks the service which `method` values it accepts (GET /health). A service older than the selector reports
// none, which callers treat as "only what every service has".
func (p *LocalProvider) Methods(ctx context.Context) ([]string, error) {
	if p == nil || p.BaseURL == "" {
		return nil, ErrProviderUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+"/health", nil)
	if err != nil {
		return nil, err
	}
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: forecast service health returned HTTP %d", ErrProviderFailed, resp.StatusCode)
	}
	var health struct {
		Methods []string `json:"methods"`
		// SKU24h lists what /forecast/skus can run. It is reported apart from Methods because the two endpoints load
		// different models; here each name gets the sku24hMethodPrefix so one list can answer both questions.
		SKU24h []string `json:"sku24h_methods"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&health); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	methods := health.Methods
	for _, name := range health.SKU24h {
		methods = append(methods, sku24hMethodPrefix+name)
	}
	return methods, nil
}

// sku24hMethodPrefix marks a method of the 24-hour SKU forecast in the list Methods returns.
const sku24hMethodPrefix = "sku24h:"

func (p *LocalProvider) HistoryDays() int {
	if p == nil || p.HistoryWindow <= 0 {
		return localHistoryDays
	}
	return p.HistoryWindow
}

// Forecast satisfies Provider for callers that only have observations; it uses the daily series the
// observations carry and treats yesterday as the last complete day.
func (p *LocalProvider) Forecast(ctx context.Context, observations []Observation, horizonDays int) ([]Forecast, error) {
	asOf := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
	result, err := p.ForecastSeries(ctx, SeriesRequest{Observations: observations, AsOf: asOf, Horizon: horizonDays})
	return result.Forecasts, err
}

type localDay struct {
	Date   string  `json:"date"`
	Qty    float64 `json:"qty"`
	Orders float64 `json:"orders"`
	Price  float64 `json:"price,omitempty"`
}

type localSeries struct {
	SKU       string     `json:"sku"`
	Daily     []localDay `json:"daily"`
	ProductID string     `json:"product_id,omitempty"`
	Category  string     `json:"category,omitempty"`
	Size      string     `json:"size,omitempty"`
}

// ForecastSeries sends the daily history of every variant that has sold in the window and returns the
// service's forecasts. A request with nothing to forecast never leaves the process.
func (p *LocalProvider) ForecastSeries(ctx context.Context, request SeriesRequest) (SeriesResult, error) {
	if p == nil || p.BaseURL == "" {
		return SeriesResult{}, ErrProviderUnavailable
	}
	series, ok := buildLocalSeries(request.Observations, request.AsOf)
	if !ok {
		return SeriesResult{}, nil
	}
	payload := map[string]any{"horizon_days": request.Horizon, "as_of": request.AsOf.Format("2006-01-02"), "series": series}
	if request.Method != "" {
		payload["method"] = request.Method
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return SeriesResult{}, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/forecast", bytes.NewReader(body))
	if err != nil {
		return SeriesResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return SeriesResult{}, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, localMaxReplyKB<<10))
	if err != nil {
		return SeriesResult{}, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	if resp.StatusCode != http.StatusOK {
		// 422 means the service refused our request (bounds); anything else is an outage. Both fail the
		// call: neither is a reason to invent a number.
		return SeriesResult{}, fmt.Errorf("%w: forecast service returned HTTP %d", ErrProviderFailed, resp.StatusCode)
	}
	result, model, err := parseLocal(raw)
	if err != nil {
		return SeriesResult{}, err
	}
	p.mu.Lock()
	p.model = model
	p.mu.Unlock()
	return result, nil
}

func buildLocalSeries(observations []Observation, asOf time.Time) ([]localSeries, bool) {
	cutoff := asOf.AddDate(0, 0, -(localHistoryDays - 1))
	candidates := make([]Observation, 0, len(observations))
	for _, observation := range observations {
		if len(observation.Daily) > 0 {
			candidates = append(candidates, observation)
		}
	}
	// If there are more series than the service accepts, keep the ones that sold the most; the rest are
	// reported as omitted by the caller (they have no forecast), not silently forecast as zero.
	sort.SliceStable(candidates, func(i, j int) bool { return totalUnits(candidates[i]) > totalUnits(candidates[j]) })
	if len(candidates) > localMaxSeries {
		candidates = candidates[:localMaxSeries]
	}
	out := make([]localSeries, 0, len(candidates))
	rows := 0
	for _, observation := range candidates {
		days := make([]localDay, 0, len(observation.Daily))
		for _, day := range observation.Daily {
			if day.Date.Before(cutoff) || day.Date.After(asOf) || day.Units <= 0 {
				continue
			}
			price := float64(day.UnitPriceMinor)
			days = append(days, localDay{Date: day.Date.Format("2006-01-02"), Qty: float64(day.Units), Orders: float64(day.Orders), Price: price})
		}
		if len(days) == 0 || rows+len(days) > localMaxRows {
			continue
		}
		sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
		rows += len(days)
		out = append(out, localSeries{SKU: observation.SKU, Daily: days, ProductID: observation.ProductID, Category: observation.Category, Size: observation.Size})
	}
	return out, len(out) > 0
}

func totalUnits(observation Observation) int64 {
	var total int64
	for _, day := range observation.Daily {
		total += day.Units
	}
	return total
}

func parseLocal(raw []byte) (SeriesResult, string, error) {
	var parsed struct {
		Forecasts []struct {
			SKU           string  `json:"sku"`
			HorizonDays   int     `json:"horizon_days"`
			Method        string  `json:"method"`
			ExpectedUnits float64 `json:"expected_units"`
			LowerUnits    float64 `json:"lower_units"`
			UpperUnits    float64 `json:"upper_units"`
			Q95Units      float64 `json:"q95_units"`
			IntervalLevel float64 `json:"interval_level"`
			Rationale     string  `json:"rationale"`
		} `json:"forecasts"`
		Omitted []struct {
			SKU    string `json:"sku"`
			Reason string `json:"reason"`
		} `json:"omitted"`
		Model     string `json:"model"`
		Version   string `json:"version"`
		Simulated bool   `json:"simulated_training_data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return SeriesResult{}, "", fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	if parsed.Model == "" || parsed.Version == "" {
		return SeriesResult{}, "", fmt.Errorf("%w: forecast service did not identify its model", ErrInvalidResponse)
	}
	result := SeriesResult{ModelVersion: parsed.Version, Simulated: parsed.Simulated,
		Forecasts: make([]Forecast, 0, len(parsed.Forecasts)), Omitted: make([]Omission, 0, len(parsed.Omitted))}
	for _, item := range parsed.Forecasts {
		result.Forecasts = append(result.Forecasts, Forecast{SKU: item.SKU, HorizonDays: item.HorizonDays, Units: item.ExpectedUnits, Lower: item.LowerUnits,
			Upper: item.UpperUnits, Q95: item.Q95Units, Method: item.Method, Rationale: item.Rationale,
			// Not a model "confidence": it is the nominal coverage of [lower, upper] (0.8 = an 80% band).
			Confidence: item.IntervalLevel})
	}
	for _, item := range parsed.Omitted {
		result.Omitted = append(result.Omitted, Omission{SKU: item.SKU, Reason: item.Reason})
	}
	return result, parsed.Model, nil
}
