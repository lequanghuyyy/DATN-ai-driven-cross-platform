//go:build integration

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// modeStudyShadow is what a forecast service with the study's models returns beside the published number.
var modeStudyShadow = SKUForecastShadow{
	Mean7:   &SKUForecastDist{Expected: 7, Distribution: "poisson"},
	Mean7NB: &SKUForecastDist{Expected: 7, Distribution: "nb2", Dispersion: 0.43},
	LgbmNB:  &SKUForecastDist{Expected: 6.4, Distribution: "nb2", Dispersion: 0.31},
}

func onlyStockMode(t *testing.T, s *Service) (StockModeReport, StockModeItem) {
	t.Helper()
	report, err := s.ListStockModes(context.Background(), "", stockModeMaxListed, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Items) != 1 {
		t.Fatalf("stock mode items = %d, want the one SKU of this test: %+v", len(report.Items), report.Items)
	}
	return report, report.Items[0]
}

// Advice is computed once per period by the morning pass, stored with its figures, and changes nothing by itself.
func TestStockModeAdviceIsStoredOncePerPeriodAndChangesNothing(t *testing.T) {
	w := newSKUWorld(t, 30) // 100 units; Lazada sells 6 a day, Shopify 1; each listing holds a part of 3
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	fc.shadow.Store(modeStudyShadow)
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()
	before := balances(t, w.d)
	plans, targets := count(t, w.d, `SELECT count(*) FROM allocation_plans`), count(t, w.d, `SELECT count(*) FROM channel_listings WHERE target_quantity IS NOT NULL`)

	pass, err := s.RunSKUForecastPass(ctx)
	if err != nil || pass.Published != 1 || pass.ModeAdvised != 1 || pass.ModeApplied != 0 || pass.ModeFailed != 0 {
		t.Fatalf("first pass: %+v %v", pass, err)
	}
	report, item := onlyStockMode(t, s)
	if report.Setting.Selected != StockModeSuggest || report.Setting.Coefficient != 20 || report.Setting.DelaySeconds != 300 || report.Setting.CanApply {
		t.Fatalf("setting = %+v, want the suggest default and no way to apply without an allocation engine", report.Setting)
	}
	if !report.Current || report.Date != "2026-10-26" || report.Advisory == "" {
		t.Fatalf("period = %+v", report)
	}
	// 100 units against about 6 a day: nothing can run out, so every channel may show the whole stock.
	if item.SKU != allocSKU || item.CurrentMode != StockModeSplit || item.RecommendedMode != StockModeShared || item.Reason != StockModeReasonRule || item.Status != "suggested" {
		t.Fatalf("advice = %+v", item)
	}
	if item.Stock != 100 || item.ForecastSource != "lgbm_nb" || item.Expected == nil || *item.Expected != 6.4 || *item.Dispersion != 0.31 || item.DelaySeconds != 300 || item.CatchUp {
		t.Fatalf("stored figures = %+v", item.StockModeDetail)
	}
	if len(item.Channels) != 2 || item.Channels[0].QuotaNow != 3 || item.Channels[0].QuotaIfSplit == nil || *item.Channels[0].QuotaIfSplit+*item.Channels[1].QuotaIfSplit != 100 {
		t.Fatalf("channels = %+v", item.Channels)
	}
	if report.Summary != (StockModeSummary{Total: 1, SplitNow: 1, ToShared: 1}) {
		t.Fatalf("summary = %+v", report.Summary)
	}
	untouched(t, w.d, before, plans, targets)

	// A second pass, even after the stock collapsed, leaves the advice of this period exactly as first shown.
	setStock(t, w.d, 2)
	if pass, err := s.RunSKUForecastPass(ctx); err != nil || pass.ModeAdvised != 0 {
		t.Fatalf("second pass: %+v %v", pass, err)
	}
	if _, again := onlyStockMode(t, s); again.Stock != 100 || again.RecommendedMode != StockModeShared || again.ID != item.ID {
		t.Fatalf("advice changed inside its period: %+v", again)
	}
	// Applying needs an allocation engine; without one the advice stays advice.
	if _, err := s.ApplyStockMode(ctx, w.variant, "", stockModeAppliedBySeller); !errors.Is(err, ErrStockModeUnavailable) {
		t.Fatalf("apply without an engine: %v", err)
	}
	if _, err := s.ApplyAllStockModes(ctx, ""); !errors.Is(err, ErrStockModeUnavailable) {
		t.Fatalf("apply all without an engine: %v", err)
	}

	// "Tính lại" reads the stock as it is now. With two units left and a 60-minute delay the rule keeps the stock split,
	// and since each listing still holds the old part of 3, today's parts (one each) are a resplit to apply.
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeSuggest, map[string]any{StockModeParamDelay: 3600.0}, ""); err != nil {
		t.Fatal(err)
	}
	refreshed, err := s.RefreshStockModes(ctx)
	if err != nil || len(refreshed.Items) != 1 {
		t.Fatalf("refresh: %+v %v", refreshed, err)
	}
	if got := refreshed.Items[0]; got.Stock != 2 || got.RecommendedMode != StockModeSplit || got.Status != "suggested" || !got.Resplit || got.DelaySeconds != 3600 || got.ID != item.ID {
		t.Fatalf("recomputed advice = %+v", got)
	}
	if refreshed.Summary != (StockModeSummary{Total: 1, SplitNow: 1, Resplit: 1}) || refreshed.Setting.DelaySeconds != 3600 {
		t.Fatalf("summary after refresh = %+v, setting %+v", refreshed.Summary, refreshed.Setting)
	}
	if n := count(t, w.d, `SELECT count(*) FROM allocation_plans`); n != plans {
		t.Fatalf("recomputing advice created %d allocation plans", n-plans)
	}

	// Yesterday's advice stays readable; a day without advice is empty, not an error.
	now = now.Add(24 * time.Hour)
	if past, err := s.ListStockModes(ctx, "2026-10-26", 10, 0); err != nil || len(past.Items) != 1 || past.Current || past.NextDate != "2026-10-27" {
		t.Fatalf("yesterday: %+v %v", past, err)
	}
	if today, err := s.ListStockModes(ctx, "", 10, 0); err != nil || len(today.Items) != 0 || !today.Current {
		t.Fatalf("a period with no pass yet: %+v %v", today, err)
	}
	if _, err := s.ListStockModes(ctx, "", 0, 0); !errors.Is(err, ErrValidation) {
		t.Fatalf("limit 0: %v", err)
	}
}

