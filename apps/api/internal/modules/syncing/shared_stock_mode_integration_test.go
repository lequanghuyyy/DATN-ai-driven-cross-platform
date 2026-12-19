//go:build integration

package syncing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// This file builds its own fixture on purpose: it must compile and run with or without the package's other
// integration test files.
const (
	smVariant  = "20000000-0000-4000-8000-000000000001" // seeded demo variant
	smSKU      = "SHOE-001-BLK-41"
	smShop     = "10000000-0000-4000-8000-0000000005f1"
	smShopify  = "30000000-0000-4000-8000-000000000501"
	smEbay     = "30000000-0000-4000-8000-000000000502"
	smStock    = int64(7)
	smMaxSteps = 60
)

// smAdapter is the simulator with the verification evidence a real adapter returns after a write.
type smAdapter struct{ base *Simulator }

func (a smAdapter) Channel(ctx context.Context, id string) (string, error) {
	return a.base.Channel(ctx, id)
}
func (a smAdapter) ReadStock(ctx context.Context, id string) (ChannelStockSnapshot, error) {
	return a.base.ReadStock(ctx, id)
}
func (a smAdapter) InventoryWriteEnabled(context.Context, string) bool { return true }
func (a smAdapter) Push(ctx context.Context, request PushRequest) (PushResult, error) {
	res, err := a.base.Push(ctx, request)
	if err == nil {
		res.VerificationStatus, res.EvidenceAvailable = "VERIFIED", true
		res.RemoteAfterKnown, res.RemoteBeforeKnown, res.RemoteBefore = true, true, res.Reported
		res.MutationAcknowledged, res.VerifiedAt = true, time.Now().UTC()
	}
	return res, err
}

type smFixture struct {
	db       *testdb.Database
	adapter  smAdapter
	service  *InventoryResyncService
	run      *AllocationOrchestrator
	listings map[string]string // channel id -> listing id
}

func smExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// newSMFixture lists one variant with 7 units on two simulated channels: Shopify already takes part and shows all 7,
// eBay is mapped but not yet allocated.
func newSMFixture(t *testing.T) *smFixture {
	t.Helper()
	ctx := context.Background()
	d := testdb.New(t)
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	smExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Shared Mode Shop','VND')`, smShop)
	smExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status) VALUES
		($1,$3,'shopify','Simulated Shopify','marketplace','simulated','connected'),
		($2,$3,'ebay','Simulated eBay','marketplace','simulated','connected')`, smShopify, smEbay, smShop)
	smExec(t, d, `UPDATE inventory_balances SET on_hand=$2,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, smVariant, smStock)
	smExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,external_product_id,external_variant_id,
			external_verified_at,quantity_basis,listed,allocation_state,external_inventory_item_id,external_location_id,inventory_tracking_enabled)
		VALUES ($1,$2::uuid,$3,'sm-product','sm-variant',clock_timestamp(),'ats',true,'participating',
			'gid://shopify/InventoryItem/501','gid://shopify/Location/601',true)`, smShopify, smVariant, smSKU)
	smExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,external_product_id,external_variant_id,
			external_verified_at,quantity_basis,listed,allocation_state,external_offer_id,external_marketplace_id,merchant_location_key)
		VALUES ($1,$2::uuid,$3,'sm-product','sm-variant',clock_timestamp(),'ats',true,'excluded',
			'sm-offer','EBAY_US','sm-location')`, smEbay, smVariant, smSKU)
	f := &smFixture{db: d, listings: map[string]string{}}
	for _, channel := range []string{smShopify, smEbay} {
		var id string
		if err := d.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channel, smVariant).Scan(&id); err != nil {
			t.Fatal(err)
		}
		f.listings[channel] = id
	}
	simulator := NewSimulator(d.Pool)
	if err := simulator.Report(ctx, smShopify, smSKU, smStock); err != nil {
		t.Fatal(err)
	}
	if err := simulator.Report(ctx, smEbay, smSKU, 0); err != nil {
		t.Fatal(err)
	}
	f.adapter = smAdapter{base: simulator}
	policy, _ := NewQuotaPolicy(nil)
	f.service = NewInventoryResyncService(d.Pool, f.adapter).WithAllocation(policy)
	f.run = NewAllocationOrchestrator(d.Pool, f.adapter, f.adapter, nil, nil)
	return f
}

func (f *smFixture) ids() []string { return []string{f.listings[smShopify], f.listings[smEbay]} }

