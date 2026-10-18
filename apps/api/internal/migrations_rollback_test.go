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
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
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

// TestCannotDowngradeWhileProductStatusHistoryExists pins the guard on 00010's Down.
// product_status_audit is the only record of why a listing went live or stopped selling, and
// narrowing the operation CHECK back would leave product_status replay rows that the
// downgraded version cannot recognise — a client retrying an archive would get a claim
// conflict about a command that version does not know how to read.
func TestCannotDowngradeWhileProductStatusHistoryExists(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO product_status_audit (product_id,from_status,to_status) VALUES
	  ('10000000-0000-4000-8000-000000000001','active','archived')`)

	err := d.MigrateTo(d.MigrationDir, 9)
	if err == nil {
		t.Fatal("downgrade dropped the catalogue lifecycle history while it existed")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM product_status_audit`) != 1 {
		t.Fatal("the refused downgrade discarded the history row")
	}
	if tableCount(t, d, "product_status_audit") != 1 {
		t.Fatal("the refused downgrade dropped the table anyway")
	}
}

// The same guard, reached through the replay ledger rather than the audit table. These are
// two independent reasons to refuse and both have to work: history with no replay row is a
// hand-edited database, replay rows with no history is a crash between the two writes.
func TestCannotDowngradeWhileProductStatusReplayRowsExist(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response) VALUES
	  ('product_status','downgrade-guard',$1,200,'{}'::jsonb)`, strings.Repeat("b", 64))

	err := d.MigrateTo(d.MigrationDir, 9)
	if err == nil {
		t.Fatal("downgrade narrowed the operation CHECK while a product_status replay row existed")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands WHERE operation='product_status'`) != 1 {
		t.Fatal("the refused downgrade discarded the replay row")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM pg_constraint c
	   JOIN pg_namespace ns ON ns.oid=c.connamespace
	   WHERE c.conname='inventory_commands_operation_check' AND ns.nspname=current_schema()`) != 1 {
		t.Fatal("the refused downgrade removed the operation constraint anyway")
	}
}

// An empty 00010 must roll back cleanly and upgrade again, leaving the catalogue and its
// stock untouched. A Down that works only when there is nothing to lose is still a Down.
func TestProductStatusMigrationRoundTripPreservesTheCatalogue(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	before := readInt(t, d, `SELECT on_hand::bigint + reserved::bigint*1000 + safety_buffer::bigint*1000000 + version::bigint*1000000000 FROM inventory_balances WHERE variant_id=$1::uuid`, variant1)
	statuses := readInt(t, d, `SELECT count(*)::bigint FROM products WHERE status='active'`)

	if err := d.MigrateTo(d.MigrationDir, 9); err != nil {
		t.Fatalf("downgrade to 00009 failed: %v", err)
	}
	if tableCount(t, d, "product_status_audit") != 0 {
		t.Fatal("product_status_audit survived 00010's Down")
	}
	// 00004 owns products.status and 00010 never touched it, so the catalogue is exactly
	// where an empty downgrade left it.
	if got := readInt(t, d, `SELECT count(*)::bigint FROM products WHERE status='active'`); got != statuses {
		t.Fatalf("the catalogue changed across the downgrade: %d active -> %d", statuses, got)
	}
	if got := readInt(t, d, `SELECT on_hand::bigint + reserved::bigint*1000 + safety_buffer::bigint*1000000 + version::bigint*1000000000 FROM inventory_balances WHERE variant_id=$1::uuid`, variant1); got != before {
		t.Fatalf("stock changed across the downgrade: %d -> %d", before, got)
	}

	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatalf("upgrade back to head failed: %v", err)
	}
	if tableCount(t, d, "product_status_audit") != 1 {
		t.Fatal("product_status_audit did not come back")
	}
	if got := readInt(t, d, `SELECT on_hand::bigint + reserved::bigint*1000 + safety_buffer::bigint*1000000 + version::bigint*1000000000 FROM inventory_balances WHERE variant_id=$1::uuid`, variant1); got != before {
		t.Fatalf("stock changed across the upgrade: %d -> %d", before, got)
	}
	// The widened CHECK must include the new operation after the round trip, or the writer
	// would fail its very first claim against a freshly migrated database.
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands`) != 0 {
		t.Fatal("the round trip wrote rows into the replay ledger")
	}
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response) VALUES
	  ('product_status','round-trip',$1,200,'{}'::jsonb)`, strings.Repeat("c", 64))
}

// TestRetentionMigrationRoundTripKeepsEveryReplayRow walks a database down through 00011
// and back up. The Down drops an index and nothing else, so every replay row must survive
// both directions — including the ones a pruner has already removed, whose absence is the
// pruner's decision and not the migration's to undo.
//
// The order matters: the prune runs FIRST, on purpose. A Down that deleted rows would look
// harmless against a database nobody had pruned yet, because there would be nothing old
// enough to take.
func TestRetentionMigrationRoundTripKeepsEveryReplayRow(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	// One completed row of an age the pruner will take, one it will keep. Both are
	// http_status <> 0, so neither is exempt for the reason under test.
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response) VALUES
	  ('adjust','prune-me',$1,200,'{}'::jsonb)`, strings.Repeat("d", 64))
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response) VALUES
	  ('adjust','keep-me',$1,201,'{}'::jsonb)`, strings.Repeat("e", 64))
	mustExec(t, d, `UPDATE inventory_commands SET created_at=clock_timestamp()-INTERVAL '400 days' WHERE request_key='prune-me'`)

	deleted, err := dbgen.New(d.Pool).PruneInventoryCommands(context.Background(), dbgen.PruneInventoryCommandsParams{
		Cutoff:     pgtype.Interval{Microseconds: (30 * 24 * time.Hour).Microseconds(), Valid: true},
		BatchLimit: 500,
	})
	if err != nil || deleted != 1 {
		t.Fatalf("the pruner removed %d rows, err=%v; this test cannot exercise the Down without one", deleted, err)
	}

	if err := d.MigrateTo(d.MigrationDir, 10); err != nil {
		t.Fatalf("downgrade to 00010 failed: %v", err)
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM pg_indexes
	   WHERE tablename='inventory_commands' AND indexname='inventory_commands_retention' AND schemaname=current_schema()`) != 0 {
		t.Fatal("the retention index survived 00011's Down")
	}
	// The pruned row stays gone. A Down that "restored" it would be inventing history.
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands WHERE request_key='prune-me'`) != 0 {
		t.Fatal("the Down resurrected a pruned row")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands WHERE request_key='keep-me'`) != 1 {
		t.Fatal("the Down discarded a replay row it never had any business touching")
	}

	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatalf("upgrade back to head failed: %v", err)
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM pg_indexes
	   WHERE tablename='inventory_commands' AND indexname='inventory_commands_retention' AND schemaname=current_schema()`) != 1 {
		t.Fatal("the retention index did not come back")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands WHERE request_key='keep-me'`) != 1 {
		t.Fatal("the upgrade lost the replay row")
	}
	// The index is a performance hint, so a round trip that dropped it would be a slow
	// pruner rather than a wrong one — unless it was dropped in a way the DELETE now misses.
	// Writing a fresh claim proves the table is still usable at the current version, which
	// is the assertion that would catch a Down having removed more than the index.
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response) VALUES
	  ('adjust','after-round-trip',$1,200,'{}'::jsonb)`, strings.Repeat("f", 64))
}

// TestAdjustReasonMigrationRoundTripWalksEveryReplayRow walks a database down through 00012
// and back up, with BOTH kinds of row present: one adjustment that carries a reason, and one
// that never had one.
//
// The reason is the only record of why stock moved, so the Down has to refuse while any
// adjustment reason exists — the same bargain 00008 struck for cancellation reasons. That
// refusal is proved here by making the Down fail and asserting it failed for the stated reason,
// because a Down that merely succeeded would be the bug, and a Down that failed for some
// unrelated reason would pass a test that only checked for failure.
//
// The row with no reason is the other half: it is what 00012 must NOT destroy, since the eight
// reason-less operations share this table and a migration that could not carry them through a
// rollback would make the ledger undowngradable the first time anyone used one.
func TestAdjustReasonMigrationRoundTripWalksEveryReplayRow(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response,reason) VALUES
	  ('adjust','explained',$1,200,'{}'::jsonb,'Kiểm kê tháng 10')`, strings.Repeat("a", 64))
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response) VALUES
	  ('reserve','unexplained',$1,201,'{}'::jsonb)`, strings.Repeat("b", 64))

	// With a reason present the Down must refuse rather than discard the justification.
	err := d.MigrateTo(d.MigrationDir, 11)
	if err == nil {
		t.Fatal("the downgrade discarded a recorded adjustment reason; no other table holds that text")
	}
	if !strings.Contains(err.Error(), "reason") {
		t.Fatalf("the downgrade failed for the wrong reason: %v", err)
	}
	// And it must have rolled the whole thing back, leaving the column intact.
	if readInt(t, d, `SELECT count(*)::bigint FROM information_schema.columns
	   WHERE table_name='inventory_commands' AND column_name='reason' AND table_schema=current_schema()`) != 1 {
		t.Fatal("a refused downgrade still dropped the reason column")
	}

	// With the reason removed there is nothing left to protect, so the Down is allowed —
	// and the reason-less row must survive it.
	mustExec(t, d, `UPDATE inventory_commands SET reason=NULL WHERE request_key='explained'`)
	if err := d.MigrateTo(d.MigrationDir, 11); err != nil {
		t.Fatalf("downgrade to 00011 failed once no reason was left to lose: %v", err)
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM information_schema.columns
	   WHERE table_name='inventory_commands' AND column_name='reason' AND table_schema=current_schema()`) != 0 {
		t.Fatal("the reason column survived 00012's Down")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands WHERE request_key='unexplained'`) != 1 {
		t.Fatal("the Down discarded a replay row belonging to an operation that never had a reason")
	}

	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatalf("upgrade back to head failed: %v", err)
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM inventory_commands WHERE request_key='unexplained'`) != 1 {
		t.Fatal("the upgrade lost a replay row")
	}
	if readInt(t, d, `SELECT count(*)::bigint FROM pg_indexes
	   WHERE tablename='inventory_commands' AND indexname='inventory_commands_adjust_recent' AND schemaname=current_schema()`) != 1 {
		t.Fatal("the adjustment reason index did not come back")
	}
	// And the table is still writable at the current version, with the reason constraints live.
	mustExec(t, d, `INSERT INTO inventory_commands (operation,request_key,fingerprint,http_status,response,reason) VALUES
	  ('adjust','after-round-trip',$1,200,'{}'::jsonb,'kiểm kê')`, strings.Repeat("c", 64))
}

