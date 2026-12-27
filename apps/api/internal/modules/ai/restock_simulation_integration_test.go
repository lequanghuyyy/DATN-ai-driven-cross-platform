//go:build integration

package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestSimulatedRestockOnHMChannels(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	const sku = "HM-356289-BLACK"
	if _, _, err := seed.ApplyHM(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	end := now.Add(-time.Hour).Truncate(24*time.Hour).AddDate(0, 0, -1)
	var history []seed.HistorySale
	for i := 0; i < 10; i++ {
		history = append(history, seed.HistorySale{Date: end.AddDate(0, 0, -i), SKU: sku, Units: 1, UnitPrice: 300000})
	}
	if _, err := seed.ApplyHMHistory(ctx, d.Pool, "test", history, seed.HistoryOptions{End: end}); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.ApplyHMStock(ctx, d.Pool, "test", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.ApplyAIDemo(ctx, d.Pool, "test", seed.AIDemoOptions{TopVariants: 1, HMSimulated: true}); err != nil {
		t.Fatal(err)
	}
	var actor, variant string
	if err := d.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES ('simulation@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) SELECT id,$1::uuid,true FROM shops ON CONFLICT DO NOTHING`, actor); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE sku=$1`, sku).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	fc.shadow.Store(modeStudyShadow)
	s := skuService(d, fc, t, &now).WithOperationalScope().WithRestockAllocation().WithRestockSimulations(nil)
	sim := syncing.NewSimulator(d.Pool)
	router := syncing.NewAdapterRouter(d.Pool, sim, sim, nil)
	orch := syncing.NewAllocationOrchestrator(d.Pool, router, router, nil, nil).WithRestockPlanner(s)
	e := &modeEngine{service: s, orch: orch}
	e.setDelay(t, StockModeRestock, 8)
	staff, err := s.simulateSKUs(auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleStaff}}), sku)
	if err != nil || len(staff.Restock) != 0 || len(staff.Period.Items) != 1 {
		t.Fatalf("ordinary preview %v %v", staff.Restock, err)
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleAdmin}})
	preview := func() replayOption {
		t.Helper()
		p, err := s.simulateSKUs(ctx, sku)
		opt := p.Restock[variant]
		if err != nil || opt.ID == "" || len(opt.Channels) != 2 || opt.Production || opt.Expected != p.Period.Items[0].Expected {
			t.Fatalf("option %+v error %v", opt, err)
		}
		return opt
	}
	old := preview()
	opt := preview()
	if active, err := s.enabledReplays(ctx); err != nil || len(active) > 0 {
		t.Fatal("preview enabled a replay", err)
	}
	change := func(id string, v bool) error { return s.setReplay(ctx, actor, replayRequest{ID: id, Enabled: &v}) }
	if err := change(old.ID, true); !errors.Is(err, ErrSKUStale) {
		t.Fatalf("stale preview %v", err)
	}
	if err := change(opt.ID, true); err != nil {
		t.Fatal(err)
	}
	preview()
	if active, err := s.enabledReplays(ctx); err != nil || len(active) != 1 || active[0].ID != opt.ID {
		t.Fatal("preview replaced enabled snapshot", err)
	}
	calls := fc.calls.Load()
	adjust := inventory.NewAdjustService(d.Pool).WithEvents(restockRecorder)
	receipt := func(id string, delta int32) {
		t.Helper()
		var version int64
		if err := d.Pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&version); err != nil {
			t.Fatal(err)
		}
		if _, err := adjust.Adjust(ctx, id, inventory.AdjustRequest{SKU: sku, ExpectedVersion: version, Delta: delta, Reason: "Restock"}); err != nil {
			t.Fatal(err)
		}
		if _, err := orch.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	item := func() StockModeItem {
		t.Helper()
		r, err := s.listStockModes(ctx, "", stockModeMaxListed, 0, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range r.Items {
			if row.VariantID == variant {
				return row
			}
		}
		t.Fatal("missing catalogue entry")
		return StockModeItem{}
	}
	for i, mode := range []string{StockModeSplit, StockModeShared} {
		receipt([]string{"first-receipt", "second-receipt"}[i], []int32{1, 100}[i])
		p := item()
		if p.PlanStatus != "projected" || !p.Simulated || !p.Restock || p.ID != "" || p.Expected == nil || *p.Expected != opt.Expected || p.RecommendedMode != mode || p.Stock != []int64{6, 106}[i] {
			t.Fatalf("projected %+v", p)
		}
		e.finish(t, p.PlanID)
		done := item()
		if done.Status != "in_effect" || done.CurrentMode != mode {
			t.Fatalf("completed %+v", done)
		}
		for _, l := range done.Channels {
			reading, err := sim.ReadStock(ctx, l.ListingID)
			want := p.Stock
			if i == 0 {
				want = *l.QuotaIfSplit
			}
			if err != nil || reading.Quantity != want {
				t.Fatalf("%s expected %d got %+v %v", l.Channel, want, reading, err)
			}
			t.Logf("%s %d -> %s %d", mode, p.Stock, l.Channel, reading.Quantity)
		}
	}
	if fc.calls.Load() != calls || count(t, d, "SELECT count(*) FROM ai_sku_forecasts") != 0 || count(t, d, "SELECT count(*) FROM ai_sku_mode_decisions") != 0 {
		t.Fatal("leaked into live forecast or published advice")
	}
	receipt("third-receipt", 2)
	p := item()
	if p.PlanStatus != "projected" || !p.Simulated {
		t.Fatalf("pending %+v", p)
	}
	if err := change(opt.ID, false); err != nil {
		t.Fatal(err)
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if ok, err := s.RestockStillValid(ctx, tx, variant, p.PlanID); err != nil || ok {
		t.Fatal("disabled plan must not start", err)
	}
}

func TestSimulatedRestockMixedChannelsConfirmation(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	const sku = "HM-634426-WHITE"
	if _, _, err := seed.ApplyHM(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	var actor, variant string
	if err := d.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES ('mixed@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO shops(name) SELECT 'mixed demo' WHERE NOT EXISTS(SELECT FROM shops)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) SELECT id,$1::uuid,true FROM shops ON CONFLICT DO NOTHING`, actor); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE sku=$1`, sku).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	// Isolated database, no marketplace adapters or credentials.
	var version int64
	if err := d.Pool.QueryRow(ctx, `UPDATE inventory_balances SET version=version+1,on_hand=4 WHERE variant_id=$1::uuid RETURNING version`, variant).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `WITH c AS (
        INSERT INTO channels(shop_id,code,name,type,environment,status)
        SELECT s.id,t.code,t.code,'marketplace',t.env,'connected' FROM shops s
        CROSS JOIN (VALUES ('shopify','sandbox'),('woocommerce','development'),('lazada','production'),('tiki','production')) AS t(code,env)
        RETURNING id)
        INSERT INTO channel_listings(channel_id,variant_id,external_sku,listed,allocation_state,external_verified_at,external_product_id,external_variant_id,
                target_quantity,target_version,target_at,pushed_quantity,pushed_version,pushed_at,reported_quantity,reported_at)
            SELECT c.id,v.id,v.sku,true,'participating',now(),'123','123',1,$2,now(),1,$2,now(),1,now()
            FROM c CROSS JOIN product_variants v WHERE v.id=$1::uuid`, variant, version); err != nil {
		t.Fatal(err)
	}
	fc := &fakeForecast{}
	fc.expected.Store(8.0)
	fc.shadow.Store(modeStudyShadow)
	now := time.Now()
	s := skuService(d, fc, t, &now).WithOperationalScope().WithRestockAllocation().WithRestockSimulations(nil)
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleAdmin}})
	preview := func() replayOption {
		t.Helper()
		p, err := s.simulateSKUs(ctx, sku)
		if err != nil {
			t.Fatal(err)
		}
		return p.Restock[variant]
	}
	if p, err := s.simulateSKUs(ctx, sku); err != nil || len(p.Period.Items) != 0 || len(p.Restock) != 0 || fc.calls.Load() != 0 {
		t.Fatalf("SKU outside production allowlist reached simulation: %+v %v", p, err)
	}
	s.WithRestockSimulations([]string{sku})
	o := preview()
	if o.ID == "" || len(o.Channels) != 4 || !o.Production {
		t.Fatalf("mixed channels %+v", o)
	}
	put := func(ctx context.Context, extra string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"id":"`+o.ID+`","enabled":true`+extra+`}`)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		Handler{Service: s}.SimulatedRestock(w, req)
		if w.Code != want {
			t.Fatalf("PUT %s: status %d want %d: %s", extra, w.Code, want, w.Body.String())
		}
	}
	confirm := `,"confirm_production":true`
	put(auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleStaff}}), confirm, 403)
	put(ctx, "", 409)
	put(ctx, `,"expected":100`, 400)
	if _, err := d.Pool.Exec(ctx, `UPDATE channel_listings SET external_product_id='124' WHERE variant_id=$1::uuid`, variant); err != nil {
		t.Fatal(err)
	}
	put(ctx, confirm, 409)
	o = preview()
	put(ctx, confirm, 200)
	if active, err := s.enabledReplays(ctx); err != nil || len(active) != 1 || active[0].ID != o.ID {
		t.Fatal("missing approved replay", err)
	}
	assertActive := func(want bool) {
		t.Helper()
		tx, err := d.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		id, _, err := s.activeReplay(ctx, tx, variant, false)
		if err != nil || (id == o.ID) != want {
			t.Fatalf("active %v want %v %v", id, want, err)
		}
		if want {
			plan, err := s.PlanRestock(ctx, tx, variant)
			if err != nil || plan == nil || len(plan.After) != 4 {
				t.Fatalf("mixed plan %+v %v", plan, err)
			}
			var sum int64
			for _, target := range plan.After {
				sum += target
			}
			if plan.Mode == StockModeSplit && sum != 6 || plan.Mode == StockModeShared && sum != 24 {
				t.Fatalf("wrong mixed allocation %+v", plan)
			}
		}
	}
	assertActive(false)
	adjust := inventory.NewAdjustService(d.Pool).WithEvents(restockRecorder)
	if _, err := adjust.Adjust(ctx, "mixed-adjust", inventory.AdjustRequest{SKU: sku, ExpectedVersion: version, Delta: 2, Reason: "Restock"}); err != nil {
		t.Fatal(err)
	}
	assertActive(true)
	now = now.Add(24 * time.Hour)
	assertActive(false)
	if active, err := s.enabledReplays(ctx); err != nil || len(active) != 0 {
		t.Fatal("expired replay", err)
	}
}
