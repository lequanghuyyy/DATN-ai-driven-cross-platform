package seed

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HistoryChannel marks every order written by ApplyHMHistory. It is how a re-import finds (and, with
// Replace, removes) exactly the rows it wrote, and how a reader can tell this history is imported data.
const HistoryChannel = "hm-history"

// HistorySale is one (day, SKU) row of the sales file: units sold that day at an average unit price (VND).
type HistorySale struct {
	Date      time.Time
	SKU       string
	Units     int64
	UnitPrice int64
}

// HistoryOptions controls ApplyHMHistory.
type HistoryOptions struct {
	// RecentDays limits imported source history before shifting or filling gaps.
	// Each inserted order holds an advisory lock until the transaction commits.
	RecentDays int
	// End is the last day the shifted history should reach. Zero means yesterday (UTC).
	End time.Time
	// Replace deletes the orders this import wrote earlier (channel hm-history) before importing again.
	Replace bool
	// FillGap repeats the file's last days so the history reaches End. The shift is a whole number of weeks, so up to
	// six days before End are otherwise left without a single sale, and every forecast reads that as demand that
	// stopped. The repeated days are a copy of the same weekdays one week earlier; the report counts them.
	FillGap bool
}

// HistoryReport is what an import did.
type HistoryReport struct {
	Orders       int64
	Units        int64
	FirstDay     time.Time
	LastDay      time.Time
	ShiftDays    int
	SKUs         int
	ReplacedRows int64
	// GapDays is how many days at the end were filled by repeating the week before (FillGap).
	GapDays int
}

// ReadHistoryCSV parses sales_daily.csv (date,sku,qty,orders,unit_price,returned_qty). Only date, sku,
// qty and unit_price are used. A malformed row fails the whole file: a half-imported history would
// look like a real quiet period.
func ReadHistoryCSV(r io.Reader) ([]HistorySale, error) {
	reader := csv.NewReader(r)
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("history csv: %w", err)
	}
	column := map[string]int{}
	for i, name := range header {
		column[strings.TrimSpace(name)] = i
	}
	for _, name := range []string{"date", "sku", "qty", "unit_price"} {
		if _, ok := column[name]; !ok {
			return nil, fmt.Errorf("history csv: missing column %q", name)
		}
	}
	var sales []HistorySale
	for line := 2; ; line++ {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("history csv line %d: %w", line, err)
		}
		day, err := time.Parse("2006-01-02", record[column["date"]])
		if err != nil {
			return nil, fmt.Errorf("history csv line %d: bad date: %w", line, err)
		}
		units, err := strconv.ParseInt(record[column["qty"]], 10, 64)
		if err != nil || units <= 0 {
			return nil, fmt.Errorf("history csv line %d: qty must be a positive whole number", line)
		}
		price, err := strconv.ParseInt(record[column["unit_price"]], 10, 64)
		if err != nil || price < 0 {
			return nil, fmt.Errorf("history csv line %d: unit_price must be a non-negative whole number", line)
		}
		sku := strings.TrimSpace(record[column["sku"]])
		if sku == "" {
			return nil, fmt.Errorf("history csv line %d: empty sku", line)
		}
		sales = append(sales, HistorySale{Date: day, SKU: sku, Units: units, UnitPrice: price})
	}
	if len(sales) == 0 {
		return nil, errors.New("history csv: no rows")
	}
	return sales, nil
}