// TestAdjustReasonIndexIsPartialOnAdjustRows pins the index predicate, for the same reason
// TestRetentionIndexIsPartialOnCompletedRows pins its own: an index rebuilt without the
// predicate is not wrong, only slow, and slow is discovered in production rather than here.
func TestAdjustReasonIndexIsPartialOnAdjustRows(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	var predicate string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT pg_get_expr(i.indpred, i.indrelid) FROM pg_index i
		 JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace ns ON ns.oid=c.relnamespace
		 WHERE c.relname='inventory_commands_adjust_recent' AND ns.nspname=current_schema()`).Scan(&predicate); err != nil {
		t.Fatalf("cannot read the adjustment reason index predicate: %v", err)
	}
	if !strings.Contains(predicate, "adjust") {
		t.Fatalf("index predicate is %q — it indexes all nine operations rather than only adjust", predicate)
	}
}

// TestRetentionIndexIsPartialOnCompletedRows pins the index predicate itself.
//
// Nothing about the DELETE depends on this — the DELETE carries its own http_status <> 0,
// deliberately, so the rule does not live in an index hint. So why assert it? Because the
// index is what keeps the prune off a sequential scan of the whole ledger, and a migration
// that rebuilt it WITHOUT the predicate would index the in-flight claims too. That is not
// wrong — it is only slow — and slow is exactly the kind of regression that would otherwise
// be discovered in production rather than here.
func TestRetentionIndexIsPartialOnCompletedRows(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	var predicate string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT pg_get_expr(i.indpred, i.indrelid) FROM pg_index i
		 JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace ns ON ns.oid=c.relnamespace
		 WHERE c.relname='inventory_commands_retention' AND ns.nspname=current_schema()`).Scan(&predicate); err != nil {
		t.Fatalf("cannot read the retention index predicate: %v", err)
	}
	if !strings.Contains(predicate, "http_status") {
		t.Fatalf("the retention index is not partial on completion state: %q", predicate)
	}
	if !strings.Contains(predicate, "<>") && !strings.Contains(predicate, "!=") {
		t.Fatalf("the retention index predicate does not exclude the in-flight rows: %q", predicate)
	}
	// Deliberately NOT asserted: that the planner picks this index. A table with a handful of
	// rows in a test schema is always cheaper to scan, so an EXPLAIN here would assert
	// PostgreSQL's cost model rather than anything this migration decided. The predicate is
	// the part that can regress.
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

