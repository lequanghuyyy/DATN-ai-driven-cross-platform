//go:build integration

package syncing

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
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
	adjust    *inventory.AdjustService
}

type selectiveFailureDeliverer struct {
	base       *Simulator
	failID     string
	fail       bool
	pushCounts map[string]int
}

type channelOutcomeDeliverer struct {
	base     *Simulator
	blocked  string
	verified string
}

type rateLimitOnceDeliverer struct {
	base       *Simulator
	failID     string
	mu         sync.Mutex
	pushCounts map[string]int
}

type blockingFirstPushDeliverer struct {
	base    *Simulator
	once    sync.Once
	entered chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   map[string]int
}

func (d *channelOutcomeDeliverer) Channel(ctx context.Context, id string) (string, error) {
	return d.base.Channel(ctx, id)
}

func (d *channelOutcomeDeliverer) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	if req.ChannelID == d.blocked {
		return PushResult{EvidenceAvailable: true, VerificationStatus: "BLOCKED", EvidenceErrorCode: "WRITE_DISABLED"},
			&RefusedError{Channel: req.ChannelCode, Reason: "channel inventory writer is disabled"}
	}
	result, err := d.base.Push(ctx, req)
	if err == nil && req.ChannelID == d.verified {
		result.VerificationStatus = "VERIFIED"
		result.EvidenceAvailable = true
		result.RemoteAfterKnown = true
		result.RemoteBeforeKnown = true
		result.RemoteBefore = result.Reported
		result.MutationAcknowledged = true
		result.VerifiedAt = time.Now().UTC()
	}
	return result, err
}

func (d *selectiveFailureDeliverer) Channel(ctx context.Context, id string) (string, error) {
	return d.base.Channel(ctx, id)
}

func (d *selectiveFailureDeliverer) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	d.pushCounts[req.ChannelID]++
	if d.fail && req.ChannelID == d.failID {
		return PushResult{}, errors.New("selective transport failure")
	}
	return d.base.Push(ctx, req)
}

func (d *rateLimitOnceDeliverer) Channel(ctx context.Context, id string) (string, error) {
	return d.base.Channel(ctx, id)
}

func (d *rateLimitOnceDeliverer) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	d.mu.Lock()
	d.pushCounts[req.ChannelID]++
	count := d.pushCounts[req.ChannelID]
	d.mu.Unlock()
	if req.ChannelID == d.failID && count == 1 {
		return PushResult{EvidenceAvailable: true, VerificationStatus: "DEFERRED", EvidenceErrorCode: "RATE_LIMITED"},
			&DeferredError{Reason: "eBay rate limit", RetryAfter: time.Millisecond}
	}
	result, err := d.base.Push(ctx, req)
	if err == nil {
		result.EvidenceAvailable = true
		result.VerificationStatus = "VERIFIED"
		result.RemoteBeforeKnown = true
		result.RemoteAfterKnown = true
		result.MutationAcknowledged = true
		result.VerifiedAt = time.Now().UTC()
	}
	return result, err
}

func (d *blockingFirstPushDeliverer) Channel(ctx context.Context, id string) (string, error) {
	return d.base.Channel(ctx, id)
}

func (d *blockingFirstPushDeliverer) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	d.mu.Lock()
	d.calls[req.ChannelID]++
	d.mu.Unlock()
	first := false
	d.once.Do(func() {
		first = true
		close(d.entered)
	})
	if first {
		select {
		case <-d.release:
			return PushResult{}, errors.New("first channel delivery timed out")
		case <-ctx.Done():
			return PushResult{}, ctx.Err()
		}
	}
	return d.base.Push(ctx, req)
}