// Without the study's models the rule still runs on the 7-day mean; switched off, it does not run at all.
func TestStockModeAdviceFallsBackAndCanBeSwitchedOff(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0) // an old forecast service: one number, no spread
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	_, item := onlyStockMode(t, s)
	if item.ForecastSource != "mean7" || item.Expected == nil || *item.Expected != 8 || item.Dispersion == nil || !(*item.Dispersion > 0) || item.RecommendedMode != StockModeShared {
		t.Fatalf("advice from an old forecast service = %+v", item)
	}

	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeOff, nil, ""); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	if pass, err := s.RunSKUForecastPass(ctx); err != nil || pass.Published != 1 || pass.ModeAdvised != 0 {
		t.Fatalf("pass with the feature off: %+v %v", pass, err)
	}
	if report, err := s.ListStockModes(ctx, "", 10, 0); err != nil || len(report.Items) != 0 || report.Setting.Selected != StockModeOff {
		t.Fatalf("list with the feature off: %+v %v", report, err)
	}
	if _, err := s.RefreshStockModes(ctx); !errors.Is(err, ErrStockModeOff) {
		t.Fatalf("refresh with the feature off: %v", err)
	}
	if _, err := s.ApplyStockMode(ctx, w.variant, "", stockModeAppliedBySeller); !errors.Is(err, ErrStockModeNotFound) {
		t.Fatalf("apply with no advice in the period: %v", err)
	}
}

func TestStockModeSettingsSayWhatThisDeploymentCanRun(t *testing.T) {
	w := newSKUWorld(t, 30)
	now := skuInWindow
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	s := skuService(w.d, fc, t, &now)
	ctx := context.Background()

	mode := featureByKey(t, mustSettings(t, s), FeatureStockMode)
	if mode.Selected != StockModeSuggest || !mode.Ready || len(mode.Options) != 3 {
		t.Fatalf("stock mode setting = %+v", mode)
	}
	for _, option := range mode.Options {
		wantAvailable := option.Key != StockModeAuto // no allocation engine is wired in this test
		if option.Available != wantAvailable || (option.Key == StockModeAuto && option.Reason != "no_allocation_engine") {
			t.Fatalf("option %+v", option)
		}
	}
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeAuto, nil, ""); !errors.Is(err, ErrOptionUnavailable) {
		t.Fatalf("auto without an allocation engine was saved: %v", err)
	}
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeSuggest, map[string]any{StockModeParamCoefficient: 0.0}, ""); !errors.Is(err, ErrBadParams) {
		t.Fatalf("coefficient 0 was saved: %v", err)
	}
	s.WithStockModeApplier(func(context.Context, string, []string, string, map[string]int64, string) (string, error) {
		return "", errors.New("unused")
	})
	saved, err := s.SetSelection(ctx, FeatureStockMode, StockModeAuto, map[string]any{StockModeParamCoefficient: 40.0}, "")
	if err != nil || saved.Selected != StockModeAuto || !saved.Ready || saved.Params[StockModeParamCoefficient] != 40.0 {
		t.Fatalf("auto with an engine: %+v %v", saved, err)
	}

	// LightGBM is offered only when the forecast service says the model file is loaded.
	lgbm := func() OptionView {
		for _, option := range featureByKey(t, mustSettings(t, s), FeatureDailySKUForecast).Options {
			if option.Key == SKUForecastLGBM {
				return option
			}
		}
		t.Fatal("the daily forecast has no LightGBM option")
		return OptionView{}
	}
	if option := lgbm(); option.Available || option.Reason != "lgbm_model_not_installed" {
		t.Fatalf("LightGBM without the model file: %+v", option)
	}
	if _, err := s.SetSelection(ctx, FeatureDailySKUForecast, SKUForecastLGBM, nil, ""); !errors.Is(err, ErrOptionUnavailable) {
		t.Fatalf("LightGBM was saved without its model: %v", err)
	}
	fc.health.Store(`{"status":"ok","methods":["auto","ses","naive"],"sku24h_methods":["mean7","poisson","lgbm_nb"]}`)
	if option := lgbm(); !option.Available {
		t.Fatalf("LightGBM with the model loaded: %+v", option)
	}
	if _, err := s.SetSelection(ctx, FeatureDailySKUForecast, SKUForecastLGBM, nil, ""); err != nil {
		t.Fatal(err)
	}
	// The 7-30 day forecast must not read the 24-hour list as its own: "lstm" is still not loaded.
	for _, option := range featureByKey(t, mustSettings(t, s), FeatureDemandForecast).Options {
		if option.Key == ForecastLSTM && option.Available {
			t.Fatal("the 24-hour model list made the LSTM look available")
		}
	}
}

