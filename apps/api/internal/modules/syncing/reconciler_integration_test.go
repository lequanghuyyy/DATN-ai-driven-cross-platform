//go:build integration

package syncing

import (
	"context"
	"sync"
	"testing"
)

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
