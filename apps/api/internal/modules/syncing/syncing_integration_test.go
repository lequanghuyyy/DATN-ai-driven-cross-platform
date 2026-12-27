//go:build integration

package syncing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	sku41 = "SHOE-001-BLK-41"
	sku42 = "SHOE-001-BLK-42"
	v41   = "20000000-0000-4000-8000-000000000001"
	v42   = "20000000-0000-4000-8000-000000000002"

	channelA = "30000000-0000-4000-8000-000000000001"
	channelB = "30000000-0000-4000-8000-000000000002"
	channelC = "30000000-0000-4000-8000-000000000003"
	shopID   = "10000000-0000-4000-8000-0000000000f1"
)

type harness struct {
	db        *testdb.Database
	pool      *pgxpool.Pool
	repo      *Repository
	simulator *Simulator
	dispatch  *Dispatcher
	orders    *orders.Service
	adjust    currentVersionAdjuster
}

// recorder is the factory every stock writer is given in this package's fixtures. It writes
// through the caller's transaction, which is the whole point — see outbox.SQLRecorder.
func recorder(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }

// currentVersionAdjuster adjusts from the balance as it stands now. The tests here are about
// what follows an adjustment; refusing a stale version is covered in the inventory package.
type currentVersionAdjuster struct {
	pool *pgxpool.Pool
	*inventory.AdjustService
}

func (a currentVersionAdjuster) Adjust(ctx context.Context, key string, req inventory.AdjustRequest) (inventory.Adjustment, error) {
	if req.ExpectedVersion == 0 {
		if err := a.pool.QueryRow(ctx, `SELECT b.version FROM inventory_balances b JOIN product_variants v ON v.id=b.variant_id WHERE v.sku=$1`, req.SKU).Scan(&req.ExpectedVersion); err != nil {
			return inventory.Adjustment{}, err
		}
	}
	return a.AdjustService.Adjust(ctx, key, req)
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Test Shop','VND')`, shopID)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status) VALUES
		($1,$3,'shop-a','Simulator A','marketplace','simulated','connected'),
		($2,$3,'shop-b','Simulator B','marketplace','simulated','connected')`, channelA, channelB, shopID)
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 50 WHERE variant_id IN ($1::uuid,$2::uuid)`, v41, v42)
	// Both demo SKUs are listed on BOTH channels, so every event in this file has somewhere
	// real to fan out to. A SKU listed on one channel only would make "delivered to two"
	// untestable and would hide a fan-out bug behind a fixture that only ever needed one push.
	listBoth(t, d, v41, sku41, "SHOE-001-BLK-41", "SHOE-001-BLK-41")
	listBoth(t, d, v42, sku42, "SHOE-001-BLK-42", "SHOE-001-BLK-42")

	pool := d.Pool
	simulator := NewSimulator(pool)
	dispatcher := NewDispatcher(pool, simulator, nil)
	dispatcher.BaseBackoff = time.Millisecond
	return &harness{
		db: d, pool: pool, repo: NewRepository(pool), simulator: simulator, dispatch: dispatcher,
		orders: orders.NewService(pool).WithEvents(recorder),
		adjust: currentVersionAdjuster{pool, inventory.NewAdjustService(pool).WithEvents(recorder)},
	}
}

