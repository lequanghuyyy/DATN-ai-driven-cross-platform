package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// SKUForecastItem is one SKU for one 24-hour period. History holds the periods known immediately before it,
// oldest first, built by Go from the order ledger for exactly the participating listings.
type SKUForecastItem struct {
	Key     string    `json:"key"`
	History []float64 `json:"history"`
	Weekday int       `json:"weekday"` // 0 = Monday
}

type SKUForecastDist struct {
	Expected float64 `json:"expected"`
	P10      float64 `json:"p10"`
	P50      float64 `json:"p50"`
	P90      float64 `json:"p90"`
	// Distribution is "poisson" or "nb2"; Dispersion is the NB2 alpha (variance = mean + alpha*mean^2), 0 for Poisson.
	// Both are absent in answers from a forecast service older than the stock-mode rule.
	Distribution string  `json:"distribution,omitempty"`
	Dispersion   float64 `json:"dispersion,omitempty"`
}

// SKUForecastShadow keeps alternate distributions for evaluation. Only the published result drives stock decisions.
type SKUForecastShadow struct {
	Mean7   *SKUForecastDist `json:"mean7"`
	Poisson *SKUForecastDist `json:"poisson"`
	Mean7NB *SKUForecastDist `json:"mean7_nb,omitempty"`
	LgbmNB  *SKUForecastDist `json:"lgbm_nb,omitempty"`
}

// SKUForecastTrace identifies the published value independently of the other methods computed alongside it.
type SKUForecastTrace struct {
	RequestedMethod string `json:"requested_method,omitempty"`
	ModelVersion    string `json:"model_version,omitempty"`
	ModelSHA256     string `json:"model_sha256,omitempty"`
	FallbackReason  string `json:"fallback_reason,omitempty"`
	SchemaVersion   string `json:"schema_version,omitempty"`
}

// Keep trace data in the existing JSONB snapshot. Old rows only contain the method keys.
type skuForecastSnapshot struct {
	SKUForecastShadow
	Trace        SKUForecastTrace `json:"trace"`
	Distribution string           `json:"distribution,omitempty"`
	Dispersion   float64          `json:"dispersion,omitempty"`
}

// SKUForecastResult is what /forecast/skus returned for one item. Status is ok, insufficient_history or error.
type SKUForecastResult struct {
	// ID is the stored forecast row; empty for a result that was not stored.
	ID                string `json:"id,omitempty"`
	CatchUp           bool   `json:"catch_up,omitempty"`
	Needed            int    `json:"needed,omitempty"`
	ActualProvisional *int64 `json:"actual_provisional,omitempty"`
	ActualUnits       *int64 `json:"actual_units,omitempty"`
	LabeledAt         string `json:"labeled_at,omitempty"`
	Key               string `json:"key"`
	Status            string `json:"status"`
	Error             string `json:"error,omitempty"`
	Method            string `json:"method,omitempty"`
	PeriodsUsable     int    `json:"periods_usable"`
	LowConfidence     bool   `json:"low_confidence"`
	SKUForecastTrace
	SKUForecastDist
	Shadow SKUForecastShadow `json:"shadow"`
}

// ForecastSKUs asks the Python service for the 24-hour total of each item. Results are matched by key, never by
// position. method is auto, mean7, poisson or lgbm_nb.
func (p *LocalProvider) ForecastSKUs(ctx context.Context, cutoff, method string, items []SKUForecastItem) (map[string]SKUForecastResult, error) {
	if p == nil {
		return nil, ErrProviderFailed
	}
	body, _ := json.Marshal(map[string]any{"cutoff": cutoff, "method": method, "items": items})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/forecast/skus", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, localMaxReplyKB<<10))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrProviderFailed, resp.StatusCode)
	}
	var parsed struct {
		Results []SKUForecastResult `json:"results"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	out := make(map[string]SKUForecastResult, len(parsed.Results))
	for _, r := range parsed.Results {
		if strings.TrimSpace(r.Key) == "" {
			return nil, ErrInvalidResponse
		}
		if r.Status == "ok" && (r.Expected < 0 || r.Expected != r.Expected) {
			r = SKUForecastResult{Key: r.Key, Status: "error", Error: "invalid_expected"}
		}
		out[r.Key] = r
	}
	return out, nil
}
