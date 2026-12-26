//go:build integration

package ai

import (
	"context"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

func (e *modeEngine) counterSold(t *testing.T, days, daily int) {
	t.Helper()
	for day := 1; day <= days; day++ {
		sellOn(t, e.w.d, counterChannel, day, daily)
	}
}

func (e *modeEngine) quota(t *testing.T) posquota.State {
	t.Helper()
	state, err := posquota.NewRepository(e.w.d.Pool).Get(context.Background(), e.w.variant)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// counterSells makes one sale at the shop counter the way orders do: Core loses the units and the counter's part shrinks.
func (e *modeEngine) counterSells(t *testing.T, quantity int64) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.w.d.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	repo := posquota.NewRepository(tx)
	if _, err := repo.CheckSale(ctx, e.w.variant, quantity); err != nil {
		t.Fatal(err)
	}
	var version, onHand int64
	var reservation string
	if err := tx.QueryRow(ctx, `UPDATE inventory_balances SET on_hand=on_hand-$2,version=version+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid RETURNING version,on_hand,gen_random_uuid()::text`, e.w.variant, quantity).Scan(&version, &onHand, &reservation); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Consume(ctx, e.w.variant, quantity, reservation); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sync_events (variant_id,sku,operation,source,correlation_id,before,after,version,state)
		VALUES ($1::uuid,$2,'sold','orders',$3::uuid,
			jsonb_build_object('on_hand',$4::bigint+$5::bigint,'reserved',0,'safety_buffer',0,'available_to_sell',$4::bigint+$5::bigint),
			jsonb_build_object('on_hand',$4::bigint,'reserved',0,'safety_buffer',0,'available_to_sell',$4::bigint),$6,'pending')`,
		e.w.variant, allocSKU, reservation, onHand, quantity, version); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func (e *modeEngine) setDelay(t *testing.T, mode string, hours float64) {
	t.Helper()
	if _, err := e.service.SetSelection(context.Background(), FeatureStockMode, mode, map[string]any{StockModeParamDelay: hours * 3600}, ""); err != nil {
		t.Fatal(err)
	}
}

// The counter end to end on the real engine: it is in the forecast, gets its own part of the same stock, sells only that
// part, and next morning what is left everywhere is divided again without anyone clicking. When stock is plentiful it
// goes back to the common stock.
func TestStockModeDividesTheStockWithTheCounter(t *testing.T) {
	e := newModeEngine(t, 12) // Shopify sells 6 a day, WooCommerce 1, the counter 3; the counter takes from the common stock
	e.counterSold(t, 30, 3)
	s, ctx := e.service, context.Background()
	e.setDelay(t, StockModeSuggest, 8)
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	// The forecast covers the counter: its scope says so and its history holds all ten units a day.
	in, err := s.gatherSKUInputs(ctx, e.w.variant, skuCutoff(s.now()))
	if err != nil {
		t.Fatal(err)
	}
	if !in.counter.sells || in.counter.manual || in.total[len(in.total)-1] != 10 || in.perChannel[counterChannel][len(in.total)-1] != 3 {
		t.Fatalf("counter %+v, last day total %v", in.counter, in.total[len(in.total)-1])
	}
	if n := count(t, e.w.d, `SELECT count(*) FROM ai_sku_forecasts WHERE channel_codes = ARRAY['pos','shopify','woocommerce']`); n != 1 {
		t.Fatalf("stored forecasts that cover the counter = %d", n)
	}

	_, advice := onlyStockMode(t, s)
	parts := partsOf(t, advice)
	if advice.RecommendedMode != StockModeSplit || advice.Status != "suggested" || !advice.Resplit || advice.Counter == nil || advice.Counter.QuotaIfSplit == nil || advice.Counter.QuotaNow != nil {
		t.Fatalf("advice = %+v, counter %+v", advice, advice.Counter)
	}
	pos := *advice.Counter.QuotaIfSplit
	if advice.Stock != 12 || parts["shopify"]+parts["woocommerce"]+pos != 12 || pos < 2 || pos >= parts["shopify"] || !(advice.Counter.Share > 0.2 && advice.Counter.Share < 0.4) {
		t.Fatalf("12 units: %v and %d for the counter (share %.2f)", parts, pos, advice.Counter.Share)
	}
	t.Logf("day 1: 12 units -> %v, counter %d", parts, pos)
	if q := e.quota(t); q.Mode != posquota.Shared || q.TransitionState != posquota.Stable {
		t.Fatalf("reading the advice changed the counter: %+v", q)
	}

	all, err := s.ApplySelectedStockModes(ctx, "", approveAt(s, advice))
	if err != nil || all.Submitted != 1 || len(all.Failed) != 0 {
		t.Fatalf("apply: %+v %v", all, err)
	}
	e.finish(t, all.Report.Items[0].PlanID)
	if a, b := e.shown(); a != parts["shopify"] || b != parts["woocommerce"] {
		t.Fatalf("the channels show %d and %d, want %v", a, b, parts)
	}
	if q := e.quota(t); q.Mode != posquota.Dedicated || q.RemainingQuota != pos || q.TransitionState != posquota.Stable {
		t.Fatalf("the counter holds %+v, want %d", q, pos)
	}
	if n := count(t, e.w.d, `SELECT count(*) FROM allocation_plans WHERE preview_source LIKE 'ai_%'`); n != 1 {
		t.Fatalf("%d plans for one approval, want one that moves every seller together", n)
	}
	if _, advice = onlyStockMode(t, s); advice.Status != "in_effect" || advice.CurrentMode != StockModeSplit {
		t.Fatalf("after the plan: %+v", advice)
	}

	// The counter sells its whole part. The listings keep theirs, and nobody can sell the same unit twice.
	e.counterSells(t, pos)
	for i := 0; i < 15; i++ {
		if _, err := e.orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if a, b := e.shown(); a != parts["shopify"] || b != parts["woocommerce"] || e.quota(t).RemainingQuota != 0 {
		t.Fatalf("after the counter sold out: %d and %d online, %d at the counter", a, b, e.quota(t).RemainingQuota)
	}

	// Next morning in auto mode: no person is involved, and the counter gets a new part from what is left.
	*e.now = e.now.Add(24 * time.Hour)
	e.setDelay(t, StockModeAuto, 8)
	pass, err := s.RunSKUForecastPass(ctx)
	if err != nil || pass.ModeAdvised != 1 || pass.ModeApplied != 1 || pass.ModeFailed != 0 {
		t.Fatalf("auto pass: %+v %v", pass, err)
	}
	_, advice = onlyStockMode(t, s)
	next := partsOf(t, advice)
	if left := 12 - pos; advice.Stock != left || *advice.Counter.QuotaNow != 0 || *advice.Counter.QuotaIfSplit < 1 || next["shopify"]+next["woocommerce"]+*advice.Counter.QuotaIfSplit != left {
		t.Fatalf("day 2: %d units, %v and %+v for the counter", advice.Stock, next, advice.Counter)
	}
	t.Logf("day 2: %d units -> %v, counter %d", advice.Stock, next, *advice.Counter.QuotaIfSplit)
	e.finish(t, advice.PlanID)
	if a, b := e.shown(); a != next["shopify"] || b != next["woocommerce"] || e.quota(t).RemainingQuota != *advice.Counter.QuotaIfSplit {
		t.Fatalf("day 2 after the plan: %d and %d online, counter %+v", a, b, e.quota(t))
	}

	// A delivery and a fast sync: everyone sells from the common stock again, the counter included.
	if _, err := e.w.d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand=30 WHERE variant_id=$1::uuid`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	*e.now = e.now.Add(24 * time.Hour)
	e.setDelay(t, StockModeAuto, 0.01)
	if pass, err := s.RunSKUForecastPass(ctx); err != nil || pass.ModeAdvised != 1 {
		t.Fatalf("day 3: %+v %v", pass, err)
	}
	if _, advice = onlyStockMode(t, s); advice.RecommendedMode != StockModeShared || advice.Stock != 30 || advice.Status != "applying" {
		t.Fatalf("day 3 advice: %+v", advice)
	}
	e.finish(t, advice.PlanID)
	if a, b := e.shown(); a != 30 || b != 30 || e.quota(t).Mode != posquota.Shared || e.engineMode(t) != syncing.StockModeShared {
		t.Fatalf("day 3 after the plan: %d and %d online, counter %+v", a, b, e.quota(t))
	}
}

// A quota a person set stays as it is, and only what is left is divided.
func TestStockModeLeavesAQuotaSetByHandAlone(t *testing.T) {
	e := newModeEngine(t, 12)
	e.counterSold(t, 30, 3)
	s, ctx := e.service, context.Background()
	if _, err := e.w.d.Pool.Exec(ctx, `UPDATE variant_pos_allocations SET mode='dedicated',active_quota=5,remaining_quota=5,desired_mode='dedicated',desired_quota=5
		WHERE variant_id=$1::uuid`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	e.setDelay(t, StockModeSuggest, 8)
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	_, advice := onlyStockMode(t, s)
	parts := partsOf(t, advice)
	if advice.Stock != 7 || parts["shopify"]+parts["woocommerce"] != 7 || advice.Counter == nil || advice.Counter.ManagedBy != counterByHand || *advice.Counter.QuotaNow != 5 || advice.Counter.QuotaIfSplit != nil {
		t.Fatalf("5 of 12 units fixed for the counter: %+v, counter %+v", advice, advice.Counter)
	}
	if advice.RecommendedMode != StockModeSplit {
		t.Fatalf("advice = %+v", advice)
	}
	applied, err := s.ApplyStockMode(ctx, e.w.variant, "", approveAt(s, advice))
	if err != nil {
		t.Fatal(err)
	}
	e.finish(t, applied.PlanID)
	if q := e.quota(t); q.Mode != posquota.Dedicated || q.RemainingQuota != 5 || q.ActiveQuota != 5 {
		t.Fatalf("the hand-set quota became %+v", q)
	}
	if a, b := e.shown(); a+b != 7 {
		t.Fatalf("online shows %d and %d, want the 7 left", a, b)
	}
}

// If the counter's quota moves between reading the advice and approving it, nothing is applied.
func TestStockModeRefusesAdviceMadeForAnotherCounterQuota(t *testing.T) {
	e := newModeEngine(t, 12)
	e.counterSold(t, 30, 3)
	s, ctx := e.service, context.Background()
	e.setDelay(t, StockModeSuggest, 8)
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	_, advice := onlyStockMode(t, s)
	if _, err := e.w.d.Pool.Exec(ctx, `UPDATE variant_pos_allocations SET mode='dedicated',active_quota=5,remaining_quota=5,desired_mode='dedicated',desired_quota=5,revision=revision+1
		WHERE variant_id=$1::uuid`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	plans := count(t, e.w.d, `SELECT count(*) FROM allocation_plans`)
	if _, err := s.ApplyStockMode(ctx, e.w.variant, "", approveAt(s, advice)); err == nil {
		t.Fatal("advice for a counter without a quota was applied over a quota set by hand")
	}
	if n := count(t, e.w.d, `SELECT count(*) FROM allocation_plans`); n != plans || e.quota(t).RemainingQuota != 5 {
		t.Fatalf("plans %d -> %d, counter %+v", plans, n, e.quota(t))
	}
}

// One listing and the counter: two sellers, so the stock is divided between them.
func TestStockModeDividesBetweenOneListingAndTheCounter(t *testing.T) {
	e := newModeEngine(t, 6)
	e.counterSold(t, 30, 3)
	s, ctx := e.service, context.Background()
	if _, err := e.w.d.Pool.Exec(ctx, `DELETE FROM channel_listings WHERE id=$1::uuid`, e.listings["woocommerce"]); err != nil {
		t.Fatal(err)
	}
	e.setDelay(t, StockModeSuggest, 8)
	if _, err := s.RunSKUForecastPass(ctx); err != nil {
		t.Fatal(err)
	}
	_, advice := onlyStockMode(t, s)
	if len(advice.Channels) != 1 || advice.Reason != StockModeReasonRule || advice.CurrentMode != StockModeShared || advice.RecommendedMode != StockModeSplit || advice.Status != "suggested" {
		t.Fatalf("advice = %+v", advice)
	}
	online, pos := partsOf(t, advice)["shopify"], *advice.Counter.QuotaIfSplit
	if online+pos != 6 || online < 1 || pos < 1 || *advice.CounterDelay != advice.DelaySeconds/2 {
		t.Fatalf("6 units: %d online, %d at the counter, delay %v of %v", online, pos, *advice.CounterDelay, advice.DelaySeconds)
	}
	applied, err := s.ApplyStockMode(ctx, e.w.variant, "", approveAt(s, advice))
	if err != nil {
		t.Fatal(err)
	}
	e.finish(t, applied.PlanID)
	if a, _ := e.shown(); a != online || e.quota(t).RemainingQuota != pos {
		t.Fatalf("after the plan: %d online, counter %+v", a, e.quota(t))
	}
	if _, advice = onlyStockMode(t, s); advice.Status != "in_effect" || advice.CurrentMode != StockModeSplit {
		t.Fatalf("after the plan: %+v", advice)
	}
}
