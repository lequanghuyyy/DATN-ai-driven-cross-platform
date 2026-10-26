package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func localObservations() []Observation {
	a := obs("A", 2, 60)
	a.Category, a.ProductID, a.Size = "APPAREL", "p1", "FREE"
	empty := Observation{VariantID: "v-E", SKU: "E"} // never sold: not sent
	return []Observation{a, empty}
}

func serve(t *testing.T, status int, body string, capture *map[string]any) *LocalProvider {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/forecast" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if capture != nil {
			_ = json.NewDecoder(r.Body).Decode(capture)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return &LocalProvider{BaseURL: server.URL, HistoryWindow: 400, model: "octoflow-shop-forecast", Client: server.Client()}
}

const okBody = `{"forecasts":[{"sku":"A","horizon_days":7,"method":"lstm","expected_units":14,"lower_units":8,"upper_units":20,"q95_units":26,"interval_level":0.8,"rationale":"r"}],
"omitted":[{"sku":"X","reason":"insufficient_history"}],"model":"octoflow-shop-forecast","version":"shop-abc","simulated_training_data":true}`

func TestLocalProviderSendsDailySeriesAndParsesTheAnswer(t *testing.T) {
	var sent map[string]any
	provider := serve(t, 200, okBody, &sent)
	result, err := provider.ForecastSeries(context.Background(), SeriesRequest{Observations: localObservations(), AsOf: asOf, Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if sent["as_of"] != "2026-10-20" || sent["horizon_days"].(float64) != 7 {
		t.Fatalf("request header wrong: %v", sent)
	}
	series := sent["series"].([]any)
	if len(series) != 1 {
		t.Fatalf("only the SKU with sales is sent, got %d series", len(series))
	}
	first := series[0].(map[string]any)
	if first["sku"] != "A" || first["category"] != "APPAREL" || first["product_id"] != "p1" || len(first["daily"].([]any)) != 60 {
		t.Fatalf("series payload wrong: %v", first)
	}
	if len(result.Forecasts) != 1 || result.Forecasts[0].Method != "lstm" || result.Forecasts[0].Q95 != 26 || result.Forecasts[0].Confidence != 0.8 {
		t.Fatalf("forecast parsed wrong: %+v", result.Forecasts)
	}
	if result.ModelVersion != "shop-abc" || !result.Simulated || len(result.Omitted) != 1 || provider.Model() != "octoflow-shop-forecast" {
		t.Fatalf("metadata wrong: %+v", result)
	}
}

func TestLocalProviderMakesNoCallWhenThereIsNothingToForecast(t *testing.T) {
	provider := &LocalProvider{BaseURL: "http://127.0.0.1:1"} // would fail if called
	result, err := provider.ForecastSeries(context.Background(), SeriesRequest{Observations: []Observation{{SKU: "E"}}, AsOf: asOf, Horizon: 7})
	if err != nil || len(result.Forecasts) != 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestLocalProviderMapsFailuresToTheRightErrors(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"service refused the request", 422, `{"detail":"x"}`, ErrProviderFailed},
		{"service down", 503, "", ErrProviderFailed},
		{"not json", 200, "<html>", ErrInvalidResponse},
		{"no model identity", 200, `{"forecasts":[]}`, ErrInvalidResponse},
	} {
		provider := serve(t, c.status, c.body, nil)
		if _, err := provider.ForecastSeries(context.Background(), SeriesRequest{Observations: localObservations(), AsOf: asOf, Horizon: 7}); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	var none *LocalProvider
	if _, err := none.ForecastSeries(context.Background(), SeriesRequest{}); !errors.Is(err, ErrProviderUnavailable) {
		t.Errorf("nil provider: %v", err)
	}
}

func TestLocalProviderTimesOutInsteadOfHanging(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // read the body so the server notices the client hanging up
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	provider := &LocalProvider{BaseURL: server.URL, Client: server.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := provider.ForecastSeries(ctx, SeriesRequest{Observations: localObservations(), AsOf: asOf, Horizon: 7}); !errors.Is(err, ErrProviderFailed) {
		t.Fatalf("got %v", err)
	}
}

func TestLocalSeriesDropsDaysOutsideTheWindowAndKeepsTheBusiestSeriesFirst(t *testing.T) {
	old := Observation{VariantID: "o", SKU: "OLD", Daily: []DayUnits{{Date: asOf.AddDate(0, 0, -900), Units: 5, Orders: 1}}}
	future := Observation{VariantID: "f", SKU: "FUT", Daily: []DayUnits{{Date: asOf.AddDate(0, 0, 3), Units: 5, Orders: 1}}}
	series, ok := buildLocalSeries([]Observation{old, future, obs("A", 1, 10), obs("B", 5, 10)}, asOf)
	if !ok || len(series) != 2 || series[0].SKU != "B" || series[1].SKU != "A" {
		t.Fatalf("series = %+v", series)
	}
}