func (f *smFixture) preview(t *testing.T, request AllocationPreviewRequest) AllocationPlanPreview {
	t.Helper()
	request.VariantID, request.ListingIDs = smVariant, f.ids()
	plan, err := f.service.PreviewAllocation(context.Background(), request)
	if err != nil {
		t.Fatalf("preview %+v: %v", request, err)
	}
	return plan
}

// execute starts a previewed plan and steps the orchestrator until the plan completes.
func (f *smFixture) execute(t *testing.T, plan AllocationPlanPreview) {
	t.Helper()
	ctx := context.Background()
	if !plan.CanExecute {
		t.Fatalf("plan is not executable: %v", plan.Issues)
	}
	if _, err := f.run.StartAllocation(ctx, plan.ID); err != nil {
		t.Fatalf("start plan: %v", err)
	}
	for i := 0; i < smMaxSteps; i++ {
		if _, err := f.run.Step(ctx); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		execution, err := f.run.GetAllocationExecution(ctx, plan.ID)
		if err != nil {
			t.Fatal(err)
		}
		if execution.Status == "completed" {
			return
		}
		if execution.Status == "paused" || execution.Status == "blocked" {
			t.Fatalf("plan stopped: %s (%s)", execution.Status, execution.LastError)
		}
	}
	t.Fatal("plan did not complete")
}

func (f *smFixture) remote(t *testing.T) (shopify, ebay int64) {
	t.Helper()
	read := func(channel string) int64 {
		snapshot, err := f.adapter.ReadStock(context.Background(), f.listings[channel])
		if err != nil {
			t.Fatal(err)
		}
		return snapshot.Quantity
	}
	return read(smShopify), read(smEbay)
}

func (f *smFixture) mode(t *testing.T) string {
	t.Helper()
	var mode string
	if err := f.db.Pool.QueryRow(context.Background(), `SELECT stock_mode FROM variant_allocation_state WHERE variant_id=$1::uuid`, smVariant).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	return mode
}

func smProposed(plan AllocationPlanPreview) map[string]int64 {
	out := map[string]int64{}
	for _, item := range plan.Items {
		if item.WillParticipate {
			out[item.ChannelCode] = item.ProposedQuantity
		}
	}
	return out
}