// modeEngine is the real allocation preview and orchestrator over fake marketplaces, wired the way the server does.
type modeEngine struct {
	w        skuWorld
	fake     *fakeChannels
	orch     *syncing.AllocationOrchestrator
	listings map[string]string // channel code -> listing id
	service  *Service
	now      *time.Time
}

func newModeEngine(t *testing.T, stock int) *modeEngine {
	t.Helper()
	ctx := context.Background()
	d := fixture(t)
	e := &modeEngine{w: skuWorld{d: d, variant: setStock(t, d, stock)}, fake: newFakeChannels(), listings: map[string]string{}}
	for _, code := range []string{"shopify", "woocommerce"} {
		id := channel(t, d, code)
		if _, err := d.Pool.Exec(ctx, `INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, allocation_state)
SELECT $1::uuid, $2::uuid, sku, true, 'participating' FROM product_variants WHERE id=$2::uuid`, id, e.w.variant); err != nil {
			t.Fatal(err)
		}
		var listing string
		if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid`, id).Scan(&listing); err != nil {
			t.Fatal(err)
		}
		e.listings[code], e.fake.code[id] = listing, code
		makeExecutable(t, e.w, code, listing)
	}
	// Shopify sells six a day, WooCommerce one.
	for day := 1; day <= 30; day++ {
		sellOn(t, d, "shopify", day, 6)
		sellOn(t, d, "woocommerce", day, 1)
	}
	// Today each listing holds its own part of three units, in sync with the Core.
	if _, err := d.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=3, target_at=clock_timestamp(),
  target_version=(SELECT version FROM inventory_balances WHERE variant_id=$1::uuid), reported_quantity=3, reported_at=clock_timestamp(),
  pushed_version=(SELECT version FROM inventory_balances WHERE variant_id=$1::uuid) WHERE variant_id=$1::uuid`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	for _, listing := range e.listings {
		e.fake.qty[listing], e.fake.rev[listing] = 3, [2]int64{0, 0}
	}
	router := syncing.NewAdapterRouter(d.Pool, e.fake, e.fake, nil)
	resync := syncing.NewInventoryResyncService(d.Pool, router).WithAllocationReader(router)
	e.orch = syncing.NewAllocationOrchestrator(d.Pool, router, router, nil, nil)
	now := skuInWindow
	e.now = &now
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	fc.shadow.Store(modeStudyShadow)
	e.service = skuService(d, fc, t, e.now)
	// The same steps as cmd/server: preview with the real checks, then start the plan on the orchestrator.
	e.service.WithStockModeApplier(func(ctx context.Context, variantID string, listingIDs []string, mode string, weights map[string]int64, actor string) (string, error) {
		plan, err := resync.PreviewAllocation(ctx, syncing.AllocationPreviewRequest{VariantID: variantID, ListingIDs: listingIDs,
			StockMode: mode, Weights: weights, ActorUserID: actor, Interactive: true})
		switch {
		case errors.Is(err, syncing.ErrAllocationPlanConflict), errors.Is(err, syncing.ErrValidation):
			return "", ErrSKUStale
		case err != nil:
			return "", err
		case !plan.CanExecute:
			t.Logf("plan issues: %v", plan.Issues)
			return "", ErrStockModeBlocked
		}
		if _, err := e.orch.StartAllocation(ctx, plan.ID); err != nil {
			return "", err
		}
		return plan.ID, nil
	})
	return e
}

// finish steps the orchestrator until the plan completes.
func (e *modeEngine) finish(t *testing.T, planID string) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 60; i++ {
		if _, err := e.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
		execution, err := e.orch.GetAllocationExecution(ctx, planID)
		if err != nil {
			t.Fatal(err)
		}
		if execution.Status == "completed" {
			return
		}
	}
	t.Fatalf("plan %s did not complete", planID)
}

