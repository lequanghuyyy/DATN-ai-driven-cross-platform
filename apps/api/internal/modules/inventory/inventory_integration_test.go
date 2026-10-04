//go:build integration

package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const variant42 = "20000000-0000-4000-8000-000000000002"

func seeded(t *testing.T) *testdb.Database {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSeedAndReadEverySKU(t *testing.T) {
	d := seeded(t)
	repo := NewRepository(d.Pool)
	expected := map[string]int64{"SHOE-001-BLK-41": 5, "SHOE-001-BLK-42": 10, "SHOE-001-WHT-41": 7, "SHOE-001-WHT-42": 3}
	for sku, stock := range expected {
		t.Run(sku, func(t *testing.T) {
			got, err := repo.Get(context.Background(), sku)
			if err != nil || got.OnHand != stock || got.Reserved != 0 || got.SafetyBuffer != 0 || got.AvailableToSell != stock || got.Version != 1 {
				t.Fatalf("snapshot=%+v err=%v", got, err)
			}
			if got.VariantID == "" || got.ProductID == "" {
				t.Fatal("missing identity")
			}
		})
	}
	if _, err := repo.Get(context.Background(), "UNKNOWN"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(), `UPDATE inventory_balances SET reserved=2,safety_buffer=1 WHERE variant_id=$1::uuid`, variant42); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(context.Background(), "SHOE-001-BLK-42")
	if err != nil || got.AvailableToSell != 7 || got.Reserved != 2 || got.SafetyBuffer != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	t.Log("four report SKUs verified; nonzero reserved/buffer yield ATS=7")
}

func TestSeedRerunDoesNotResetStock(t *testing.T) {
	d := seeded(t)
	ctx := context.Background()
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand=8,reserved=2,safety_buffer=1 WHERE variant_id=$1::uuid`, variant42); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewRepository(d.Pool).Get(ctx, "SHOE-001-BLK-42")
	if err != nil || got.OnHand != 8 || got.Reserved != 2 || got.SafetyBuffer != 1 || got.AvailableToSell != 5 {
		t.Fatalf("seed reset stock %+v %v", got, err)
	}
	// The catalogue is 34 variants wide and grows as the Seller App's fixtures grow, so this
	// asserts the seed does not duplicate rather than pinning a number that a new fixture SKU
	// would invalidate.
	var count int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE product_id='10000000-0000-4000-8000-000000000001'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE product_id='10000000-0000-4000-8000-000000000001'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != count {
		t.Fatalf("reseeding changed the catalogue size: %d variants became %d", count, after)
	}
	if err := seed.Apply(ctx, d.Pool, "production"); err == nil {
		t.Fatal("production seed accepted")
	}
}

func TestDatabaseConstraints(t *testing.T) {
	d := seeded(t)
	ctx := context.Background()
	cases := []struct{ name, query, code string }{
		{"negative on_hand", `UPDATE inventory_balances SET on_hand=-1 WHERE variant_id='` + variant42 + `'`, "23514"},
		{"negative reserved", `UPDATE inventory_balances SET reserved=-1 WHERE variant_id='` + variant42 + `'`, "23514"},
		{"negative buffer", `UPDATE inventory_balances SET safety_buffer=-1 WHERE variant_id='` + variant42 + `'`, "23514"},
		{"overreserved", `UPDATE inventory_balances SET reserved=11 WHERE variant_id='` + variant42 + `'`, "23514"},
		{"overbudget", `UPDATE inventory_balances SET reserved=8,safety_buffer=3 WHERE variant_id='` + variant42 + `'`, "23514"},
		{"overflow prevented", `UPDATE inventory_balances SET on_hand=2147483647,reserved=2147483647,safety_buffer=2147483647 WHERE variant_id='` + variant42 + `'`, "23514"},
		{"zero version", `UPDATE inventory_balances SET version=0 WHERE variant_id='` + variant42 + `'`, "23514"},
		{"null counter", `UPDATE inventory_balances SET on_hand=NULL WHERE variant_id='` + variant42 + `'`, "23502"},
		{"duplicate SKU", `UPDATE product_variants SET sku='SHOE-001-BLK-41' WHERE id='` + variant42 + `'`, "23505"},
		{"duplicate attributes", `UPDATE product_variants SET size='41' WHERE id='` + variant42 + `'`, "23505"},
		{"lowercase SKU", `UPDATE product_variants SET sku='lowercase' WHERE id='` + variant42 + `'`, "23514"},
		{"blank color", `UPDATE product_variants SET color='' WHERE id='` + variant42 + `'`, "23514"},
		{"lowercase color", `UPDATE product_variants SET color='black' WHERE id='` + variant42 + `'`, "23514"},
		{"blank size", `UPDATE product_variants SET size='' WHERE id='` + variant42 + `'`, "23514"},
		{"missing product", `UPDATE product_variants SET product_id='99999999-0000-4000-8000-000000000000' WHERE id='` + variant42 + `'`, "23503"},
		{"missing variant", `INSERT INTO inventory_balances(variant_id) VALUES('99999999-0000-4000-8000-000000000000')`, "23503"},
		{"delete referenced variant", `DELETE FROM product_variants WHERE id='` + variant42 + `'`, "23503"},
		{"delete referenced product", `DELETE FROM products`, "23503"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := d.Pool.Exec(ctx, c.query)
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || !acceptsSQLState(c.code, pgerr.Code) {
				t.Fatalf("expected SQLSTATE %s, got %v", c.code, err)
			}
			got, err := NewRepository(d.Pool).Get(ctx, "SHOE-001-BLK-42")
			if err != nil || got.OnHand != 10 || got.Reserved != 0 || got.SafetyBuffer != 0 {
				t.Fatalf("failed write changed state %+v %v", got, err)
			}
		})
	}
}

// acceptsSQLState treats ON DELETE RESTRICT as equivalent to the generic foreign-key
// violation. PostgreSQL 17 and older raise 23503 for RESTRICT; 18 raises 23001. The
// invariant under test is "the delete is refused", not which class the server chose.
func acceptsSQLState(want, got string) bool {
	if got == want {
		return true
	}
	const restrictViolation = "23001"
	const foreignKeyViolation = "23503"
	if want == foreignKeyViolation {
		return got == restrictViolation
	}
	return false
}

func TestRenameSKUKeepsUUIDAndAttributes(t *testing.T) {
	d := seeded(t)
	ctx := context.Background()
	repo := NewRepository(d.Pool)
	before, err := repo.Get(ctx, "SHOE-001-BLK-42")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Pool.Exec(ctx, `UPDATE product_variants SET sku='NEW-CODE' WHERE id=$1::uuid`, variant42); err != nil {
		t.Fatal(err)
	}
	after, err := repo.Get(ctx, "NEW-CODE")
	if err != nil || before.VariantID != after.VariantID || after.Color != "BLACK" || after.Size != "42" || after.OnHand != 10 {
		t.Fatalf("%+v %v", after, err)
	}
	if _, err = repo.Get(ctx, "SHOE-001-BLK-42"); !errors.Is(err, ErrNotFound) {
		t.Fatal("old SKU should return not found")
	}
	if err = seed.Apply(ctx, d.Pool, "test"); err == nil {
		t.Fatal("seed silently accepted conflicting demo identity")
	}
	if got, err := repo.Get(ctx, "NEW-CODE"); err != nil || got.OnHand != 10 {
		t.Fatal("failed seed did not rollback")
	}
}

func TestMissingBalanceIsNotFakeZeroStock(t *testing.T) {
	d := seeded(t)
	if _, err := d.Pool.Exec(context.Background(), `DELETE FROM inventory_balances WHERE variant_id=$1::uuid`, variant42); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRepository(d.Pool).Get(context.Background(), "SHOE-001-BLK-42"); !errors.Is(err, ErrInconsistent) {
		t.Fatal(err)
	}
}

func TestSeedFailureRollsBackAllInserts(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	_, err := d.Pool.Exec(ctx, `INSERT INTO products(id,name) VALUES('90000000-0000-4000-8000-000000000000','Existing'); INSERT INTO product_variants(product_id,sku,color,size) VALUES('90000000-0000-4000-8000-000000000000','SHOE-001-BLK-42','RED','41')`)
	if err != nil {
		t.Fatal(err)
	}
	if err = seed.Apply(ctx, d.Pool, "test"); err == nil {
		t.Fatal("expected conflicting SKU failure")
	}
	var count int
	if err = d.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM products").Scan(&count); err != nil || count != 1 {
		t.Fatalf("partial seed persisted %d %v", count, err)
	}
}

func TestMigrationUpDownUpAndTransactionalFailure(t *testing.T) {
	d := seeded(t)
	ctx := context.Background()
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatal(err)
	}
	// This disposable schema has no holds. Reset all versions, not only the newest one.
	if err := d.Migrate(d.MigrationDir, "reset"); err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := d.Pool.QueryRow(ctx, `SELECT to_regclass('inventory_balances') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatal("reset did not remove table")
	}
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatal(err)
	}
	if err := seed.Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files, err := os.ReadDir(d.MigrationDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".sql") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(d.MigrationDir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, file.Name()), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var beforeVersion int
	if err = d.Pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&beforeVersion); err != nil {
		t.Fatal(err)
	}
	bad := `-- +goose Up
CREATE TABLE rollback_probe(id integer);
SELECT 1 / 0;
-- +goose Down
DROP TABLE rollback_probe;
`
	if err = os.WriteFile(filepath.Join(dir, "00003_intentional_failure.sql"), []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	if err = d.Migrate(dir, "up"); err == nil {
		t.Fatal("broken migration unexpectedly succeeded")
	}
	if err = d.Pool.QueryRow(ctx, `SELECT to_regclass('rollback_probe') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatal("failed migration leaked DDL")
	}
	var version int
	if err = d.Pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil || version != beforeVersion {
		t.Fatalf("version=%d %v", version, err)
	}
	if got, err := NewRepository(d.Pool).Get(ctx, "SHOE-001-BLK-42"); err != nil || got.OnHand != 10 {
		t.Fatal("failed migration changed existing data")
	}
}

func TestHTTPReadsRealPostgres(t *testing.T) {
	d := seeded(t)
	router := chi.NewRouter()
	router.Get("/api/v1/inventory/{sku}", Handler{Reader: NewRepository(d.Pool), Timeout: 2 * time.Second}.Read)
	for _, sku := range []string{"SHOE-001-BLK-41", "SHOE-001-BLK-42", "SHOE-001-WHT-41", "SHOE-001-WHT-42"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/inventory/"+sku, nil))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var row Snapshot
		if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil || row.SKU != sku {
			t.Fatal("incorrect JSON contract")
		}
	}
	d.Pool.Close()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/inventory/SHOE-001-BLK-42", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "closed pool") {
		t.Fatal("DB error not sanitized")
	}
}
