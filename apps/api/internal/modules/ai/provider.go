package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// HTTPProvider calls an OpenAI-compatible chat-completions endpoint.
//
// It is the "model-calling middle layer" the report claimed existed. It is here, it compiles,
// it is covered by a test against a stub server, and it makes no call at all unless
// AI_BASE_URL and AI_API_KEY are both set — which, in this deployment, they are not.
type HTTPProvider struct {
	BaseURL string
	APIKey  string
	// modelName, because a field named Model would collide with the Model() method the
	// Provider interface requires — and Go does not allow both on one type.
	modelName string
	Client    *http.Client
}

// NewHTTPProviderFromEnv builds a provider from the SHARED credentials. `slot` selects a
// per-feature credential and model; an empty slot uses AI_BASE_URL / AI_API_KEY / AI_MODEL,
// which is what the forecast endpoint uses when no per-feature override is set.
//
// Credentials stay shared because a deployment that provisions two keys for one shop is a
// deployment with two places to leak one. The MODEL is what a per-feature selector changes:
// which weights answer is a policy choice; whose account pays is an operational one.
func NewHTTPProviderFromEnv(slot string) *HTTPProvider {
	base := strings.TrimSpace(os.Getenv("AI_BASE_URL"))
	key := strings.TrimSpace(os.Getenv("AI_API_KEY"))
	if slot != "" {
		if featureBase := strings.TrimSpace(os.Getenv("AI_BASE_URL_" + strings.ToUpper(slot))); featureBase != "" {
			base = featureBase
		}
		if featureKey := strings.TrimSpace(os.Getenv("AI_API_KEY_" + strings.ToUpper(slot))); featureKey != "" {
			key = featureKey
		}
	}
	if base == "" || key == "" {
		return nil
	}
	model := strings.TrimSpace(os.Getenv("AI_MODEL"))
	if slot != "" {
		if featureModel := strings.TrimSpace(os.Getenv("AI_MODEL_" + strings.ToUpper(slot))); featureModel != "" {
			model = featureModel
		}
	}
	if model == "" {
		model = "gpt-4o-mini"
	}
	return &HTTPProvider{BaseURL: base, APIKey: key, modelName: model, Client: &http.Client{Timeout: 30 * time.Second}}
}

func (p *HTTPProvider) Name() string {
	if p == nil {
		return ""
	}
	return "openai-compatible"
}

func (p *HTTPProvider) Model() string {
	if p == nil {
		return ""
	}
	return p.modelName
}

// Forecast asks for one JSON object per SKU and refuses to accept prose as an answer.
//
// The instruction is explicit that the model must return null rather than a guess for any SKU
// it cannot judge, because a model that feels obliged to fill in every row is the exact
// failure mode that turns a missing provider into an invented forecast one layer down.
func (p *HTTPProvider) Forecast(ctx context.Context, observations []Observation, horizonDays int) ([]Forecast, error) {
	if p == nil || p.BaseURL == "" || p.APIKey == "" {
		return nil, ErrProviderUnavailable
	}
	payload := map[string]any{
		"model": p.modelName,
		// A low temperature and an explicit "null when you cannot judge" are not style
		// choices here. A forecast is a number someone reorders stock against.
		"temperature":     0,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt(observations, horizonDays)},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	req.Header.Set("Content-Type", "application/json")

	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: provider returned HTTP %d", ErrProviderFailed, resp.StatusCode)
	}
	return parseForecast(raw, horizonDays)
}

const systemPrompt = `You forecast unit demand for retail SKUs.
Return a single JSON object: {"forecasts":[{"sku":string,"expected_units":number,"lower_units":number,"upper_units":number,"confidence":number,"rationale":string}]}.
Rules:
- Use ONLY the observed_units field you are given. Never invent a sales figure.
- If the observation is insufficient to judge a SKU, OMIT that SKU. Returning null is correct; returning a number is not.
- units may be fractional. lower_units must be <= expected_units <= upper_units.
- confidence is between 0 and 1 and must reflect how little history the SKU has.
- rationale is one sentence naming the evidence used. Do not mention prices; they are context, not a driver.`

func userPrompt(observations []Observation, horizonDays int) string {
	type row struct {
		SKU           string `json:"sku"`
		Category      string `json:"category"`
		OnHand        int64  `json:"on_hand"`
		Reserved      int64  `json:"reserved"`
		ObservedUnits int64  `json:"observed_units"`
	}
	rows := make([]row, 0, len(observations))
	for _, observation := range observations {
		rows = append(rows, row{
			SKU: observation.SKU, Category: observation.Category,
			OnHand: observation.OnHand, Reserved: observation.Reserved,
			ObservedUnits: observation.UnitsSold,
		})
	}
	encoded, _ := json.Marshal(rows)
	return fmt.Sprintf("Forecast the next %d days of unit demand for these SKUs:\n%s", horizonDays, encoded)
}

func parseForecast(raw []byte, horizonDays int) ([]Forecast, error) {
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	if len(envelope.Choices) == 0 {
		return nil, fmt.Errorf("%w: provider returned no choices", ErrInvalidResponse)
	}
	var parsed struct {
		Forecasts []struct {
			SKU           string  `json:"sku"`
			ExpectedUnits float64 `json:"expected_units"`
			LowerUnits    float64 `json:"lower_units"`
			UpperUnits    float64 `json:"upper_units"`
			Confidence    float64 `json:"confidence"`
			Rationale     string  `json:"rationale"`
		} `json:"forecasts"`
	}
	if err := json.Unmarshal([]byte(envelope.Choices[0].Message.Content), &parsed); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	out := make([]Forecast, 0, len(parsed.Forecasts))
	for _, item := range parsed.Forecasts {
		// A model that returns an inverted band has produced a number nobody can act on.
		// Dropping the row leaves an honest gap; passing it through would put a band with
		// the wrong sign into an order form.
		if item.LowerUnits > item.ExpectedUnits || item.ExpectedUnits > item.UpperUnits {
			continue
		}
		out = append(out, Forecast{
			SKU: item.SKU, HorizonDays: horizonDays,
			Units: item.ExpectedUnits, Lower: item.LowerUnits, Upper: item.UpperUnits,
			Confidence: item.Confidence, Rationale: item.Rationale,
		})
	}
	return out, nil
}
