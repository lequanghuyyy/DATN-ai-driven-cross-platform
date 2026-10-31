//go:build integration

package reports

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	sku41 = "SHOE-001-BLK-41"
	v41   = "20000000-0000-4000-8000-000000000001"
	v42   = "20000000-0000-4000-8000-000000000002"
	// BTL-750-BLK belongs to an ACCESSORIES product, so a single order can carry a FOOTWEAR
	// line and an ACCESSORIES line — the shape that proves the category filter does not fan an
	// order out into one row per matching line.
	sku05 = "BTL-750-BLK"
	v05   = "20000000-0000-4000-8000-000000000005"
)

var (
	// 2026-10-10T09:00:00Z. Pinned so the period maths is asserted against a date the test
	// chose rather than whatever day it happens to run.
	anchor = time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	shopID = "10000000-0000-4000-8000-0000000000f1"
	chanA  = "30000000-0000-4000-8000-000000000001"
	chanB  = "30000000-0000-4000-8000-000000000002"
)

func fixture(t *testing.T) (*testdb.Database, *Service) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Report Shop','VND')`, shopID)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status) VALUES
		($1,$3,'shop-a','Simulator A','marketplace','simulated','connected'),
		($2,$3,'shop-b','Simulator B','marketplace','simulated','connected')`, chanA, chanB, shopID)
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 12, safety_buffer = 2 WHERE variant_id = $1::uuid`, v41)
	// A buffer of 9 against 12 on hand leaves 3 sellable: inside the buffer, above zero. The
	// budget CHECK refuses reserved + buffer > on_hand, so the two settings move together.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 12, reserved = 0, safety_buffer = 9 WHERE variant_id = $1::uuid`, v42)
	return d, NewService(d.Pool)
}

// writeOrder inserts an order whose placed_at sits inside the 7d window that ends on
// 2026-10-10.
func writeOrder(t *testing.T, d *testdb.Database, reference, channel string, at time.Time, status string, quantity int, price int64) {
	t.Helper()
	orderID := writeOrderRow(t, d, reference, channel, status, "paid", at, quantity, int64(quantity)*price)
	addLine(t, d, orderID, v41, sku41, quantity, price)
}

// writeOrderRow writes the orders row alone and returns its id, so a test can attach several
// lines to one order or set a payment_status other than 'paid'.
func writeOrderRow(t *testing.T, d *testdb.Database, reference, channel, status, payment string, at time.Time, itemCount int, total int64) string {
	t.Helper()
	var orderID string
	reason := any(nil)
	if status == "cancelled" {
		reason = "customer changed their mind"
	}
	if err := d.Pool.QueryRow(context.Background(),
		`INSERT INTO orders (reference,channel_code,status,payment_status,cancelled_reason,item_count,subtotal_minor,total_minor,placed_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$8) RETURNING id`,
		reference, channel, status, payment, reason, itemCount, total, at).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	return orderID
}

func addLine(t *testing.T, d *testdb.Database, orderID, variantID, sku string, quantity int, price int64) {
	t.Helper()
	mustExec(t, d, `INSERT INTO order_items (order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor)
		VALUES ($1::uuid,$2::uuid,gen_random_uuid(),$3,'Test Item',$4,$5)`, orderID, variantID, sku, quantity, price)
}

func writeSyncEvent(t *testing.T, d *testdb.Database, variantID, sku, state string, at time.Time) {
	t.Helper()
	deliveredAt := any(nil)
	if state == "delivered" {
		deliveredAt = at
	}
	mustExec(t, d, `INSERT INTO sync_events
		(variant_id,sku,operation,source,before,after,version,occurred_at,state,delivered_at)
		VALUES ($1::uuid,$2,'adjusted','admin','{}'::jsonb,'{}'::jsonb,1,$3::timestamptz,$4,$5)`,
		variantID, sku, at, state, deliveredAt)
}

func mustExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func TestPeriodsRejectsUnknownWindow(t *testing.T) {
	for _, key := range []string{"", "14d", "year", "7D", "-7d"} {
		if _, err := Periods(key, anchor); err == nil {
			t.Errorf("Periods(%q) accepted a window it does not serve; a typo would silently show the wrong range", key)
		}
	}
	period, err := Periods("7d", anchor)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := period.From.UTC(), time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("from = %v, want %v", got, want)
	}
	if got, want := period.To.UTC(), time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("to = %v, want %v", got, want)
	}
	if period.Days() != 7 {
		t.Errorf("Days() = %d, want 7", period.Days())
	}
}

func TestSummaryCountsOrdersAndSeparatesCancellations(t *testing.T) {
	d, service := fixture(t)
	writeOrder(t, d, "R-1", "pos", anchor.AddDate(0, 0, -2), "confirmed", 2, 450000)
	writeOrder(t, d, "R-2", "shop-a", anchor.AddDate(0, 0, -1), "placed", 1, 450000)
	writeOrder(t, d, "R-3", "shop-b", anchor.AddDate(0, 0, -1), "cancelled", 3, 450000)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Metrics.OrderCount != 3 {
		t.Errorf("OrderCount = %d, want 3", summary.Metrics.OrderCount)
	}
	if summary.Metrics.CancelledOrders != 1 {
		t.Errorf("CancelledOrders = %d, want 1", summary.Metrics.CancelledOrders)
	}
	// Three units on the cancelled order must not appear as sales. This is the number a
	// report gets wrong by folding the cancellation into a later subtraction.
	if summary.Metrics.UnitsSold != 3 {
		t.Errorf("UnitsSold = %d, want 3 (2 + 1, cancelled units excluded)", summary.Metrics.UnitsSold)
	}
	if summary.Metrics.UnitsGross != 6 {
		t.Errorf("UnitsGross = %d, want 6", summary.Metrics.UnitsGross)
	}
	if summary.Metrics.NonCancelledOrderValueMinor != 1350000 {
		t.Errorf("NonCancelledOrderValueMinor = %d, want 1350000", summary.Metrics.NonCancelledOrderValueMinor)
	}
	if summary.Metrics.GrossOrderValueMinor != 2700000 {
		t.Errorf("GrossOrderValueMinor = %d, want 2700000", summary.Metrics.GrossOrderValueMinor)
	}
	if got := summary.Metrics.AverageOrderValue(); got != 675000 {
		t.Errorf("AverageOrderValue = %d, want 675000", got)
	}
	if summary.AverageOrderValue != summary.Metrics.AverageOrderValue() {
		t.Errorf("published AOV %d disagrees with the totals beside it (%d); a client that reads the field and one that divides get different answers",
			summary.AverageOrderValue, summary.Metrics.AverageOrderValue())
	}
	if summary.Source != "core-database" {
		t.Errorf("Source = %q, want core-database", summary.Source)
	}
}

