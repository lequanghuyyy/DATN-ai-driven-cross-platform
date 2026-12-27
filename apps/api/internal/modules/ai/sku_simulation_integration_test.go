//go:build integration

package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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
	const eligible = "HM-822789-LIGHT-PINK"
	// Two verified test storefronts, one single-channel SKU, and one
	// partially verified SKU. Other active H&M variants are unlisted.
	if _, err := d.Pool.Exec(ctx, `INSERT INTO shops(name) SELECT 'Simulation' WHERE NOT EXISTS (SELECT FROM shops)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `WITH c AS (
        INSERT INTO channels(shop_id,code,name,type,environment,status)
        SELECT s.id,t.code,t.code,'website',t.env,'connected' FROM shops s
        CROSS JOIN (VALUES ('shopify','sandbox'),('woocommerce','development')) AS t(code,env)
        RETURNING id,code)
        INSERT INTO channel_listings(channel_id,variant_id,external_sku,listed,allocation_state,external_verified_at,
            external_product_id,external_variant_id,target_quantity,target_version,target_at,pushed_quantity,pushed_version,pushed_at,reported_quantity,reported_at)
        SELECT c.id,v.id,v.sku,true,'participating',
            CASE WHEN v.sku='HM-634426-WHITE' AND c.code='shopify' THEN NULL ELSE now() END,
            v.product_id::text,v.id::text,0,b.version,now(),0,b.version,now(),0,now()
        FROM c CROSS JOIN product_variants v JOIN inventory_balances b ON b.variant_id=v.id
        WHERE v.sku IN ($1,'HM-634426-WHITE') OR (v.sku='HM-356289-BLACK' AND c.code='shopify')`, eligible); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Cutoff, Method string
			Items          []SKUForecastItem
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Cutoff != "2026-12-28" || req.Method != "lgbm_nb" || r.URL.Path != "/forecast/skus" {
			t.Error(req.Cutoff, req.Method, r.URL.Path, err)
		}
		calls.Add(1)
		if len(req.Items) != 1 {
			t.Errorf("invalid forecast batch size %d", len(req.Items))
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
	list := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		Handler{Service: svc}.ListSimulationSKUs(w, httptest.NewRequest("GET", "/api/v1/ai/sku-forecasts/simulation-skus", nil))
		var resp struct {
			Items []simulationSKU `json:"items"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Items == nil || len(resp.Items) != want || (want == 1 && (resp.Items[0].SKU != eligible || resp.Items[0].ChannelCount != 2)) {
			t.Fatalf("ineligible picker response %d %s", w.Code, w.Body.String())
		}
	}
	list(1)
	for _, test := range []struct {
		query string
		count int
	}{{"", 1}, {"?sku=" + eligible, 1}, {"?sku=HM-356289-BLACK", 0}, {"?sku=HM-634426-WHITE", 0}, {"?sku=HM-634426-DARK-GREEN", 0}, {"?sku=UNKNOWN", 0}} {
		w := httptest.NewRecorder()
		Handler{Service: svc}.SimulateSKUForecasts(w, httptest.NewRequest("POST", "/api/v1/ai/sku-forecasts/simulate"+test.query, nil))
		var result skuSimulation
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Period.Items) != test.count || len(result.Histories) != test.count {
			t.Fatalf("status=%d rows=%d query=%s", w.Code, len(result.Period.Items), test.query)
		}
		for _, row := range result.Period.Items {
			h := result.Histories[row.VariantID]
			if row.SKU != eligible || row.Expected != 2.3 || row.Method != "lgbm_nb" || len(h.Points) != 29 || h.Points[27].Date != "2026-12-27" || !h.Points[28].Target || h.Points[28].Forecast.Expected != 2.3 {
				t.Fatal(row, h)
			}
		}
	}
	// A stale UI selection cannot bypass the fresh eligibility check.
	if _, err := d.Pool.Exec(ctx, `UPDATE channel_listings SET reported_quantity=1 WHERE channel_id IN(SELECT id FROM channels WHERE code='woocommerce')`); err != nil {
		t.Fatal(err)
	}
	list(0)
	for _, sku := range []string{eligible, ""} {
		r, err := svc.simulateSKUs(ctx, sku)
		if err != nil || len(r.Period.Items) > 0 || len(r.Histories) > 0 || len(r.Restock) > 0 {
			t.Fatalf("stale simulation %+v %v", r, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("unexpected AI-01 calls %d", calls.Load())
	}
	if after := snapshot(); after != before {
		t.Fatal("simulation wrote to live state", before, after)
	}
}
