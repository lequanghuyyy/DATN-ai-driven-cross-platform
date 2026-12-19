//go:build integration

package ai

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func adminUser(t *testing.T, d *testdb.Database) string {
	t.Helper()
	var id string
	err := d.Pool.QueryRow(context.Background(), `
INSERT INTO users (email, password_hash, role) VALUES ('admin@example.test', repeat('x', 64), 'ADMIN') RETURNING id::text`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func featureByKey(t *testing.T, s Settings, key string) FeatureSetting {
	t.Helper()
	for _, f := range s.Features {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("feature %q missing from %+v", key, s)
	return FeatureSetting{}
}

func TestSettingsStartAtTheDefaultsAndSaysSo(t *testing.T) {
	d := fixture(t)
	settings, err := service(d, nil).Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{FeatureDemandForecast: ForecastAuto, FeatureDailySKUForecast: SKUForecastPoisson, FeatureAllocation: AllocationFixed, FeatureSyncMonitor: MonitorIsolationForest, FeatureBuffer: BufferOff,
		FeatureStockMode: StockModeSuggest}
	if len(settings.Features) != len(want) {
		t.Fatalf("features = %d, want %d", len(settings.Features), len(want))
	}
	for key, option := range want {
		f := featureByKey(t, settings, key)
		if f.Selected != option || f.Default != option || f.Saved || len(f.Options) < 2 || f.UpdatedAt != nil {
			t.Fatalf("%s = %+v; nobody chose, so it must report its default and saved=false", key, f)
		}
	}
	// Nothing is configured here, so the features that need Python/the monitor say they are not ready and why.
	if f := featureByKey(t, settings, FeatureDemandForecast); f.Ready || f.Reason != "no_ai_provider_configured" {
		t.Fatalf("forecast with no provider must not claim to be ready: %+v", f)
	}
	if f := featureByKey(t, settings, FeatureSyncMonitor); f.Ready || f.Reason != "no_sync_monitor_configured" {
		t.Fatalf("iforest monitor with no service must not claim to be ready: %+v", f)
	}
	if f := featureByKey(t, settings, FeatureStockMode); f.Ready || f.Reason != "needs_local_forecast_service" {
		t.Fatalf("stock mode advice reads the 24-hour forecast and must not claim to be ready without it: %+v", f)
	}
	if f := featureByKey(t, settings, FeatureAllocation); !f.Ready {
		t.Fatalf("allocation needs only the database and must be ready: %+v", f)
	}
}

func TestSavingAChoiceRoundTripsAndWritesHistory(t *testing.T) {
	d := fixture(t)
	admin := adminUser(t, d)
	s := service(d, nil)
	ctx := context.Background()
	saved, err := s.SetSelection(ctx, FeatureAllocation, AllocationRecentShare, nil, admin)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Selected != AllocationRecentShare || !saved.Saved || saved.UpdatedBy != admin || saved.UpdatedAt == nil {
		t.Fatalf("saved = %+v", saved)
	}
	if _, err := s.SetSelection(ctx, FeatureAllocation, AllocationRecencyWeights, nil, admin); err != nil {
		t.Fatal(err)
	}
	read, _ := s.Settings(ctx)
	if f := featureByKey(t, read, FeatureAllocation); f.Selected != AllocationRecencyWeights {
		t.Fatalf("second choice not saved: %+v", f)
	}
	events, err := s.SettingHistory(ctx, FeatureAllocation, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Selected != AllocationRecencyWeights || events[0].Previous != AllocationRecentShare ||
		events[1].Selected != AllocationRecentShare || events[1].Previous != AllocationFixed || events[1].By != admin || events[1].ByEmail != "admin@example.test" {
		t.Fatalf("history = %+v; newest first, the first change replaces the default", events)
	}
	if other, _ := s.SettingHistory(ctx, FeatureBuffer, 10); len(other) != 0 {
		t.Fatalf("history leaked across features: %+v", other)
	}
	if _, err := s.SettingHistory(ctx, "nonsense", 10); !errors.Is(err, ErrUnknownFeature) {
		t.Fatalf("unknown feature in history = %v", err)
	}
}

func TestBadChoicesAreRefusedAndChangeNothing(t *testing.T) {
	d := fixture(t)
	s := service(d, nil)
	ctx := context.Background()
	cases := []struct {
		name    string
		feature string
		option  string
		params  map[string]any
		want    error
	}{
		{"unknown feature", "telepathy", "x", nil, ErrUnknownFeature},
		{"unknown option", FeatureAllocation, "clairvoyant", nil, ErrUnknownOption},
		{"option of another feature", FeatureAllocation, BufferDynamic, nil, ErrUnknownOption},
		{"an evaluated-and-rejected policy is not a choice", FeatureAllocation, AllocationForecastRisk, nil, ErrUnknownOption},
		{"ses needs the local forecast service", FeatureDemandForecast, ForecastSES, nil, ErrOptionUnavailable},
		{"iforest needs the monitor", FeatureSyncMonitor, MonitorIsolationForest, nil, ErrOptionUnavailable},
		{"penalty below range", FeatureBuffer, BufferDynamic, map[string]any{BufferParamPenaltyRatio: 0.5}, ErrBadParams},
		{"penalty above range", FeatureBuffer, BufferDynamic, map[string]any{BufferParamPenaltyRatio: 5000.0}, ErrBadParams},
		{"penalty not a number", FeatureBuffer, BufferDynamic, map[string]any{BufferParamPenaltyRatio: "high"}, ErrBadParams},
		{"unknown parameter", FeatureBuffer, BufferDynamic, map[string]any{"colour": 1.0}, ErrBadParams},
		{"parameter on an option that has none", FeatureBuffer, BufferOff, map[string]any{BufferParamPenaltyRatio: 30.0}, ErrBadParams},
	}
	for _, c := range cases {
		if _, err := s.SetSelection(ctx, c.feature, c.option, c.params, ""); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	if n := count(t, d, `SELECT count(*) FROM ai_feature_settings`); n != 0 {
		t.Fatalf("%d rows saved by refused requests", n)
	}
	if n := count(t, d, `SELECT count(*) FROM ai_feature_setting_events`); n != 0 {
		t.Fatalf("%d history rows written by refused requests", n)
	}
}

func TestASavedOptionThisBuildDoesNotKnowIsReadAsTheDefault(t *testing.T) {
	d := fixture(t)
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO ai_feature_settings (feature, selected) VALUES ('allocation', 'from_the_future')`); err != nil {
		t.Fatal(err)
	}
	s := service(d, nil)
	read, _ := s.Settings(context.Background())
	if f := featureByKey(t, read, FeatureAllocation); f.Selected != AllocationFixed || f.Saved {
		t.Fatalf("an unknown saved option must read as the default: %+v", f)
	}
	if option, _ := s.selection(context.Background(), FeatureAllocation); option != AllocationFixed {
		t.Fatalf("selection() = %q", option)
	}
}

func TestTheSelectedForecastMethodReachesTheProviderAndTheAudit(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 30; i++ {
		sell(t, d, i, 2, "delivered")
	}
	provider := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "octoflow-shop-forecast"},
		result: SeriesResult{Forecasts: []Forecast{goodForecast(14)}, ModelVersion: "v"}}
	s := service(d, provider)
	ctx := context.Background()

	auto, err := s.Recommend(ctx, Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if provider.method != ForecastAuto || auto.RequestedMethod != ForecastAuto {
		t.Fatalf("default must be auto, provider saw %q, response says %q", provider.method, auto.RequestedMethod)
	}
	if _, err := s.SetSelection(ctx, FeatureDemandForecast, ForecastNaive, nil, ""); err != nil {
		t.Fatal(err)
	}
	naive, err := s.Recommend(ctx, Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if provider.method != ForecastNaive || naive.RequestedMethod != ForecastNaive {
		t.Fatalf("provider saw %q, response says %q; want naive", provider.method, naive.RequestedMethod)
	}
	if n := count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE id=$1::uuid AND requested_option='naive'`, naive.RunID); n != 1 {
		t.Fatalf("the audit run must record requested_option=naive")
	}
	if n := count(t, d, `SELECT count(*) FROM ai_forecast_runs WHERE id=$1::uuid AND requested_option='auto'`, auto.RunID); n != 1 {
		t.Fatalf("the first run must record requested_option=auto")
	}
}

func TestAHostedProviderIsNotAskedForAMethodItCannotRun(t *testing.T) {
	d := fixture(t)
	hosted := &stubProvider{name: "openai-compatible", model: "gpt", reply: []Forecast{goodForecast(5)}}
	// The API refuses to save this combination; a row can still exist (a provider swapped after the choice), and
	// then the answer must be "not ready", not a hosted forecast mislabelled as the selected method.
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO ai_feature_settings (feature, selected) VALUES ('demand_forecast', 'ses')`); err != nil {
		t.Fatal(err)
	}
	result, err := service(d, hosted).Recommend(context.Background(), Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if result.Ready || result.Reason != "selected_method_not_supported_by_provider" || hosted.calls != 0 || len(result.Forecasts) != 0 {
		t.Fatalf("ready=%v reason=%q forecasts=%d, provider calls = %d", result.Ready, result.Reason, len(result.Forecasts), hosted.calls)
	}
	if len(result.Observations) == 0 {
		t.Fatal("the observed history must still be returned")
	}
}

// slowChannel gives a channel `n` delivered updates with the given latency, all within the last day.
func slowChannel(t *testing.T, d *testdb.Database, code string, n int, latencyMs int) string {
	t.Helper()
	id := channel(t, d, code)
	for i := 0; i < n; i++ {
		delivered(t, d, id, 30+float64(i), "succeeded", latencyMs)
	}
	return id
}

func TestDynamicBufferUsesTheMeasuredDelayAndOffStaysOff(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 30; i++ {
		sell(t, d, i, 4, "delivered")
	}
	slowChannel(t, d, "slow-shop", 30, 2*3600*1000)   // p95 = 2 hours
	slowChannel(t, d, "fast-shop", 30, 5*1000)        // p95 = 5 seconds
	slowChannel(t, d, "thin-shop", 3, 9*3600*1000*10) // absurd, but only 3 samples: must be ignored
	provider := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"},
		result: SeriesResult{Forecasts: []Forecast{goodForecast(120)}, ModelVersion: "v"}}
	s := service(d, provider)
	ctx := context.Background()

	off, err := s.Recommend(ctx, Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	if b := off.Forecasts[0].Buffer; b == nil || b.Source != "disabled" || b.Units != 0 || b.DelaySource != "off" {
		t.Fatalf("with the buffer off the suggestion must say so: %+v", b)
	}

	if _, err := s.SetSelection(ctx, FeatureBuffer, BufferDynamic, map[string]any{BufferParamPenaltyRatio: 30.0}, ""); err != nil {
		t.Fatal(err)
	}
	on, err := s.Recommend(ctx, Filter{Horizon: 7})
	if err != nil {
		t.Fatal(err)
	}
	b := on.Forecasts[0].Buffer
	if b == nil || b.Source != "dynamic" || b.Units <= 0 || b.DelaySource != "measured:slow-shop" || b.DelaySeconds < 7000 || b.DelaySeconds > 7400 {
		t.Fatalf("dynamic buffer = %+v; want the 2-hour channel's p95 and a positive suggestion", b)
	}

	if _, err := s.SetSelection(ctx, FeatureBuffer, BufferDynamic, map[string]any{BufferParamPenaltyRatio: 3.0}, ""); err != nil {
		t.Fatal(err)
	}
	cheap, _ := s.Recommend(ctx, Filter{Horizon: 7})
	if b := cheap.Forecasts[0].Buffer; b.Source != "disabled" || b.Units != 0 {
		t.Fatalf("EX03 still applies: a low oversell penalty must keep the buffer at 0, got %+v", b)
	}
}

func TestDynamicBufferWithNothingMeasuredFallsBackToTheConfiguredDelayAndSaysSo(t *testing.T) {
	d := fixture(t)
	for i := 1; i <= 30; i++ {
		sell(t, d, i, 4, "delivered")
	}
	provider := &historyStub{stubProvider: stubProvider{name: "octoflow-local", model: "m"},
		result: SeriesResult{Forecasts: []Forecast{goodForecast(120)}, ModelVersion: "v"}}
	s := service(d, provider)
	ctx := context.Background()
	if _, err := s.SetSelection(ctx, FeatureBuffer, BufferDynamic, map[string]any{BufferParamPenaltyRatio: 30.0}, ""); err != nil {
		t.Fatal(err)
	}
	none, _ := s.Recommend(ctx, Filter{Horizon: 7})
	if b := none.Forecasts[0].Buffer; b.Source != "disabled" || b.DelaySource != "none" {
		t.Fatalf("no measurement and no configured delay: want disabled/none, got %+v", b)
	}
	cfg := DefaultBufferConfig()
	cfg.SyncDelay = 2 * time.Hour
	configured, _ := s.WithBuffer(cfg).Recommend(ctx, Filter{Horizon: 7})
	if b := configured.Forecasts[0].Buffer; b.Source != "dynamic" || b.DelaySource != "configured" || b.Units <= 0 {
		t.Fatalf("want the configured fallback, labelled as such: %+v", b)
	}
}

func TestChannelProfilesMeasureOnlyWhatThereIsEvidenceFor(t *testing.T) {
	d := fixture(t)
	slowChannel(t, d, "steady", 40, 2000)
	thin := channel(t, d, "thin")
	for i := 0; i < 3; i++ {
		delivered(t, d, thin, float64(10+i), "succeeded", 900)
	}
	flaky := channel(t, d, "flaky")
	for i := 0; i < 20; i++ {
		delivered(t, d, flaky, float64(5+i), "succeeded", 1000)
	}
	for i := 0; i < 5; i++ {
		delivered(t, d, flaky, float64(40+i), "failed", 0)
	}
	channel(t, d, "silent")
	profiles, err := service(d, nil).ChannelProfiles(context.Background(), 7*24*time.Hour, flowNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := profiles["silent"]; has {
		t.Fatal("a channel that delivered nothing must be absent, not zero")
	}
	steady := profiles["steady"]
	if !steady.Measured() || steady.Attempts != 40 || *steady.LatencyP95Ms < 1999 || *steady.LatencyP95Ms > 2001 || steady.FailRate != 0 {
		t.Fatalf("steady = %+v", steady)
	}
	if p := profiles["thin"]; p.Measured() || p.LatencyP95Ms != nil || p.Attempts != 3 {
		t.Fatalf("three samples must not produce a latency: %+v", p)
	}
	if p := profiles["flaky"]; p.Attempts != 25 || p.Failed != 5 || p.FailRate != 0.2 || !p.Measured() {
		t.Fatalf("flaky = %+v; failed attempts count as failures but never as latency", p)
	}
}

func TestTheChannelProfileMonitorNeedsNoPythonAndFlagsFailingChannels(t *testing.T) {
	d := fixture(t)
	slowChannel(t, d, "healthy", 40, 1500)
	broken := channel(t, d, "broken")
	for i := 0; i < 10; i++ {
		delivered(t, d, broken, float64(1+2*i), "failed", 0)
	}
	channel(t, d, "silent")
	s := service(d, nil)
	ctx := context.Background()
	if _, err := s.SetSelection(ctx, FeatureSyncMonitor, MonitorChannelProfile, nil, ""); err != nil {
		t.Fatalf("channel_profile needs only the database, got %v", err)
	}
	report, err := s.SyncHealth(ctx, 30, "")
	if err != nil {
		t.Fatal(err)
	}
	if !report.Ready || report.Method != MonitorChannelProfile || report.Model != "octoflow-channel-profile" || report.Simulated {
		t.Fatalf("report = %+v", report)
	}
	status := map[string]ChannelHealth{}
	for _, c := range report.Channels {
		status[c.Code] = c
	}
	if status["broken"].Status != "alarm" || !hasString(status["broken"].Reasons, "fail_rate_high") || status["broken"].Profile == nil {
		t.Fatalf("broken = %+v", status["broken"])
	}
	if status["healthy"].Status != "ok" && status["healthy"].Status != "idle" {
		t.Fatalf("a healthy channel must not alarm: %+v", status["healthy"])
	}
	if status["silent"].Status != "idle" {
		t.Fatalf("a channel with no attempts is idle, not ok: %+v", status["silent"])
	}
	one, err := s.SyncHealth(ctx, 30, "broken")
	if err != nil || len(one.Channels) != 1 || one.Channels[0].Code != "broken" {
		t.Fatalf("channel filter: %v %+v", err, one)
	}
}
