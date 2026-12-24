//go:build integration

package ai

import (
	"context"
	"testing"
	"time"
)

func TestStockModeForecastQuotaTwoMornings(t *testing.T) {
	t.Setenv("AI_STOCK_MODE_FORECAST_QUOTA", "1")
	w := newSKUWorld(t, 30)
	now := skuInWindow
	f := &fakeForecast{}
	f.expected.Store(8.0)
	f.shadow.Store(modeStudyShadow)
	s := skuService(w.d, f, t, &now)
	var lastID string
	for day := 0; day < 2; day++ {
		pass, err := s.RunSKUForecastPass(context.Background())
		if err != nil || pass.Published != 1 || pass.ModeAdvised != 1 || pass.ModeApplied != 0 {
			t.Fatalf("day %d: %+v %v", day, pass, err)
		}
		_, item := onlyStockMode(t, s)
		if item.ID == lastID || !item.ForecastQuota || item.Reason != StockModeReasonRule || item.Expected == nil || item.Dispersion == nil {
			t.Fatalf("day %d: %+v", day, item)
		}
		var weights []float64
		for _, c := range item.Channels {
			weights = append(weights, c.Share)
		}
		want := AdviseForecastStockMode(StockModeInput{Stock: item.Stock, Mu: *item.Expected, Alpha: *item.Dispersion, Weights: weights,
			DelaySecs: item.DelaySeconds, Coefficient: item.Coefficient, PreviousSplit: item.PreviousSplit})
		if want.Mode != item.RecommendedMode || item.Gap == nil || *item.Gap != want.Gap {
			t.Fatal(day, item, want)
		}
		for i, c := range item.Channels {
			if c.QuotaIfSplit == nil || *c.QuotaIfSplit != want.Quota[i] {
				t.Fatal(day, c, want)
			}
		}
		lastID = item.ID
		now = now.Add(24 * time.Hour)
	}
}