// recorder is the factory every stock writer is given in this package's fixtures. It writes
// through the caller's transaction, which is the whole point — see outbox.SQLRecorder.
func recorder(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }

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
	listBoth(t, d, v41, sku41, "SKU-A-001", "SKU-B-001")
	listBoth(t, d, v42, sku42, "SKU-A-002", "SKU-B-002")

	pool := d.Pool
	simulator := NewSimulator(pool)
	dispatcher := NewDispatcher(pool, simulator, nil)
	dispatcher.BaseBackoff = time.Millisecond
	return &harness{
		db: d, pool: pool, repo: NewRepository(pool), simulator: simulator, dispatch: dispatcher,
		orders: orders.NewService(pool).WithEvents(recorder),
		adjust: inventory.NewAdjustService(pool).WithEvents(recorder),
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

func TestManualRetryReopensDeadDeliveryWithoutRepeatingInventoryBusinessWork(t *testing.T) {
	h := newHarness(t)
	// The first channel is refused, but fan-out must still finish the second channel. Manual
	// retry reopens only the blocked channel and must not repeat the successful mutation.
	h.simulator.RefuseNext(1, "channel refused")
	if _, err := h.adjust.Adjust(context.Background(), "manual-retry-adjust", inventory.AdjustRequest{SKU: sku41, Delta: 3, Reason: "receipt"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	event := h.latest(t, sku41)
	if event.State != StateDead {
		t.Fatalf("setup event ended %s, want dead after simulated channel refusal", event.State)
	}
	var deadJobs, succeededJobs, succeededAttempts int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE status='dead'),
		count(*) FILTER (WHERE status='succeeded'),COALESCE(sum(attempts) FILTER (WHERE status='succeeded'),0)
		FROM sync_jobs WHERE event_id=$1::uuid`, event.EventID).Scan(&deadJobs, &succeededJobs, &succeededAttempts); err != nil {
		t.Fatal(err)
	}
	if deadJobs != 1 || succeededJobs != 1 || succeededAttempts != 1 {
		t.Fatalf("initial fan-out jobs dead=%d succeeded=%d successful attempts=%d, want 1/1/1", deadJobs, succeededJobs, succeededAttempts)
	}
	var beforeOnHand, beforeReserved, beforeBuffer, beforeVersion int64
	if err := h.pool.QueryRow(context.Background(), `SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances WHERE variant_id = $1::uuid`, v41).
		Scan(&beforeOnHand, &beforeReserved, &beforeBuffer, &beforeVersion); err != nil {
		t.Fatal(err)
	}
	admin, err := auth.NewService(h.pool, time.Hour).CreateUser(context.Background(),
		"manual-retry-admin@example.test", "manual-retry-test-password", auth.RoleAdmin)
	if err != nil {
		t.Fatalf("create administrator: %v", err)
	}
	request, err := h.repo.RequestRetry(context.Background(), event.EventID, "retry-dead-event-001", admin.ID, "channel token renewed", "corr-manual-retry")
	if err != nil {
		t.Fatalf("request retry: %v", err)
	}
	if request.Status != "queued" || request.Repeated {
		t.Fatalf("first receipt = %+v, want queued/new", request)
	}
	duplicate, err := h.repo.RequestRetry(context.Background(), event.EventID, "retry-dead-event-001", admin.ID, "channel token renewed", "corr-manual-retry")
	if err != nil {
		t.Fatalf("repeat retry: %v", err)
	}
	if !duplicate.Repeated || duplicate.ID != request.ID {
		t.Fatalf("repeat receipt = %+v, want original %s", duplicate, request.ID)
	}
	var pendingJobs int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_jobs WHERE event_id = $1::uuid AND status = 'queued'`, event.EventID).Scan(&pendingJobs); err != nil {
		t.Fatal(err)
	}
	if pendingJobs != 1 {
		t.Fatalf("queued jobs = %d, want the one existing failed delivery reopened", pendingJobs)
	}
	var eventCount int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE event_id = $1::uuid`, event.EventID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 1 {
		t.Fatalf("event count for original committed change = %d, want 1", eventCount)
	}
	var afterOnHand, afterReserved, afterBuffer, afterVersion int64
	if err := h.pool.QueryRow(context.Background(), `SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances WHERE variant_id = $1::uuid`, v41).
		Scan(&afterOnHand, &afterReserved, &afterBuffer, &afterVersion); err != nil {
		t.Fatal(err)
	}
	if afterOnHand != beforeOnHand || afterReserved != beforeReserved || afterBuffer != beforeBuffer || afterVersion != beforeVersion {
		t.Fatalf("retry mutated inventory balance: before=(%d,%d,%d,v%d) after=(%d,%d,%d,v%d)", beforeOnHand, beforeReserved, beforeBuffer, beforeVersion, afterOnHand, afterReserved, afterBuffer, afterVersion)
	}
	h.drain(t, 10)
	if got := h.latest(t, sku41); got.EventID != event.EventID || got.State != StateDelivered {
		t.Fatalf("delivery retry result = %s/%s, want original event delivered", got.EventID, got.State)
	}
	var retryStatus string
	if err := h.pool.QueryRow(context.Background(), `SELECT status FROM sync_manual_retry_requests WHERE id = $1::uuid`, request.ID).Scan(&retryStatus); err != nil {
		t.Fatal(err)
	}
	if retryStatus != "recovered" {
		t.Fatalf("manual retry status = %s, want recovered", retryStatus)
	}
	history, err := h.repo.RetryHistory(context.Background(), event.EventID)
	if err != nil {
		t.Fatalf("read retry history: %v", err)
	}
	if len(history) < 3 {
		t.Fatalf("retry history has %d entries, want the retry request plus channel attempts", len(history))
	}
	manualAttempts := 0
	manualRequests := 0
	for _, item := range history {
		if item.Kind == "manual_request" {
			manualRequests++
			if item.Status != "recovered" || item.Reason != "channel token renewed" || item.RequestedBy == "" {
				t.Fatalf("manual retry request lost its terminal result or operator audit: %+v", item)
			}
			continue
		}
		if item.Kind != "attempt" || item.CorrelationID != "corr-manual-retry" {
			continue
		}
		manualAttempts++
		if item.Status != "succeeded" || item.Reason != "channel token renewed" || item.RequestedBy == "" {
			t.Fatalf("manual retry attempt lost result or operator audit: %+v", item)
		}
	}
	if manualAttempts != 1 {
		t.Fatalf("manual retry attempts = %d, want only the blocked channel to be retried", manualAttempts)
	}
	if manualRequests != 1 {
		t.Fatalf("manual retry request history rows = %d, want the persisted terminal receipt", manualRequests)
	}
	var finalOnHand, finalReserved, finalBuffer, finalVersion int64
	if err := h.pool.QueryRow(context.Background(), `SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances WHERE variant_id = $1::uuid`, v41).
		Scan(&finalOnHand, &finalReserved, &finalBuffer, &finalVersion); err != nil {
		t.Fatal(err)
	}
	if finalOnHand != beforeOnHand || finalReserved != beforeReserved || finalBuffer != beforeBuffer || finalVersion != beforeVersion {
		t.Fatalf("delivery retry changed inventory: before=(%d,%d,%d,v%d) after=(%d,%d,%d,v%d)", beforeOnHand, beforeReserved, beforeBuffer, beforeVersion, finalOnHand, finalReserved, finalBuffer, finalVersion)
	}
	var successfulAttemptsAfter int
	if err := h.pool.QueryRow(context.Background(), `SELECT COALESCE(sum(attempts),0) FROM sync_jobs WHERE event_id=$1::uuid AND channel_id=$2::uuid`, event.EventID, channelB).Scan(&successfulAttemptsAfter); err != nil {
		t.Fatal(err)
	}
	if successfulAttemptsAfter != 1 {
		t.Fatalf("already-successful channel attempts after retry = %d, want 1 (no duplicate mutation)", successfulAttemptsAfter)
	}
}

func TestEbayWriteDisabledDoesNotBlockShopifyFanout(t *testing.T) {
	h := newHarness(t)
	// Put Shopify first in the listing order. The result must be the same when eBay is
	// encountered after another channel has already completed its delivery.
	mustExec(t, h.db, `UPDATE channels SET code='shopify' WHERE id=$1::uuid`, channelA)
	mustExec(t, h.db, `UPDATE channels SET code='ebay' WHERE id=$1::uuid`, channelB)
	// This test double represents an adapter whose independent read-back matched. It does not
	// contact either marketplace and is not Sandbox acceptance evidence.
	h.dispatch.deliverer = &channelOutcomeDeliverer{base: h.simulator, blocked: channelB, verified: channelA}
	if _, err := h.adjust.Adjust(context.Background(), "sync-ebay-disabled-shopify", inventory.AdjustRequest{
		SKU: sku41, Delta: 1, Reason: "cross-channel regression",
	}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	event := h.latest(t, sku41)
	if event.State != StateDead || len(event.DeliveredChannels) != 1 || event.DeliveredChannels[0] != "shopify" {
		t.Fatalf("event state/channels = %s/%v, want blocked aggregate and Shopify delivery", event.State, event.DeliveredChannels)
	}
	var ebayStatus, shopifyStatus, shopifyEvidence string
	if err := h.pool.QueryRow(context.Background(), `SELECT status FROM sync_jobs WHERE event_id=$1::uuid AND channel_id=$2::uuid`, event.EventID, channelB).Scan(&ebayStatus); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT status FROM sync_jobs WHERE event_id=$1::uuid AND channel_id=$2::uuid`, event.EventID, channelA).Scan(&shopifyStatus); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT verification_status FROM channel_sync_evidence WHERE event_id=$1::text AND channel_id=$2::uuid ORDER BY created_at DESC LIMIT 1`, event.EventID, channelA).Scan(&shopifyEvidence); err != nil {
		t.Fatal(err)
	}
	if ebayStatus != "dead" || shopifyStatus != "succeeded" || shopifyEvidence != "VERIFIED" {
		t.Fatalf("eBay/Shopify/evidence = %s/%s/%s, want dead/succeeded/VERIFIED", ebayStatus, shopifyStatus, shopifyEvidence)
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

func TestAnEventReachesEveryChannelThatListsTheSKU(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-fanout",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "fan out"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	event := h.latest(t, sku41)
	if event.State != StateDelivered {
		t.Fatalf("event ended %s: %s", event.State, event.LastError)
	}
	if len(event.DeliveredChannels) != 2 {
		t.Fatalf("delivered to %v, want both simulator channels", event.DeliveredChannels)
	}
	jobs, err := h.repo.Jobs(context.Background(), ListParams{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, job := range jobs.Jobs {
		if job.EventID == event.EventID {
			seen[job.ChannelCode] = true
		}
	}
	if len(seen) != 2 {
		t.Fatalf("jobs recorded for %v, want one per channel", seen)
	}
}

func TestAVariantNoChannelListsIsRecordedRatherThanDropped(t *testing.T) {
	h := newHarness(t)
	// An unlisted SKU still changes stock, and "the core moved and nobody was told" is a fact
	// the Sync Center has to be able to show.
	mustExec(t, h.db, `DELETE FROM channel_listings WHERE variant_id = $1::uuid`, v42)
	mustExec(t, h.db, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,$2::uuid,'SKU-B-002',false)`, channelB, v42)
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

