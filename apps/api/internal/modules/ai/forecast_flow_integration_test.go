//go:build integration

package ai

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

var flowNow = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

const flowSKU = "SHOE-001-BLK-41"

// historyStub is a history-aware provider that records the series it was shown.
type historyStub struct {
	stubProvider
	result   SeriesResult
	seen     []Observation
	asOf     time.Time
	histErr  error
	histCall int
	method   string
}

func (h *historyStub) HistoryDays() int { return 120 }
func (h *historyStub) ForecastSeries(_ context.Context, request SeriesRequest) (SeriesResult, error) {
	h.histCall++
	h.seen, h.asOf = request.Observations, request.AsOf
	h.method = request.Method
	return h.result, h.histErr
}

func service(d *testdb.Database, provider Provider) *Service {
	s := NewService(d.Pool, provider, 5*time.Second)
	s.now = func() time.Time { return flowNow }
	return s
}

// sell inserts one historical order for the SKU `daysAgo` days before flowNow. It writes sales history only;
// it never touches inventory_balances (history import is not a stock movement).
func sell(t *testing.T, d *testdb.Database, daysAgo int, qty int, status string) {
	t.Helper()
	placed := flowNow.AddDate(0, 0, -daysAgo).Truncate(24 * time.Hour).Add(10 * time.Hour)
	ref := fmt.Sprintf("hist-%d-%d-%s", daysAgo, qty, status)
	_, err := d.Pool.Exec(context.Background(), `
WITH o AS (
  INSERT INTO orders (reference, channel_code, status, cancelled_reason, item_count, total_minor, placed_at, updated_at)
  VALUES ($1, 'hm-history', $2, CASE WHEN $2 = 'cancelled' THEN 'test' END, $3, $4, $5, $5) RETURNING id)
INSERT INTO order_items (order_id, variant_id, reservation_id, sku, name, quantity, unit_price_minor, created_at)
SELECT o.id, pv.id, gen_random_uuid(), pv.sku, 'history', $3, 100000, $5 FROM o, product_variants pv WHERE pv.sku = $6`,
		ref, status, qty, int64(qty)*100000, placed, flowSKU)
	if err != nil {
		t.Fatal(err)
	}
}

func balances(t *testing.T, d *testdb.Database) string {
	t.Helper()
	var sum string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT COALESCE(string_agg(variant_id::text || ':' || on_hand || ':' || reserved || ':' || safety_buffer, ',' ORDER BY variant_id), '') FROM inventory_balances`).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	return sum
}

func count(t *testing.T, d *testdb.Database, query string, args ...any) int {
	t.Helper()
	var n int
	if err := d.Pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func goodForecast(units float64) Forecast {
	return Forecast{SKU: flowSKU, HorizonDays: 7, Units: units, Lower: units / 2, Upper: units * 1.5, Q95: units * 2, Confidence: 0.8, Method: "ses", Rationale: "r"}
}

func TestHistoryProviderIsShownTheDailySeriesAndTheRunIsAudited(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 40; i++ {
		sell(t, d, i, 3, "delivered")
	}
	sell(t, d, 5, 50, "cancelled") // not demand
	before := balances(t, d)
	provider := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "octoflow-shop-forecast"},
		result: SeriesResult{Forecasts: []Forecast{goodForecast(21)}, ModelVersion: "shop-abc", Simulated: false}}
	result, err := service(d, provider).Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if provider.histCall != 1 || provider.asOf.Format("2006-01-02") != "2026-10-25" {
		t.Fatalf("history calls=%d asOf=%v; the last complete day is 2026-10-25", provider.histCall, provider.asOf)
	}
	var shown *Observation
	for i := range provider.seen {
		if provider.seen[i].SKU == flowSKU {
			shown = &provider.seen[i]
		}
	}
	if shown == nil || len(shown.Daily) != 40 {
		t.Fatalf("provider saw %v daily rows, want 40 (cancelled order excluded, today excluded)", shown)
	}
	var total int64
	for _, day := range shown.Daily {
		total += day.Units
		if day.Date.After(provider.asOf) {
			t.Fatalf("a day after as_of leaked into the series: %v", day.Date)
		}
	}
	if total != 120 {
		t.Errorf("units in series = %d, want 120", total)
	}
	if !result.Ready || result.ModelVersion != "shop-abc" || result.RunID == "" || len(result.Forecasts) != 1 {
		t.Fatalf("result = %+v", result)
	}
	forecast := result.Forecasts[0]
	if forecast.VariantID == "" || forecast.Buffer == nil || forecast.Buffer.Source != "disabled" || forecast.Buffer.Units != 0 {
		t.Fatalf("forecast must be bound to a variant and carry a disabled-by-default buffer suggestion: %+v", forecast)
	}
	if got := count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE status='ok' AND accepted=1 AND rejected=0 AND model_version='shop-abc' AND id=$1::uuid`, result.RunID); got != 1 {
		t.Errorf("audit run rows = %d, want 1", got)
	}
	if got := count(t, d, `SELECT count(*) FROM ai_forecast_items WHERE run_id=$1::uuid AND sku=$2 AND method='ses' AND q95_units=42`, result.RunID, flowSKU); got != 1 {
		t.Errorf("audit item rows = %d, want 1", got)
	}
	if after := balances(t, d); after != before {
		t.Fatal("recommending changed inventory_balances: the AI module must never write stock")
	}
}

