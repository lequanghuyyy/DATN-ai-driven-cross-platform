//go:build integration

package syncing

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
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

func TestStockAdvicePreservesHeldOnlineAndIdentifiesApproval(t *testing.T) {
	f := newSMFixture(t)
	f.service.WithAllocationReader(f.adapter)
	f.execute(t, f.preview(t, AllocationPreviewRequest{StockMode: StockModeShared}))
	smExec(t, f.db, "UPDATE variant_allocation_state SET held_online=2 WHERE variant_id=$1::uuid", smVariant)
	checkSource := func(plan AllocationPlanPreview, want string) {
		t.Helper()
		var source string
		err := f.db.Pool.QueryRow(context.Background(), "SELECT preview_source FROM allocation_plans WHERE id=$1::uuid", plan.ID).Scan(&source)
		if err != nil || source != want || plan.HeldOnline != 2 {
			t.Fatalf("source=%q want=%q held=%d err=%v", source, want, plan.HeldOnline, err)
		}
	}
	split := f.preview(t, AllocationPreviewRequest{StockMode: StockModeSplit, StockModeAdvice: true,
		Weights: map[string]int64{"shopify": 2, "ebay": 1}})
	checkSource(split, "ai_auto")
	f.execute(t, split)
	if a, b := f.remote(t); a+b != smStock-2 || a <= b {
		t.Fatalf("split sent %d and %d, expected five weighted units", a, b)
	}
	var seller string
	if err := f.db.Pool.QueryRow(context.Background(), `INSERT INTO users(email,password_hash,role)
		VALUES('seller@ai01.invalid',repeat('x',60),'ADMIN') RETURNING id::text`).Scan(&seller); err != nil {
		t.Fatal(err)
	}
	shared := f.preview(t, AllocationPreviewRequest{StockMode: StockModeShared, StockModeAdvice: true, ActorUserID: seller, Interactive: true})
	checkSource(shared, "ai_seller")
	f.execute(t, shared)
	if a, b := f.remote(t); a != smStock-2 || b != smStock-2 {
		t.Fatalf("shared sent %d and %d, expected five on each channel", a, b)
	}
	checkSource(f.preview(t, AllocationPreviewRequest{StockMode: StockModeSplit, Interactive: true}), "manual")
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

// sell leaves behind what a real sale on one channel leaves: the channel's own quantity drops by itself, the Core loses
// the units, and an order-backed "sold" event names the channel. It returns the new Core version.
func (f *smFixture) sell(t *testing.T, channel string, quantity int64) int64 {
	t.Helper()
	ctx := context.Background()
	smExec(t, f.db, `UPDATE simulated_channel_inventory SET actual_quantity=actual_quantity-$2,
		remote_revision=remote_revision+1,observed_at=clock_timestamp() WHERE listing_id=$1::uuid`, f.listings[channel], quantity)
	var version, onHand int64
	if err := f.db.Pool.QueryRow(ctx, `UPDATE inventory_balances SET on_hand=on_hand-$2,version=version+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid RETURNING version,on_hand`, smVariant, quantity).Scan(&version, &onHand); err != nil {
		t.Fatal(err)
	}
	var orderID, reservation string
	if err := f.db.Pool.QueryRow(ctx, `INSERT INTO orders (reference,channel_code,status,payment_status,fulfillment_status,item_count,total_minor,placed_at,updated_at)
		SELECT 'sm-sale-'||($1::bigint)::text, c.code, 'delivered','paid','delivered',$2::int,$2::bigint*1000,clock_timestamp(),clock_timestamp()
		FROM channels c WHERE c.id=$3::uuid RETURNING id::text`, version, quantity, channel).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Pool.QueryRow(ctx, `INSERT INTO order_items (order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor)
		VALUES ($1::uuid,$2::uuid,gen_random_uuid(),$3,'Shared mode item',$4::int,1000) RETURNING reservation_id::text`,
		orderID, smVariant, smSKU, quantity).Scan(&reservation); err != nil {
		t.Fatal(err)
	}
	smExec(t, f.db, `INSERT INTO sync_events (variant_id,sku,channel_id,operation,source,correlation_id,before,after,version,state)
		VALUES ($1::uuid,$2,$3::uuid,'sold','orders',$4::uuid,
			jsonb_build_object('on_hand',$5::bigint+$6::bigint,'reserved',0,'safety_buffer',0,'available_to_sell',$5::bigint+$6::bigint),
			jsonb_build_object('on_hand',$5::bigint,'reserved',0,'safety_buffer',0,'available_to_sell',$5::bigint),$7,'pending')`,
		smVariant, smSKU, channel, reservation, onHand, quantity, version)
	return version
}

// corePlan returns the newest automatic plan of the variant for one Core version.
func (f *smFixture) corePlan(t *testing.T, version int64) (id, status, lastError string) {
	t.Helper()
	err := f.db.Pool.QueryRow(context.Background(), `SELECT id::text,status,COALESCE(last_error,'') FROM allocation_plans
		WHERE variant_id=$1::uuid AND plan_kind IN ('core_sync','core_reallocation') AND core_version=$2
		ORDER BY created_at DESC,id DESC LIMIT 1`, smVariant, version).Scan(&id, &status, &lastError)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	return id, status, lastError
}

// stepUntil steps the orchestrator until done says so, and fails with the plans it left behind otherwise.
func (f *smFixture) stepUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < smMaxSteps; i++ {
		if done() {
			return
		}
		if _, err := f.run.Step(ctx); err != nil {
			t.Fatalf("%s: step %d: %v", what, i, err)
		}
	}
	if done() {
		return
	}
	rows, _ := f.db.Pool.Query(ctx, `SELECT plan_kind||' v'||core_version||' '||status||' '||COALESCE(last_error,'') FROM allocation_plans
		WHERE variant_id=$1::uuid ORDER BY created_at`, smVariant)
	var plans []string
	for rows != nil && rows.Next() {
		var line string
		_ = rows.Scan(&line)
		plans = append(plans, line)
	}
	shopify, ebay := f.remote(t)
	t.Fatalf("%s: not reached after %d steps; channels show %d and %d; plans: %v", what, smMaxSteps, shopify, ebay, plans)
}

