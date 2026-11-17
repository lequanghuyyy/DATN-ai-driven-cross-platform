//go:build integration

package syncing

import (
	"context"
	"errors"
	"sync"
	"testing"
)

const resyncTestActorID = "70000000-0000-4000-8000-000000000001"

func ensureResyncTestActor(t *testing.T, h *harness) {
	t.Helper()
	mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
		VALUES($1::uuid,'inventory-resync@example.test',repeat('x',32),'ADMIN')`, resyncTestActorID)
}

func TestReconcilerRepairsIndependentSimulatorDriftAtSameVersion(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=20,reserved=3,safety_buffer=2 WHERE variant_id=$1::uuid`, v41)
	policy, err := NewQuotaPolicy(map[string]int64{"shop-a": 2, "shop-b": 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewPoller(h.pool, h.simulator, policy, nil).Step(ctx); err != nil {
		t.Fatal(err)
	}
	var coreVersion int64
	var desiredA, desiredB int64
	if err := h.pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&coreVersion); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT target_quantity FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&desiredA); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT target_quantity FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelB, v41).Scan(&desiredB); err != nil {
		t.Fatal(err)
	}
	if desiredA != 10 || desiredB != 5 {
		t.Fatalf("quota targets = %d/%d, want 10/5", desiredA, desiredB)
	}
	var beforeBalance string
	if err := h.pool.QueryRow(ctx, `SELECT on_hand::text||':'||reserved::text||':'||safety_buffer::text||':'||version::text FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&beforeBalance); err != nil {
		t.Fatal(err)
	}
	var ordersBefore, reservationsBefore, eventsBefore int64
	_ = h.pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&ordersBefore)
	_ = h.pool.QueryRow(ctx, `SELECT count(*) FROM reservations`).Scan(&reservationsBefore)
	_ = h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events`).Scan(&eventsBefore)
	if err := h.simulator.Report(ctx, channelA, sku41, 14); err != nil {
		t.Fatal(err)
	}
	var coreAfterFault string
	if err := h.pool.QueryRow(ctx, `SELECT on_hand::text||':'||reserved::text||':'||safety_buffer::text||':'||version::text FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&coreAfterFault); err != nil {
		t.Fatal(err)
	}
	if coreAfterFault != beforeBalance || coreVersion < 1 {
		t.Fatalf("external adjustment changed Core: before=%s after=%s version=%d", beforeBalance, coreAfterFault, coreVersion)
	}
	reconciler := NewReconciler(h.pool, h.simulator, h.simulator, policy, nil)
	fixed, err := reconciler.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fixed != 1 {
		t.Fatalf("reconciled %d listings, want only the drifted listing", fixed)
	}
	var remote ChannelStockSnapshot
	listingID := ""
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	remote, err = h.simulator.ReadStock(ctx, listingID)
	if err != nil {
		t.Fatal(err)
	}
	if remote.Quantity != 10 || remote.RemoteVersion != coreVersion {
		t.Fatalf("simulator snapshot after repair = %+v; want quantity 10 at core version %d", remote, coreVersion)
	}
	var observedBefore, observedAfter int64
	var repairStatus string
	if err := h.pool.QueryRow(ctx, `SELECT observed_before,observed_after,status FROM reconciliation_attempts WHERE listing_id=$1::uuid AND status='recovered' ORDER BY started_at DESC LIMIT 1`, listingID).Scan(&observedBefore, &observedAfter, &repairStatus); err != nil {
		t.Fatal(err)
	}
	if observedBefore != 14 || observedAfter != 10 || repairStatus != "recovered" {
		t.Fatalf("audit before/after/status=%d/%d/%s", observedBefore, observedAfter, repairStatus)
	}
	var afterBalance string
	if err := h.pool.QueryRow(ctx, `SELECT on_hand::text||':'||reserved::text||':'||safety_buffer::text||':'||version::text FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&afterBalance); err != nil {
		t.Fatal(err)
	}
	if afterBalance != beforeBalance {
		t.Fatalf("reconciliation mutated Core: before=%s after=%s", beforeBalance, afterBalance)
	}
	var ordersAfter, reservationsAfter, eventsAfter int64
	_ = h.pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&ordersAfter)
	_ = h.pool.QueryRow(ctx, `SELECT count(*) FROM reservations`).Scan(&reservationsAfter)
	_ = h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_events`).Scan(&eventsAfter)
	if ordersAfter != ordersBefore || reservationsAfter != reservationsBefore || eventsAfter != eventsBefore {
		t.Fatalf("reconciliation created business events: orders %d/%d reservations %d/%d sync events %d/%d", ordersBefore, ordersAfter, reservationsBefore, reservationsAfter, eventsBefore, eventsAfter)
	}
	for i := 0; i < 20; i++ {
		if _, err := reconciler.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var finalRevision int64
	if err := h.pool.QueryRow(ctx, `SELECT remote_revision FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, listingID).Scan(&finalRevision); err != nil {
		t.Fatal(err)
	}
	if finalRevision != remote.RemoteRevision {
		t.Fatalf("healthy no-op changed remote revision %d -> %d", remote.RemoteRevision, finalRevision)
	}
}