func TestATransportFailureIsRetriedAndThenDelivered(t *testing.T) {
	h := newHarness(t)
	h.simulator.FailNext(2)
	if _, err := h.adjust.Adjust(context.Background(), "sync-retry",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "retry path"}); err != nil {
		t.Fatal(err)
	}
	// Three passes: the first two fail, the third succeeds. Bounded rather than "until it
	// works" so a dispatcher that never recovers fails the test instead of hanging it.
	for i := 0; i < 12; i++ {
		if _, err := h.dispatch.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.drain(t, 10)
	event := h.latest(t, sku41)
	if event.State != StateDelivered {
		t.Fatalf("a retried event ended %s: %s", event.State, event.LastError)
	}
	if event.Attempts < 2 {
		t.Fatalf("attempts = %d; the failures were not counted", event.Attempts)
	}
	if len(event.DeliveredChannels) != 2 {
		t.Fatalf("delivered to %v after retrying, want both channels", event.DeliveredChannels)
	}
}

func TestScopedSimulatorFaultAffectsOnlySelectedChannelAndSKU(t *testing.T) {
	h := newHarness(t)
	h.simulator.ConfigureFault(1, 0, channelA, sku41, "")

	if _, err := h.adjust.Adjust(context.Background(), "sync-scoped-fault-a", inventory.AdjustRequest{
		SKU: sku41, Delta: 1, Reason: "scoped simulator fault",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	var failedA, succeededA, failedB, succeededB int
	if err := h.pool.QueryRow(context.Background(), `SELECT
		count(*) FILTER (WHERE j.channel_id=$2::uuid AND a.status='failed'),
		count(*) FILTER (WHERE j.channel_id=$2::uuid AND a.status='succeeded'),
		count(*) FILTER (WHERE j.channel_id=$3::uuid AND a.status='failed'),
		count(*) FILTER (WHERE j.channel_id=$3::uuid AND a.status='succeeded')
		FROM sync_job_attempts a JOIN sync_jobs j ON j.id=a.job_id
		WHERE j.event_id=(SELECT event_id FROM sync_events WHERE sku=$1 ORDER BY id DESC LIMIT 1)`,
		sku41, channelA, channelB).Scan(&failedA, &succeededA, &failedB, &succeededB); err != nil {
		t.Fatal(err)
	}
	if failedA != 1 || succeededA != 1 || failedB != 0 || succeededB != 1 {
		t.Fatalf("scoped attempts A failed/succeeded=%d/%d B=%d/%d; want 1/1 and 0/1", failedA, succeededA, failedB, succeededB)
	}

	// The still-pending fault is scoped to SKU 41. A separate business change for SKU 42
	// must pass both channels, and the simulator fault must not create or replay that change.
	if _, err := h.adjust.Adjust(context.Background(), "sync-scoped-fault-b", inventory.AdjustRequest{
		SKU: sku42, Delta: 1, Reason: "scope isolation",
	}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	if event := h.latest(t, sku42); event.State != StateDelivered || len(event.DeliveredChannels) != 2 {
		t.Fatalf("unmatched scope result = %s/%v, want delivered to both channels", event.State, event.DeliveredChannels)
	}
	var events41, events42, onHand41, onHand42 int64
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE sku=$1`, sku41).Scan(&events41); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE sku=$1`, sku42).Scan(&events42); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&onHand41); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, v42).Scan(&onHand42); err != nil {
		t.Fatal(err)
	}
	if onHand41 != 51 || onHand42 != 51 || events41 != 1 || events42 != 1 {
		t.Fatalf("business state changed unexpectedly: quantities SKU41=%d SKU42=%d events=%d/%d", onHand41, onHand42, events41, events42)
	}
}

