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
	var orderID string
	reason := any(nil)
	if status == "cancelled" {
		reason = "customer changed their mind"
	}
	if err := d.Pool.QueryRow(context.Background(),
		`INSERT INTO orders (reference,channel_code,status,payment_status,cancelled_reason,item_count,total_minor,placed_at)
		 VALUES ($1,$2,$3,'paid',$4,$5,$6,$7) RETURNING id`,
		reference, channel, status, reason, quantity, int64(quantity)*price, at).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO order_items (order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor)
		VALUES ($1::uuid,$2::uuid,gen_random_uuid(),$3,'Test Shoe',$4,$5)`, orderID, v41, sku41, quantity, price)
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
	if summary.Metrics.NetMinor != 1350000 {
		t.Errorf("NetMinor = %d, want 1350000", summary.Metrics.NetMinor)
	}
	if summary.Metrics.GrossMinor != 2700000 {
		t.Errorf("GrossMinor = %d, want 2700000", summary.Metrics.GrossMinor)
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