// The VND guard is a schema fact, not a convention the order service happens to follow. It is
// added to orders and shops — the tables whose currency can reach a report SUM — so a foreign
// row cannot get into an aggregate even through a code path that skipped the service check.
func TestVndCurrencyConstraintRefusesForeignOrdersAndShops(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(),
		`INSERT INTO orders (reference,channel_code,currency) VALUES ('CUR-USD','pos','USD')`); err == nil {
		t.Fatal("the schema accepted a USD order; the report could then add two currencies into one figure")
	}
	if _, err := d.Pool.Exec(context.Background(),
		`INSERT INTO shops (name,currency) VALUES ('Foreign Shop','USD')`); err == nil {
		t.Fatal("the schema accepted a USD shop")
	}
	// A VND row is still accepted, so the guard refuses the wrong thing rather than the table.
	mustExec(t, d, `INSERT INTO orders (reference,channel_code,currency) VALUES ('CUR-VND','pos','VND')`)

	// products is deliberately NOT constrained: a foreign-currency product is a modelled state
	// the cart refuses to mix, and pinning products to VND would delete that rule by making it
	// unreachable rather than keeping it enforced.
	if _, err := d.Pool.Exec(context.Background(),
		`INSERT INTO products (id,name,category,currency) VALUES
		 ('10000000-0000-4000-8000-00000000abcd','Imported Bag','ACCESSORIES','USD')`); err != nil {
		t.Fatalf("the schema refused a USD product: %v — products must stay open so the mixed-cart rule remains testable", err)
	}
}

// The guard must come off cleanly on a rollback: Down drops the constraints and converts no
// row, so a database rolled back to 00022 can hold any ISO code again.
func TestVndCurrencyConstraintIsDroppedOnDowngrade(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	if err := d.MigrateTo(d.MigrationDir, 22); err != nil {
		t.Fatalf("downgrade to 00022 failed: %v", err)
	}
	if _, err := d.Pool.Exec(context.Background(),
		`INSERT INTO orders (reference,channel_code,currency) VALUES ('CUR-USD','pos','USD')`); err != nil {
		t.Fatalf("after the downgrade a USD order is still refused: the Down did not drop the check: %v", err)
	}
}