func TestRetryDoesNotRepeatPreviouslyAcknowledgedChannel(t *testing.T) {
	h := newHarness(t)
	mustExec(t, h.db, `UPDATE channels SET code='ebay' WHERE id=$1::uuid`, channelA)
	mustExec(t, h.db, `UPDATE channels SET code='shopify' WHERE id=$1::uuid`, channelB)
	deliverer := &selectiveFailureDeliverer{
		base: h.simulator, failID: channelB, fail: true,
		pushCounts: make(map[string]int),
	}
	h.dispatch.deliverer = deliverer
	if _, err := h.adjust.Adjust(context.Background(), "sync-partial-fanout",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "partial fanout recovery"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if deliverer.pushCounts[channelA] != 1 || deliverer.pushCounts[channelB] != 1 {
		t.Fatalf("first attempt push counts A/B = %d/%d, want 1/1", deliverer.pushCounts[channelA], deliverer.pushCounts[channelB])
	}
	deliverer.fail = false
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at = clock_timestamp() WHERE state = 'failed'`)
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if deliverer.pushCounts[channelA] != 1 || deliverer.pushCounts[channelB] != 2 {
		t.Fatalf("retry push counts A/B = %d/%d, want acknowledged A not repeated and B retried once", deliverer.pushCounts[channelA], deliverer.pushCounts[channelB])
	}
	event := h.latest(t, sku41)
	if event.State != StateDelivered || len(event.DeliveredChannels) != 2 {
		t.Fatalf("partial fanout recovery state/channels = %s/%v, want delivered to both", event.State, event.DeliveredChannels)
	}
}

func TestEbayRateLimitDoesNotBlockOrRepeatShopifyDelivery(t *testing.T) {
	h := newHarness(t)
	mustExec(t, h.db, `UPDATE channels SET code='ebay' WHERE id=$1::uuid`, channelA)
	mustExec(t, h.db, `UPDATE channels SET code='shopify' WHERE id=$1::uuid`, channelB)
	deliverer := &rateLimitOnceDeliverer{base: h.simulator, failID: channelA, pushCounts: make(map[string]int)}
	h.dispatch.deliverer = deliverer
	if _, err := h.adjust.Adjust(context.Background(), "sync-ebay-rate-limit-shopify", inventory.AdjustRequest{
		SKU: sku41, Delta: 1, Reason: "eBay rate limit fanout regression",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if deliverer.pushCounts[channelA] != 1 || deliverer.pushCounts[channelB] != 1 {
		t.Fatalf("first delivery attempts eBay/Shopify=%d/%d, want 1/1", deliverer.pushCounts[channelA], deliverer.pushCounts[channelB])
	}
	var eventID string
	if err := h.pool.QueryRow(context.Background(), `SELECT event_id::text FROM sync_events WHERE sku=$1 ORDER BY id DESC LIMIT 1`, sku41).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	var ebayStatus, shopifyStatus string
	if err := h.pool.QueryRow(context.Background(), `SELECT status FROM sync_jobs WHERE event_id=$1::uuid AND channel_id=$2::uuid`, eventID, channelA).Scan(&ebayStatus); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT status FROM sync_jobs WHERE event_id=$1::uuid AND channel_id=$2::uuid`, eventID, channelB).Scan(&shopifyStatus); err != nil {
		t.Fatal(err)
	}
	if ebayStatus != "failed" || shopifyStatus != "succeeded" {
		t.Fatalf("first delivery job states eBay/Shopify=%s/%s, want failed/succeeded", ebayStatus, shopifyStatus)
	}
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE event_id=$1::uuid`, eventID)
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if deliverer.pushCounts[channelA] != 2 || deliverer.pushCounts[channelB] != 1 {
		t.Fatalf("retry attempts eBay/Shopify=%d/%d, want retry eBay once and no duplicate Shopify write", deliverer.pushCounts[channelA], deliverer.pushCounts[channelB])
	}
	if event := h.latest(t, sku41); event.State != StateDelivered || len(event.DeliveredChannels) != 2 {
		t.Fatalf("retried event state/channels=%s/%v, want delivered to both", event.State, event.DeliveredChannels)
	}
}

func TestConcurrentDispatchersKeepRetryableChannelClaimedOnce(t *testing.T) {
	h := newHarness(t)
	deliverer := &blockingFirstPushDeliverer{base: h.simulator, entered: make(chan struct{}), release: make(chan struct{}), calls: make(map[string]int)}
	h.dispatch.deliverer = deliverer
	if _, err := h.adjust.Adjust(context.Background(), "sync-concurrent-dispatchers", inventory.AdjustRequest{
		SKU: sku41, Delta: 1, Reason: "concurrent dispatcher regression",
	}); err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan error, 1)
	go func() {
		_, err := h.dispatch.Step(context.Background())
		firstDone <- err
	}()
	select {
	case <-deliverer.entered:
	case <-time.After(5 * time.Second):
		close(deliverer.release)
		t.Fatal("first dispatcher did not reach the channel adapter")
	}
	second := NewDispatcher(h.pool, deliverer, nil)
	claimed, err := second.Step(context.Background())
	if err != nil || claimed != 0 {
		close(deliverer.release)
		t.Fatalf("second dispatcher claimed=%d err=%v while first held the event lease; want no claim", claimed, err)
	}
	close(deliverer.release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	var eventID string
	if err := h.pool.QueryRow(context.Background(), `SELECT event_id::text FROM sync_events WHERE sku=$1 ORDER BY id DESC LIMIT 1`, sku41).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE event_id=$1::uuid`, eventID)
	if _, err := second.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	deliverer.mu.Lock()
	callsA, callsB := deliverer.calls[channelA], deliverer.calls[channelB]
	deliverer.mu.Unlock()
	if callsA != 2 || callsB != 1 {
		t.Fatalf("dispatcher calls A/B=%d/%d, want failed listing retried once and successful listing not repeated", callsA, callsB)
	}
	if event := h.latest(t, sku41); event.State != StateDelivered || len(event.DeliveredChannels) != 2 {
		t.Fatalf("concurrent dispatch recovery state/channels=%s/%v, want delivered to both", event.State, event.DeliveredChannels)
	}
}

