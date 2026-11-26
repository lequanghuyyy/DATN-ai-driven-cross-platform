//go:build integration

package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const v41 = "20000000-0000-4000-8000-000000000001"

func fixture(t *testing.T) *testdb.Database {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	return d
}

// stubProvider stands in for a hosted model. It records what it was shown, so a test can
// assert the model is handed observations and not prices.
type stubProvider struct {
	name        string
	model       string
	calls       int
	lastHorizon int
	lastSeen    []Observation
	reply       []Forecast
	err         error
}

func (s *stubProvider) Name() string  { return s.name }
func (s *stubProvider) Model() string { return s.model }
func (s *stubProvider) Forecast(_ context.Context, observations []Observation, horizon int) ([]Forecast, error) {
	s.calls++
	s.lastHorizon = horizon
	s.lastSeen = observations
	return s.reply, s.err
}

func TestRecommendWithoutAProviderReturnsHistoryAndNoForecast(t *testing.T) {
	d := fixture(t)
	service := NewService(d.Pool, nil, 5*time.Second)
	if service.Ready() {
		t.Fatal("Ready() is true with no provider attached")
	}
	result, err := service.Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if result.Ready {
		t.Error("Ready is true with no provider; the screen would then show an empty list as a judgement")
	}
	if result.Reason != "no_ai_provider_configured" {
		t.Errorf("Reason = %q, want no_ai_provider_configured", result.Reason)
	}
	// The history IS returned: it is the core's own record and costs nothing to be honest
	// about. Only the prediction is withheld.
	if len(result.Observations) == 0 {
		t.Fatal("no observations returned; the screen would have nothing to show at all")
	}
	if len(result.Forecasts) != 0 {
		t.Errorf("Forecasts has %d rows with no provider; every one would be invented", len(result.Forecasts))
	}
	if result.WindowDays != windowDays || result.Source != "core-database" {
		t.Errorf("provenance = %d days from %q, want %d days from core-database",
			result.WindowDays, result.Source, windowDays)
	}
}

func TestRecommendPassesObservationsToTheProviderAndBindsResults(t *testing.T) {
	d := fixture(t)
	provider := &stubProvider{name: "stub", model: "stub-1", reply: []Forecast{
		{VariantID: "", SKU: "SHOE-001-BLK-41", HorizonDays: 7, Units: 12, Lower: 8, Upper: 18, Confidence: 0.4, Rationale: "28-day history"},
		{VariantID: "", SKU: "NOT-A-REAL-SKU", HorizonDays: 7, Units: 5, Lower: 1, Upper: 9},
	}}
	service := NewService(d.Pool, provider, 5*time.Second)
	if !service.Ready() {
		t.Fatal("Ready() is false with a provider attached")
	}
	result, err := service.Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Ready || provider.calls != 1 {
		t.Fatalf("provider calls = %d, ready = %v", provider.calls, result.Ready)
	}
	if provider.lastHorizon != 7 {
		t.Errorf("horizon passed to the provider = %d, want 7", provider.lastHorizon)
	}
	if len(provider.lastSeen) != len(result.Observations) || len(provider.lastSeen) == 0 {
		t.Errorf("provider saw %d observations, response carries %d", len(provider.lastSeen), len(result.Observations))
	}
	// A forecast for a SKU nobody can reorder is dropped rather than displayed.
	if len(result.Forecasts) != 1 || result.Forecasts[0].VariantID == "" {
		t.Fatalf("Forecasts = %+v, want one row bound to a real variant", result.Forecasts)
	}
}

func TestRecommendSurfacesAProviderFailureInsteadOfReturningAnEmptyForecast(t *testing.T) {
	d := fixture(t)
	provider := &stubProvider{name: "stub", model: "stub-1", err: ErrProviderFailed}
	service := NewService(d.Pool, provider, 5*time.Second)
	if _, err := service.Recommend(context.Background(), Filter{Horizon: 7}); err == nil {
		t.Fatal("a failed provider call returned 200 with no forecasts; a quiet week and an outage are different facts")
	}
}