func (f *smFixture) shareStock(t *testing.T) {
	t.Helper()
	f.execute(t, f.preview(t, AllocationPreviewRequest{StockMode: StockModeShared}))
	if shopify, ebay := f.remote(t); shopify != smStock || ebay != smStock {
		t.Fatalf("channels show %d and %d, want %d on both", shopify, ebay, smStock)
	}
}

// Two channels sell before the engine has reacted to the first sale. Each channel lowered itself by what it sold,
// so neither is at the new shared quantity; both must still be brought down to what the Core has left.
func TestSharedStockFollowsSalesOnTwoChannelsAtOnce(t *testing.T) {
	f := newSMFixture(t)
	f.shareStock(t)

	f.sell(t, smShopify, 2)
	last := f.sell(t, smEbay, 1)
	if shopify, ebay := f.remote(t); shopify != 5 || ebay != 6 {
		t.Fatalf("right after the two sales the channels show %d and %d, want 5 and 6", shopify, ebay)
	}
	f.stepUntil(t, "automatic sync after sales on both channels", func() bool {
		_, status, _ := f.corePlan(t, last)
		return status == "completed"
	})
	if shopify, ebay := f.remote(t); shopify != 4 || ebay != 4 {
		t.Fatalf("7 units, 3 sold: the channels show %d and %d, want 4 on both", shopify, ebay)
	}
	if mode := f.mode(t); mode != StockModeShared {
		t.Fatalf("the automatic sync changed the stock mode to %q", mode)
	}
}

// The second sale arrives while the plan for the first one is still running. That plan is paused as stale and has to
// be replaced by a fresh one. The replacement is only allowed when every channel's quantity is explained by recorded
// sales; in shared mode a channel that sold shows more than the new target, which must not count as unexplained.
func TestSharedStockRecoversWhenASecondChannelSellsDuringThePlan(t *testing.T) {
	f := newSMFixture(t)
	ctx := context.Background()
	f.shareStock(t)

	first := f.sell(t, smShopify, 2)
	var stale string
	f.stepUntil(t, "the plan for the first sale to start", func() bool {
		id, status, _ := f.corePlan(t, first)
		stale = id
		return status == "applying"
	})
	second := f.sell(t, smEbay, 1)
	f.stepUntil(t, "the running plan to be paused as stale", func() bool {
		_, status, lastError := f.corePlan(t, first)
		if status == "completed" {
			t.Fatal("the plan for the first sale completed before the second sale was noticed; the scenario was not reproduced")
		}
		return status == "paused" && strings.HasPrefix(lastError, "PLAN_STALE:")
	})
	// Recovery waits a minute before it touches a paused plan; the test does not.
	smExec(t, f.db, `UPDATE allocation_plans SET updated_at=clock_timestamp()-interval '2 minutes' WHERE id=$1::uuid`, stale)

	f.stepUntil(t, "a fresh plan to replace the stale one and complete", func() bool {
		_, status, _ := f.corePlan(t, second)
		return status == "completed"
	})
	if shopify, ebay := f.remote(t); shopify != 4 || ebay != 4 {
		t.Fatalf("7 units, 3 sold: the channels show %d and %d, want 4 on both", shopify, ebay)
	}
	var status string
	if err := f.db.Pool.QueryRow(ctx, `SELECT status FROM allocation_plans WHERE id=$1::uuid`, stale).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "superseded" {
		t.Fatalf("the stale plan is %q, want superseded", status)
	}
}