func (e *modeEngine) shown() (shopify, woocommerce int64) {
	return e.fake.get(e.listings["shopify"]), e.fake.get(e.listings["woocommerce"])
}

func (e *modeEngine) engineMode(t *testing.T) string {
	t.Helper()
	var mode string
	if err := e.w.d.Pool.QueryRow(context.Background(), `SELECT stock_mode FROM variant_allocation_state WHERE variant_id=$1::uuid`, e.w.variant).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	return mode
}

// The whole feature on the real engine: advice -> apply -> every channel shows the full stock; next morning the stock
// is nearly gone and the sync is slow -> advice -> apply -> each channel holds its own unit again.
func TestStockModeAdviceIsAppliedThroughTheRealAllocationEngine(t *testing.T) {
	e := newModeEngine(t, 100)
	s, ctx := e.service, context.Background()

	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	report, advice := onlyStockMode(t, s)
	if advice.RecommendedMode != StockModeShared || advice.Status != "suggested" || !report.Setting.CanApply {
		t.Fatalf("advice = %+v, can apply = %t", advice, report.Setting.CanApply)
	}
	if a, b := e.shown(); a != 3 || b != 3 {
		t.Fatalf("reading the advice changed the channels to %d and %d", a, b)
	}

	applied, err := s.ApplyStockMode(ctx, e.w.variant, "", stockModeAppliedBySeller)
	if err != nil || applied.Status != "applying" || applied.PlanID == "" || applied.AppliedBy != stockModeAppliedBySeller || applied.AppliedAt == "" {
		t.Fatalf("apply: %+v %v", applied, err)
	}
	if _, err := s.ApplyStockMode(ctx, e.w.variant, "", stockModeAppliedBySeller); !errors.Is(err, ErrStockModeBusy) {
		t.Fatalf("a second apply while the plan runs: %v", err)
	}
	e.finish(t, applied.PlanID)
	if a, b := e.shown(); a != 100 || b != 100 {
		t.Fatalf("shared stock: the channels show %d and %d, want all 100 on both", a, b)
	}
	if mode := e.engineMode(t); mode != syncing.StockModeShared {
		t.Fatalf("engine stock mode = %q", mode)
	}
	report, advice = onlyStockMode(t, s)
	if advice.CurrentMode != StockModeShared || advice.Status != "in_effect" || advice.PlanStatus != "completed" || report.Summary.SharedNow != 1 || report.Summary.InEffect != 1 {
		t.Fatalf("after the plan: %+v, summary %+v", advice, report.Summary)
	}
	// Applying again is a no-op, and a shared SKU has no parts for AI-02 to move.
	plans := count(t, e.w.d, `SELECT count(*) FROM allocation_plans`)
	if again, err := s.ApplyStockMode(ctx, e.w.variant, "", stockModeAppliedBySeller); err != nil || again.Status != "in_effect" {
		t.Fatalf("apply when already in the advised mode: %+v %v", again, err)
	}
	if all, err := s.ApplyAllStockModes(ctx, ""); err != nil || all.Requested != 0 || len(all.Report.Items) != 1 {
		t.Fatalf("apply all with nothing to change: %+v %v", all, err)
	}
	if n := count(t, e.w.d, `SELECT count(*) FROM allocation_plans`); n != plans {
		t.Fatalf("a no-op apply created %d plans", n-plans)
	}
	transfer, err := s.ProposeSKUTransfer(ctx, e.w.variant, "")
	if err != nil || transfer.Decision.Action != "blocked" || transfer.Decision.Reason != SKUBlockSharedStock {
		t.Fatalf("quota transfer advice for a shared SKU: %+v %v", transfer.Decision, err)
	}

	// Next morning 98 units are gone. The engine's own Core sync lowers both channels to 2 first.
	var version int64
	if err := e.w.d.Pool.QueryRow(ctx, `UPDATE inventory_balances SET on_hand=2,version=version+1,updated_at=clock_timestamp() WHERE variant_id=$1::uuid RETURNING version`, e.w.variant).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.d.Pool.Exec(ctx, `INSERT INTO sync_events (variant_id,sku,operation,source,before,after,version,state)
		VALUES ($1::uuid,$2,'adjusted','adjust','{"on_hand":100,"reserved":0,"safety_buffer":0,"available_to_sell":100}'::jsonb,
			'{"on_hand":2,"reserved":0,"safety_buffer":0,"available_to_sell":2}'::jsonb,$3,'pending')`, e.w.variant, allocSKU, version); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		if _, err := e.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
		if a, b := e.shown(); a == 2 && b == 2 {
			break
		}
	}
	if a, b := e.shown(); a != 2 || b != 2 {
		t.Fatalf("after the stock fell to 2 the shared channels show %d and %d", a, b)
	}
	for i := 0; i < 10; i++ { // let the automatic plan finish its bookkeeping
		if _, err := e.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	*e.now = e.now.Add(24 * time.Hour)
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeSuggest, map[string]any{StockModeParamDelay: 3600.0}, ""); err != nil {
		t.Fatal(err)
	}
	if pass, err := s.RunSKUForecastPass(ctx); err != nil || pass.ModeAdvised != 1 {
		t.Fatalf("next morning's pass: %+v %v", pass, err)
	}
	_, advice = onlyStockMode(t, s)
	if advice.Stock != 2 || advice.CurrentMode != StockModeShared || advice.RecommendedMode != StockModeSplit || advice.Status != "suggested" || !(*advice.Gap > 0) {
		t.Fatalf("advice with 2 units and a 60-minute delay = %+v", advice)
	}
	all, err := s.ApplyAllStockModes(ctx, "")
	if err != nil || all.Requested != 1 || all.Submitted != 1 || len(all.Failed) != 0 {
		t.Fatalf("apply all: %+v %v", all, err)
	}
	e.finish(t, all.Report.Items[0].PlanID)
	if a, b := e.shown(); a != 1 || b != 1 {
		t.Fatalf("split stock: the channels show %d and %d, want one unit each (the parts the rule compared)", a, b)
	}
	if mode := e.engineMode(t); mode != syncing.StockModeSplit {
		t.Fatalf("engine stock mode = %q", mode)
	}
	if _, advice = onlyStockMode(t, s); advice.Status != "in_effect" || advice.CurrentMode != StockModeSplit {
		t.Fatalf("after the split plan: %+v", advice)
	}
}