func TestSharedStockModeShowsFullStockEverywhereAndFollowsTheCore(t *testing.T) {
	f := newSMFixture(t)
	ctx := context.Background()

	// 1. Switching to shared stock: both channels are to show all 7 units, and the plan says why that is allowed.
	plan := f.preview(t, AllocationPreviewRequest{StockMode: StockModeShared})
	if got := smProposed(plan); got["shopify"] != smStock || got["ebay"] != smStock {
		t.Fatalf("shared preview targets = %v, want %d on both channels", got, smStock)
	}
	if plan.Policy.Type != "shared" || plan.StockMode != StockModeShared {
		t.Fatalf("plan policy type = %q, stock mode = %q", plan.Policy.Type, plan.StockMode)
	}
	if plan.Unallocated != 0 {
		t.Fatalf("unallocated = %d; shared stock is counted once, so nothing is left over", plan.Unallocated)
	}
	f.execute(t, plan)
	if shopify, ebay := f.remote(t); shopify != smStock || ebay != smStock {
		t.Fatalf("channels show %d and %d, want %d on both", shopify, ebay, smStock)
	}
	if mode := f.mode(t); mode != StockModeShared {
		t.Fatalf("variant stock mode = %q after a completed shared plan", mode)
	}
	policy, err := PolicyForVariant(ctx, f.db.Pool, smVariant, nil)
	if err != nil || !policy.Shared() {
		t.Fatalf("runtime policy shared=%t err=%v", policy.Shared(), err)
	}

	// 2. While shared, moving units between channels means nothing and is refused; a background caller that carries
	// weights keeps the mode; a person typing parts on the allocation screen asks for split stock.
	_, err = f.service.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: smVariant, ListingIDs: f.ids(), checkOnly: true,
		Adjustment: &AllocationAdjustment{Type: "transfer", SourceListingID: f.listings[smShopify], DestinationListingID: f.listings[smEbay], Quantity: 1}})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("transfer between listings in shared mode: err = %v, want a validation error", err)
	}
	background := f.preview(t, AllocationPreviewRequest{Weights: map[string]int64{"shopify": 2, "ebay": 1}, checkOnly: true})
	if background.Policy.Type != "shared" || smProposed(background)["ebay"] != smStock {
		t.Fatalf("a background request with weights left shared mode: %q %v", background.Policy.Type, smProposed(background))
	}
	typed := f.preview(t, AllocationPreviewRequest{Weights: map[string]int64{"shopify": 2, "ebay": 1}, Interactive: true, checkOnly: true})
	if typed.Policy.Type != "weighted" || typed.StockMode != StockModeSplit {
		t.Fatalf("parts typed by a person kept shared mode: %q", typed.Policy.Type)
	}

	// 3. The Core loses two units (a sale, a write-off). In shared mode every channel must follow, not only one.
	var version int64
	if err := f.db.Pool.QueryRow(ctx, `UPDATE inventory_balances SET on_hand=on_hand-2,version=version+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid RETURNING version`, smVariant).Scan(&version); err != nil {
		t.Fatal(err)
	}
	snapshot := `{"on_hand":5,"reserved":0,"safety_buffer":0,"available_to_sell":5}`
	smExec(t, f.db, `INSERT INTO sync_events (variant_id,sku,operation,source,before,after,version,state)
		VALUES ($1::uuid,$2,'adjusted','adjust',$3::jsonb,$3::jsonb,$4,'pending')`, smVariant, smSKU, snapshot, version)
	completed := false
	for i := 0; i < smMaxSteps && !completed; i++ {
		if _, err := f.run.Step(ctx); err != nil {
			t.Fatalf("automatic sync step %d: %v", i, err)
		}
		if err := f.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM allocation_plans WHERE variant_id=$1::uuid
			AND plan_kind IN ('core_sync','core_reallocation') AND core_version=$2 AND status='completed')`, smVariant, version).Scan(&completed); err != nil {
			t.Fatal(err)
		}
	}
	if !completed {
		var status, lastError string
		_ = f.db.Pool.QueryRow(ctx, `SELECT status,COALESCE(last_error,'') FROM allocation_plans WHERE variant_id=$1::uuid ORDER BY created_at DESC LIMIT 1`, smVariant).Scan(&status, &lastError)
		t.Fatalf("automatic sync after the Core change did not complete: %s %s", status, lastError)
	}
	if shopify, ebay := f.remote(t); shopify != 5 || ebay != 5 {
		t.Fatalf("after losing two units the channels show %d and %d, want 5 on both", shopify, ebay)
	}
	if mode := f.mode(t); mode != StockModeShared {
		t.Fatalf("an automatic sync changed the stock mode to %q", mode)
	}

	// 4. Back to split: each channel gets its own part again and the parts fit in the stock.
	split := f.preview(t, AllocationPreviewRequest{StockMode: StockModeSplit})
	parts := smProposed(split)
	if split.Policy.Type == "shared" || parts["shopify"]+parts["ebay"] != 5 || parts["shopify"] == 5 || parts["ebay"] == 5 {
		t.Fatalf("split preview = %q %v, want two parts that add up to 5", split.Policy.Type, parts)
	}
	f.execute(t, split)
	if shopify, ebay := f.remote(t); shopify != parts["shopify"] || ebay != parts["ebay"] {
		t.Fatalf("channels show %d and %d, want the parts %v", shopify, ebay, parts)
	}
	if mode := f.mode(t); mode != StockModeSplit {
		t.Fatalf("variant stock mode = %q after a completed split plan", mode)
	}
}

func TestSharedStockModeRequestsAreValidated(t *testing.T) {
	f := newSMFixture(t)
	ctx := context.Background()
	for name, request := range map[string]AllocationPreviewRequest{
		"unknown mode":           {StockMode: "everything"},
		"shared with weights":    {StockMode: StockModeShared, Weights: map[string]int64{"shopify": 1}},
		"shared with adjustment": {StockMode: StockModeShared, Adjustment: &AllocationAdjustment{Type: "add", DestinationListingID: f.listings[smEbay], Quantity: 1}},
	} {
		request.VariantID, request.ListingIDs, request.checkOnly = smVariant, f.ids(), true
		if _, err := f.service.PreviewAllocation(ctx, request); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: err = %v, want a validation error", name, err)
		}
	}
	// Nothing asked for: the variant stays split, exactly as before this mode existed.
	plan := f.preview(t, AllocationPreviewRequest{checkOnly: true})
	parts := smProposed(plan)
	if plan.Policy.Type != "equal" || plan.StockMode != StockModeSplit || parts["shopify"]+parts["ebay"] != smStock {
		t.Fatalf("default preview = %q %q %v", plan.Policy.Type, plan.StockMode, parts)
	}
}