// Rolling the migration back must not leave quantities on the channels that the older code cannot explain: it is
// refused while a variant is shared, and also while a plan that switches to shared stock is still unfinished.
func TestRollingBackSharedModeIsRefusedWhileItIsInUse(t *testing.T) {
	f := newSMFixture(t)
	ctx := context.Background()
	const before = 151 // the migration just before shared stock mode
	t.Cleanup(func() { _ = f.db.MigrateBackUp(f.db.MigrationDir) })
	refused := func(when, want string) {
		t.Helper()
		err := f.db.MigrateTo(f.db.MigrationDir, before)
		if err == nil {
			t.Fatalf("%s: the rollback went through", when)
		}
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: rollback failed for another reason: %v", when, err)
		}
		// Goose already reverted migrations newer than the refused one. Restore
		// them before using the current planner (including preview_source).
		if err := f.db.MigrateBackUp(f.db.MigrationDir); err != nil {
			t.Fatal(err)
		}
	}

	// A shared plan was previewed but has not run: the variant still says split, yet the plan could start any moment.
	plan := f.preview(t, AllocationPreviewRequest{StockMode: StockModeShared})
	if mode := f.mode(t); mode != StockModeSplit {
		t.Fatalf("a preview alone changed the stock mode to %q", mode)
	}
	refused("with an unfinished shared plan", "shared allocation plan is unfinished")

	f.execute(t, plan)
	refused("with a shared variant", "a variant still uses it")

	// Back to split and nothing unfinished: now the rollback is allowed, and old shared plans keep a valid label.
	f.execute(t, f.preview(t, AllocationPreviewRequest{StockMode: StockModeSplit}))
	if err := f.db.MigrateTo(f.db.MigrationDir, before); err != nil {
		t.Fatalf("rollback after every variant is split again: %v", err)
	}
	var columns, shared int
	if err := f.db.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema()
			AND table_name='variant_allocation_state' AND column_name='stock_mode'),
		(SELECT count(*) FROM allocation_plans WHERE policy_type NOT IN ('equal','weighted'))`).Scan(&columns, &shared); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || shared != 0 {
		t.Fatalf("after the rollback: stock_mode columns = %d, plans with a label the old code does not know = %d", columns, shared)
	}
}

func TestPOSReserveSurvivesSaleAndStockModeSwitch(t *testing.T) {
	f := newSMFixture(t)
	ctx := t.Context()
	var actor string
	if err := f.db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('pos@example.invalid',repeat('x',60),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	mode, qty, revision := posquota.Dedicated, int64(3), int64(1)
	f.execute(t, f.preview(t, AllocationPreviewRequest{StockMode: StockModeShared, DesiredPOSMode: &mode, DesiredPOSQuota: &qty, POSRevision: &revision, ActorUserID: actor}))
	if a, b := f.remote(t); a != 4 || b != 4 {
		t.Fatal("shared", a, b)
	}
	tx, err := f.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	repo := posquota.NewRepository(tx)
	if _, err = repo.CheckSale(ctx, smVariant, 4); !errors.Is(err, posquota.ErrQuotaExceeded) {
		t.Fatal(err)
	}
	if _, err = repo.CheckSale(ctx, smVariant, 2); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE inventory_balances SET on_hand=on_hand-2,version=version+1 WHERE variant_id=$1`, smVariant); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.Consume(ctx, smVariant, 2, actor); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	split := f.preview(t, AllocationPreviewRequest{StockMode: StockModeSplit, StockModeAdvice: true, Weights: map[string]int64{"shopify": 3, "ebay": 1}})
	if split.PlannedPOSRemaining != 1 || split.OnlineBudget != 4 {
		t.Fatal(split)
	}
	f.execute(t, split)
	if a, b := f.remote(t); a != 3 || b != 1 {
		t.Fatal("split", a, b)
	}
	if _, err = posquota.NewRepository(f.db.Pool).CheckSale(ctx, smVariant, 2); !errors.Is(err, posquota.ErrQuotaExceeded) {
		t.Fatal(err)
	}
}