func TestARefusalIsNotRetried(t *testing.T) {
	h := newHarness(t)
	hub := NewHub()
	frames := hub.Subscribe()
	h.dispatch = h.dispatch.WithHub(hub)
	defer hub.Unsubscribe(frames)
	// Five refusals queued. If a refusal were retried, the event would consume all five and
	// end 'failed' rather than 'dead'; the assertion below is on the dead-letter AND on the
	// attempt count, because the count is what proves it was not retried.
	h.simulator.RefuseNext(5, "listing archived on this channel")
	if _, err := h.adjust.Adjust(context.Background(), "sync-refuse",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "refusal path"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)
	event := h.latest(t, sku41)
	if event.State != StateDead {
		t.Fatalf("a refusal ended %s, want dead: %s", event.State, event.LastError)
	}
	if event.Attempts != 1 {
		t.Fatalf("attempts = %d; a refusal must not be retried", event.Attempts)
	}
	if event.LastError == "" {
		t.Fatal("the dead-letter carries no reason")
	}
	if len(event.DeliveredChannels) != 0 {
		t.Fatalf("dead event claims successful channel delivery: %v", event.DeliveredChannels)
	}
	var deadJobs, succeededJobs int
	if err := h.pool.QueryRow(context.Background(), `SELECT
		count(*) FILTER (WHERE status = 'dead'), count(*) FILTER (WHERE status = 'succeeded')
		FROM sync_jobs WHERE event_id = $1::uuid`, event.EventID).Scan(&deadJobs, &succeededJobs); err != nil {
		t.Fatal(err)
	}
	if deadJobs != 1 || succeededJobs != 0 {
		t.Fatalf("refusal jobs dead/succeeded = %d/%d, want 1/0", deadJobs, succeededJobs)
	}
	select {
	case frame := <-frames:
		t.Fatalf("permanently refused event emitted an SSE completion: %+v", frame)
	default:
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

// The target comes from global ATS but is a quota, not the full global number repeated on
// every channel. With two equal channels and ATS 51, deterministic targets are 26 and 25.
func TestThePushAllocatesAvailableToSellInsteadOfRepeatingIt(t *testing.T) {
	h := newHarness(t)
	// A hold sitting on the balance before the movement. The adjustment then raises on_hand to
	// 61 with the 10 still held, so available-to-sell is 51.
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand = 60, reserved = 10, safety_buffer = 0 WHERE variant_id = $1::uuid`, v41)
	if _, err := h.adjust.Adjust(context.Background(), "sync-ats",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "receive while held"}); err != nil {
		t.Fatal(err)
	}
	h.drain(t, 10)

	var pushedQuantity, pushedOnHand, reportedQuantity, targetQuantity int64
	var basis string
	if err := h.pool.QueryRow(context.Background(),
		`SELECT target_quantity, pushed_quantity, pushed_on_hand, reported_quantity, quantity_basis
		 FROM channel_listings WHERE channel_id = $1::uuid AND variant_id = $2::uuid`,
		channelA, v41).Scan(&targetQuantity, &pushedQuantity, &pushedOnHand, &reportedQuantity, &basis); err != nil {
		t.Fatal(err)
	}
	if targetQuantity != 26 || pushedQuantity != targetQuantity {
		t.Fatalf("target/pushed = %d/%d, want 26/26", targetQuantity, pushedQuantity)
	}
	if pushedOnHand != 61 {
		t.Fatalf("pushed_on_hand = %d, want the gross 61 dual-written", pushedOnHand)
	}
	if pushedQuantity == pushedOnHand {
		t.Fatal("the sellable number equals the gross number; a hold is not being subtracted")
	}
	if reportedQuantity != 26 {
		t.Fatalf("reported_quantity = %d, want what the channel echoed: 26", reportedQuantity)
	}
	if basis != "ats" {
		t.Fatalf("quantity_basis = %q, want ats", basis)
	}

	var total int64
	if err := h.pool.QueryRow(context.Background(),
		`SELECT sum(pushed_quantity)::bigint FROM channel_listings WHERE variant_id=$1::uuid`, v41).Scan(&total); err != nil {
		t.Fatal(err)
	}
	event := h.latest(t, sku41)
	if event.After.AvailableToSell != total {
		t.Fatalf("global ATS is %d but quota total is %d", event.After.AvailableToSell, total)
	}
}

func addThirdChannel(t *testing.T, h *harness, variantID string) {
	t.Helper()
	mustExec(t, h.db, `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'pos-web','POS/Web Simulator','website','simulated','connected')`, channelC, shopID)
	listOne(t, h.db, channelC, variantID, "POS-"+variantID[len(variantID)-4:])
}

func examplePolicy(t *testing.T) *QuotaPolicy {
	t.Helper()
	policy, err := NewQuotaPolicy(map[string]int64{"shop-a": 35, "shop-b": 25, "pos-web": 20})
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func setExampleBalance(t *testing.T, h *harness) {
	t.Helper()
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=100,reserved=10,safety_buffer=10,
		version=10,updated_at=clock_timestamp() WHERE variant_id=$1::uuid`, v41)
}