func TestUnitsSoldCountsUnitsNotOrderLines(t *testing.T) {
	d := fixture(t)
	sell(t, d, 2, 3, "delivered")
	sell(t, d, 3, 4, "delivered")
	result, err := service(d, nil).Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	for _, observation := range result.Observations {
		if observation.SKU == flowSKU && observation.UnitsSold != 7 {
			t.Fatalf("units_sold = %d, want 7 (3+4 units, two lines)", observation.UnitsSold)
		}
	}
}

func TestTheGuardRejectionsAreReportedAndNotStored(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 30; i++ {
		sell(t, d, i, 1, "delivered")
	}
	insane := goodForecast(100000)
	provider := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"},
		result: SeriesResult{Forecasts: []Forecast{insane, {SKU: "GHOST", HorizonDays: 7, Units: 1, Lower: 0, Upper: 2, Confidence: 0.8}}, ModelVersion: "v"}}
	result, err := service(d, provider).Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Forecasts) != 0 || len(result.Rejected) != 2 {
		t.Fatalf("forecasts=%d rejected=%v; the implausible and the unknown SKU must both be refused", len(result.Forecasts), result.Rejected)
	}
	reasons := map[string]string{}
	for _, r := range result.Rejected {
		reasons[r.SKU] = r.Reason
	}
	if reasons[flowSKU] != "implausibly_high" || reasons["GHOST"] != "unknown_sku" {
		t.Fatalf("reasons = %v", reasons)
	}
	if count(t, d, `SELECT count(*) FROM ai_forecast_items WHERE run_id=$1::uuid`, result.RunID) != 0 ||
		count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE id=$1::uuid AND rejected=2 AND accepted=0`, result.RunID) != 1 {
		t.Fatal("rejected forecasts must be counted in the run and absent from the stored items")
	}
}

func TestPrimaryFailureFallsBackAndSaysSo(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 30; i++ {
		sell(t, d, i, 2, "delivered")
	}
	primary := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"}, histErr: fmt.Errorf("%w: connection refused", ErrProviderFailed)}
	hosted := &stubProvider{name: "openai-compatible", model: "gpt", reply: []Forecast{{SKU: flowSKU, HorizonDays: 7, Units: 14, Lower: 8, Upper: 20, Confidence: 0.5, Rationale: "r"}}}
	result, err := service(d, primary).WithFallback(hosted).Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Ready || result.Provider != "openai-compatible" || result.FallbackFrom != "octoflow-local" || len(result.Forecasts) != 1 {
		t.Fatalf("fallback not reported honestly: %+v", result)
	}
	if count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE status='failed' AND error_code='provider_failed' AND provider='octoflow-local'`) != 1 ||
		count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE status='ok' AND fallback_from='octoflow-local' AND provider='openai-compatible'`) != 1 {
		t.Fatal("both the failed primary and the fallback answer must be audited")
	}
}

func TestPrimaryFailureWithoutFallbackIsAnErrorAndIsAudited(t *testing.T) {
	d := fixture(t)
	sell(t, d, 1, 1, "delivered")
	primary := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"}, histErr: fmt.Errorf("%w: down", ErrProviderFailed)}
	if _, err := service(d, primary).Recommend(context.Background(), Filter{Horizon: 7}); !errors.Is(err, ErrProviderFailed) {
		t.Fatalf("err = %v, want ErrProviderFailed (an outage must not look like a quiet week)", err)
	}
	if count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE status='failed'`) != 1 {
		t.Fatal("the failed call was not audited")
	}
}

func TestAnInvalidResponseDoesNotFallBack(t *testing.T) {
	d := fixture(t)
	sell(t, d, 1, 1, "delivered")
	primary := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"}, histErr: fmt.Errorf("%w: junk", ErrInvalidResponse)}
	hosted := &stubProvider{name: "openai-compatible", model: "gpt"}
	if _, err := service(d, primary).WithFallback(hosted).Recommend(context.Background(), Filter{Horizon: 7}); !errors.Is(err, ErrInvalidResponse) || hosted.calls != 0 {
		t.Fatalf("err=%v hostedCalls=%d: a bad answer from the primary is reported, not papered over by asking someone else", err, hosted.calls)
	}
}

func TestCategoryFilterNarrowsTheScreenButNotWhatTheProviderSees(t *testing.T) {
	d := fixture(t)
	sell(t, d, 1, 2, "delivered")
	provider := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"}, result: SeriesResult{ModelVersion: "v"}}
	result, err := service(d, provider).Recommend(context.Background(), Filter{Horizon: 7, Category: "NO-SUCH-CATEGORY"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Observations) != 0 || len(provider.seen) == 0 {
		t.Fatalf("screen shows %d observations, provider saw %d: the model needs the whole shop for shop-wide features", len(result.Observations), len(provider.seen))
	}
}