// sell leaves what a real sale on one channel leaves: the channel's own count drops by itself, the Core loses the units,
// and an order-backed "sold" event names the channel (the same shape as the sync module's shared-stock tests).
func (e *modeEngine) sell(t *testing.T, code string, quantity int64, placed time.Time) {
	t.Helper()
	ctx := context.Background()
	listing := e.listings[code]
	e.fake.mu.Lock()
	e.fake.qty[listing] -= quantity
	e.fake.mu.Unlock()
	var channelID, orderID, reservation string
	var version, onHand int64
	if err := e.w.d.Pool.QueryRow(ctx, `SELECT channel_id::text FROM channel_listings WHERE id=$1::uuid`, listing).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	if err := e.w.d.Pool.QueryRow(ctx, `UPDATE inventory_balances SET on_hand=on_hand-$2,version=version+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid RETURNING version,on_hand`, e.w.variant, quantity).Scan(&version, &onHand); err != nil {
		t.Fatal(err)
	}
	if err := e.w.d.Pool.QueryRow(ctx, `INSERT INTO orders (reference,channel_code,status,item_count,total_minor,placed_at,updated_at)
		VALUES ('mode-sale-'||($1::bigint)::text,$2,'delivered',$3::int,$3::bigint*1000,$4,$4) RETURNING id::text`, version, code, quantity, placed).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := e.w.d.Pool.QueryRow(ctx, `INSERT INTO order_items (order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor,created_at)
		VALUES ($1::uuid,$2::uuid,gen_random_uuid(),$3,'sale',$4::int,1000,$5) RETURNING reservation_id::text`, orderID, e.w.variant, allocSKU, quantity, placed).Scan(&reservation); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.d.Pool.Exec(ctx, `INSERT INTO sync_events (variant_id,sku,channel_id,operation,source,correlation_id,before,after,version,state)
		VALUES ($1::uuid,$2,$3::uuid,'sold','orders',$4::uuid,
			jsonb_build_object('on_hand',$5::bigint+$6::bigint,'reserved',0,'safety_buffer',0,'available_to_sell',$5::bigint+$6::bigint),
			jsonb_build_object('on_hand',$5::bigint,'reserved',0,'safety_buffer',0,'available_to_sell',$5::bigint),$7,'pending')`,
		e.w.variant, allocSKU, channelID, reservation, onHand, quantity, version); err != nil {
		t.Fatal(err)
	}
}