func TestReconcilerDefersDriftUntilInboundOrderIsProcessed(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	policy, _ := NewQuotaPolicy(map[string]int64{"shop-a": 2, "shop-b": 1})
	if _, err := NewPoller(h.pool, h.simulator, policy, nil).Step(ctx); err != nil {
		t.Fatal(err)
	}
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	if err := h.simulator.Report(ctx, channelA, sku41, 14); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `INSERT INTO inbound_order_events
		(shop_id,channel_id,external_order_id,external_event_id,event_type,external_status,event_timestamp,currency,payload,payload_fingerprint,status)
		VALUES ($1::uuid,$2::uuid,'pending-order','pending-event','created','unpaid',clock_timestamp(),'VND','{}'::jsonb,repeat('0',64),'received')`, shopID, channelA)
	reconciler := NewReconciler(h.pool, h.simulator, h.simulator, policy, nil)
	fixed, err := reconciler.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fixed != 0 {
		t.Fatalf("repaired %d listings while inbound order was unresolved", fixed)
	}
	// A new adapter instance represents a process restart; the remote actual and audit live in PostgreSQL.
	remote, err := NewSimulator(h.pool).ReadStock(ctx, listingID)
	if err != nil {
		t.Fatal(err)
	}
	if remote.Quantity != 14 {
		t.Fatalf("deferred listing was overwritten to %d", remote.Quantity)
	}
	var deferred int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM reconciliation_attempts WHERE listing_id=$1::uuid AND status='deferred'`, listingID).Scan(&deferred); err != nil {
		t.Fatal(err)
	}
	if deferred != 1 {
		t.Fatalf("deferred audit count = %d, want 1", deferred)
	}
	mustExec(t, h.db, `UPDATE inbound_order_events SET status='processed',internal_order_id=(SELECT id FROM orders LIMIT 1),processed_at=clock_timestamp() WHERE external_event_id='pending-event'`)
	fixed, err = reconciler.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fixed != 1 {
		t.Fatalf("repaired %d listings after inbound processing, want 1", fixed)
	}
	remote, err = h.simulator.ReadStock(ctx, listingID)
	if err != nil {
		t.Fatal(err)
	}
	if remote.Quantity != 33 {
		t.Fatalf("post-ingestion quota target = %d, want 33", remote.Quantity)
	}
}

func TestReconcilerUsesReadBackAfterAckTimeoutFollowingRemoteSuccess(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=20,reserved=3,safety_buffer=2 WHERE variant_id=$1::uuid`, v41)
	policy, _ := NewQuotaPolicy(map[string]int64{"shop-a": 2, "shop-b": 1})
	if _, err := NewPoller(h.pool, h.simulator, policy, nil).Step(ctx); err != nil {
		t.Fatal(err)
	}
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	if err := h.simulator.Report(ctx, channelA, sku41, 14); err != nil {
		t.Fatal(err)
	}
	h.simulator.TimeoutAfterNext(1, channelA, sku41)
	reconciler := NewReconciler(h.pool, h.simulator, h.simulator, policy, nil)
	fixed, err := reconciler.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fixed != 1 {
		t.Fatalf("recovered %d listings, want 1", fixed)
	}
	remote, err := NewSimulator(h.pool).ReadStock(ctx, listingID)
	if err != nil {
		t.Fatal(err)
	}
	if remote.Quantity != 10 {
		t.Fatalf("remote quantity after lost ACK = %d", remote.Quantity)
	}
	var before, after int64
	var status string
	if err := h.pool.QueryRow(ctx, `SELECT observed_before,observed_after,status FROM reconciliation_attempts WHERE listing_id=$1::uuid ORDER BY started_at DESC LIMIT 1`, listingID).Scan(&before, &after, &status); err != nil {
		t.Fatal(err)
	}
	if before != 14 || after != 10 || status != "recovered" {
		t.Fatalf("timeout recovery audit = %d/%d %s", before, after, status)
	}
}

