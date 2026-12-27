//go:build integration

package syncing

import (
	"context"
	"errors"
	"testing"
)

const resyncTestActorID = "70000000-0000-4000-8000-000000000001"

func ensureResyncTestActor(t *testing.T, h *harness) {
	t.Helper()
	mustExec(t, h.db, `INSERT INTO users(id,email,password_hash,role)
		VALUES($1::uuid,'inventory-resync@example.test',repeat('x',32),'ADMIN')`, resyncTestActorID)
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
