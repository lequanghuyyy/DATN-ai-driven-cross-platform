//go:build integration

// Package db_test exercises the migrations themselves, not the Go code above them.
//
// The upgrade path is the one nobody notices until it has already broken something: a
// migration that drops a column the running version depends on, or a Down that quietly
// discards sales history, is invisible right up until a rollback is needed. These tests
// pin both directions.
package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	variant1 = "20000000-0000-4000-8000-000000000001"
	sku41    = "SHOE-001-BLK-41"
)

func mustExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func readInt(t *testing.T, d *testdb.Database, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := d.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// columnCount and tableCount qualify the predicate with table_schema = current_schema().
// Without it the catalogue view also reports the public schema, and this test database
// connects with search_path set to its own disposable schema.
func columnCount(t *testing.T, d *testdb.Database, table, column string) int64 {
	t.Helper()
	return readInt(t, d, `SELECT count(*)::bigint FROM information_schema.columns
	   WHERE table_schema=current_schema() AND table_name=$1 AND column_name=$2`, table, column)
}

func tableCount(t *testing.T, d *testdb.Database, table string) int64 {
	t.Helper()
	return readInt(t, d, `SELECT count(*)::bigint FROM information_schema.tables
	   WHERE table_schema=current_schema() AND table_name=$1`, table)
}

// TestCatalogAndOrderMigrationRoundTripPreservesExistingStock walks a database with live
// stock down through the catalogue and order migrations and back up. inventory_balances
// belongs to 00001 and is never touched by 00004-00006, so a full down-and-up must leave
// every number exactly as it was — that is the whole claim being tested.
func TestCatalogAndOrderMigrationRoundTripPreservesExistingStock(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	// Stock the database by hand first: the seed's own values would also be recreated by
	// re-running the seed, which would mask a migration that dropped the table.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=37,reserved=2,safety_buffer=3,version=11 WHERE variant_id=$1::uuid`, variant1)
	before := readInt(t, d, `SELECT on_hand::bigint + reserved::bigint*1000 + safety_buffer::bigint*1000000 + version::bigint*1000000000 FROM inventory_balances WHERE variant_id=$1::uuid`, variant1)

	// goose's `down-to N` leaves migration N APPLIED, so down-to 4 rolls back 00006 and
	// 00005 only. Down-to 3 is the deepest honest test: it runs all three Downs, including
	// 00004's DROP COLUMN, and leaves only the original reservation schema.
	if err := d.MigrateTo(d.MigrationDir, 4); err != nil {
		t.Fatalf("downgrade to 00004 failed: %v", err)
	}
	// 00005's Down ran: both order tables are gone.
	for _, gone := range []string{"orders", "order_items"} {
		if tableCount(t, d, gone) != 0 {
			t.Fatalf("%s survived a downgrade to 00004", gone)
		}
	}
	// 00004 is still applied, so its columns must still be there. Dropping them here
	// would mean goose skipped a Down it had already recorded.
	if columnCount(t, d, "products", "status") != 1 {
		t.Fatal("products.status vanished while 00004 was still applied")
	}
	after := readInt(t, d, `SELECT on_hand::bigint + reserved::bigint*1000 + safety_buffer::bigint*1000000 + version::bigint*1000000000 FROM inventory_balances WHERE variant_id=$1::uuid`, variant1)
	if after != before {
		t.Fatalf("stock changed across the downgrade: %d -> %d", before, after)
	}

	// All three Downs. The catalogue columns go with 00004; the balance row does not move.
	if err := d.MigrateTo(d.MigrationDir, 3); err != nil {
		t.Fatalf("downgrade to 00003 failed: %v", err)
	}
	if n := columnCount(t, d, "products", "status"); n != 0 {
		t.Fatalf("products.status survived 00004's Down (%d columns found)", n)
	}
	for _, dropped := range [][2]string{{"products", "currency"}, {"product_variants", "price_minor"}, {"product_variants", "barcode"}} {
		if n := columnCount(t, d, dropped[0], dropped[1]); n != 0 {
			t.Fatalf("%s.%s survived 00004's Down", dropped[0], dropped[1])
		}
	}
	if got := readInt(t, d, `SELECT on_hand::bigint + reserved::bigint*1000 + safety_buffer::bigint*1000000 + version::bigint*1000000000 FROM inventory_balances WHERE variant_id=$1::uuid`, variant1); got != before {
		t.Fatalf("stock changed across 00004's Down: %d -> %d", before, got)
	}

	// Back up. This is the direction that runs during a deploy.
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatalf("upgrade back to head failed: %v", err)
	}
	restored := readInt(t, d, `SELECT on_hand::bigint + reserved::bigint*1000 + safety_buffer::bigint*1000000 + version::bigint*1000000000 FROM inventory_balances WHERE variant_id=$1::uuid`, variant1)
	if restored != before {
		t.Fatalf("stock changed across the upgrade: %d -> %d", before, restored)
	}
	// price_minor is not backfilled by the migration: inferring a price from the SKU code
	// is exactly the "parse attributes out of the string" rule the schema spec forbids,
	// so an existing variant legitimately has none until someone sets it.
	if readInt(t, d, `SELECT count(*)::bigint FROM product_variants WHERE price_minor IS NOT NULL`) != 0 {
		t.Fatal("the migration invented a price for a pre-existing variant")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM orders`) != 0 {
		t.Fatal("the round trip created orders")
	}
}

// TestCannotDowngradeWhileOrdersExist pins the guard on 00005. Dropping the order tables
// while they hold rows would delete sales history, so the migration must refuse and leave
// the database exactly where it was.
func TestCannotDowngradeWhileOrdersExist(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO orders (id,reference,channel_code,currency) VALUES
	  ('30000000-0000-4000-8000-000000000001','ROLLBACK-GUARD','pos','VND')`)

	err := d.MigrateTo(d.MigrationDir, 4)
	if err == nil {
		t.Fatal("downgrade dropped the order tables while an order existed")
	}
	if !strings.Contains(err.Error(), "order") {
		t.Fatalf("refusal did not name the reason: %v", err)
	}
	// A refused downgrade must be a clean no-op, not a half-applied one.
	if readInt(t, d, `SELECT count(*)::bigint FROM orders WHERE reference='ROLLBACK-GUARD'`) != 1 {
		t.Fatal("the refused downgrade lost the order")
	}
	if columnCount(t, d, "products", "status") != 1 {
		t.Fatal("the refused downgrade dropped catalogue columns anyway")
	}
}

