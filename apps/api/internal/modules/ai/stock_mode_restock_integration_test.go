//go:build integration

package ai

import (
	"context"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/receiving"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

func restockRecorder(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }

func restockEngine(t *testing.T, stock int) *modeEngine {
	t.Helper()
	e := newModeEngine(t, stock)
	e.orch.WithRestockPlanner(e.service.WithRestockAllocation())
	return e
}

func (e *modeEngine) morning(t *testing.T) {
	t.Helper()
	if r, err := e.service.RunSKUForecastPass(context.Background()); err != nil || r.Published != 1 || r.ModeApplied != 0 {
		t.Fatalf("morning %+v %v", r, err)
	}
	*e.now = e.now.Add(6 * time.Hour)
}

func (e *modeEngine) receiveStock(t *testing.T, delta int32) {
	t.Helper()
	svc := receiving.NewService(e.w.d.Pool).WithEvents(restockRecorder)
	ctx := context.Background()
	var actor string
	if err := e.w.d.Pool.QueryRow(ctx, "INSERT INTO users(email,password_hash,role) VALUES ('restock@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text").Scan(&actor); err != nil {
		t.Fatal(err)
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Email: "restock@example.invalid"}})
	r, err := svc.Create(ctx, "create-restock", receiving.CreateReceiptRequest{SupplierName: "Restock", Items: []receiving.CreateItemInput{{SKU: allocSKU, ExpectedQuantity: delta}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Receive(ctx, r.ID, "receive-restock", receiving.ReceiveRequest{Items: []receiving.ReceiveItemInput{{SKU: allocSKU, AcceptedQuantity: delta}}}); err != nil {
		t.Fatal(err)
	}
}

func (e *modeEngine) adjustStock(t *testing.T, delta int32) {
	t.Helper()
	svc := inventory.NewAdjustService(e.w.d.Pool).WithEvents(restockRecorder)
	var version int64
	if err := e.w.d.Pool.QueryRow(context.Background(), "SELECT version FROM inventory_balances WHERE variant_id=$1::uuid", e.w.variant).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Adjust(context.Background(), "adjust-restock", inventory.AdjustRequest{SKU: allocSKU, Delta: delta, Reason: "Recount", ExpectedVersion: version}); err != nil {
		t.Fatal(err)
	}
}

func (e *modeEngine) projectRestock(t *testing.T) StockModeItem {
	t.Helper()
	if n, err := e.orch.Step(context.Background()); err != nil || n == 0 {
		t.Fatalf("projection %d %v", n, err)
	}
	_, item := onlyStockMode(t, e.service)
	if !item.Restock || item.PlanStatus != "projected" || item.Status != "applying" || item.AppliedBy != "auto" {
		t.Fatalf("missing restock plan %+v", item)
	}
	return item
}

func TestRestockRedistributesAllThenSharesOnSecondReceipt(t *testing.T) {
	e := restockEngine(t, 6)
	e.setDelay(t, StockModeRestock, 8)
	e.morning(t)
	e.receiveStock(t, 1)
	first := e.projectRestock(t)
	e.finish(t, first.PlanID)
	a, b := e.shown()
	parts := partsOf(t, first)
	if !first.Resplit || first.Stock != 7 || a+b != 7 || b >= 3 || a != parts["shopify"] || b != parts["woocommerce"] {
		t.Fatalf("3+3 with one receipt must reclaim from the slower listing, got %d/%d %+v", a, b, first)
	}
	t.Logf("3/3 + 1 => %d/%d", a, b)
	e.adjustStock(t, 100)
	second := e.projectRestock(t)
	e.finish(t, second.PlanID)
	_, current := onlyStockMode(t, e.service)
	if a, b := e.shown(); a != 107 || b != 107 || e.engineMode(t) != StockModeShared || current.Status != "in_effect" || current.PlanID == first.PlanID || current.Stock != 107 {
		t.Fatalf("second receipt %d/%d %+v", a, b, current)
	}
	for i := 0; i < 4; i++ {
		if _, err := e.orch.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, e.w.d, "SELECT count(*) FROM allocation_plans") != 2 {
		t.Fatal("duplicate plan")
	}
}

func TestRestockDefaultPreservesManualCounterAndWithheldStock(t *testing.T) {
	e := restockEngine(t, 16)
	ctx := context.Background()
	if _, err := e.w.d.Pool.Exec(ctx, `UPDATE variant_pos_allocations SET mode='dedicated',active_quota=5,remaining_quota=5,desired_mode='dedicated',desired_quota=5 WHERE variant_id=$1::uuid`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.d.Pool.Exec(ctx, `INSERT INTO variant_allocation_state(variant_id,held_online) VALUES ($1::uuid,2) ON CONFLICT (variant_id) DO UPDATE SET held_online=2`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.d.Pool.Exec(ctx, `UPDATE inventory_balances SET reserved=2,safety_buffer=1 WHERE variant_id=$1::uuid`, e.w.variant); err != nil {
		t.Fatal(err)
	}
	e.morning(t)
	e.receiveStock(t, 100)
	item := e.projectRestock(t)
	e.finish(t, item.PlanID)
	if a, b := e.shown(); a != 106 || b != 106 || item.Stock != 106 || e.quota(t).RemainingQuota != 5 {
		t.Fatalf("manual quota %d/%d %+v", a, b, item)
	}
}

func TestRestockRedistributesCounterWithListings(t *testing.T) {
	e := restockEngine(t, 6)
	e.counterSold(t, 30, 3)
	e.setDelay(t, StockModeRestock, 8)
	e.morning(t)
	e.receiveStock(t, 2)
	split := e.projectRestock(t)
	e.finish(t, split.PlanID)
	if a, b := e.shown(); a+b+e.quota(t).RemainingQuota != 8 || e.quota(t).Mode != posquota.Dedicated {
		t.Fatalf("split %d/%d %+v", a, b, e.quota(t))
	}
	e.adjustStock(t, 100)
	shared := e.projectRestock(t)
	e.finish(t, shared.PlanID)
	if a, b := e.shown(); a != 108 || b != 108 || e.quota(t).Mode != posquota.Shared {
		t.Fatalf("shared %d/%d %+v", a, b, e.quota(t))
	}
}

func TestRestockPublishesMissingForecastAndIncludesConcurrentSale(t *testing.T) {
	e := restockEngine(t, 6)
	*e.now = e.now.Add(5 * time.Hour)
	e.receiveStock(t, 100)
	e.sell(t, "shopify", 1, *e.now)
	plan := e.projectRestock(t)
	if !plan.CatchUp || plan.Stock != 105 || count(t, e.w.d, "SELECT count(*) FROM ai_sku_forecasts") != 1 {
		t.Fatalf("forecast and sale %+v", plan)
	}
	e.finish(t, plan.PlanID)
	if a, b := e.shown(); a != 105 || b != 105 {
		t.Fatalf("sale coalesced with receipt %d/%d", a, b)
	}
	e.sell(t, "shopify", 1, *e.now)
	e.stepUntil(t, "standalone sale", func() bool { a, b := e.shown(); return a == 104 && b == 104 })
	if count(t, e.w.d, "SELECT count(*) FROM allocation_plans WHERE preview_source='ai_auto'") != 1 {
		t.Fatal("sale triggered restock")
	}
}

func TestRestockOptOutBeforeActivation(t *testing.T) {
	e := restockEngine(t, 6)
	e.morning(t)
	e.adjustStock(t, 100)
	plan := e.projectRestock(t)
	e.setDelay(t, StockModeSuggest, 1)
	e.stepUntil(t, "ordinary sync after opt out", func() bool { a, b := e.shown(); return a == 53 && b == 53 })
	ex, err := e.orch.GetAllocationExecution(context.Background(), plan.PlanID)
	if err != nil || ex.Status != "superseded" || e.engineMode(t) != StockModeSplit {
		t.Fatalf("opt out %+v %v", ex, err)
	}
}

func TestRestockRejectsUnverifiedScopeAndMissingHistory(t *testing.T) {
	for _, condition := range []string{"operational", "no_history", "off", "stale_observation", "decrease"} {
		t.Run(condition, func(t *testing.T) {
			e := restockEngine(t, 6)
			ctx := context.Background()
			delta := int32(100)
			switch condition {
			case "operational":
				e.morning(t)
				e.service.WithOperationalScope()
			case "no_history":
				*e.now = e.now.AddDate(0, 0, -40)
			case "off":
				e.morning(t)
				if _, err := e.service.SetSelection(ctx, FeatureStockMode, StockModeOff, nil, ""); err != nil {
					t.Fatal(err)
				}
			case "stale_observation":
				e.morning(t)
				if _, err := e.w.d.Pool.Exec(ctx, "UPDATE channel_listings SET reported_quantity=2 WHERE variant_id=$1::uuid", e.w.variant); err != nil {
					t.Fatal(err)
				}
			case "decrease":
				e.morning(t)
				delta = -1
			}
			e.adjustStock(t, delta)
			if n, err := e.orch.Step(ctx); err != nil || n == 0 {
				t.Fatalf("ordinary projection %d %v", n, err)
			}
			if n := count(t, e.w.d, "SELECT count(*) FROM allocation_plans WHERE preview_source='system' AND status='projected'"); n != 1 {
				t.Fatalf("ordinary sync plans %d", n)
			}
			if n := count(t, e.w.d, "SELECT count(*) FROM ai_sku_mode_decisions WHERE plan_id IS NOT NULL"); n != 0 {
				t.Fatal("ineligible restock was submitted")
			}
		})
	}
}