func readTargets(t *testing.T, h *harness) map[string]int64 {
	t.Helper()
	rows, err := h.pool.Query(context.Background(), `SELECT c.code,l.target_quantity
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		WHERE l.variant_id=$1::uuid ORDER BY c.code`, v41)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]int64{}
	for rows.Next() {
		var code string
		var target int64
		if err := rows.Scan(&code, &target); err != nil {
			t.Fatal(err)
		}
		got[code] = target
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPollingPublishesVerifiableQuotaExample(t *testing.T) {
	h := newHarness(t)
	addThirdChannel(t, h, v41)
	setExampleBalance(t, h)
	poller := NewPoller(h.pool, h.simulator, examplePolicy(t), nil)
	processed, err := poller.Step(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if processed != 5 { // Three listings for v41 and two existing listings for v42.
		t.Fatalf("processed %d listings, want 5", processed)
	}
	got := readTargets(t, h)
	want := map[string]int64{"shop-a": 35, "shop-b": 25, "pos-web": 20}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets=%v want=%v", got, want)
	}
	var total, pushed, reported int64
	if err := h.pool.QueryRow(context.Background(), `SELECT sum(target_quantity)::bigint,
		sum(pushed_quantity)::bigint,sum(reported_quantity)::bigint FROM channel_listings
		WHERE variant_id=$1::uuid`, v41).Scan(&total, &pushed, &reported); err != nil {
		t.Fatal(err)
	}
	if total != 80 || pushed != 80 || reported != 80 {
		t.Fatalf("target/pushed/reported totals=%d/%d/%d, want 80/80/80", total, pushed, reported)
	}
}

func TestSaleOnChannelAIsVisibleOnBAfterPolling(t *testing.T) {
	h := newHarness(t)
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=20,reserved=0,safety_buffer=0,
		version=1,updated_at=clock_timestamp() WHERE variant_id=$1::uuid`, v41)
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	poller := NewPoller(h.pool, h.simulator, policy, nil)
	if _, err := poller.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.orders.Create(context.Background(), "poll-sale-a", orders.CreateRequest{
		Reference: "POLL-A", ChannelCode: "shop-a", Lines: []orders.Line{{SKU: sku41, Quantity: 2}},
	}); err != nil {
		t.Fatal(err)
	}
	core, err := inventory.NewRepository(h.pool).Get(context.Background(), sku41)
	if err != nil {
		t.Fatal(err)
	}
	if core.OnHand != 18 || core.Reserved != 0 || core.AvailableToSell != 18 || core.Version != 3 {
		t.Fatalf("core after channel A sale: %+v", core)
	}
	if _, err := poller.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	var target, pushed, reported, version, latency int64
	if err := h.pool.QueryRow(context.Background(), `SELECT l.target_quantity,l.pushed_quantity,
		l.reported_quantity,l.pushed_version,a.latency_ms FROM channel_listings l
		JOIN inventory_poll_attempts a ON a.listing_id=l.id
		WHERE l.channel_id=$1::uuid AND l.variant_id=$2::uuid AND a.snapshot_version=3
		ORDER BY a.id DESC LIMIT 1`, channelB, v41).Scan(&target, &pushed, &reported, &version, &latency); err != nil {
		t.Fatal(err)
	}
	if target != 9 || pushed != 9 || reported != 9 || version != 3 || latency < 0 {
		t.Fatalf("channel B target/pushed/reported/version/latency=%d/%d/%d/%d/%d", target, pushed, reported, version, latency)
	}
	t.Logf("core commit -> channel B acknowledgement latency: %dms, snapshot version %d", latency, version)
}

func TestPollingRejectsStaleSnapshotVersion(t *testing.T) {
	h := newHarness(t)
	mustExec(t, h.db, `UPDATE inventory_balances SET version=10,updated_at=clock_timestamp() WHERE variant_id=$1::uuid`, v41)
	policy, _ := NewQuotaPolicy(nil)
	poller := NewPoller(h.pool, h.simulator, policy, nil)
	if _, err := poller.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := dbgen.New(h.pool).ListPollingCandidates(context.Background(), pgtype.Text{})
	if err != nil {
		t.Fatal(err)
	}
	var stale dbgen.ListPollingCandidatesRow
	for _, row := range rows {
		if row.ListingID != "" && row.VariantID == v41 {
			stale = row
			break
		}
	}
	stale.Version = 9
	didProcess, err := poller.pushCandidate(context.Background(), stale, 999)
	if err != nil || didProcess {
		t.Fatalf("stale candidate processed=%v err=%v", didProcess, err)
	}
	var target, pushedVersion int64
	if err := h.pool.QueryRow(context.Background(), `SELECT target_quantity,pushed_version
		FROM channel_listings WHERE id=$1::uuid`, stale.ListingID).Scan(&target, &pushedVersion); err != nil {
		t.Fatal(err)
	}
	if target == 999 || pushedVersion != 10 {
		t.Fatalf("stale version overwrote target/version: %d/%d", target, pushedVersion)
	}
}

func TestPollingFailureIsRecordedAndRecovers(t *testing.T) {
	h := newHarness(t)
	policy, _ := NewQuotaPolicy(nil)
	poller := NewPoller(h.pool, h.simulator, policy, nil)
	h.simulator.FailNext(1)
	if _, err := poller.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	var failed int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_poll_attempts
		WHERE status='failed' AND error IS NOT NULL`).Scan(&failed); err != nil || failed != 1 {
		t.Fatalf("failed attempts=%d err=%v", failed, err)
	}
	if _, err := poller.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	var succeeded int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_poll_attempts
		WHERE status='succeeded'`).Scan(&succeeded); err != nil || succeeded != 4 {
		t.Fatalf("successful attempts=%d err=%v, want all four listings recovered", succeeded, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := poller.Step(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled database read returned %v", err)
	}
	if _, err := poller.Step(context.Background()); err != nil {
		t.Fatalf("poller did not remain usable after a read failure: %v", err)
	}
}

func TestPollingSkipsInvalidMappingsAndNonSimulatedChannels(t *testing.T) {
	h := newHarness(t)
	mustExec(t, h.db, `DELETE FROM channel_listings`)
	const sandbox = "30000000-0000-4000-8000-000000000009"
	mustExec(t, h.db, `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'sandbox-shop','Sandbox','marketplace','sandbox','connected')`, sandbox, shopID)
	listOne(t, h.db, sandbox, v41, "SANDBOX-41")
	mustExec(t, h.db, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,$2::uuid,'UNLISTED-42',false)`, channelA, v42)
	policy, _ := NewQuotaPolicy(map[string]int64{"sandbox-shop": 1})
	poller := NewPoller(h.pool, h.simulator, policy, nil)
	processed, err := poller.Step(context.Background())
	if err != nil || processed != 1 {
		t.Fatalf("processed=%d err=%v", processed, err)
	}
	var status string
	var pushed *int64
	var target *int64
	if err := h.pool.QueryRow(context.Background(), `SELECT a.status,l.pushed_quantity
		FROM inventory_poll_attempts a JOIN channel_listings l ON l.id=a.listing_id
		WHERE l.channel_id=$1::uuid`, sandbox).Scan(&status, &pushed); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT l.target_quantity FROM channel_listings l
		WHERE l.channel_id=$1::uuid`, sandbox).Scan(&target); err != nil {
		t.Fatal(err)
	}
	if status != "skipped" || pushed != nil || target != nil {
		t.Fatalf("sandbox listing status=%s target=%v pushed=%v", status, target, pushed)
	}
	var unlistedAttempts int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_poll_attempts a
		JOIN channel_listings l ON l.id=a.listing_id WHERE NOT l.listed`).Scan(&unlistedAttempts); err != nil || unlistedAttempts != 0 {
		t.Fatalf("unlisted mapping received %d attempts err=%v", unlistedAttempts, err)
	}
}