// listOne maps one SKU onto one channel. It is deliberately per-channel: the channel's own
// identifiers are part of what is being tested, so a helper that assigned both channels at
// once could only ever produce one shape of data.
func listOne(t *testing.T, d *testdb.Database, channelID, variantID, externalSKU string) {
	t.Helper()
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed,allocation_state)
		VALUES ($1,$2::uuid,$3,true,'participating')`, channelID, variantID, externalSKU)
}

func listBoth(t *testing.T, d *testdb.Database, variantID, sku, externalA, externalB string) {
	t.Helper()
	listOne(t, d, channelA, variantID, externalA)
	listOne(t, d, channelB, variantID, externalB)
}

func mustExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// drain runs the dispatcher until nothing is claimable, and fails rather than looping
// forever. A dispatcher that cannot make progress must surface as a failing test, not as a
// hang that a CI timeout eventually kills with no explanation.
func (h *harness) drain(t *testing.T, maxPasses int) {
	t.Helper()
	for i := 0; i < maxPasses; i++ {
		n, err := h.dispatch.Step(context.Background())
		if err != nil {
			t.Fatalf("dispatch step %d: %v", i, err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("dispatcher still had work after the pass limit")
}

func (h *harness) latest(t *testing.T, sku string) Event {
	t.Helper()
	list, err := h.repo.List(context.Background(), ListParams{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range list.Events {
		if event.SKU == sku {
			return event
		}
	}
	t.Fatalf("no event for %s", sku)
	return Event{}
}

func TestAnAdjustmentIsRecordedInTheSameTransactionAsTheChange(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-adjust-1",
		inventory.AdjustRequest{SKU: sku41, Delta: 5, Reason: "goods in"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	event := h.latest(t, sku41)
	if event.Operation != outbox.OpAdjusted || event.Source != outbox.SourceAdjust {
		t.Fatalf("expected an adjustment event, got %s/%s", event.Operation, event.Source)
	}
	if event.After.OnHand != 55 {
		t.Fatalf("after.on_hand = %d, want 55", event.After.OnHand)
	}
	if event.Before.OnHand != 50 {
		t.Fatalf("before.on_hand = %d, want 50", event.Before.OnHand)
	}
	if event.After.AvailableToSell != event.After.OnHand-event.After.Reserved-event.After.SafetyBuffer {
		t.Fatalf("the stored snapshot is not the core's own arithmetic: %+v", event.After)
	}
	if event.Version <= 0 {
		t.Fatalf("version = %d, want a positive balance version", event.Version)
	}
}

func TestAnOrderSaleRecordsBothTheHoldAndTheSale(t *testing.T) {
	h := newHarness(t)
	if _, err := h.orders.Create(context.Background(), "sync-order-1", orders.CreateRequest{
		Reference: "SYNC-1", ChannelCode: "pos",
		Lines: []orders.Line{{SKU: sku41, Quantity: 2}},
	}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	list, err := h.repo.List(context.Background(), ListParams{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var reserved, sold int
	for _, event := range list.Events {
		if event.SKU != sku41 || event.Source != outbox.SourcePOS {
			continue
		}
		switch event.Operation {
		case outbox.OpReserved:
			reserved++
		case outbox.OpSold:
			sold++
		}
	}
	if reserved != 1 || sold != 1 {
		t.Fatalf("expected one reserved and one sold event, got %d/%d", reserved, sold)
	}
	// The sell event's before must show the hold still on the balance, or the two events
	// describe two unrelated transactions.
	for _, event := range list.Events {
		if event.Operation == outbox.OpSold {
			if event.Before.Reserved != 2 || event.After.Reserved != 0 {
				t.Fatalf("sell event does not show the hold converting: before=%+v after=%+v", event.Before, event.After)
			}
			if event.Before.OnHand != event.After.OnHand+2 {
				t.Fatalf("sell event does not show on_hand falling by 2: %+v -> %+v", event.Before, event.After)
			}
		}
	}
}

func TestARolledBackChangeLeavesNoEventBehind(t *testing.T) {
	h := newHarness(t)
	// An oversize cart is refused whole. If the event were written outside the transaction,
	// this is exactly the case that would leave one: stock unmoved, a Sync Center row saying
	// something happened.
	_, err := h.orders.Create(context.Background(), "sync-order-rollback", orders.CreateRequest{
		Reference: "SYNC-RB", ChannelCode: "pos",
		Lines: []orders.Line{{SKU: sku41, Quantity: 2147483647}},
	})
	if !errors.Is(err, reservations.ErrInsufficientStock) && !errors.Is(err, orders.ErrValidation) {
		t.Fatalf("expected the oversized cart to be refused, got %v", err)
	}
	var count int
	if err := h.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM sync_events WHERE sku = $1`, sku41).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("a refused sale left %d events behind", count)
	}
}