// ShiftDays is how many days to move the history so that its last day lands on or just before `end`,
// rounded DOWN to a whole number of weeks so every sale keeps its weekday (weekly demand patterns
// survive the shift). It never moves history backwards.
func ShiftDays(last, end time.Time) int {
	days := int(end.Sub(last).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days / 7 * 7
}

// RepeatLastDays returns the sales that fill the `gap` days after `last` (the file's last day): each is a copy of the
// sale on the same weekday one week earlier, so the weekly pattern continues unbroken. It is only meaningful for a gap
// of 1 to 6 days, which is what a whole-week shift can leave; any other gap returns nothing.
func RepeatLastDays(sales []HistorySale, last time.Time, gap int) []HistorySale {
	if gap < 1 || gap > 6 {
		return nil
	}
	from, to := last.AddDate(0, 0, -7), last.AddDate(0, 0, gap-7)
	var extra []HistorySale
	for _, sale := range sales {
		if sale.Date.After(from) && !sale.Date.After(to) {
			copied := sale
			copied.Date = sale.Date.AddDate(0, 0, 7)
			extra = append(extra, copied)
		}
	}
	return extra
}

// ApplyHMHistory writes the sales history of the H&M-dataset catalogue as delivered, paid orders
// (one per day and SKU) on the hm-history channel. It writes sales history only: it never touches
// inventory_balances, reservations or the stock ledger, so importing history cannot change what the
// shop can sell. Development/test only.
func ApplyHMHistory(ctx context.Context, pool *pgxpool.Pool, environment string, sales []HistorySale, options HistoryOptions) (HistoryReport, error) {
	if environment != "development" && environment != "test" {
		return HistoryReport{}, errors.New("demo history import is disabled outside development/test")
	}
	var report HistoryReport
	if err := checkHistoryTarget(ctx, pool, environment); err != nil {
		return report, err
	}
	sales, err := recentSales(sales, options.RecentDays)
	if err != nil {
		return report, err
	}
	if len(sales) == 0 {
		return report, errors.New("empty history")
	}
	first, last := sales[0].Date, sales[0].Date
	skus := map[string]bool{}
	for _, sale := range sales {
		if sale.Date.Before(first) {
			first = sale.Date
		}
		if sale.Date.After(last) {
			last = sale.Date
		}
		skus[sale.SKU] = true
	}
	end := options.End
	if end.IsZero() {
		end = time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
	}
	report.ShiftDays = ShiftDays(last, end)
	report.FirstDay, report.LastDay = first.AddDate(0, 0, report.ShiftDays), last.AddDate(0, 0, report.ShiftDays)
	report.SKUs = len(skus)
	if options.FillGap {
		gap := int(end.Sub(report.LastDay).Hours() / 24)
		if extra := RepeatLastDays(sales, last, gap); len(extra) > 0 {
			// a new slice: the caller's history is not changed
			sales = append(append(make([]HistorySale, 0, len(sales)+len(extra)), sales...), extra...)
			report.GapDays = gap
			report.LastDay = report.LastDay.AddDate(0, 0, gap)
		}
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return report, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	// Every SKU in the file must exist. A missing one means the catalogue and the history are from
	// different builds, and importing around the gap would silently drop that SKU's sales.
	skuList := make([]string, 0, len(skus))
	for sku := range skus {
		skuList = append(skuList, sku)
	}
	var known int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE sku = ANY($1::text[])`, skuList).Scan(&known); err != nil {
		return report, err
	}
	if known != len(skuList) {
		return report, fmt.Errorf("%d of %d SKUs in the history file are not in the catalogue; run seed-hm first", len(skuList)-known, len(skuList))
	}

	var existing int64
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM orders WHERE channel_code = $1 OR reference LIKE 'hmhist:%'`, HistoryChannel).Scan(&existing); err != nil {
		return report, err
	}
	if existing > 0 {
		if !options.Replace {
			return report, fmt.Errorf("%d imported history orders already exist; pass --replace to import again", existing)
		}
		if _, err = tx.Exec(ctx, `DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE channel_code = $1 OR reference LIKE 'hmhist:%')`, HistoryChannel); err != nil {
			return report, err
		}
		// Every order gets a row in the unified order list, and that row must go first.
		if _, err = tx.Exec(ctx, `DELETE FROM unified_order_ids WHERE core_order_id IN (SELECT id FROM orders WHERE channel_code = $1 OR reference LIKE 'hmhist:%')`, HistoryChannel); err != nil {
			return report, err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM orders WHERE channel_code = $1 OR reference LIKE 'hmhist:%'`, HistoryChannel); err != nil {
			return report, err
		}
		report.ReplacedRows = existing
	}

	refs := make([]string, len(sales))
	days := make([]time.Time, len(sales))
	units := make([]int32, len(sales))
	prices := make([]int64, len(sales))
	skuCol := make([]string, len(sales))
	for i, sale := range sales {
		day := sale.Date.AddDate(0, 0, report.ShiftDays)
		refs[i] = "hmhist:" + day.Format("20060102") + ":" + sale.SKU
		days[i] = day.Add(12 * time.Hour) // midday UTC: the same UTC day for every consumer
		units[i], prices[i], skuCol[i] = int32(sale.Units), sale.UnitPrice, sale.SKU
		report.Units += sale.Units
	}
	tag, err := tx.Exec(ctx, `
INSERT INTO orders (reference, channel_code, status, payment_status, fulfillment_status, item_count, total_minor, placed_at, updated_at)
SELECT t.ref, $1, 'delivered', 'paid', 'delivered', t.units, t.units::bigint * t.price, t.ts, t.ts
FROM unnest($2::text[], $3::int[], $4::bigint[], $5::timestamptz[]) AS t(ref, units, price, ts)`,
		HistoryChannel, refs, units, prices, days)
	if err != nil {
		return report, fmt.Errorf("history orders: %w", err)
	}
	report.Orders = tag.RowsAffected()
	if _, err = tx.Exec(ctx, `
INSERT INTO order_items (order_id, variant_id, reservation_id, sku, name, quantity, unit_price_minor, created_at)
SELECT o.id, pv.id, gen_random_uuid(), pv.sku, p.name, t.units, t.price, t.ts
FROM unnest($1::text[], $2::text[], $3::int[], $4::bigint[], $5::timestamptz[]) AS t(ref, sku, units, price, ts)
JOIN orders o ON o.reference = t.ref
JOIN product_variants pv ON pv.sku = t.sku
JOIN products p ON p.id = pv.product_id`, refs, skuCol, units, prices, days); err != nil {
		return report, fmt.Errorf("history items: %w", err)
	}
	return report, tx.Commit(ctx)
}

func recentSales(sales []HistorySale, days int) ([]HistorySale, error) {
	if days < 0 || days > 36500 {
		return nil, errors.New("--recent-days must be between 0 and 36500")
	}
	if days == 0 {
		return sales, nil
	}
	var end time.Time
	for _, s := range sales {
		if s.Date.After(end) {
			end = s.Date
		}
	}
	start := end.AddDate(0, 0, 1-days)
	var out []HistorySale
	for _, s := range sales {
		if !s.Date.Before(start) {
			out = append(out, s)
		}
	}
	return out, nil
}

// ApplyHMHistoryFile reads path and imports it.
func ApplyHMHistoryFile(ctx context.Context, pool *pgxpool.Pool, environment, path string, options HistoryOptions) (HistoryReport, error) {
	file, err := os.Open(path)
	if err != nil {
		return HistoryReport{}, err
	}
	defer file.Close()
	sales, err := ReadHistoryCSV(file)
	if err != nil {
		return HistoryReport{}, err
	}
	return ApplyHMHistory(ctx, pool, environment, sales, options)
}

// ApplyHMStock gives every H&M-catalogue variant that has no stock an opening quantity of `weeks` weeks of
// its recent demand (at least 5 units), measured from the end of the imported history. It only RAISES empty
// balances: a variant that already has stock is left alone, and nothing is ever lowered. Development/test only;
// real stock arrives through POST /api/v1/inventory/adjust.
func ApplyHMStock(ctx context.Context, pool *pgxpool.Pool, environment string, weeks int) (int64, error) {
	if err := checkHistoryTarget(ctx, pool, environment); err != nil {
		return 0, err
	}
	if environment != "development" && environment != "test" {
		return 0, errors.New("demo stock seeding is disabled outside development/test")
	}
	if weeks < 1 || weeks > 26 {
		return 0, errors.New("weeks must be between 1 and 26")
	}
	tag, err := pool.Exec(ctx, `
WITH anchor AS (
    SELECT max(o.placed_at) AS last_day FROM orders o WHERE o.channel_code = $1
), demand AS (
    SELECT pv.id AS variant_id,
           COALESCE(sum(oi.quantity) FILTER (WHERE o.placed_at > a.last_day - interval '28 days'), 0) AS units28
    FROM product_variants pv
    CROSS JOIN anchor a
    LEFT JOIN order_items oi ON oi.variant_id = pv.id
    LEFT JOIN orders o ON o.id = oi.order_id AND o.channel_code = $1
    WHERE pv.sku LIKE 'HM-%'
    GROUP BY pv.id, a.last_day
)
UPDATE inventory_balances b
SET on_hand = GREATEST(5, ceil($2::numeric * d.units28 / 4.0))::int, version = b.version + 1, updated_at = now()
FROM demand d
WHERE b.variant_id = d.variant_id AND b.on_hand = 0`, HistoryChannel, weeks)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
