//go:build integration

package ai

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt in with the URL of a test forecast container. Only synthetic sales from the
// isolated schema leave this test. No channel writer or auto mode is installed.
func TestStockModeReleaseWithPython(t *testing.T) {
	url := os.Getenv("AI01_TEST_FORECAST_URL")
	if url == "" {
		t.Skip("set AI01_TEST_FORECAST_URL to the test forecasting service")
	}
	t.Setenv("AI_LOCAL_URL", url)
	w := newSKUWorld(t, 30)
	s := NewService(w.d.Pool, NewLocalProviderFromEnv(), 30*time.Second)
	s.now = func() time.Time { return skuInWindow }
	ctx := context.Background()
	pass, err := s.RunSKUForecastPass(ctx)
	if err != nil || pass.Published != 1 || pass.ModeAdvised != 1 || pass.ModeApplied != 0 {
		t.Fatalf("unexpected morning pass %+v: %v", pass, err)
	}
	period, err := s.ListSKUForecasts(ctx, "", 10, 0)
	if err != nil || len(period.Items) != 1 {
		t.Fatalf("published forecasts %+v: %v", period, err)
	}
	published := period.Items[0].SKUForecastResult
	report, advice := onlyStockMode(t, s)
	if published == nil || !isStockModeRelease(published) || published.FallbackReason != "" ||
		published.RequestedMethod != SKUForecastLGBM || published.ModelVersion != "hm_x22_last_walk_f0" {
		t.Fatalf("unexpected published model %+v", published)
	}
	if report.Setting.Selected != StockModeSuggest || advice.Reason != StockModeReasonRule ||
		advice.Coefficient != 5 || advice.ForecastSource != published.Method || advice.Expected == nil ||
		*advice.Expected != published.Expected || advice.SKUForecastTrace != published.SKUForecastTrace {
		t.Fatalf("advice does not match the published forecast: %+v", advice)
	}
	t.Logf("published=%s stock=%s version=%s k=%g mode=%s", published.Method, advice.ForecastSource,
		advice.ModelVersion, advice.Coefficient, advice.RecommendedMode)
}
