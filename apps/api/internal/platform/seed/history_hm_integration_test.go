//go:build integration

package seed

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func historyFixture(t *testing.T) (*testdb.Database, string) {
	t.Helper()
	d := testdb.New(t)
	if _, _, err := ApplyHM(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	var sku string
	if err := d.Pool.QueryRow(context.Background(), `SELECT sku FROM product_variants WHERE sku LIKE 'HM-%' ORDER BY sku LIMIT 1`).Scan(&sku); err != nil {
		t.Fatal(err)
	}
	return d, sku
}

func table(t *testing.T, d *testdb.Database) string {
	t.Helper()
	var sum string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT COALESCE(string_agg(variant_id::text || ':' || on_hand || ':' || reserved || ':' || safety_buffer, ',' ORDER BY variant_id), '') FROM inventory_balances`).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	return sum
}

func TestHistoryImportWritesOrdersShiftsDatesAndNeverTouchesStock(t *testing.T) {
	d, sku := historyFixture(t)
	before := table(t, d)
	sales := []HistorySale{
		{Date: day("2020-09-21"), SKU: sku, Units: 3, UnitPrice: 390000},
		{Date: day("2020-09-22"), SKU: sku, Units: 2, UnitPrice: 400000},
	}
	end := day("2026-10-25")
	report, err := ApplyHMHistory(context.Background(), d.Pool, "test", sales, HistoryOptions{End: end})
	if err != nil {
		t.Fatal(err)
	}
	if report.Orders != 2 || report.Units != 5 || report.ShiftDays%7 != 0 || report.LastDay.After(end) {
		t.Fatalf("report = %+v", report)
	}
	var units, lines int
	var lastDay time.Time
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT COALESCE(sum(oi.quantity),0), count(*), max(o.placed_at) FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE o.channel_code = $1 AND o.status = 'delivered' AND o.payment_status = 'paid'`,
		HistoryChannel).Scan(&units, &lines, &lastDay); err != nil {
		t.Fatal(err)
	}
	if units != 5 || lines != 2 || lastDay.UTC().Format("2006-01-02") != report.LastDay.Format("2006-01-02") {
		t.Fatalf("units=%d lines=%d last=%v want 5, 2, %v", units, lines, lastDay, report.LastDay)
	}
	if after := table(t, d); after != before {
		t.Fatal("importing history changed inventory_balances")
	}
	var ledger int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM reservations`).Scan(&ledger); err != nil || ledger != 0 {
		t.Fatalf("history import created %d reservations (err=%v)", ledger, err)
	}
}

func TestHistoryImportRefusesASecondRunUnlessReplaced(t *testing.T) {
	d, sku := historyFixture(t)
	sales := []HistorySale{{Date: day("2020-09-22"), SKU: sku, Units: 1, UnitPrice: 100000}}
	options := HistoryOptions{End: day("2026-10-25")}
	if _, err := ApplyHMHistory(context.Background(), d.Pool, "test", sales, options); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyHMHistory(context.Background(), d.Pool, "test", sales, options); err == nil || !strings.Contains(err.Error(), "--replace") {
		t.Fatalf("second import err = %v, want a refusal that names --replace", err)
	}
	options.Replace = true
	report, err := ApplyHMHistory(context.Background(), d.Pool, "test", sales, options)
	if err != nil || report.ReplacedRows != 1 || report.Orders != 1 {
		t.Fatalf("replace: report=%+v err=%v", report, err)
	}
	var n int
	_ = d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE channel_code = $1`, HistoryChannel).Scan(&n)
	if n != 1 {
		t.Fatalf("orders after replace = %d, want 1", n)
	}
}

func TestHistoryImportRejectsUnknownSKUsAndProductionAndWritesNothing(t *testing.T) {
	d, sku := historyFixture(t)
	sales := []HistorySale{{Date: day("2020-09-22"), SKU: sku, Units: 1, UnitPrice: 1}, {Date: day("2020-09-22"), SKU: "HM-NOPE-RED", Units: 1, UnitPrice: 1}}
	if _, err := ApplyHMHistory(context.Background(), d.Pool, "test", sales, HistoryOptions{End: day("2026-10-25")}); err == nil || !strings.Contains(err.Error(), "not in the catalogue") {
		t.Fatalf("unknown SKU err = %v", err)
	}
	var n int
	_ = d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE channel_code = $1`, HistoryChannel).Scan(&n)
	if n != 0 {
		t.Fatalf("a failed import left %d orders behind", n)
	}
	if _, err := ApplyHMHistory(context.Background(), d.Pool, "production", sales[:1], HistoryOptions{}); err == nil {
		t.Fatal("history import must be refused in production")
	}
}

func TestOpeningStockOnlyRaisesEmptyBalancesFromRecentDemand(t *testing.T) {
	d, sku := historyFixture(t)
	ctx := context.Background()
	var other string
	if err := d.Pool.QueryRow(ctx, `SELECT sku FROM product_variants WHERE sku LIKE 'HM-%' AND sku <> $1 ORDER BY sku LIMIT 1`, sku).Scan(&other); err != nil {
		t.Fatal(err)
	}
	// 56 units in the last 28 days of history for `sku`; `other` already has stock.
	sales := []HistorySale{{Date: day("2020-09-22"), SKU: sku, Units: 56, UnitPrice: 1000}, {Date: day("2020-01-01"), SKU: sku, Units: 400, UnitPrice: 1000}}
	if _, err := ApplyHMHistory(ctx, d.Pool, "test", sales, HistoryOptions{End: day("2026-10-25")}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand = 77 WHERE variant_id = (SELECT id FROM product_variants WHERE sku = $1)`, other); err != nil {
		t.Fatal(err)
	}
	n, err := ApplyHMStock(ctx, d.Pool, "test", 3)
	if err != nil || n == 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	get := func(s string) int {
		var v int
		if err := d.Pool.QueryRow(ctx, `SELECT b.on_hand FROM inventory_balances b JOIN product_variants pv ON pv.id = b.variant_id WHERE pv.sku = $1`, s).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := get(sku); got != 42 { // 3 weeks x 56 units / 4 weeks; the January sales are outside the 28-day anchor window
		t.Errorf("opening stock = %d, want 42", got)
	}
	if got := get(other); got != 77 {
		t.Errorf("a balance that already had stock was changed to %d", got)
	}
	if again, _ := ApplyHMStock(ctx, d.Pool, "test", 3); again != 0 && get(sku) != 42 {
		t.Error("running it twice must not change a balance that now has stock")
	}
	if _, err := ApplyHMStock(ctx, d.Pool, "production", 3); err == nil {
		t.Error("must be refused outside development/test")
	}
}
