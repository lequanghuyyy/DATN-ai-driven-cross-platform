//go:build integration

package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestSKUSimulationUsesForecastServiceWithoutPublishing(t *testing.T) {
	d := testdb.New(t)
	ctx := t.Context()
	if _, _, err := seed.ApplyHM(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Cutoff, Method string
			Items          []SKUForecastItem
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Cutoff != "2026-12-28" || req.Method != "lgbm_nb" || r.URL.Path != "/forecast/skus" {
			t.Error(req.Cutoff, req.Method, r.URL.Path, err)
		}
		results := []SKUForecastResult{}
		for _, item := range req.Items {
			if len(item.History) != 28 || item.Weekday != 0 || item.History[27] < 1 {
				t.Error(item)
			}
			results = append(results, SKUForecastResult{Key: item.Key, Status: "ok", Method: "lgbm_nb", PeriodsUsable: 28, SKUForecastDist: SKUForecastDist{Expected: 2.3, P50: 2, P90: 6, Distribution: "nb2", Dispersion: 1}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer server.Close()
	svc := NewService(d.Pool, &LocalProvider{BaseURL: server.URL, Client: server.Client()}, 5*time.Second).WithOperationalScope()
	svc.now = func() time.Time { return time.Date(2026, 12, 27, 3, 15, 0, 0, time.UTC) }
	snapshot := func() [5]int64 {
		var n [5]int64
		if err := d.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM orders),(SELECT count(*) FROM ai_sku_forecasts),
 (SELECT count(*) FROM allocation_plans),(SELECT COALESCE(sum(on_hand),0) FROM inventory_balances),(SELECT count(*) FROM sync_events)`).Scan(&n[0], &n[1], &n[2], &n[3], &n[4]); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := snapshot()
	for _, test := range []struct {
		query string
		count int
	}{{"", 183}, {"?sku=HM-822789-LIGHT-PINK", 1}, {"?sku=HM-822789-LIGHT-PINK", 1}, {"?sku=UNKNOWN", 0}} {
		w := httptest.NewRecorder()
		Handler{Service: svc}.SimulateSKUForecasts(w, httptest.NewRequest("POST", "/api/v1/ai/sku-forecasts/simulate"+test.query, nil))
		var result skuSimulation
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Period.Items) != test.count || len(result.Histories) != test.count {
			t.Fatalf("status=%d rows=%d query=%s", w.Code, len(result.Period.Items), test.query)
		}
		for _, row := range result.Period.Items {
			h := result.Histories[row.VariantID]
			if row.Expected != 2.3 || row.Method != "lgbm_nb" || len(h.Points) != 29 || h.Points[27].Date != "2026-12-27" || !h.Points[28].Target || h.Points[28].Forecast.Expected != 2.3 {
				t.Fatal(row, h)
			}
		}
	}
	if after := snapshot(); after != before {
		t.Fatal("simulation wrote to live state", before, after)
	}
}