// stepUntil runs the orchestrator until done, then a few more steps so an automatic plan finishes its bookkeeping.
func (e *modeEngine) stepUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 60 && !done(); i++ {
		if _, err := e.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !done() {
		a, b := e.shown()
		t.Fatalf("%s: the channels show %d and %d", what, a, b)
	}
	for i := 0; i < 10; i++ {
		if _, err := e.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func partsOf(t *testing.T, item StockModeItem) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, c := range item.Channels {
		if c.QuotaIfSplit == nil {
			t.Fatalf("no part for %s in %+v", c.Channel, item.Channels)
		}
		out[c.Channel] = *c.QuotaIfSplit
	}
	return out
}

// A SKU that is split and stays split gets today's parts every morning (AI-02). Without that, a channel that sold its
// part stays at zero until the next restock while the other channel still holds stock, and its buyers are turned away.
func TestStockModeResplitsSplitStockEveryMorning(t *testing.T) {
	e := newModeEngine(t, 8) // 8 units, but each listing still holds the old part of 3
	s, ctx := e.service, context.Background()
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeSuggest, map[string]any{StockModeParamDelay: 3600.0}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	report, advice := onlyStockMode(t, s)
	parts := partsOf(t, advice)
	if advice.CurrentMode != StockModeSplit || advice.RecommendedMode != StockModeSplit || !advice.Resplit || advice.Status != "suggested" {
		t.Fatalf("8 units, Shopify selling 6 a day, a 60-minute delay: %+v", advice)
	}
	if parts["shopify"]+parts["woocommerce"] != 8 || parts["shopify"] <= parts["woocommerce"] || parts["woocommerce"] < 1 {
		t.Fatalf("today's parts %v: want all 8, most of them on Shopify, at least one on WooCommerce", parts)
	}
	if report.Summary != (StockModeSummary{Total: 1, SplitNow: 1, Resplit: 1}) {
		t.Fatalf("summary = %+v", report.Summary)
	}
	t.Logf("day 1: 8 units held 3/3, today's parts %v (forecast %.2f)", parts, *advice.Expected)
	if a, b := e.shown(); a != 3 || b != 3 {
		t.Fatalf("reading the advice changed the channels to %d and %d", a, b)
	}

	// "Áp dụng tất cả" includes the resplit and the real engine pushes exactly today's parts.
	all, err := s.ApplyAllStockModes(ctx, "")
	if err != nil || all.Requested != 1 || all.Submitted != 1 || len(all.Failed) != 0 {
		t.Fatalf("apply all: %+v %v", all, err)
	}
	e.finish(t, all.Report.Items[0].PlanID)
	if a, b := e.shown(); a != parts["shopify"] || b != parts["woocommerce"] {
		t.Fatalf("after the resplit the channels show %d and %d, want today's parts %v", a, b, parts)
	}
	if mode := e.engineMode(t); mode != syncing.StockModeSplit {
		t.Fatalf("engine stock mode = %q", mode)
	}
	report, advice = onlyStockMode(t, s)
	if advice.Status != "in_effect" || advice.PlanStatus != "completed" || report.Summary != (StockModeSummary{Total: 1, SplitNow: 1, InEffect: 1}) {
		t.Fatalf("after the resplit plan: %+v, summary %+v", advice, report.Summary)
	}
	plans := count(t, e.w.d, `SELECT count(*) FROM allocation_plans`)
	if again, err := s.ApplyAllStockModes(ctx, ""); err != nil || again.Requested != 0 {
		t.Fatalf("a second apply all after the resplit: %+v %v", again, err)
	}
	if n := count(t, e.w.d, `SELECT count(*) FROM allocation_plans`); n != plans {
		t.Fatalf("a no-op apply created %d plans", n-plans)
	}

	// During the day Shopify sells its whole part through real orders. Split stock means only Shopify's part goes down.
	e.sell(t, "shopify", parts["shopify"], e.now.Add(3*time.Hour))
	e.stepUntil(t, "after Shopify sold its part", func() bool { a, b := e.shown(); return a == 0 && b == parts["woocommerce"] })

	// Next morning, in auto mode: the pass itself divides what is left again, so Shopify can sell again.
	*e.now = e.now.Add(24 * time.Hour)
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeAuto, map[string]any{StockModeParamDelay: 3600.0}, ""); err != nil {
		t.Fatal(err)
	}
	pass, err := s.RunSKUForecastPass(ctx)
	if err != nil || pass.ModeAdvised != 1 || pass.ModeApplied != 1 || pass.ModeFailed != 0 {
		t.Fatalf("next morning's auto pass: %+v %v", pass, err)
	}
	_, advice = onlyStockMode(t, s)
	next := partsOf(t, advice)
	if advice.Stock != parts["woocommerce"] || !advice.Resplit || advice.Status != "applying" || advice.AppliedBy != stockModeAppliedByAuto {
		t.Fatalf("next morning's advice = %+v", advice)
	}
	for _, c := range advice.Channels {
		if c.Channel == "shopify" && c.QuotaNow != 0 {
			t.Fatalf("Shopify held %d this morning, want 0", c.QuotaNow)
		}
	}
	if next["shopify"] < 1 || next["shopify"]+next["woocommerce"] != parts["woocommerce"] {
		t.Fatalf("next morning's parts %v of %d units: want Shopify back on sale", next, parts["woocommerce"])
	}
	t.Logf("day 2: %d units held 0/%d, today's parts %v", advice.Stock, parts["woocommerce"], next)
	e.finish(t, advice.PlanID)
	if a, b := e.shown(); a != next["shopify"] || b != next["woocommerce"] {
		t.Fatalf("after the morning resplit the channels show %d and %d, want %v", a, b, next)
	}
	if pass, err := s.RunSKUForecastPass(ctx); err != nil || pass.ModeApplied != 0 {
		t.Fatalf("a later pass in the same period: %+v %v", pass, err)
	}
}