func TestThreeChannelScenarioPlan(t *testing.T) {
	f := newSMFixture(t)
	ctx := t.Context()
	var actor string
	if err := f.db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('plan@example.invalid',repeat('x',60),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	// eBay has an excluded mapping, but only the three participating channels
	// should receive a target. Their shared budget is 7 minus 3 kept for POS.
	ids := []string{f.listings[smShopify]}
	for _, code := range []string{"woocommerce", "lazada"} {
		var channel, listing string
		if err := f.db.Pool.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status)
			VALUES($1,$2::text,$2::text,'marketplace','simulated','connected') RETURNING id::text`, smShop, code).Scan(&channel); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Pool.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
			external_verified_at,quantity_basis,listed,allocation_state,woocommerce_stock_managed)
			VALUES($1,$2,$3,'1001',CASE WHEN $4::boolean THEN 'wc:1001:1002' ELSE '1002' END,clock_timestamp(),'ats',true,'excluded',CASE WHEN $4 THEN true END) RETURNING id::text`, channel, smVariant, smSKU, code == "woocommerce").Scan(&listing); err != nil {
			t.Fatal(err)
		}
		if err := f.adapter.base.Report(ctx, channel, smSKU, 0); err != nil {
			t.Fatal(err)
		}
		if code == "lazada" {
			smExec(t, f.db, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status) VALUES($1,$2,'12345','vn','connected')`, channel, smShop)
			smExec(t, f.db, `INSERT INTO lazada_order_poll_checkpoints(channel_id,cursor_at,last_success_at) VALUES($1,now(),now())`, channel)
		}
		ids = append(ids, listing)
	}
	mode, qty, revision := posquota.Dedicated, int64(3), int64(1)
	shared, err := f.service.PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: smVariant, ListingIDs: ids, StockMode: StockModeShared, DesiredPOSMode: &mode, DesiredPOSQuota: &qty, POSRevision: &revision, ActorUserID: actor})
	if err != nil {
		t.Fatal(err)
	}
	f.execute(t, shared)
	f.service.WithAllocationReader(f.adapter)
	request := AllocationPreviewRequest{VariantID: smVariant, ListingIDs: ids, Interactive: true, StockModeAdvice: true, ActorUserID: actor,
		ScenarioReview: []byte(`{"mode":"split"}`), StockMode: StockModeSplit, Weights: map[string]int64{"shopify": 2, "woocommerce": 1, "lazada": 1},
		ReviewedBefore: map[string]int64{ids[0]: 4, ids[1]: 4, ids[2]: 4}, ReviewedAfter: map[string]int64{ids[0]: 2, ids[1]: 1, ids[2]: 1}}
	split, err := f.service.PreviewAllocation(ctx, request)
	if err != nil || !split.CanExecute || len(split.Items) != 3 || split.OnlineBudget != 4 || split.PlannedPOSRemaining != 3 {
		t.Fatalf("three-channel plan: %v, issues=%v items=%+v", err, split.Issues, split.Items)
	}
	var count int
	if err = f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM allocation_plan_items WHERE plan_id=$1 AND listing_id<>$2`, split.ID, f.listings[smEbay]).Scan(&count); err != nil || count != 3 {
		t.Fatalf("wrong plan items: %d %v", count, err)
	}
	request.ListingIDs = ids[:2]
	delete(request.ReviewedBefore, ids[2])
	delete(request.ReviewedAfter, ids[2])
	request.Weights = map[string]int64{"shopify": 1, "woocommerce": 1}
	request.ReviewedAfter[ids[1]] = 2
	if _, err = f.service.PreviewAllocation(ctx, request); !errors.Is(err, ErrAllocationPlanConflict) {
		t.Fatalf("missing participating channel: %v", err)
	}
}