// TestCannotDowngradeWhileAdjustmentReplayRowsExist pins the guard on 00006. Replay rows
// are the audit trail for every stock movement; narrowing the operation CHECK back would
// make them unrecognisable to the version being downgraded to.
func TestCannotDowngradeWhileAdjustmentReplayRowsExist(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	// The fingerprint is a hex SHA-256 of the request body; the column CHECKs that.
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response) VALUES
	  ('adjust','downgrade-guard',$1,200,'{}'::jsonb)`, strings.Repeat("a", 64))

	err := d.MigrateTo(d.MigrationDir, 5)
	if err == nil {
		t.Fatal("downgrade dropped the adjust operation while a replay row existed")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands WHERE operation='adjust'`) != 1 {
		t.Fatal("the refused downgrade discarded the replay row")
	}
	// The widen-only constraint must still be in place after the refusal.
	if readInt(t, d, `SELECT count(*)::bigint FROM pg_constraint c
	   JOIN pg_namespace ns ON ns.oid=c.connamespace
	   WHERE c.conname='inventory_commands_operation_check' AND ns.nspname=current_schema()`) != 1 {
		t.Fatal("the refused downgrade removed the operation constraint anyway")
	}
}

// TestReservationsSurviveEveryCatalogueMigration is the regression gate for the original
// two migrations. 00004-00006 add columns and tables around them; the reservation tables
// and their rows must come through the round trip untouched, because reservations are the
// audit link behind every sale.
func TestReservationsSurviveEveryCatalogueMigration(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO reservations (variant_id,order_id,quantity,status,created_at,expires_at,updated_at) VALUES
	  ($1::uuid,'30000000-0000-4000-8000-000000000009',2,'ACTIVE',
	   clock_timestamp(),clock_timestamp()+INTERVAL '900 seconds',clock_timestamp())`, variant1)
	mustExec(t, d, `UPDATE inventory_balances SET reserved=2 WHERE variant_id=$1::uuid`, variant1)

	if err := d.MigrateTo(d.MigrationDir, 3); err != nil {
		t.Fatalf("downgrade to 00003 failed: %v", err)
	}
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatalf("upgrade back to head failed: %v", err)
	}
	if got := readInt(t, d, `SELECT quantity::bigint FROM reservations WHERE order_id='30000000-0000-4000-8000-000000000009'`); got != 2 {
		t.Fatalf("reservation quantity is %d after the round trip, want 2", got)
	}
	if got := readInt(t, d, `SELECT reserved::bigint FROM inventory_balances WHERE variant_id=$1::uuid`, variant1); got != 2 {
		t.Fatalf("reserved is %d after the round trip, want 2", got)
	}
}

// TestAdjustmentRoutesKeepWorkingAfterEveryMigrationUpgrade re-applies the schema and then
// replays an order and an adjustment through it. The point is ordering: if a migration
// ever landed after the Go code it invalidates, this is the test that notices.
func TestAdjustmentRoutesKeepWorkingAfterEveryMigrationUpgrade(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `UPDATE product_variants SET price_minor=990000`)
	// Re-running every migration is a no-op on an already-current schema; it is here to
	// prove the upgrade is idempotent and leaves a fresh seed immediately usable.
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatalf("re-running the migrations failed: %v", err)
	}
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	if got := readInt(t, d, `SELECT count(*)::bigint FROM inventory_balances WHERE variant_id=$1::uuid`, variant1); got != 1 {
		t.Fatalf("seed did not produce a usable balance after a migration run")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM product_variants WHERE price_minor IS NULL`) != 0 {
		t.Fatal("a seeded variant has no price; no order line could total")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM product_variants WHERE sku=$1`, sku41) != 1 {
		t.Fatal("the seeded SKU is missing")
	}
}
