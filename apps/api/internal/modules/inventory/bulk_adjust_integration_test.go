//go:build integration

package inventory

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func bulkFixture(t *testing.T) (*testdb.Database, *BulkAdjustService) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	factory := func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) }
	return d, NewBulkAdjustService(d.Pool).WithEvents(factory)
}

func TestBulkPreviewIsReadOnlyAndReturnsVersionedRows(t *testing.T) {
	d, service := bulkFixture(t)
	before := read(t, d, v42)
	preview, err := service.Preview(context.Background(), BulkAdjustRequest{Reason: "stocktake", Items: []BulkAdjustLine{{SKU: sku42, Delta: 2, ExpectedVersion: before.version}}})
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Valid || len(preview.Items) != 1 || preview.Items[0].ProjectedOnHand != before.onHand+2 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if after := read(t, d, v42); after != before {
		t.Fatalf("preview wrote inventory: before=%+v after=%+v", before, after)
	}
	var count int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_commands WHERE operation='adjust_bulk'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("preview wrote %d command rows", count)
	}
}

func TestBulkCommitReplayWritesOneBatchAndOneEventPerSKU(t *testing.T) {
	d, service := bulkFixture(t)
	lines := []BulkAdjustLine{{SKU: "SHOE-001-BLK-41", Delta: 1, ExpectedVersion: 1}, {SKU: sku42, Delta: 2, ExpectedVersion: 1}}
	first, err := service.Commit(context.Background(), "bulk-success", BulkAdjustRequest{Reason: "stocktake", Items: lines})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := service.Commit(context.Background(), "bulk-success", BulkAdjustRequest{Reason: "stocktake", Items: lines})
	if err != nil {
		t.Fatal(err)
	}
	if first.BatchID == "" || first.BatchID != replay.BatchID || len(first.Items) != 2 || len(replay.Items) != 2 {
		t.Fatalf("invalid initial/replay results: %+v / %+v", first, replay)
	}
	var auditCount, eventCount int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_adjustments WHERE batch_id=$1::uuid`, first.BatchID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE correlation_id=$1`, first.BatchID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 2 || eventCount != 2 {
		t.Fatalf("batch audit/events = %d/%d, want 2/2", auditCount, eventCount)
	}
	assertBalance(t, d, balance{onHand: 12, version: 2, ats: 12})
}

func TestBulkCommitFailureIsAtomicAcrossAllRows(t *testing.T) {
	d, service := bulkFixture(t)
	before := read(t, d, v42)
	_, err := service.Commit(context.Background(), "bulk-atomic", BulkAdjustRequest{Reason: "stocktake", Items: []BulkAdjustLine{{SKU: sku42, Delta: 1, ExpectedVersion: before.version}, {SKU: "SHOE-001-BLK-41", Delta: -maxAbsDelta, ExpectedVersion: 1}}})
	if err != ErrInsufficientBuffer {
		t.Fatalf("error = %v, want insufficient buffer", err)
	}
	if after := read(t, d, v42); after != before {
		t.Fatalf("partial first-row update: %+v -> %+v", before, after)
	}
	var commands, audits, events int
	_ = d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_commands WHERE operation='adjust_bulk'`).Scan(&commands)
	_ = d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_adjustments WHERE batch_id IS NOT NULL`).Scan(&audits)
	_ = d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sync_events WHERE correlation_id IS NOT NULL AND source='adjust'`).Scan(&events)
	if commands != 0 || audits != 0 || events != 0 {
		t.Fatalf("rollback leaked rows command/audit/event=%d/%d/%d", commands, audits, events)
	}
}

func TestBulkCommitRejectsAStaleExpectedVersion(t *testing.T) {
	d, service := bulkFixture(t)
	if _, err := service.Commit(context.Background(), "bulk-version-one", BulkAdjustRequest{Reason: "stocktake", Items: []BulkAdjustLine{{SKU: sku42, Delta: 1, ExpectedVersion: 1}}}); err != nil {
		t.Fatal(err)
	}
	_, err := service.Commit(context.Background(), "bulk-stale-version", BulkAdjustRequest{Reason: "stocktake", Items: []BulkAdjustLine{{SKU: sku42, Delta: 2, ExpectedVersion: 1}}})
	if err != ErrStaleInventory {
		t.Fatalf("stale commit error=%v, want ErrStaleInventory", err)
	}
	assertBalance(t, d, balance{onHand: 11, version: 2, ats: 11})
	var commands int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inventory_commands WHERE operation='adjust_bulk'`).Scan(&commands); err != nil {
		t.Fatal(err)
	}
	if commands != 1 {
		t.Fatalf("stale commit left a command row: count=%d", commands)
	}
}