func TestRecommendRejectsAnImpossibleHorizon(t *testing.T) {
	d := fixture(t)
	service := NewService(d.Pool, &stubProvider{}, 5*time.Second)
	for _, horizon := range []int{-1, 0 + 91, 3650} {
		if _, err := service.Recommend(context.Background(), Filter{Horizon: horizon}); err == nil {
			t.Errorf("horizon %d was accepted", horizon)
		}
	}
}

func TestHTTPProviderRefusesWithoutCredentials(t *testing.T) {
	provider := &HTTPProvider{}
	if _, err := provider.Forecast(context.Background(), nil, 7); err != ErrProviderUnavailable {
		t.Fatalf("err = %v, want ErrProviderUnavailable; a configured-looking provider must not guess", err)
	}
}

func TestHTTPProviderCallsAnOpenAICompatibleEndpointAndValidatesTheBand(t *testing.T) {
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("provider called %s, want /chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		// One inverted band and one usable band. The inverted one must be dropped rather
		// than reordered silently, because reordering would make the model look right when
		// it was not.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": `{"forecasts":[
				{"sku":"A","expected_units":10,"lower_units":4,"upper_units":16,"confidence":0.6,"rationale":"steady"},
				{"sku":"B","expected_units":3,"lower_units":9,"upper_units":20,"confidence":0.9,"rationale":"inverted"}]}`}}},
		})
	}))
	defer server.Close()

	provider := &HTTPProvider{BaseURL: server.URL, APIKey: "test-key", modelName: "stub-model", Client: server.Client()}
	forecasts, err := provider.Forecast(context.Background(), []Observation{
		{SKU: "A", Category: "footwear", UnitsSold: 12},
	}, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(forecasts) != 1 || forecasts[0].SKU != "A" {
		t.Fatalf("forecasts = %+v, want only the well-formed band", forecasts)
	}
	if forecasts[0].HorizonDays != 7 {
		t.Errorf("horizon not carried onto the row: %d", forecasts[0].HorizonDays)
	}
	if received["model"] != "stub-model" {
		t.Errorf("model sent = %v", received["model"])
	}
	// The prompt must not carry prices. A forecast that learned a price would recommend
	// moving more stock on a sale that happened to be discounted.
	messages, _ := received["messages"].([]any)
	encoded, _ := json.Marshal(messages)
	if containsString(string(encoded), "unit_price") {
		t.Error("the provider prompt carries a price field; forecasting must not learn from price")
	}
}

func TestNewHTTPProviderFromEnvStaysNilWithoutBothVariables(t *testing.T) {
	t.Setenv("AI_BASE_URL", "")
	t.Setenv("AI_API_KEY", "key-without-url")
	if NewHTTPProviderFromEnv("") != nil {
		t.Error("a half-configured provider was built; it would report Ready() and then fail every call")
	}
	t.Setenv("AI_BASE_URL", "https://example.invalid")
	t.Setenv("AI_API_KEY", "")
	if NewHTTPProviderFromEnv("") != nil {
		t.Error("a provider was built without an API key")
	}
	t.Setenv("AI_API_KEY", "real-key")
	if NewHTTPProviderFromEnv("") == nil {
		t.Error("a fully configured provider was refused")
	}
}

func TestHandlerReturnsBadGatewayWhenTheProviderFails(t *testing.T) {
	d := fixture(t)
	handler := Handler{Service: NewService(d.Pool, &stubProvider{err: ErrProviderFailed}, time.Second)}
	rec := httptest.NewRecorder()
	handler.Recommend(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ai/recommendations", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 so a caller can tell an outage from a quiet week", rec.Code)
	}
}

func TestHandlerRejectsAnOutOfRangeHorizon(t *testing.T) {
	d := fixture(t)
	handler := Handler{Service: NewService(d.Pool, nil, time.Second)}
	rec := httptest.NewRecorder()
	handler.Recommend(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ai/recommendations?horizon_days=400", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.Recommend(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ai/recommendations?horizon_days=abc", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a non-numeric horizon", rec.Code)
	}
}

func containsString(haystack, needle string) bool {
	return len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}

// Regression, found by running the binary rather than by reading it: /api/v1/system reported
// ai_ready=true on a deployment with no provider, because a nil *HTTPProvider stored in a
// Provider interface is a non-nil interface.
func TestReadyIsFalseForATypedNilProvider(t *testing.T) {
	d := fixture(t)
	var absent *HTTPProvider
	service := NewService(d.Pool, absent, time.Second)
	if service.Ready() {
		t.Error("Ready() is true for a typed-nil provider; the system flag would claim a model this deployment cannot call")
	}
	result, err := service.Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if result.Ready || len(result.Forecasts) != 0 {
		t.Errorf("typed-nil provider produced ready=%v with %d forecasts", result.Ready, len(result.Forecasts))
	}
}

// The registry is the screen the 11/10 report described as finished while it was still a
// fixture. It has to be readable when nothing is configured — that IS its answer.
func TestRegistryIsHonestWithNoProviderConfigured(t *testing.T) {
	t.Setenv("AI_BASE_URL", "")
	t.Setenv("AI_API_KEY", "")
	for _, slot := range []string{"forecast", "replenishment", "price_review"} {
		t.Setenv("AI_BASE_URL_"+strings.ToUpper(slot), "")
		t.Setenv("AI_API_KEY_"+strings.ToUpper(slot), "")
	}
	registry := (&Service{}).Registry()
	if len(registry.Features) != 3 {
		t.Fatalf("registry has %d features, want 3", len(registry.Features))
	}
	for _, feature := range registry.Features {
		if feature.Ready {
			t.Errorf("%s reports ready with no credentials", feature.Key)
		}
		if feature.Reason != "no_ai_provider_configured" {
			t.Errorf("%s reason = %q, want the reason stated", feature.Key, feature.Reason)
		}
		if feature.Model != "" || feature.Provider != "" {
			t.Errorf("%s names a model (%q) and provider (%q) with neither configured", feature.Key, feature.Model, feature.Provider)
		}
		if len(feature.Candidates) != 0 {
			t.Errorf("%s offers %d candidates that this deployment cannot call", feature.Key, len(feature.Candidates))
		}
	}
}

func TestRegistryReadsAPerFeatureModelOverride(t *testing.T) {
	t.Setenv("AI_BASE_URL", "https://shared.invalid")
	t.Setenv("AI_API_KEY", "shared-key")
	t.Setenv("AI_MODEL", "shared-model")
	t.Setenv("AI_MODEL_FORECAST", "forecast-model")
	t.Setenv("AI_MODELS_FORECAST", " zeta-model , alpha-model , alpha-model ")

	registry := (&Service{}).Registry()
	byKey := make(map[string]FeatureConfig, len(registry.Features))
	for _, feature := range registry.Features {
		byKey[feature.Key] = feature
	}
	forecast := byKey[FeatureDemandForecast]
	if !forecast.Ready || forecast.Model != "forecast-model" {
		t.Errorf("forecast = %+v, want ready with the per-feature model", forecast)
	}
	// Sorted and de-duplicated, so two deployments with the same environment render the same
	// dropdown rather than a different order on each boot.
	if len(forecast.Candidates) != 2 || forecast.Candidates[0] != "alpha-model" || forecast.Candidates[1] != "zeta-model" {
		t.Errorf("candidates = %v, want [alpha-model zeta-model]", forecast.Candidates)
	}
	// The other features share the credentials and fall back to the shared model. They are not
	// ready-and-unnamed, and they are not silently given the forecast's override either.
	replenishment := byKey[FeatureReplenishment]
	if !replenishment.Ready || replenishment.Model != "shared-model" {
		t.Errorf("replenishment = %+v, want ready on the shared model", replenishment)
	}
	if len(replenishment.Candidates) != 0 {
		t.Errorf("replenishment offers candidates with no AI_MODELS_REPLENISHMENT set")
	}
}

func TestHandlerFeaturesAnswersWithoutAnyProvider(t *testing.T) {
	d := fixture(t)
	handler := Handler{Service: NewService(d.Pool, nil, time.Second)}
	rec := httptest.NewRecorder()
	handler.Features(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ai/features", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; the registry is the answer when nothing is configured", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"no_ai_provider_configured"`) {
		t.Errorf("body does not carry the reason: %s", body)
	}
	if strings.Contains(body, `"model":""`) && !strings.Contains(body, `"model":"`) {
		t.Errorf("body names no model at all: %s", body)
	}
}