// The AI's online budget must be the allocation engine's: a dedicated POS keeps what it has not sold yet, not the quota
// it was given, and stock the seller withdrew is not a part to divide. Otherwise the parts the AI shows never match
// what a plan pushes, and a split SKU would be divided again every morning.
func TestStockModeBudgetIsTheAllocationEngines(t *testing.T) {
	e := newModeEngine(t, 20)
	ctx := context.Background()
	if _, err := e.w.d.Pool.Exec(ctx, `INSERT INTO variant_pos_allocations (variant_id, mode, desired_mode, desired_quota, active_quota, remaining_quota)
VALUES ($1::uuid, 'dedicated', 'dedicated', 5, 5, 3)
ON CONFLICT (variant_id) DO UPDATE SET mode='dedicated', desired_mode='dedicated', desired_quota=5, active_quota=5, remaining_quota=3`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	cutoff := skuCutoff(e.now.UTC())
	in, err := e.service.gatherSKUInputs(ctx, e.w.variant, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if in.pos != 3 || in.budget != 17 || in.held != 0 {
		t.Fatalf("POS given 5, sold 2: pos %d, budget %d, held %d; want 3 kept and 17 online", in.pos, in.budget, in.held)
	}
	plan, err := syncing.NewInventoryResyncService(e.w.d.Pool, syncing.NewAdapterRouter(e.w.d.Pool, e.fake, e.fake, nil)).
		PreviewAllocation(ctx, syncing.AllocationPreviewRequest{VariantID: e.w.variant, ListingIDs: in.listingIDs, Interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	if plan.OnlineBudget != in.budget {
		t.Fatalf("the engine plans with %d online, the AI with %d", plan.OnlineBudget, in.budget)
	}
	if _, err := e.w.d.Pool.Exec(ctx, `INSERT INTO variant_allocation_state (variant_id, current_revision, next_revision, held_online)
VALUES ($1::uuid, 0, 1, 4) ON CONFLICT (variant_id) DO UPDATE SET held_online = 4`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	if in, err = e.service.gatherSKUInputs(ctx, e.w.variant, cutoff); err != nil || in.held != 4 {
		t.Fatalf("held stock: %+v %v", in, err)
	}
}

// In auto mode the morning pass itself hands the change to the allocation engine, and says it was the worker.
func TestStockModeAutoAppliesInTheMorningPass(t *testing.T) {
	e := newModeEngine(t, 100)
	s, ctx := e.service, context.Background()
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeAuto, nil, ""); err != nil {
		t.Fatal(err)
	}
	pass, err := s.RunSKUForecastPass(ctx)
	if err != nil || pass.ModeAdvised != 1 || pass.ModeApplied != 1 || pass.ModeFailed != 0 {
		t.Fatalf("auto pass: %+v %v", pass, err)
	}
	_, advice := onlyStockMode(t, s)
	if advice.Status != "applying" || advice.AppliedBy != stockModeAppliedByAuto || advice.PlanID == "" {
		t.Fatalf("advice after the auto pass: %+v", advice)
	}
	// The next pass ten minutes later must not start a second plan for the same SKU.
	if pass, err := s.RunSKUForecastPass(ctx); err != nil || pass.ModeApplied != 0 || pass.ModeFailed != 0 {
		t.Fatalf("second auto pass: %+v %v", pass, err)
	}
	e.finish(t, advice.PlanID)
	if a, b := e.shown(); a != 100 || b != 100 {
		t.Fatalf("auto mode: the channels show %d and %d", a, b)
	}
	if pass, err := s.RunSKUForecastPass(ctx); err != nil || pass.ModeApplied != 0 {
		t.Fatalf("pass after completion: %+v %v", pass, err)
	}
	if n := count(t, e.w.d, `SELECT count(*) FROM allocation_plans WHERE policy_type='shared'`); n != 1 {
		t.Fatalf("shared plans created = %d, want exactly one", n)
	}
}

// A channel that refuses the write must never leave the advice looking applied, and auto mode gives up after a few tries.
func TestStockModeApplyFailureIsVisibleAndBounded(t *testing.T) {
	e := newModeEngine(t, 100)
	s, ctx := e.service, context.Background()
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	// The allocation engine is replaced by one that always reports a conflict.
	attempts := 0
	s.WithStockModeApplier(func(context.Context, string, []string, string, map[string]int64, string) (string, error) {
		attempts++
		return "", ErrSKUStale
	})
	failed, err := s.ApplyStockMode(ctx, e.w.variant, "", stockModeAppliedBySeller)
	if !errors.Is(err, ErrSKUStale) || failed.Status != "failed" || failed.LastError != "allocation_changed" || failed.PlanID != "" {
		t.Fatalf("failed apply: %+v %v", failed, err)
	}
	if a, b := e.shown(); a != 3 || b != 3 {
		t.Fatalf("a failed apply changed the channels to %d and %d", a, b)
	}
	if _, err := s.SetSelection(ctx, FeatureStockMode, StockModeAuto, nil, ""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		if _, err := s.RunSKUForecastPass(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if attempts != stockModeAutoAttempts {
		t.Fatalf("the engine was asked %d times for one SKU in one period, want %d (one by the seller, the rest by the worker)", attempts, stockModeAutoAttempts)
	}
	// A person can still retry, and recomputing clears the failure.
	if _, err := s.ApplyStockMode(ctx, e.w.variant, "", stockModeAppliedBySeller); !errors.Is(err, ErrSKUStale) || attempts != stockModeAutoAttempts+1 {
		t.Fatalf("manual retry: %v after %d attempts", err, attempts)
	}
	refreshed, err := s.RefreshStockModes(ctx)
	if err != nil || len(refreshed.Items) != 1 || refreshed.Items[0].Status != "suggested" || refreshed.Items[0].LastError != "" {
		t.Fatalf("after recomputing: %+v %v", refreshed.Items, err)
	}
}

func TestStockModeOverHTTP(t *testing.T) {
	e := newModeEngine(t, 100)
	h := Handler{Service: e.service, Timeout: 10 * time.Second}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(rw, req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{User: auth.User{Role: auth.RoleAdmin}})))
		})
	})
	r.Get("/m", h.ListStockModes)
	r.Post("/m/refresh", h.RefreshStockModes)
	r.Post("/m/apply-all", h.ApplyAllStockModes)
	r.Post("/m/{variantId}/apply", h.ApplyStockMode)
	do := func(method, path string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(""))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	errorCode := func(body map[string]any) any {
		if inner, ok := body["error"].(map[string]any); ok {
			return inner["code"]
		}
		return body["code"]
	}

	if code, body := do("GET", "/m"); code != 200 || len(body["items"].([]any)) != 0 {
		t.Fatalf("list before any pass: %d %v", code, body)
	}
	if code, body := do("POST", "/m/"+e.w.variant+"/apply"); code != 404 || errorCode(body) != "STOCK_MODE_NOT_FOUND" {
		t.Fatalf("apply before any advice: %d %v", code, body)
	}
	code, body := do("POST", "/m/refresh")
	if code != 200 || len(body["items"].([]any)) != 1 {
		t.Fatalf("refresh: %d %v", code, body)
	}
	item := body["items"].([]any)[0].(map[string]any)
	if item["recommended_mode"] != "shared" || item["current_mode"] != "split" || item["status"] != "suggested" || item["stock"] != 100.0 ||
		item["forecast_source"] != "lgbm_nb" || len(item["channels"].([]any)) != 2 {
		t.Fatalf("item over HTTP: %v", item)
	}
	if summary := body["summary"].(map[string]any); summary["to_shared"] != 1.0 || summary["total"] != 1.0 {
		t.Fatalf("summary over HTTP: %v", summary)
	}
	if setting := body["setting"].(map[string]any); setting["selected"] != "suggest" || setting["can_apply"] != true || setting["coefficient"] != 20.0 {
		t.Fatalf("setting over HTTP: %v", setting)
	}
	code, applied := do("POST", "/m/"+e.w.variant+"/apply")
	if code != 200 || applied["status"] != "applying" || applied["plan_id"] == "" {
		t.Fatalf("apply: %d %v", code, applied)
	}
	if code, body := do("POST", "/m/"+e.w.variant+"/apply"); code != 409 || errorCode(body) != "STOCK_MODE_BUSY" {
		t.Fatalf("apply while running: %d %v", code, body)
	}
	e.finish(t, applied["plan_id"].(string))
	if code, body := do("POST", "/m/apply-all"); code != 200 || body["requested"] != 0.0 {
		t.Fatalf("apply all: %d %v", code, body)
	}
	if code, _ := do("POST", "/m/not-a-uuid/apply"); code != 400 {
		t.Fatalf("bad variant id: %d", code)
	}
	if code, _ := do("GET", "/m?date=2026-13-40"); code != 400 {
		t.Fatalf("bad date: %d", code)
	}
	if code, _ := do("GET", "/m?limit=x"); code != 400 {
		t.Fatalf("bad limit: %d", code)
	}
}
