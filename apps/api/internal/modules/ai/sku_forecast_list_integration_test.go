//go:build integration

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The Forecast tab reads stored 24-hour forecasts by period: the published number, the Poisson figure beside it, and
// the sold units once frozen. It must never forecast a day on request, and a future day is a client error.
func TestSKUForecastListReadsOnePeriodWithItsSoldUnits(t *testing.T) {
	d := fixture(t)
	variant := setStock(t, d, 100)
	ctx := context.Background()
	now := skuInWindow // 08:20 on 26 Oct 2026 in Ho Chi Minh City
	s := NewService(d.Pool, nil, 5*time.Second)
	s.now = func() time.Time { return now }

	insert := func(periodStart time.Time, expected float64, poisson float64, actual *int64) {
		t.Helper()
		shadow, _ := json.Marshal(map[string]any{
			"mean7":   map[string]float64{"expected": expected, "p10": 1, "p50": expected, "p90": expected + 3},
			"poisson": map[string]float64{"expected": poisson, "p10": 0, "p50": poisson, "p90": poisson + 3},
		})
		if _, err := d.Pool.Exec(ctx, `INSERT INTO ai_sku_forecasts(variant_id,period_start,period_end,strategy,status,method,expected,p10,p50,p90,
			periods_usable,low_confidence,listing_ids,channel_codes,shadow,actual_units,labeled_at)
			VALUES ($1::uuid,$2::timestamptz,$2::timestamptz+interval '24 hours','sku_rw_24h_v1','ok','mean7',$3::float8,1,$3::float8,$3::float8+3,28,false,'{}','{}',$4::jsonb,$5::bigint,
			CASE WHEN $5::bigint IS NULL THEN NULL ELSE clock_timestamp() END)`, variant, periodStart, expected, shadow, actual); err != nil {
			t.Fatal(err)
		}
	}
	today := time.Date(2026, 10, 26, 1, 0, 0, 0, time.UTC) // 08:00 ICT
	sold := int64(4)
	insert(today, 3, 2.5, nil)
	insert(today.AddDate(0, 0, -1), 5, 4, &sold)
	insert(today.AddDate(0, 0, -2), 9, 9, nil) // another period, which must not leak into either answer

	current, err := s.ListSKUForecasts(ctx, "", 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	if current.Date != "2026-10-26" || !current.Current || current.NextDate != "" || current.PreviousDate != "2026-10-25" {
		t.Fatalf("current period = %+v", current)
	}
	if current.PeriodStart != "2026-10-26T08:00:00+07:00" || current.PeriodEnd != "2026-10-27T08:00:00+07:00" {
		t.Fatalf("current period bounds = %s → %s, want 08:00 to 08:00 ICT", current.PeriodStart, current.PeriodEnd)
	}
	if len(current.Items) != 1 {
		t.Fatalf("current items = %d, want 1", len(current.Items))
	}
	got := current.Items[0]
	if got.VariantID != variant || got.SKU == "" || got.Expected != 3 || got.Shadow.Poisson == nil || got.Shadow.Poisson.Expected != 2.5 || got.ActualUnits != nil {
		t.Fatalf("current row = %+v (poisson %+v)", got, got.Shadow.Poisson)
	}

	past, err := s.ListSKUForecasts(ctx, "2026-10-25", 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	if past.Current || past.NextDate != "2026-10-26" || len(past.Items) != 1 || past.Items[0].Expected != 5 {
		t.Fatalf("past period = %+v", past)
	}
	if past.Items[0].ActualUnits == nil || *past.Items[0].ActualUnits != 4 || past.Items[0].LabeledAt == "" {
		t.Fatalf("past row lost its frozen sold count: %+v", past.Items[0])
	}

	empty, err := s.ListSKUForecasts(ctx, "2026-10-01", 500, 0)
	if err != nil || len(empty.Items) != 0 {
		t.Fatalf("a day with nothing stored = %+v, %v; want an empty period, not a forecast made now", empty, err)
	}
	var stored int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM ai_sku_forecasts`).Scan(&stored); err != nil || stored != 3 {
		t.Fatalf("reading periods stored new forecasts: %d rows, %v", stored, err)
	}

	for _, bad := range []struct {
		date          string
		limit, offset int
	}{{"2026-10-27", 500, 0}, {"26/10/2026", 500, 0}, {"", 0, 0}, {"", 501, 0}, {"", 10, -1}} {
		if _, err := s.ListSKUForecasts(ctx, bad.date, bad.limit, bad.offset); !errors.Is(err, ErrValidation) {
			t.Fatalf("ListSKUForecasts(%q, %d, %d) = %v, want a validation error", bad.date, bad.limit, bad.offset, err)
		}
	}

	// Over HTTP: the date reaches the service and a future day answers 400.
	h := Handler{Service: s, Timeout: 10 * time.Second}
	for path, want := range map[string]int{"/f?date=2026-10-25": 200, "/f": 200, "/f?date=2026-10-27": 400, "/f?limit=x": 400} {
		rec := httptest.NewRecorder()
		h.ListSKUForecasts(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatalf("GET %s = %d %s, want %d", path, rec.Code, rec.Body.String(), want)
		}
		if want == 200 && rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s may be cached", path)
		}
	}
}

// The history behind one 24-hour forecast is exactly what the forecast reads: the 28 periods before it, each with the
// units sold on the participating listings, then the period itself with the stored forecast.
func TestSKUForecastHistoryShowsWhatTheForecastRead(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()
	if _, err := s.ProposeSKUTransfer(ctx, w.variant, ""); err != nil {
		t.Fatal(err)
	}
	before := count(t, w.d, `SELECT count(*) FROM ai_sku_forecasts`)

	h, err := s.SKUForecastHistory(ctx, w.variant, "")
	if err != nil {
		t.Fatal(err)
	}
	if !h.Current || h.Date != "2026-10-26" || len(h.Points) != 29 {
		t.Fatalf("current history = %s current=%v with %d points, want 2026-10-26 with 28 + 1", h.Date, h.Current, len(h.Points))
	}
	if first := h.Points[0]; first.Date != "2026-09-28" || first.Sold != 7 || first.Target || first.Forecast != nil {
		t.Fatalf("oldest point = %+v, want 2026-09-28 with 7 sold (6 lazada + 1 shopify) and no forecast", first)
	}
	last := h.Points[28]
	if !last.Target || !last.Partial || last.Sold != 0 || last.Forecast == nil || last.Forecast.Expected != 8 {
		t.Fatalf("target point = %+v, want the running period with its stored forecast of 8", last)
	}

	past, err := s.SKUForecastHistory(ctx, w.variant, "2026-10-20")
	if err != nil {
		t.Fatal(err)
	}
	if past.Current || len(past.Points) != 25 || past.Points[0].Date != "2026-09-26" || past.Points[24].Date != "2026-10-20" || past.Points[24].Sold != 7 || past.Points[24].Partial || past.Points[24].Forecast != nil {
		t.Fatalf("history of 20/10 = %d points, target %+v; want the 24 periods since the first order (26/9) + the finished period", len(past.Points), past.Points[len(past.Points)-1])
	}
	if _, err := s.SKUForecastHistory(ctx, w.variant, "2026-10-27"); !errors.Is(err, ErrValidation) {
		t.Fatalf("a period that has not opened = %v, want a validation error", err)
	}
	if _, err := s.SKUForecastHistory(ctx, "00000000-0000-0000-0000-000000000001", ""); !errors.Is(err, ErrVariantNotFound) {
		t.Fatalf("unknown variant = %v, want not found", err)
	}
	if after := count(t, w.d, `SELECT count(*) FROM ai_sku_forecasts`); after != before {
		t.Fatalf("reading history stored forecasts: %d → %d", before, after)
	}

	handler := Handler{Service: s, Timeout: 10 * time.Second}
	for path, want := range map[string]int{"/h?variant_id=" + w.variant: 200, "/h": 400, "/h?variant_id=" + w.variant + "&date=2026-10-27": 400, "/h?variant_id=nope": 400} {
		rec := httptest.NewRecorder()
		handler.SKUForecastHistory(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatalf("GET %s = %d %s, want %d", path, rec.Code, rec.Body.String(), want)
		}
		if want == 200 && rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s may be cached", path)
		}
	}
}
