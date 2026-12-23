//go:build integration

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// 08:20 on 26 Oct 2026 in Ho Chi Minh City: inside the 60-minute approval window of the 08:00 period.
var skuInWindow = time.Date(2026, 10, 26, 1, 20, 0, 0, time.UTC)

type fakeForecast struct {
	expected atomic.Value // float64
	calls    atomic.Int32
	method   atomic.Value // string: the method the API asked for last
	// shadow, when set, is returned with every ok result: the figures a service with the study's models sends.
	shadow atomic.Value // SKUForecastShadow
	// health, when set, is the body of GET /health (which models the service says it loaded).
	health atomic.Value // string
}

func (f *fakeForecast) server(t *testing.T) *LocalProvider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			body, _ := f.health.Load().(string)
			if body == "" {
				body = `{"status":"ok"}`
			}
			_, _ = w.Write([]byte(body))
			return
		}
		f.calls.Add(1)
		var req struct {
			Method string            `json:"method"`
			Items  []SKUForecastItem `json:"items"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.method.Store(req.Method)
		e := f.expected.Load().(float64)
		// Like the real service: it answers with the method it was asked for, and Mean7 for anything else.
		answered := "mean7"
		if req.Method == "poisson" {
			answered = "poisson"
		}
		results := []SKUForecastResult{}
		for _, it := range req.Items {
			res := SKUForecastResult{Key: it.Key, Status: "ok", Method: answered, PeriodsUsable: len(it.History)}
			if len(it.History) < 7 {
				res.Status = "insufficient_history"
			} else {
				res.SKUForecastDist = SKUForecastDist{Expected: e, P10: e / 2, P50: e, P90: e * 2}
				if shadow, ok := f.shadow.Load().(SKUForecastShadow); ok {
					res.Shadow = shadow
					if req.Method == SKUForecastLGBM && shadow.LgbmNB != nil {
						res.Method = SKUForecastLGBM
						res.SKUForecastDist = *shadow.LgbmNB
						res.ModelVersion, res.ModelSHA256 = stockModeRelease, stockModeReleaseSHA
					}
				}
				if req.Method == SKUForecastLGBM && res.Method == SKUForecastMean7 {
					res.FallbackReason = "lgbm_unavailable"
					res.ModelVersion = "mean7_smoothed.v1"
				}
			}
			results = append(results, res)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	t.Cleanup(srv.Close)
	return &LocalProvider{BaseURL: srv.URL, Client: srv.Client(), HistoryWindow: 28}
}

func skuService(d *testdb.Database, f *fakeForecast, t *testing.T, now *time.Time) *Service {
	s := NewService(d.Pool, f.server(t), 5*time.Second)
	s.now = func() time.Time { return *now }
	return s
}

type skuWorld struct {
	d       *testdb.Database
	variant string
	lz, sh  string
}

func newSKUWorld(t *testing.T, days int) skuWorld {
	d := fixture(t)
	w := skuWorld{d: d, variant: setStock(t, d, 100)}
	listChannel(t, d, "lazada")
	listChannel(t, d, "shopify")
	listing := func(code string) string {
		var id string
		if err := d.Pool.QueryRow(context.Background(), `SELECT l.id::text FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE c.code=$1 AND l.variant_id=$2::uuid`, code, w.variant).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	w.lz, w.sh = listing("lazada"), listing("shopify")
	if _, err := d.Pool.Exec(context.Background(), `UPDATE channel_listings SET target_quantity=3, target_at=clock_timestamp(), target_version=(SELECT version FROM inventory_balances WHERE variant_id=$1::uuid) WHERE variant_id=$1::uuid`, w.variant); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= days; i++ {
		sellOn(t, d, "lazada", i, 6)
		sellOn(t, d, "shopify", i, 1)
	}
	return w
}

func TestSKUForecastIsPublishedOnceAndTransferHasALifecycle(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()

	first, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Decision.Action != "transfer" || first.Decision.Source != w.sh || first.Decision.Dest != w.lz || first.ReferenceOnly {
		t.Fatalf("expected a live transfer shopify→lazada, got %+v reference=%v", first.Decision, first.ReferenceOnly)
	}
	if first.Status != "proposed" {
		t.Fatalf("a fresh proposal must say it is proposed, got %q", first.Status)
	}
	if first.ID == "" || first.ForecastID == "" {
		t.Fatalf("proposal and forecast must be stored: %+v", first)
	}
	// A second request for the same period reuses the stored forecast even if the model would now say something else.
	fc.expected.Store(40.0)
	second, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if second.ForecastID != first.ForecastID || second.Forecast.Expected != 8 {
		t.Fatalf("forecast was recomputed: first %s %.1f, second %s %.1f", first.ForecastID, first.Forecast.Expected, second.ForecastID, second.Forecast.Expected)
	}
	if n := count(t, w.d, `SELECT count(*) FROM ai_sku_forecasts WHERE variant_id=$1::uuid`, w.variant); n != 1 {
		t.Fatalf("expected one stored forecast, have %d", n)
	}
	// Reading a proposal returns what was shown, with its status.
	read, err := s.GetSKUTransfer(ctx, first.ID)
	if err != nil || read.Status != "proposed" || read.Decision.Units != first.Decision.Units {
		t.Fatalf("read = %+v, %v", read, err)
	}

	// Reject, then everything that needs a live proposal is refused, and rejecting twice is a conflict.
	if err := s.RejectSKUTransfer(ctx, first.ID, "", "không cần"); err != nil {
		t.Fatal(err)
	}
	if err := s.RejectSKUTransfer(ctx, first.ID, "", ""); !errors.Is(err, ErrSKUConflict) {
		t.Fatalf("second reject = %v, want conflict", err)
	}
	if _, err := s.PreviewSKUTransfer(ctx, first.ID, ""); !errors.Is(err, ErrSKUConflict) && !errors.Is(err, ErrInconsistent) {
		t.Fatalf("preview of a rejected proposal = %v", err)
	}
	if err := s.RejectSKUTransfer(ctx, "00000000-0000-4000-8000-000000000000", "", ""); !errors.Is(err, ErrSKUNotFound) {
		t.Fatalf("reject unknown = %v", err)
	}
	read, _ = s.GetSKUTransfer(ctx, first.ID)
	if read.Status != "rejected" || read.RejectedAt == "" {
		t.Fatalf("status after reject = %q", read.Status)
	}
}

func TestSKUPreviewUsesServerPairAndRefusesStaleOrLate(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()
	var got struct {
		source, dest string
		qty          int64
		listings     int
	}
	var previewCalls int
	s.WithTransferPreviewer(func(_ context.Context, variantID string, listingIDs []string, source, dest string, qty int64, _ string) (string, any, error) {
		previewCalls++
		got.source, got.dest, got.qty, got.listings = source, dest, qty, len(listingIDs)
		var plan string
		err := w.d.Pool.QueryRow(ctx, `
INSERT INTO allocation_plans (variant_id, core_version, base_allocation_revision, allocation_revision, available_to_sell, online_budget, pos_remaining, policy_type, status, can_execute)
SELECT $1::uuid, 0, COALESCE(max(allocation_revision), 0), COALESCE(max(allocation_revision), 0) + 1, 100, 100, 0, 'equal', 'projected', true
FROM allocation_plans WHERE variant_id = $1::uuid RETURNING id::text`, variantID).Scan(&plan)
		return plan, map[string]string{"id": plan}, err
	})

	p, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil || p.Decision.Action != "transfer" {
		t.Fatalf("propose: %+v %v", p.Decision, err)
	}
	if _, err := s.PreviewSKUTransfer(ctx, p.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got.source != p.Decision.Source || got.dest != p.Decision.Dest || got.qty != p.Decision.Units || got.listings != 2 {
		t.Fatalf("preview got %+v, proposal says %s→%s ×%d", got, p.Decision.Source, p.Decision.Dest, p.Decision.Units)
	}
	read, _ := s.GetSKUTransfer(ctx, p.ID)
	if read.Status != "previewed" || read.PlanID == "" {
		t.Fatalf("status after preview = %q plan %q", read.Status, read.PlanID)
	}
	// Previewing again is allowed (same plan slot), and a second proposal cannot also take the slot.
	if _, err := s.PreviewSKUTransfer(ctx, p.ID, ""); err != nil {
		t.Fatalf("re-preview: %v", err)
	}
	p2, _ := s.ProposeSKUTransfer(ctx, w.variant, "")
	if _, err := s.PreviewSKUTransfer(ctx, p2.ID, ""); !errors.Is(err, ErrSKUConflict) {
		t.Fatalf("a second previewed transfer for the same period = %v, want conflict", err)
	}
	// Reject releases the slot.
	if err := s.RejectSKUTransfer(ctx, p.ID, "", "đổi ý"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PreviewSKUTransfer(ctx, p2.ID, ""); err != nil {
		t.Fatalf("after reject the other proposal should preview: %v", err)
	}

	// A quota edited behind the proposal's back makes it stale; no plan is requested.
	before := previewCalls
	if _, err := w.d.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=4, target_at=clock_timestamp() WHERE id=$1::uuid`, w.lz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PreviewSKUTransfer(ctx, p2.ID, ""); !errors.Is(err, ErrSKUStale) || previewCalls != before {
		t.Fatalf("quota drift: err=%v calls %d→%d", err, before, previewCalls)
	}
	if _, err := w.d.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=3, target_at=clock_timestamp() WHERE id=$1::uuid`, w.lz); err != nil {
		t.Fatal(err)
	}

	// A sale after the cutoff also makes it stale.
	sellAt(t, w, "lazada", time.Date(2026, 10, 26, 1, 10, 0, 0, time.UTC))
	if _, err := s.PreviewSKUTransfer(ctx, p2.ID, ""); !errors.Is(err, ErrSKUStale) {
		t.Fatalf("sale since cutoff: %v", err)
	}
	// Advice read after the 60-minute window is reference only and cannot be previewed.
	now = time.Date(2026, 10, 26, 2, 30, 0, 0, time.UTC)
	late, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil || !late.ReferenceOnly {
		t.Fatalf("late advice must be reference only: %+v %v", late.ReferenceWhy, err)
	}
	if _, err := s.PreviewSKUTransfer(ctx, late.ID, ""); !errors.Is(err, ErrSKUConflict) {
		t.Fatalf("preview of reference-only = %v", err)
	}
}

func sellAt(t *testing.T, w skuWorld, code string, at time.Time) {
	t.Helper()
	_, err := w.d.Pool.Exec(context.Background(), `
WITH o AS (INSERT INTO orders (reference, channel_code, status, item_count, total_minor, placed_at, updated_at)
  VALUES ('live-'||$1::text||'-'||extract(epoch from $2::timestamptz)::bigint::text, $1::text, 'delivered', 1, 100000, $2::timestamptz, $2::timestamptz) RETURNING id)
INSERT INTO order_items (order_id, variant_id, reservation_id, sku, name, quantity, unit_price_minor, created_at)
SELECT o.id, pv.id, gen_random_uuid(), pv.sku, 'live', 1, 100000, $2::timestamptz FROM o, product_variants pv WHERE pv.sku=$3`, code, at, allocSKU)
	if err != nil {
		t.Fatal(err)
	}
}

func TestSKUNewProductHasNoZeroHistoryAndNoTransfer(t *testing.T) {
	ctx := context.Background()
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	for _, tc := range []struct {
		days   int
		reason string
	}{{0, "insufficient_history"}, {3, "insufficient_history"}, {10, "new_sku_reference_only"}} {
		w := newSKUWorld(t, tc.days)
		now := skuInWindow
		s := skuService(w.d, fc, t, &now)
		p, err := s.ProposeSKUTransfer(ctx, w.variant, "")
		if err != nil {
			t.Fatal(err)
		}
		if p.Decision.Action == "transfer" {
			t.Fatalf("%d days of history must not move quota", tc.days)
		}
		if p.Decision.Reason != tc.reason {
			t.Fatalf("%d days: reason %q, want %q", tc.days, p.Decision.Reason, tc.reason)
		}
		if tc.days < 7 && p.Forecast != nil && p.Forecast.Status == "ok" {
			t.Fatalf("%d days: a forecast was invented", tc.days)
		}
	}
}

func TestSKUWorkerPublishesOnceThenLabelsAndFreezes(t *testing.T) {
	w := newSKUWorld(t, 12)
	ctx := context.Background()
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(w.d, fc, t, &now)

	r, err := s.RunSKUForecastPass(ctx)
	if err != nil || r.Published != 1 {
		t.Fatalf("pass 1: %+v %v", r, err)
	}
	if n := count(t, w.d, `SELECT count(*) FROM ai_sku_forecasts WHERE catch_up`); n != 0 {
		t.Fatal("an on-time pass must not be flagged catch_up")
	}
	calls := fc.calls.Load()
	if _, err := s.RunSKUForecastPass(ctx); err != nil || fc.calls.Load() != calls {
		t.Fatalf("a second pass in the same period must not call the model again (calls %d→%d, err %v)", calls, fc.calls.Load(), err)
	}
	// Two units sell in the period, one of them late.
	sellAt(t, w, "lazada", time.Date(2026, 10, 26, 3, 0, 0, 0, time.UTC))
	sellAt(t, w, "shopify", time.Date(2026, 10, 26, 20, 0, 0, 0, time.UTC))
	// 26h after the cutoff: period over, provisional only.
	now = time.Date(2026, 10, 27, 3, 0, 0, 0, time.UTC)
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.d, `SELECT count(*) FROM ai_sku_forecasts WHERE actual_provisional=2 AND actual_units IS NULL AND labeled_at IS NULL`); n != 1 {
		t.Fatal("provisional label should be 2 and not frozen")
	}
	// A late edit arrives after the freeze: it must not change the published label.
	now = time.Date(2026, 10, 28, 2, 0, 0, 0, time.UTC)
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.d, `SELECT count(*) FROM ai_sku_forecasts WHERE actual_units=2 AND labeled_at IS NOT NULL`); n != 1 {
		t.Fatal("label should be frozen at 2 after T+48h")
	}
	sellAt(t, w, "lazada", time.Date(2026, 10, 26, 4, 0, 0, 0, time.UTC))
	now = time.Date(2026, 10, 29, 2, 0, 0, 0, time.UTC)
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, w.d, `SELECT count(*) FROM ai_sku_forecasts WHERE actual_units=2`); n != 1 {
		t.Fatal("a frozen label changed after a late order")
	}
}

func TestSKUQuotaBehindTheStockIsReferenceOnly(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()
	// Stock moved after these quotas were computed: the inventory preview would call the plan stale, so advice built
	// on them is shown for reference but cannot be previewed.
	if _, err := w.d.Pool.Exec(ctx, `UPDATE channel_listings SET target_version = target_version - 1 WHERE variant_id=$1::uuid`, w.variant); err != nil {
		t.Skipf("fixture has no version to fall behind: %v", err)
	}
	p, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if !p.ReferenceOnly || p.ReferenceWhy != SKUReasonNotInSync {
		t.Fatalf("reference=%v why=%q", p.ReferenceOnly, p.ReferenceWhy)
	}
	if _, err := s.PreviewSKUTransfer(ctx, p.ID, ""); !errors.Is(err, ErrSKUConflict) && !errors.Is(err, ErrInconsistent) {
		t.Fatalf("preview = %v", err)
	}
}

// LightGBM is the published 24-hour figure by default; an administrator can switch back to Mean7, and a forecast already
// published for a period keeps the method it was published with.
func TestDailySKUForecastPublishesTheChosenMethod(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	fc.health.Store("{\"status\":\"ok\",\"sku24h_methods\":[\"mean7\",\"lgbm_nb\"]}")
	fc.shadow.Store(modeStudyShadow)
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()

	if f := featureByKey(t, mustSettings(t, s), FeatureDailySKUForecast); f.Selected != SKUForecastLGBM || !f.Ready {
		t.Fatalf("daily forecast setting = %+v, want LightGBM by default and ready with a local service", f)
	}
	first, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := fc.method.Load(); got != SKUForecastLGBM || first.Forecast == nil || first.Forecast.Method != SKUForecastLGBM {
		t.Fatalf("asked the service for %v and published %+v, want lgbm_nb", got, first.Forecast)
	}

	if _, err := s.SetSelection(ctx, FeatureDailySKUForecast, SKUForecastMean7, nil, ""); err != nil {
		t.Fatal(err)
	}
	again, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if again.ForecastID != first.ForecastID || again.Forecast.Method != SKUForecastLGBM {
		t.Fatalf("switching the setting rewrote a published forecast: %+v", again.Forecast)
	}
	now = now.Add(24 * time.Hour) // the next period is forecast with the new choice
	next, err := s.ProposeSKUTransfer(ctx, w.variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := fc.method.Load(); got != SKUForecastMean7 || next.Forecast == nil || next.Forecast.Method != SKUForecastMean7 {
		t.Fatalf("after choosing Mean7 the service was asked for %v and published %+v", got, next.Forecast)
	}
	if _, err := s.SetSelection(ctx, FeatureDailySKUForecast, "lstm", nil, ""); !errors.Is(err, ErrUnknownOption) {
		t.Fatalf("an option outside the catalogue was accepted: %v", err)
	}
}

func mustSettings(t *testing.T, s *Service) Settings {
	t.Helper()
	out, err := s.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out
}
