//go:build integration

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeForecastService stands in for apps/ai forecast.serve. `methods` is what its /health reports; every /forecast
// request body is recorded so a test can see which method Go asked for.
type fakeForecastService struct {
	*httptest.Server
	mu       sync.Mutex
	methods  []string
	requests []map[string]any
}

func newFakeForecastService(t *testing.T, methods []string) *fakeForecastService {
	t.Helper()
	f := &fakeForecastService{methods: methods}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "methods": f.methods})
	})
	mux.HandleFunc("/forecast", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.requests = append(f.requests, body)
		f.mu.Unlock()
		method, _ := body["method"].(string)
		if method == "" || method == "auto" {
			method = "ses"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "octoflow-shop-forecast", "version": "v-test", "simulated_training_data": false,
			"forecasts": []map[string]any{{"sku": flowSKU, "horizon_days": 7, "method": method, "expected_units": 14, "lower_units": 7, "upper_units": 21, "q95_units": 28, "interval_level": 0.8, "rationale": "r"}},
			"omitted":   []any{},
		})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeForecastService) provider() *LocalProvider {
	return &LocalProvider{BaseURL: f.URL, HistoryWindow: 120, model: "octoflow-shop-forecast", Client: &http.Client{Timeout: 5 * time.Second}}
}

func forecastOption(t *testing.T, s Settings, key string) OptionView {
	t.Helper()
	for _, option := range featureByKey(t, s, FeatureDemandForecast).Options {
		if option.Key == key {
			return option
		}
	}
	t.Fatalf("option %q missing", key)
	return OptionView{}
}

func TestLSTMIsOfferedOnlyWhenTheServiceLoadedItsWeights(t *testing.T) {
	d := fixture(t)
	ctx := context.Background()

	without := newFakeForecastService(t, []string{"auto", "ses", "naive"})
	s := service(d, without.provider())
	settings, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if o := forecastOption(t, settings, ForecastLSTM); o.Available || o.Reason != "lstm_weights_not_loaded" {
		t.Fatalf("a service without weights must show lstm as unavailable: %+v", o)
	}
	for _, key := range []string{ForecastAuto, ForecastSES, ForecastNaive} {
		if o := forecastOption(t, settings, key); !o.Available {
			t.Fatalf("%s should be available: %+v", key, o)
		}
	}
	if _, err := s.SetSelection(ctx, FeatureDemandForecast, ForecastLSTM, nil, ""); !errors.Is(err, ErrOptionUnavailable) {
		t.Fatalf("saving lstm without weights = %v, want ErrOptionUnavailable", err)
	}

	with := newFakeForecastService(t, []string{"auto", "ses", "naive", "lstm"})
	s = service(d, with.provider())
	settings, _ = s.Settings(ctx)
	if o := forecastOption(t, settings, ForecastLSTM); !o.Available {
		t.Fatalf("lstm should be available when the service reports it: %+v", o)
	}
	if _, err := s.SetSelection(ctx, FeatureDemandForecast, ForecastLSTM, nil, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAnUnreachableServiceCannotRunLSTMAndSaysWhy(t *testing.T) {
	d := fixture(t)
	f := newFakeForecastService(t, []string{"lstm"})
	provider := f.provider()
	f.Close() // the service goes away
	settings, err := service(d, provider).Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if o := forecastOption(t, settings, ForecastLSTM); o.Available || o.Reason != "forecast_service_unreachable" {
		t.Fatalf("unreachable service: %+v", o)
	}
}

func TestAProviderThatIsNotTheLocalServiceCannotRunLSTM(t *testing.T) {
	d := fixture(t)
	provider := &historyStub{stubProvider: stubProvider{name: "other", model: "m"}}
	settings, _ := service(d, provider).Settings(context.Background())
	if o := forecastOption(t, settings, ForecastLSTM); o.Available || o.Reason != "needs_local_forecast_service" {
		t.Fatalf("%+v", o)
	}
}

func TestChoosingLSTMReachesTheServiceAndTheAuditAndTheGuardAcceptsIt(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 30; i++ {
		sell(t, d, i, 2, "delivered")
	}
	f := newFakeForecastService(t, []string{"auto", "ses", "naive", "lstm"})
	s := service(d, f.provider())
	ctx := context.Background()
	if _, err := s.SetSelection(ctx, FeatureDemandForecast, ForecastLSTM, nil, ""); err != nil {
		t.Fatal(err)
	}
	result, err := s.Recommend(ctx, Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 1 || f.requests[0]["method"] != "lstm" {
		t.Fatalf("the service was asked %v, want method lstm", f.requests)
	}
	if !result.Ready || result.RequestedMethod != ForecastLSTM || len(result.Forecasts) != 1 || result.Forecasts[0].Method != "lstm" || len(result.Rejected) != 0 {
		t.Fatalf("ready=%v requested=%q forecasts=%d rejected=%v", result.Ready, result.RequestedMethod, len(result.Forecasts), result.Rejected)
	}
	if n := count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE id=$1::uuid AND requested_option='lstm'`, result.RunID); n != 1 {
		t.Fatal("the audit run must record requested_option=lstm")
	}
	if n := count(t, d, `SELECT count(*) FROM ai_forecast_items WHERE run_id=$1::uuid AND method='lstm'`, result.RunID); n != 1 {
		t.Fatal("the audited item must name the method lstm")
	}
}

func TestIfTheServiceLosesTheWeightsAfterTheChoiceTheForecastFailsRatherThanSubstitutes(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 30; i++ {
		sell(t, d, i, 2, "delivered")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]any{"methods": []string{"auto", "ses", "naive", "lstm"}})
			return
		}
		http.Error(w, `{"detail":"lstm_not_loaded"}`, http.StatusConflict) // the service restarted without SHOP_LSTM_PATH
	}))
	t.Cleanup(srv.Close)
	s := service(d, &LocalProvider{BaseURL: srv.URL, HistoryWindow: 120, model: "m", Client: srv.Client()})
	if _, err := s.SetSelection(context.Background(), FeatureDemandForecast, ForecastLSTM, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Recommend(context.Background(), Filter{Horizon: 7}); !errors.Is(err, ErrProviderFailed) {
		t.Fatalf("want a provider failure (no silent substitution), got %v", err)
	}
}