func TestAVariantNoChannelListsIsRecordedRatherThanDropped(t *testing.T) {
	h := newHarness(t)
	// An unlisted SKU still changes stock, and "the core moved and nobody was told" is a fact
	// the Sync Center has to be able to show.
	mustExec(t, h.db, `DELETE FROM channel_listings WHERE variant_id = $1::uuid`, v42)
	mustExec(t, h.db, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,$2::uuid,'SHOE-001-BLK-42',false)`, channelB, v42)
	if _, err := h.adjust.Adjust(context.Background(), "sync-unlisted",
		inventory.AdjustRequest{SKU: sku42, Delta: 1, Reason: "unlisted sku"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	event := h.latest(t, sku42)
	if event.State != StateDelivered {
		t.Fatalf("event ended %s: %s", event.State, event.LastError)
	}
	if len(event.DeliveredChannels) != 0 {
		t.Fatalf("an unlisted SKU was pushed to %v", event.DeliveredChannels)
	}
}

func TestTheSimulatorRefusesAnyChannelThatIsNotSimulated(t *testing.T) {
	h := newHarness(t)
	const realChannel = "30000000-0000-4000-8000-000000000009"
	mustExec(t, h.db, `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'real-shop','A real sandbox','marketplace','sandbox','connected')`, realChannel, shopID)
	_, err := h.simulator.Channel(context.Background(), realChannel)
	var refused *RefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("the simulator accepted a sandbox channel: %v", err)
	}
	if refused.Reason == "" {
		t.Fatal("the refusal gives no reason, so an operator cannot act on it")
	}
}

func TestAStalePushNeverMovesAListingBackwards(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-v1",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "first"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	first := h.latest(t, sku41)
	mustExec(t, h.db, `UPDATE channel_listings SET pushed_version = $2::bigint, pushed_on_hand = 999
		WHERE channel_id = $1::uuid`, channelA, first.Version+10)
	var onHand int64
	if err := h.pool.QueryRow(context.Background(),
		`SELECT pushed_on_hand FROM channel_listings WHERE channel_id = $1::uuid`, channelA).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != 999 {
		t.Fatalf("fixture did not take: pushed_on_hand = %d", onHand)
	}
	// A new event at a LOWER version than the listing already carries must not overwrite it.
	if _, err := h.adjust.Adjust(context.Background(), "sync-v2",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "second"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	if err := h.pool.QueryRow(context.Background(),
		`SELECT pushed_on_hand FROM channel_listings WHERE channel_id = $1::uuid`, channelA).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != 999 {
		t.Fatalf("a push from an older version overwrote a newer one: %d", onHand)
	}
}

// A superseded push echoes the quantity the channel already holds, never the balance version.
// The two are both integers, so returning the version as a quantity typechecked and only a
// test that reads the reported number can catch it.
func TestASupersededPushEchoesTheHeldQuantityNotTheVersion(t *testing.T) {
	h := newHarness(t)
	var listingID string
	if err := h.pool.QueryRow(context.Background(),
		`SELECT id::text FROM channel_listings WHERE channel_id = $1::uuid AND variant_id = $2::uuid`,
		channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE channel_listings SET quantity_basis = 'ats', pushed_version = 7,
		pushed_quantity = 3, reported_quantity = 3 WHERE id = $1::uuid`, listingID)
	mustExec(t, h.db, `INSERT INTO simulated_channel_inventory
		(listing_id,channel_id,external_sku,actual_quantity,remote_version,remote_revision)
		VALUES ($1::uuid,$2::uuid,'SHOE-001-BLK-41',3,7,1)`, listingID, channelA)

	result, err := h.simulator.Push(context.Background(), PushRequest{
		ChannelID: channelA, ListingID: listingID, VariantID: v41, SKU: sku41,
		ExternalSKU: "SHOE-001-BLK-41", Quantity: 5, OnHand: 8, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Accepted {
		t.Fatal("a superseded push was not accepted; it is a no-op, not a failure")
	}
	if result.Reported != 3 {
		t.Fatalf("superseded push reported %d, want the held quantity 3 — reporting the version 7 would make drift compare a version against a quantity", result.Reported)
	}
}

func TestAnEventWithAnUnreadableSnapshotIsNotRenderedAsAHistoryRow(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-corrupt",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "corrupt"}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE sync_events SET after = '{"on_hand":-5}'::jsonb`)
	_, err := h.repo.List(context.Background(), ListParams{Limit: 10})
	if !errors.Is(err, ErrInconsistent) {
		t.Fatalf("a corrupt snapshot read as history: %v", err)
	}
}