func TestPollingAndEDATargetsMatchForTheSameSnapshot(t *testing.T) {
	policy := examplePolicy(t)
	pollHarness := newHarness(t)
	addThirdChannel(t, pollHarness, v41)
	setExampleBalance(t, pollHarness)
	if _, err := NewPoller(pollHarness.pool, pollHarness.simulator, policy, nil).Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	pollTargets := readTargets(t, pollHarness)

	edaHarness := newHarness(t)
	addThirdChannel(t, edaHarness, v41)
	setExampleBalance(t, edaHarness)
	snapshot := outbox.Snapshot{OnHand: 100, Reserved: 10, SafetyBuffer: 10, AvailableToSell: 80}
	if err := outbox.NewSQLRecorder(dbgen.New(edaHarness.pool)).Record(context.Background(), outbox.Event{
		VariantID: v41, SKU: sku41, Operation: outbox.OpAdjusted, Source: outbox.SourceAdjust,
		Before: snapshot, After: snapshot, Version: 10,
	}); err != nil {
		t.Fatal(err)
	}
	edaHarness.dispatch = NewDispatcher(edaHarness.pool, edaHarness.simulator, nil).WithAllocation(policy)
	edaHarness.drain(t, 10)
	edaTargets := readTargets(t, edaHarness)
	if !reflect.DeepEqual(pollTargets, edaTargets) {
		t.Fatalf("polling targets %v differ from EDA targets %v", pollTargets, edaTargets)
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
		VALUES ($1::uuid,$2::uuid,'SKU-A-001',3,7,1)`, listingID, channelA)

	result, err := h.simulator.Push(context.Background(), PushRequest{
		ChannelID: channelA, ListingID: listingID, VariantID: v41, SKU: sku41,
		ExternalSKU: "SKU-A-001", Quantity: 5, OnHand: 8, Version: 1,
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

func TestLateAcknowledgementCannotOverwriteNewerReportedQuantity(t *testing.T) {
	h := newHarness(t)
	var listingID string
	if err := h.pool.QueryRow(context.Background(),
		`SELECT id::text FROM channel_listings WHERE channel_id = $1::uuid AND variant_id = $2::uuid`,
		channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	queries := dbgen.New(h.pool)
	if _, err := queries.RecordListingPush(context.Background(), dbgen.RecordListingPushParams{
		ListingID: listingID, PushedVersion: 12, PushedQuantity: 8, PushedOnHand: 8,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.RecordListingReport(context.Background(), dbgen.RecordListingReportParams{
		ListingID: listingID, ReportedQuantity: 8, ReportVersion: 12,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.RecordListingReport(context.Background(), dbgen.RecordListingReportParams{
		ListingID: listingID, ReportedQuantity: 9, ReportVersion: 11,
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("late version 11 acknowledgement error = %v, want stale no-op", err)
	}
	var version, reported int64
	if err := h.pool.QueryRow(context.Background(),
		`SELECT pushed_version, reported_quantity FROM channel_listings WHERE id = $1::uuid`, listingID).
		Scan(&version, &reported); err != nil {
		t.Fatal(err)
	}
	if version != 12 || reported != 8 {
		t.Fatalf("listing version/report = %d/%d, want 12/8 after late ack", version, reported)
	}
}

func TestPushAndAcknowledgementPersistAtomically(t *testing.T) {
	h := newHarness(t)
	var listingID string
	var before int64
	if err := h.pool.QueryRow(context.Background(), `SELECT id::text, pushed_version
		FROM channel_listings WHERE channel_id = $1::uuid AND variant_id = $2::uuid`, channelA, v41).
		Scan(&listingID, &before); err != nil {
		t.Fatal(err)
	}
	version := before + 5
	req := PushRequest{Quantity: 7, OnHand: 7}
	if err := recordListingPush(context.Background(), h.pool, listingID, version, req, PushResult{Reported: -1}); err == nil {
		t.Fatal("invalid report unexpectedly committed")
	}
	var after int64
	if err := h.pool.QueryRow(context.Background(), `SELECT pushed_version FROM channel_listings WHERE id = $1::uuid`, listingID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("pushed_version after failed report = %d, want transaction rollback to %d", after, before)
	}
	if err := recordListingPush(context.Background(), h.pool, listingID, version, req, PushResult{Reported: 7}); err != nil {
		t.Fatalf("retry valid push/report for version %d: %v", version, err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT pushed_version, reported_quantity FROM channel_listings WHERE id = $1::uuid`, listingID).
		Scan(&after, &before); err != nil {
		t.Fatal(err)
	}
	if after != version || before != 7 {
		t.Fatalf("atomic listing push/report = %d/%d, want %d/7", after, before, version)
	}
}