func TestSummaryReportsInspectedSellableReturnUnitsByInspectionDate(t *testing.T) {
	d, service := fixture(t)
	actorID := "70000000-0000-4000-8000-000000000001"
	mustExec(t, d, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,'report-return@example.test',repeat('x',32),'ADMIN')`, actorID)
	orderID := writeOrderRow(t, d, "R-RETURN", "pos", "delivered", "paid", anchor.AddDate(0, 0, -1), 2, 900000)
	addLine(t, d, orderID, v41, sku41, 2, 450000)
	var itemID string
	if err := d.Pool.QueryRow(context.Background(), `SELECT id::text FROM order_items WHERE order_id=$1::uuid`, orderID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	returnID := "70000000-0000-4000-8000-000000000002"
	inspectedAt := anchor.AddDate(0, 0, -1).Add(2 * time.Hour)
	mustExec(t, d, `INSERT INTO order_returns(id,order_id,status,reason,created_by,received_by,inspected_by,created_at,received_at,inspected_at)
VALUES($1::uuid,$2::uuid,'completed','customer return',$3::uuid,$3::uuid,$3::uuid,$4,$4,$5)`, returnID, orderID, actorID, inspectedAt.Add(-time.Hour), inspectedAt)
	mustExec(t, d, `INSERT INTO order_return_items(return_id,order_item_id,requested_quantity,sellable_quantity,condition_note)
VALUES($1::uuid,$2::uuid,2,1,'one unit resaleable')`, returnID, itemID)
	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{Channel: "pos"})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Metrics.CompletedReturns != 1 || summary.Metrics.ReturnedSellableUnits != 1 {
		t.Fatalf("return metrics = (%d returns, %d sellable units), want (1, 1)", summary.Metrics.CompletedReturns, summary.Metrics.ReturnedSellableUnits)
	}
}

func TestSummaryEmitsEmptyDaysRatherThanDroppingThem(t *testing.T) {
	d, service := fixture(t)
	writeOrder(t, d, "R-1", "pos", anchor, "confirmed", 1, 450000)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.SalesByDay) != 7 {
		t.Fatalf("SalesByDay has %d buckets, want 7 — a missing day draws a straight line through the gap", len(summary.SalesByDay))
	}
	var sold int64
	for _, bucket := range summary.SalesByDay {
		sold += bucket.UnitsSold
	}
	if sold != 1 {
		t.Errorf("UnitsSold across buckets = %d, want 1", sold)
	}
}

// Found by running the binary rather than by reading it: on a +08 connection the old
// date_trunc form cut the series at local midnight and labelled every bucket with the
// PREVIOUS day in UTC, while also dropping the last day of the window entirely.
func TestDailyBucketsLandOnTheDayTheyAreLabelled(t *testing.T) {
	d, service := fixture(t)
	// Late in the last day of the window, which is exactly what the old form lost.
	lastDay := time.Date(2026, 10, 10, 22, 30, 0, 0, time.UTC)
	writeOrder(t, d, "R-LATE", "pos", lastDay, "confirmed", 4, 450000)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.SalesByDay) != 7 {
		t.Fatalf("SalesByDay has %d buckets, want 7", len(summary.SalesByDay))
	}
	if got := summary.SalesByDay[0].Date; got != "2026-10-04" {
		t.Errorf("first bucket labelled %s, want 2026-10-04 (the day the window opens)", got)
	}
	last := summary.SalesByDay[len(summary.SalesByDay)-1]
	if last.Date != "2026-10-10" {
		t.Errorf("last bucket labelled %s, want 2026-10-10", last.Date)
	}
	if last.UnitsSold != 4 || last.OrderCount != 1 {
		t.Errorf("last bucket holds %d orders / %d units, want 1 / 4 — a sale on the final day vanished",
			last.OrderCount, last.UnitsSold)
	}
	// Consecutive labels, because a gap would be the same lie the empty-day row avoids.
	for i := 1; i < len(summary.SalesByDay); i++ {
		previous, _ := time.Parse("2006-01-02", summary.SalesByDay[i-1].Date)
		current, _ := time.Parse("2006-01-02", summary.SalesByDay[i].Date)
		if !current.Equal(previous.AddDate(0, 0, 1)) {
			t.Errorf("bucket %d jumps from %s to %s", i, summary.SalesByDay[i-1].Date, summary.SalesByDay[i].Date)
		}
	}
}

func TestSummaryKeepsPosOutOfTheChannelSharesItCannotHide(t *testing.T) {
	d, service := fixture(t)
	writeOrder(t, d, "R-1", "pos", anchor, "confirmed", 1, 450000)
	writeOrder(t, d, "R-2", "shop-a", anchor, "confirmed", 3, 450000)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Channels) != 2 {
		t.Fatalf("Channels has %d rows, want 2 — the till is a channel of sale like any other", len(summary.Channels))
	}
	var share int64
	for _, row := range summary.Channels {
		share += row.SharePct
		if row.ChannelCode == "shop-a" && row.SharePct != 75 {
			t.Errorf("shop-a share = %d%%, want 75", row.SharePct)
		}
	}
	if share != 100 {
		t.Errorf("shares sum to %d%%, want 100", share)
	}
}

func TestSummaryFiltersByChannelAndCategoryWithoutParsingSku(t *testing.T) {
	d, service := fixture(t)
	writeOrder(t, d, "R-1", "pos", anchor, "confirmed", 2, 450000)
	writeOrder(t, d, "R-2", "shop-a", anchor, "confirmed", 5, 450000)

	period, _ := Periods("7d", anchor)
	byChannel, err := service.Summary(context.Background(), period, Filter{Channel: "shop-a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byChannel.TopSkus) != 1 || byChannel.TopSkus[0].UnitsSold != 5 {
		t.Fatalf("channel filter did not hold: %+v", byChannel.TopSkus)
	}
	if len(byChannel.Channels) != 1 {
		t.Errorf("channel shares = %d rows, want 1 under a channel filter", len(byChannel.Channels))
	}
	// The seeded shoe carries a category from products.category. Filtering on it proves the
	// dimension is read from a column rather than inferred from "SHOE-001" in the SKU.
	if len(byChannel.TopSkus[0].Category) == 0 {
		t.Errorf("SKU row has no category; the report is inferring one from the SKU string")
	}
	byCategory, err := service.Summary(context.Background(), period, Filter{Category: "no-such-category"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byCategory.TopSkus) != 0 {
		t.Errorf("a category that matches nothing returned %d SKUs", len(byCategory.TopSkus))
	}
}

func TestSummaryInventoryHealthMatchesTheBalanceItReads(t *testing.T) {
	_, service := fixture(t)
	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Inventory.OnHand < 24 {
		t.Errorf("OnHand = %d, want at least the 12+12 the fixture set", summary.Inventory.OnHand)
	}
	// available_to_sell is on_hand - reserved - safety_buffer, the same expression the
	// reservation budget uses. v41: 12 - 0 - 2 = 10, twice its buffer of 2, so it is clear.
	// v42: 12 - 0 - 9 = 3, below its buffer of 9, so it is low. Exactly one variant.
	if summary.Inventory.LowStock != 1 {
		t.Errorf("LowStock = %d, want 1: only v42 sits inside its own buffer", summary.Inventory.LowStock)
	}
	if summary.Inventory.OutOfStock == 0 {
		t.Errorf("OutOfStock = 0, want the seeded empty variants counted")
	}
	// A buyer who adds the two figures must not be counting the same SKU twice.
	if summary.Inventory.LowStock+summary.Inventory.OutOfStock > summary.Inventory.VariantCount {
		t.Errorf("low (%d) plus out (%d) exceeds the %d variants that exist",
			summary.Inventory.LowStock, summary.Inventory.OutOfStock, summary.Inventory.VariantCount)
	}
}

func TestSummaryReportsDriftOnlyWhereTheChannelAnswered(t *testing.T) {
	d, service := fixture(t)
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed,pushed_version,pushed_on_hand)
		VALUES ($1::uuid,$2::uuid,'EXT-1',true,1,12)`, chanA, v41)
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed,pushed_version,pushed_on_hand)
		VALUES ($1::uuid,$2::uuid,'EXT-2',true,1,12)`, chanB, v42)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Drift.ListingCount != 2 {
		t.Fatalf("ListingCount = %d, want 2", summary.Drift.ListingCount)
	}
	// Neither channel has answered. That is not the same as agreeing: an unreconciled listing
	// is exactly the row an operator has to chase, so it counts as drifted and separately as
	// awaiting a report.
	if summary.Drift.Drifted != 2 || summary.Drift.AwaitingReport != 2 {
		t.Errorf("Drifted = %d / awaiting = %d, want 2 and 2 with no report on file",
			summary.Drift.Drifted, summary.Drift.AwaitingReport)
	}
	// Nothing has moved the core since these listings were pushed, so nothing is behind yet.
	// This is the case that must NOT be reported as drift.
	if summary.Drift.BehindCore != 0 {
		t.Errorf("BehindCore = %d, want 0 while the core version is unchanged", summary.Drift.BehindCore)
	}
	mustExec(t, d, `UPDATE inventory_balances SET version = version + 1 WHERE variant_id IN ($1::uuid,$2::uuid)`, v41, v42)
	moved, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Drift.BehindCore != 2 {
		t.Errorf("BehindCore = %d, want 2 after the core moved past both listings", moved.Drift.BehindCore)
	}

	mustExec(t, d, `UPDATE channel_listings SET reported_on_hand = 12, reported_at = clock_timestamp() WHERE channel_id = $1::uuid`, chanA)
	after, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	// shop-a now agrees with the 12 it was pushed, so only the silent shop-b remains unresolved.
	if after.Drift.Drifted != 1 {
		t.Errorf("Drifted = %d, want 1 after shop-a reported 12 back", after.Drift.Drifted)
	}
}

// A reconciliation that judged every row on one basis would either flag every pre-migration
// row as drift or hide a channel holding the wrong sellable number. This asserts the two bases
// are counted separately AND judged separately: the legacy row holds the gross on_hand it was
// pushed and is NOT drifted, while the ATS row holding the gross number IS.
func TestDriftJudgesEachListingOnItsOwnQuantityBasis(t *testing.T) {
	d, service := fixture(t)
	// v41: 12 on_hand, buffer 2 → ATS 10. A legacy row pushed and reporting the gross 12 has
	// not drifted; judging it on ATS would call it drift on the day this shipped.
	mustExec(t, d, `INSERT INTO channel_listings
		(channel_id,variant_id,external_sku,listed,pushed_version,pushed_on_hand,reported_on_hand,quantity_basis)
		VALUES ($1::uuid,$2::uuid,'EXT-LEGACY',true,1,12,12,'legacy')`, chanA, v41)
	// v42: 12 on_hand, buffer 9 → ATS 3. An ATS row pushed and holding 3 has not drifted.
	mustExec(t, d, `INSERT INTO channel_listings
		(channel_id,variant_id,external_sku,listed,pushed_version,pushed_quantity,reported_quantity,quantity_basis)
		VALUES ($1::uuid,$2::uuid,'EXT-ATS',true,1,3,3,'ats')`, chanB, v42)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Drift.ATSBasis != 1 || summary.Drift.LegacyBasis != 1 {
		t.Fatalf("basis counts = ats %d / legacy %d, want 1 and 1", summary.Drift.ATSBasis, summary.Drift.LegacyBasis)
	}
	if summary.Drift.Drifted != 0 {
		t.Fatalf("Drifted = %d, want 0: both listings hold exactly what they were pushed on their own basis", summary.Drift.Drifted)
	}

	// The ATS channel now claims the GROSS 12. On its own basis that is 9 units too many.
	mustExec(t, d, `UPDATE channel_listings SET reported_quantity = 12 WHERE channel_id = $1::uuid`, chanB)
	summary, err = service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Drift.Drifted != 1 {
		t.Fatalf("Drifted = %d, want 1: an ATS channel holding 12 sellable against a core selling 3", summary.Drift.Drifted)
	}
	// The legacy row is untouched by that change, which is what "judged on its own basis" means.
	if summary.Drift.LegacyBasis != 1 {
		t.Fatalf("LegacyBasis = %d, want 1", summary.Drift.LegacyBasis)
	}
}

// A SKU whose only orders in range were cancelled must report zero, not null. Before the
// COALESCE, SUM over an empty FILTER returned NULL, which pgx refuses to scan into an int64 —
// so one cancelled-and-nothing-else SKU took the entire report down with it.
func TestSummaryReportsCancelledOnlySkuAsZeroNotNull(t *testing.T) {
	d, service := fixture(t)
	writeOrder(t, d, "R-CANCELLED", "pos", anchor.AddDate(0, 0, -1), "cancelled", 2, 450000)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatalf("a SKU with only cancelled orders made the whole report fail: %v", err)
	}
	if len(summary.TopSkus) != 1 {
		t.Fatalf("TopSkus has %d rows, want the cancelled SKU still listed", len(summary.TopSkus))
	}
	row := summary.TopSkus[0]
	if row.SKU != sku41 {
		t.Fatalf("row SKU = %q, want %q", row.SKU, sku41)
	}
	if row.UnitsSold != 0 || row.NonCancelledOrderValueMinor != 0 {
		t.Errorf("cancelled-only SKU shows %d units / %d value, want 0 and 0 (none sold, not unknown)",
			row.UnitsSold, row.NonCancelledOrderValueMinor)
	}
}

// A pending payment is a placed order, not an unpaid one. The report counts its value and
// never quietly reclassifies it out of the totals the way a "revenue" figure would.
func TestSummaryCountsPendingPaymentAsOrderValue(t *testing.T) {
	d, service := fixture(t)
	id := writeOrderRow(t, d, "R-PENDING", "pos", "placed", "pending", anchor.AddDate(0, 0, -1), 1, 500000)
	addLine(t, d, id, v41, sku41, 1, 500000)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Metrics.OrderCount != 1 {
		t.Errorf("OrderCount = %d, want 1: a pending payment is still an order", summary.Metrics.OrderCount)
	}
	if summary.Metrics.NonCancelledOrderValueMinor != 500000 {
		t.Errorf("NonCancelledOrderValueMinor = %d, want 500000: payment_status must not drop a placed order",
			summary.Metrics.NonCancelledOrderValueMinor)
	}
	if summary.Metrics.RefundedOrders != 0 {
		t.Errorf("RefundedOrders = %d, want 0", summary.Metrics.RefundedOrders)
	}
}

// The headline KPI, the daily series and the channel split are three views of one window. Under
// a filter they must still agree, or the screen shows a shop a total that is not its own — the
// exact drift the filter is meant to remove.
func TestSummaryHeadlineAgreesWithDaysAndChannelsUnderFilter(t *testing.T) {
	d, service := fixture(t)
	writeOrder(t, d, "R-1", "pos", anchor.AddDate(0, 0, -2), "confirmed", 2, 450000)
	writeOrder(t, d, "R-2", "shop-a", anchor.AddDate(0, 0, -1), "confirmed", 5, 450000)
	writeOrder(t, d, "R-3", "shop-b", anchor.AddDate(0, 0, -1), "cancelled", 3, 450000)

	period, _ := Periods("7d", anchor)
	for _, filter := range []Filter{{Channel: "shop-a"}, {Category: "FOOTWEAR"}} {
		summary, err := service.Summary(context.Background(), period, filter)
		if err != nil {
			t.Fatal(err)
		}
		var dayOrders, dayValue int64
		for _, b := range summary.SalesByDay {
			dayOrders += b.OrderCount
			dayValue += b.NonCancelledOrderValueMinor
		}
		var chanOrders, chanValue int64
		for _, c := range summary.Channels {
			chanOrders += c.OrderCount
			chanValue += c.NonCancelledOrderValueMinor
		}
		if dayOrders != summary.Metrics.OrderCount || chanOrders != summary.Metrics.OrderCount {
			t.Errorf("filter %+v: headline %d orders vs days %d vs channels %d",
				filter, summary.Metrics.OrderCount, dayOrders, chanOrders)
		}
		if dayValue != summary.Metrics.NonCancelledOrderValueMinor || chanValue != summary.Metrics.NonCancelledOrderValueMinor {
			t.Errorf("filter %+v: headline value %d vs days %d vs channels %d",
				filter, summary.Metrics.NonCancelledOrderValueMinor, dayValue, chanValue)
		}
	}
	// The filter has to actually narrow, or the equality above is trivially true.
	narrowed, err := service.Summary(context.Background(), period, Filter{Channel: "shop-a"})
	if err != nil {
		t.Fatal(err)
	}
	if narrowed.Metrics.OrderCount != 1 {
		t.Errorf("shop-a headline = %d orders, want 1", narrowed.Metrics.OrderCount)
	}
}

// A single order carrying lines from two categories belongs to both. Filtering on one must not
// duplicate the order: an INNER JOIN fan-out would count it twice and double its value, which is
// exactly why the query uses EXISTS instead.
func TestSummaryCountsMultiCategoryOrderOnce(t *testing.T) {
	d, service := fixture(t)
	id := writeOrderRow(t, d, "R-MULTI", "pos", "confirmed", "paid", anchor.AddDate(0, 0, -1), 2, 900000)
	addLine(t, d, id, v41, sku41, 1, 450000) // FOOTWEAR
	addLine(t, d, id, v05, sku05, 1, 450000) // ACCESSORIES

	period, _ := Periods("7d", anchor)
	for _, category := range []string{"FOOTWEAR", "ACCESSORIES"} {
		summary, err := service.Summary(context.Background(), period, Filter{Category: category})
		if err != nil {
			t.Fatal(err)
		}
		if summary.Metrics.OrderCount != 1 {
			t.Errorf("category %s: OrderCount = %d, want 1 (counted once, not once per line)",
				category, summary.Metrics.OrderCount)
		}
		if summary.Metrics.NonCancelledOrderValueMinor != 900000 {
			t.Errorf("category %s: value = %d, want the order's full 900000, not doubled",
				category, summary.Metrics.NonCancelledOrderValueMinor)
		}
		if len(summary.TopSkus) != 1 {
			t.Errorf("category %s: TopSkus has %d rows, want only the line in that category",
				category, len(summary.TopSkus))
		}
	}
}

// The channel split must sum to exactly 100. Equal thirds under floor rounding give 33+33+33=99,
// leaving a bar chart short of its axis; largest-remainder allocation hands one row the extra
// point.
func TestSummaryChannelSharesSumTo100WhenRoundingWouldUndershoot(t *testing.T) {
	d, service := fixture(t)
	writeOrder(t, d, "R-1", "pos", anchor.AddDate(0, 0, -1), "confirmed", 1, 1)
	writeOrder(t, d, "R-2", "shop-a", anchor.AddDate(0, 0, -1), "confirmed", 1, 1)
	writeOrder(t, d, "R-3", "shop-b", anchor.AddDate(0, 0, -1), "confirmed", 1, 1)

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Channels) != 3 {
		t.Fatalf("Channels has %d rows, want 3", len(summary.Channels))
	}
	var share int64
	for _, row := range summary.Channels {
		share += row.SharePct
	}
	if share != 100 {
		t.Errorf("channel shares sum to %d%%, want exactly 100", share)
	}
}

// dead_before_period is meant to count dead events that predate the window. Filtering the same
// rows the window already restricted made it structurally zero; the scan now runs up to `to_at`
// and every in-window figure narrows itself.
func TestSummaryCountsDeadEventsFromBeforeThePeriod(t *testing.T) {
	d, service := fixture(t)
	writeSyncEvent(t, d, v41, sku41, "dead", anchor.AddDate(0, 0, -30))
	writeSyncEvent(t, d, v42, "SHOE-001-BLK-42", "dead", anchor.AddDate(0, 0, -1))
	writeSyncEvent(t, d, v41, sku41, "delivered", anchor.AddDate(0, 0, -1))

	period, _ := Periods("7d", anchor)
	summary, err := service.Summary(context.Background(), period, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Sync.Dead != 1 {
		t.Errorf("Dead = %d, want 1 (the dead event inside the window)", summary.Sync.Dead)
	}
	if summary.Sync.DeadBeforePeriod != 1 {
		t.Errorf("DeadBeforePeriod = %d, want 1 (a dead event older than the window)", summary.Sync.DeadBeforePeriod)
	}
	if summary.Sync.EventCount != 2 {
		t.Errorf("EventCount = %d, want 2 in-window events; the pre-window event must not inflate it", summary.Sync.EventCount)
	}
}

func TestHandlerRejectsAnUnknownPeriodWithFourHundred(t *testing.T) {
	_, service := fixture(t)
	handler := Handler{Service: service, Now: func() time.Time { return anchor }}

	rec := httptest.NewRecorder()
	handler.Summary(rec, httptest.NewRequest(http.MethodGet, "/api/v1/reports/summary?period=99d", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a period this API does not serve", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.Summary(rec, httptest.NewRequest(http.MethodGet, "/api/v1/reports/summary", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for the default window", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"period":"7d"`) {
		t.Errorf("body does not name the window it served: %s", body)
	}
	// The published average is part of the contract, so its absence is a contract regression
	// even though nothing in Go fails when a json tag is dropped.
	for _, field := range []string{`"average_order_value_minor"`, `"metrics"`, `"sales_by_day"`,
		`"top_skus"`, `"channels"`, `"inventory"`, `"sync"`, `"drift"`, `"channel_options"`, `"category_options"`} {
		if !strings.Contains(body, field) {
			t.Errorf("response omits %s; the contract declares it and a client reads it", field)
		}
	}
}

func TestHandlerRefusesWithoutStorageRatherThanReportingZero(t *testing.T) {
	handler := Handler{}
	rec := httptest.NewRecorder()
	handler.Summary(rec, httptest.NewRequest(http.MethodGet, "/api/v1/reports/summary", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; an empty report is a lie about an empty shop", rec.Code)
	}
}