func TestReconcilerRepairsZeroATSWithoutChangingCore(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	policy, _ := NewQuotaPolicy(map[string]int64{"shop-a": 1, "shop-b": 1})
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=5,reserved=5,safety_buffer=0 WHERE variant_id=$1::uuid`, v41)
	if _, err := NewPoller(h.pool, h.simulator, policy, nil).Step(ctx); err != nil {
		t.Fatal(err)
	}
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	if err := h.simulator.Report(ctx, channelA, sku41, 5); err != nil {
		t.Fatal(err)
	}
	reconciler := NewReconciler(h.pool, h.simulator, h.simulator, policy, nil)
	fixed, err := reconciler.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fixed != 1 {
		t.Fatalf("fixed %d listings, want 1", fixed)
	}
	remote, err := h.simulator.ReadStock(ctx, listingID)
	if err != nil {
		t.Fatal(err)
	}
	if remote.Quantity != 0 {
		t.Fatalf("simulator quantity=%d, want zero ATS", remote.Quantity)
	}
	var onHand, reserved, buffer int64
	if err := h.pool.QueryRow(ctx, `SELECT on_hand,reserved,safety_buffer FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&onHand, &reserved, &buffer); err != nil {
		t.Fatal(err)
	}
	if onHand != 5 || reserved != 5 || buffer != 0 {
		t.Fatalf("Core inventory changed: %d/%d/%d", onHand, reserved, buffer)
	}
}

func TestConcurrentReconcilersRepairOneListingOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=20,reserved=3,safety_buffer=2 WHERE variant_id=$1::uuid`, v41)
	policy, _ := NewQuotaPolicy(map[string]int64{"shop-a": 2, "shop-b": 1})
	if _, err := NewPoller(h.pool, h.simulator, policy, nil).Step(ctx); err != nil {
		t.Fatal(err)
	}
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	if err := h.simulator.Report(ctx, channelA, sku41, 14); err != nil {
		t.Fatal(err)
	}
	var revisionBefore int64
	if err := h.pool.QueryRow(ctx, `SELECT remote_revision FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, listingID).Scan(&revisionBefore); err != nil {
		t.Fatal(err)
	}
	reconciler := NewReconciler(h.pool, h.simulator, h.simulator, policy, nil)
	var wg sync.WaitGroup
	wg.Add(2)
	results := make(chan int, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { defer wg.Done(); n, err := reconciler.Step(ctx); results <- n; errs <- err }()
	}
	wg.Wait()
	close(results)
	close(errs)
	total := 0
	for n := range results {
		total += n
	}
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if total != 1 {
		t.Fatalf("concurrent workers reported %d repairs, want one", total)
	}
	var revisionAfter, actual int64
	if err := h.pool.QueryRow(ctx, `SELECT remote_revision,actual_quantity FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, listingID).Scan(&revisionAfter, &actual); err != nil {
		t.Fatal(err)
	}
	if revisionAfter != revisionBefore+1 || actual != 10 {
		t.Fatalf("remote mutation count or final target is wrong: revision %d->%d actual=%d", revisionBefore, revisionAfter, actual)
	}
}

func TestManualInventoryResyncIsIdempotentAndTargetsOnlyTheRequestedListing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	ensureResyncTestActor(t, h)
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE channel_listings l SET quantity_basis='ats',external_verified_at=clock_timestamp(),
		target_quantity=25,target_version=b.version,target_at=clock_timestamp()
		FROM inventory_balances b WHERE l.id=$1::uuid AND b.variant_id=l.variant_id`, listingID)
	markAllocationSynced(t, h, v41)
	writeRouter := NewAdapterRouter(h.pool, h.simulator, h.simulator, nil)
	service := NewInventoryResyncService(h.pool, writeRouter)
	request, err := service.RequestInventoryResync(ctx, channelA, listingID, "manual-resync-001", resyncTestActorID)
	if err != nil {
		t.Fatal(err)
	}
	if request.Status != "queued" || request.JobID == "" || request.EventID == "" || request.CoreVersion < 1 {
		t.Fatalf("accepted receipt is incomplete: %+v", request)
	}
	repeated, err := service.RequestInventoryResync(ctx, channelA, listingID, "manual-resync-001", resyncTestActorID)
	if err != nil || !repeated.Repeated || repeated.EventID != request.EventID || repeated.JobID != request.JobID {
		t.Fatalf("idempotent replay = %+v, %v", repeated, err)
	}
	if _, err := service.RequestInventoryResync(ctx, channelA, listingID, "manual-resync-002", resyncTestActorID); !errors.Is(err, ErrResyncConflict) {
		t.Fatalf("second active/recent resync error = %v, want conflict", err)
	}
	var before string
	if err := h.pool.QueryRow(ctx, `SELECT on_hand::text||':'||reserved::text||':'||safety_buffer::text||':'||version::text FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&before); err != nil {
		t.Fatal(err)
	}
	dispatcher := NewDispatcher(h.pool, writeRouter, nil)
	if _, err := dispatcher.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var jobStatus, eventState string
	if err := h.pool.QueryRow(ctx, `SELECT j.status,e.state FROM sync_jobs j JOIN sync_events e ON e.event_id=j.event_id WHERE j.id=$1::uuid`, request.JobID).Scan(&jobStatus, &eventState); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "succeeded" || eventState != StateDelivered {
		t.Fatalf("resync worker result = job %s / event %s", jobStatus, eventState)
	}
	var otherChannelJobs int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM sync_jobs WHERE event_id=$1::uuid AND channel_id=$2::uuid`, request.EventID, channelB).Scan(&otherChannelJobs); err != nil {
		t.Fatal(err)
	}
	if otherChannelJobs != 0 {
		t.Fatalf("exact-listing resync fanned out to %d unrelated channel jobs", otherChannelJobs)
	}
	var after string
	if err := h.pool.QueryRow(ctx, `SELECT on_hand::text||':'||reserved::text||':'||safety_buffer::text||':'||version::text FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("outbound resync changed Core stock: before=%s after=%s", before, after)
	}
}

func TestInventoryPreviewUsesDispatcherAllocationAndStopsChangedTarget(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	ensureResyncTestActor(t, h)
	mustExec(t, h.db, `UPDATE channel_listings l SET external_sku=v.sku,
		external_inventory_item_id='gid://shopify/InventoryItem/' || CASE WHEN l.channel_id=$2::uuid THEN '1' ELSE '2' END,
		external_location_id='gid://shopify/Location/1',inventory_tracking_enabled=true,quantity_basis='ats',external_verified_at=clock_timestamp()
		FROM product_variants v WHERE l.variant_id=v.id AND v.id=$1::uuid`, v41, channelA)
	policy, err := NewQuotaPolicy(map[string]int64{"shop-a": 2, "shop-b": 1})
	if err != nil {
		t.Fatal(err)
	}
	writeRouter := NewAdapterRouter(h.pool, h.simulator, h.simulator, nil)
	service := NewInventoryResyncService(h.pool, writeRouter).WithAllocation(policy)
	var productID, listingID, otherListingID string
	if err := h.pool.QueryRow(ctx, `SELECT product_id::text FROM product_variants WHERE id=$1::uuid`, v41).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelB, v41).Scan(&otherListingID); err != nil {
		t.Fatal(err)
	}
	before := int64(-1)
	if err := h.pool.QueryRow(ctx, `SELECT COALESCE(target_quantity,-1) FROM channel_listings WHERE id=$1::uuid`, listingID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	rows, err := service.ProductInventory(ctx, channelA, productID)
	if err != nil {
		t.Fatal(err)
	}
	var preview *ProductInventoryRow
	for i := range rows {
		if rows[i].ListingID == listingID {
			preview = &rows[i]
		}
	}
	if preview == nil || preview.PreviewQuantity == nil {
		t.Fatalf("preview missing: %+v", rows)
	}
	want, err := policy.Allocate(preview.AvailableToSell, []AllocationListing{{ID: listingID, ChannelCode: "shop-a"}, {ID: otherListingID, ChannelCode: "shop-b"}})
	if err != nil || *preview.PreviewQuantity != want[listingID] {
		t.Fatalf("preview=%+v want=%v err=%v", preview, want, err)
	}
	var after int64
	if err := h.pool.QueryRow(ctx, `SELECT COALESCE(target_quantity,-1) FROM channel_listings WHERE id=$1::uuid`, listingID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("read-only preview changed target %d -> %d", before, after)
	}
	request, err := service.RequestInventoryResync(ctx, channelA, listingID, "preview-changed-target", resyncTestActorID, ResyncExpectation{Quantity: *preview.PreviewQuantity, CoreVersion: preview.CoreVersion})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE channel_listings SET listed=false WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelB, v41)
	if _, err := NewDispatcher(h.pool, writeRouter, nil).WithAllocation(policy).Step(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := h.pool.QueryRow(ctx, `SELECT status FROM sync_jobs WHERE id=$1::uuid`, request.JobID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "superseded" {
		t.Fatalf("changed allocation job=%s, want superseded", status)
	}
}

func TestManualInventoryResyncSupersedesWhenCoreVersionChangesBeforeDispatch(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	ensureResyncTestActor(t, h)
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE channel_listings SET quantity_basis='ats',external_verified_at=clock_timestamp() WHERE id=$1::uuid`, listingID)
	var remoteRowsBefore, remoteRevisionBefore, remoteQuantityBefore int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*),COALESCE(sum(remote_revision),0),COALESCE(sum(actual_quantity),0)
		FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, listingID).Scan(&remoteRowsBefore, &remoteRevisionBefore, &remoteQuantityBefore); err != nil {
		t.Fatal(err)
	}
	writeRouter := NewAdapterRouter(h.pool, h.simulator, h.simulator, nil)
	request, err := NewInventoryResyncService(h.pool, writeRouter).RequestInventoryResync(
		ctx, channelA, listingID, "manual-resync-stale", resyncTestActorID)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=on_hand+1,version=version+1 WHERE variant_id=$1::uuid`, v41)
	dispatcher := NewDispatcher(h.pool, writeRouter, nil)
	if _, err := dispatcher.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var jobStatus string
	if err := h.pool.QueryRow(ctx, `SELECT status FROM sync_jobs WHERE id=$1::uuid`, request.JobID).Scan(&jobStatus); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "superseded" {
		t.Fatalf("stale resync job status = %s, want superseded", jobStatus)
	}
	var remoteRowsAfter, remoteRevisionAfter, remoteQuantityAfter int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*),COALESCE(sum(remote_revision),0),COALESCE(sum(actual_quantity),0)
		FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, listingID).Scan(&remoteRowsAfter, &remoteRevisionAfter, &remoteQuantityAfter); err != nil {
		t.Fatal(err)
	}
	if remoteRowsAfter != remoteRowsBefore || remoteRevisionAfter != remoteRevisionBefore || remoteQuantityAfter != remoteQuantityBefore {
		t.Fatalf("stale resync changed remote stock: before=%d/%d/%d after=%d/%d/%d", remoteRowsBefore, remoteRevisionBefore, remoteQuantityBefore,
			remoteRowsAfter, remoteRevisionAfter, remoteQuantityAfter)
	}
}

func TestManualInventoryResyncStopsIfWriteCapabilityClosesBeforeDispatch(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	ensureResyncTestActor(t, h)
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE channel_listings SET quantity_basis='ats',external_verified_at=clock_timestamp() WHERE id=$1::uuid`, listingID)
	enabled := NewAdapterRouterWithInventoryWritePolicy(h.pool, h.simulator, h.simulator, true, nil)
	request, err := NewInventoryResyncService(h.pool, enabled).RequestInventoryResync(
		ctx, channelA, listingID, "manual-resync-disabled-after-queue", resyncTestActorID)
	if err != nil {
		t.Fatal(err)
	}
	var rowsBefore, revisionBefore, quantityBefore int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*),COALESCE(sum(remote_revision),0),COALESCE(sum(actual_quantity),0)
		FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, listingID).Scan(&rowsBefore, &revisionBefore, &quantityBefore); err != nil {
		t.Fatal(err)
	}
	disabled := NewAdapterRouterWithInventoryWritePolicy(h.pool, h.simulator, h.simulator, false, nil)
	if _, err := NewDispatcher(h.pool, disabled, nil).Step(ctx); err != nil {
		t.Fatal(err)
	}
	var jobStatus, eventState string
	if err := h.pool.QueryRow(ctx, `SELECT j.status,e.state FROM sync_jobs j JOIN sync_events e ON e.event_id=j.event_id WHERE j.id=$1::uuid`, request.JobID).Scan(&jobStatus, &eventState); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "dead" || eventState != StateDead {
		t.Fatalf("disabled resync result = job %s / event %s, want dead/dead", jobStatus, eventState)
	}
	var rowsAfter, revisionAfter, quantityAfter int64
	if err := h.pool.QueryRow(ctx, `SELECT count(*),COALESCE(sum(remote_revision),0),COALESCE(sum(actual_quantity),0)
		FROM simulated_channel_inventory WHERE listing_id=$1::uuid`, listingID).Scan(&rowsAfter, &revisionAfter, &quantityAfter); err != nil {
		t.Fatal(err)
	}
	if rowsAfter != rowsBefore || revisionAfter != revisionBefore || quantityAfter != quantityBefore {
		t.Fatalf("disabled resync mutated remote stock: before=%d/%d/%d after=%d/%d/%d", rowsBefore, revisionBefore, quantityBefore,
			rowsAfter, revisionAfter, quantityAfter)
	}
}