func TestSupersededSnapshotHasDistinctNonSuccessJobStatus(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-superseded",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "supersede old snapshot"}); err != nil {
		t.Fatal(err)
	}
	event := h.latest(t, sku41)
	mustExec(t, h.db, `UPDATE channel_listings
		SET target_quantity = 0, target_version = $2 + 1, target_at = clock_timestamp()
		WHERE variant_id = $1::uuid`, v41, event.Version)
	h.drain(t, 10)

	var superseded, succeeded int
	if err := h.pool.QueryRow(context.Background(), `SELECT
		count(*) FILTER (WHERE status = 'superseded'),
		count(*) FILTER (WHERE status = 'succeeded')
		FROM sync_jobs WHERE event_id = $1::uuid`, event.EventID).Scan(&superseded, &succeeded); err != nil {
		t.Fatal(err)
	}
	if superseded != 2 || succeeded != 0 {
		t.Fatalf("jobs superseded/succeeded = %d/%d, want 2/0", superseded, succeeded)
	}
	event = h.latest(t, sku41)
	if event.State != StateDelivered || len(event.DeliveredChannels) != 0 {
		t.Fatalf("event state/channels = %s/%v, want processed event with no channel acknowledgement", event.State, event.DeliveredChannels)
	}
	metrics, err := h.repo.Metrics(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if metrics.Delivered != 0 || metrics.P50MS != 0 || metrics.P95MS != 0 {
		t.Fatalf("all-superseded event counted as channel acknowledgement: %+v", metrics)
	}
}

func TestMixedSupersededAndAcknowledgedJobsCountOnlyAcknowledgement(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-mixed-outcome",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "mixed channel outcome"}); err != nil {
		t.Fatal(err)
	}
	event := h.latest(t, sku41)
	mustExec(t, h.db, `UPDATE channel_listings
		SET target_quantity = 0, target_version = $2 + 1, target_at = clock_timestamp()
		WHERE channel_id = $3::uuid AND variant_id = $1::uuid`, v41, event.Version, channelA)
	h.drain(t, 10)

	all, err := h.repo.Metrics(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.repo.Metrics(context.Background(), channelA)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.repo.Metrics(context.Background(), channelB)
	if err != nil {
		t.Fatal(err)
	}
	if all.Delivered != 1 || a.Delivered != 0 || b.Delivered != 1 {
		t.Fatalf("acknowledgement counts all/A/B = %d/%d/%d, want 1/0/1", all.Delivered, a.Delivered, b.Delivered)
	}
	if event := h.latest(t, sku41); len(event.DeliveredChannels) != 1 || event.DeliveredChannels[0] != "shop-b" {
		t.Fatalf("mixed event acknowledged channels = %v, want [shop-b]", event.DeliveredChannels)
	}
}

func TestInventoryPublicationLogsOutcomeAndVersion(t *testing.T) {
	h := newHarness(t)
	var logs bytes.Buffer
	h.dispatch.logger = slog.New(slog.NewTextHandler(&logs, nil))

	if _, err := h.adjust.Adjust(context.Background(), "sync-log-retry",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "log retry"}); err != nil {
		t.Fatal(err)
	}
	h.simulator.FailNext(1)
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at = clock_timestamp() WHERE state = 'failed'`)
	h.drain(t, 10)

	if _, err := h.adjust.Adjust(context.Background(), "sync-log-superseded",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "log superseded"}); err != nil {
		t.Fatal(err)
	}
	event := h.latest(t, sku41)
	mustExec(t, h.db, `UPDATE channel_listings SET target_version = $2 + 1 WHERE variant_id = $1::uuid`, v41, event.Version)
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}

	if _, err := h.adjust.Adjust(context.Background(), "sync-log-dead",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "log dead"}); err != nil {
		t.Fatal(err)
	}
	h.simulator.RefuseNext(1, "archived")
	if _, err := h.dispatch.Step(context.Background()); err != nil {
		t.Fatal(err)
	}

	text := logs.String()
	for _, want := range []string{
		"result=retry", "result=applied", "result=superseded", "result=dead", "incoming_version=2", "sku=SHOE-001-BLK-41",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("structured logs missing %q:\n%s", want, text)
		}
	}
}

func TestLatencyCoversOnlyEventsThatActuallyReachedAChannel(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-latency",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "measure"}); err != nil {
		t.Fatal(err)
	}
	// Nothing has been delivered yet, so the metric must say so. A percentile computed over
	// zero delivered rows would have to be zero, and a client reading that as "sync latency
	// is 0ms" would conclude the system was instant rather than idle — the difference
	// matters most exactly when delivery has broken.
	before, err := h.repo.Metrics(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if before.Delivered != 0 {
		t.Fatalf("delivered = %d with nothing delivered yet", before.Delivered)
	}
	if before.ByState[StatePending] != 1 {
		t.Fatalf("state counts do not see the undelivered event: %v", before.ByState)
	}

	h.drain(t, 10)
	after, err := h.repo.Metrics(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if after.Delivered != 2 {
		t.Fatalf("channel acknowledgements = %d, want 2", after.Delivered)
	}
	if after.P95MS < after.P50MS {
		t.Fatalf("p95 (%d) below p50 (%d) is not a distribution", after.P95MS, after.P50MS)
	}
	if after.ByState[StatePending] != 0 {
		t.Fatalf("state counts disagree with the delivery count: %v", after.ByState)
	}

	// A filtered metric has to say what it filtered to, or a single channel's latency reads
	// as the whole shop's.
	filtered, err := h.repo.Metrics(context.Background(), channelA)
	if err != nil {
		t.Fatal(err)
	}
	if filtered.ChannelID != channelA {
		t.Fatalf("filtered metric does not name its channel: %q", filtered.ChannelID)
	}
	if filtered.Delivered != 1 || filtered.Delivered > after.Delivered {
		t.Fatalf("channel-filtered acknowledgements = %d, want 1 of %d", filtered.Delivered, after.Delivered)
	}
}

func TestAnExpiredLeaseIsReturnedToTheQueue(t *testing.T) {
	h := newHarness(t)
	if _, err := h.adjust.Adjust(context.Background(), "sync-lease",
		inventory.AdjustRequest{SKU: sku41, Delta: 1, Reason: "lease"}); err != nil {
		t.Fatal(err)
	}
	// Stand in for a dispatcher that died holding its claim.
	mustExec(t, h.db, `UPDATE sync_events SET lease_until = clock_timestamp() - interval '1 minute'`)
	mustExec(t, h.db, `UPDATE sync_events SET next_attempt_at = clock_timestamp()`)
	h.drain(t, 10)
	event := h.latest(t, sku41)
	if event.State != StateDelivered {
		t.Fatalf("an abandoned lease was never reclaimed: %s %s", event.State, event.LastError)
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
