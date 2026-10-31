package reports

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Repository aggregates the core tables. Every call is a plain read on the pool: a report may
// run while sales commit, so the figures describe a window rather than a frozen instant, and
// the response says so in `generated_at`.
type Repository struct {
	db      dbgen.DBTX
	queries *dbgen.Queries
}

func NewRepository(db dbgen.DBTX) *Repository {
	return &Repository{db: db, queries: dbgen.New(db)}
}

func pgts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func pgtext(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

func (r *Repository) summarize(ctx context.Context, period Period, filter Filter) (Summary, error) {
	if r == nil || dbgen.Missing(r.db) {
		return Summary{}, ErrInconsistent
	}
	channel := pgtext(filter.Channel)
	category := pgtext(filter.Category)
	// The same two filters go to every filtered read, including the headline. A filter that
	// narrowed the table but not the KPI beside it would show a shop a number that is not its
	// own — the exact drift the filter is supposed to remove.
	totals, err := r.queries.ReportOrderTotals(ctx, dbgen.ReportOrderTotalsParams{
		FromAt:         pgts(period.From),
		ToAt:           pgts(period.To),
		ChannelFilter:  channel,
		CategoryFilter: category,
	})
	if err != nil {
		return Summary{}, err
	}
	externalValues, err := r.externalCurrencyValues(ctx, period, channel, category)
	if err != nil {
		return Summary{}, err
	}
	var completedReturns, returnedSellableUnits int64
	if err = r.db.QueryRow(ctx, `SELECT count(DISTINCT ret.id)::bigint,COALESCE(sum(ri.sellable_quantity),0)::bigint
FROM order_returns ret
JOIN orders o ON o.id=ret.order_id
LEFT JOIN order_return_items ri ON ri.return_id=ret.id
WHERE ret.status='completed' AND ret.inspected_at >= $1 AND ret.inspected_at < $2
  AND ($3::text IS NULL OR o.channel_code=$3::text)
  AND ($4::text IS NULL OR EXISTS (
    SELECT 1 FROM order_items oi JOIN product_variants v ON v.id=oi.variant_id
    JOIN products p ON p.id=v.product_id WHERE oi.order_id=o.id AND p.category=$4::text
  ))`, pgts(period.From), pgts(period.To), channel, category).Scan(&completedReturns, &returnedSellableUnits); err != nil {
		return Summary{}, err
	}
	daily, err := r.queries.ReportSalesByDay(ctx, dbgen.ReportSalesByDayParams{
		FromAt:         pgts(period.From),
		ToAt:           pgts(period.To),
		ChannelFilter:  channel,
		CategoryFilter: category,
	})
	if err != nil {
		return Summary{}, err
	}
	skus, err := r.queries.ReportTopSkus(ctx, dbgen.ReportTopSkusParams{
		FromAt:         pgts(period.From),
		ToAt:           pgts(period.To),
		ChannelFilter:  channel,
		CategoryFilter: category,
		RowLimit:       20,
	})
	if err != nil {
		return Summary{}, err
	}
	channels, err := r.queries.ReportChannelShares(ctx, dbgen.ReportChannelSharesParams{
		FromAt:         pgts(period.From),
		ToAt:           pgts(period.To),
		ChannelFilter:  channel,
		CategoryFilter: category,
	})
	if err != nil {
		return Summary{}, err
	}
	inventory, err := r.queries.ReportInventoryHealth(ctx, category)
	if err != nil {
		return Summary{}, err
	}
	sync, err := r.queries.ReportSyncHealth(ctx, dbgen.ReportSyncHealthParams{
		FromAt: pgts(period.From),
		ToAt:   pgts(period.To),
	})
	if err != nil {
		return Summary{}, err
	}
	drift, err := r.queries.ReportListingDrift(ctx)
	if err != nil {
		return Summary{}, err
	}
	channelRows, err := r.queries.ReportDistinctChannels(ctx)
	if err != nil {
		return Summary{}, err
	}
	categoryRows, err := r.queries.ReportDistinctCategories(ctx)
	if err != nil {
		return Summary{}, err
	}

	summary := Summary{
		Period:      period.Key,
		From:        period.From,
		To:          period.To,
		GeneratedAt: time.Now().UTC(),
		Source:      "core-database",
		Currency:    "VND",
		Metrics: Metrics{
			OrderCount:                  totals.OrderCount,
			CancelledOrders:             totals.CancelledOrders,
			RefundedOrders:              totals.RefundedOrders,
			UnitsGross:                  totals.UnitsGross,
			UnitsSold:                   totals.UnitsSold,
			UnitsCancelled:              totals.UnitsCancelled,
			GrossOrderValueMinor:        totals.GrossOrderValueMinor,
			NonCancelledOrderValueMinor: totals.NonCancelledOrderValueMinor,
			Currency:                    "VND",
			CompletedReturns:            completedReturns,
			ReturnedSellableUnits:       returnedSellableUnits,
		},
		ExternalCurrencyValues: externalValues,
		SalesByDay:             make([]DayBucket, 0, len(daily)),
		TopSkus:                make([]SkuRow, 0, len(skus)),
		Channels:               make([]ChannelShare, 0, len(channels)),
		Inventory:              toInventory(inventory),
		AverageOrderValue:      summaryMetricsAverage(totals),
		Sync:                   toSync(sync),
		Drift:                  toDrift(drift),
		ChannelOptions:         make([]string, 0, len(channelRows)),
		CategoryOptions:        make([]string, 0, len(categoryRows)),
	}
	for _, row := range daily {
		summary.SalesByDay = append(summary.SalesByDay, DayBucket{
			Date:                        row.Bucket.Time.UTC().Format("2006-01-02"),
			OrderCount:                  row.OrderCount,
			UnitsSold:                   row.UnitsSold,
			NonCancelledOrderValueMinor: row.NonCancelledOrderValueMinor,
		})
	}
	for _, row := range skus {
		summary.TopSkus = append(summary.TopSkus, SkuRow{
			SKU:                         row.SKU,
			Name:                        row.Name,
			Category:                    row.Category,
			OrderCount:                  row.OrderCount,
			UnitsSold:                   row.UnitsSold,
			NonCancelledOrderValueMinor: row.NonCancelledOrderValueMinor,
		})
	}
	summary.ChannelOptions = append(summary.ChannelOptions, channelRows...)
	summary.CategoryOptions = append(summary.CategoryOptions, categoryRows...)
	// Shares are percentages of the rows returned, not of a grand total that may be filtered
	// out. They are allocated by largest remainder so that they sum to exactly 100: rounding
	// each share independently can leave a three-channel split reading 33 + 33 + 33 = 99, and
	// a bar chart that does not fill its axis contradicts the table beside it.
	netByChannel := make([]int64, len(channels))
	for i, row := range channels {
		netByChannel[i] = row.NonCancelledOrderValueMinor
	}
	shares := largestRemainderShares(netByChannel)
	for i, row := range channels {
		summary.Channels = append(summary.Channels, ChannelShare{
			ChannelCode:                 row.ChannelCode,
			OrderCount:                  row.OrderCount,
			UnitsSold:                   row.UnitsSold,
			NonCancelledOrderValueMinor: row.NonCancelledOrderValueMinor,
			SharePct:                    shares[i],
		})
	}
	return summary, nil
}

func (r *Repository) externalCurrencyValues(ctx context.Context, period Period, channel, category pgtype.Text) ([]ExternalCurrencyValue, error) {
	rows, err := r.db.Query(ctx, `SELECT s.currency,s.source,
count(*) FILTER (WHERE s.marketplace_total IS NOT NULL)::bigint,
sum(s.marketplace_total) FILTER (WHERE s.marketplace_total IS NOT NULL)::text,
COALESCE(sum(p.evidence_count),0)::bigint,
sum(p.amount_paid)::text
FROM order_external_snapshots s JOIN orders o ON o.id=s.order_id
LEFT JOIN LATERAL (
  SELECT count(*)::bigint AS evidence_count,sum(amount_paid) AS amount_paid
  FROM order_payment_observations po WHERE po.order_id=o.id AND po.currency=s.currency
) p ON true
WHERE o.placed_at >= $1 AND o.placed_at < $2
  AND ($3::text IS NULL OR o.channel_code=$3::text)
  AND ($4::text IS NULL OR EXISTS (SELECT 1 FROM order_items oi JOIN product_variants v ON v.id=oi.variant_id JOIN products pr ON pr.id=v.product_id WHERE oi.order_id=o.id AND pr.category=$4::text))
GROUP BY s.currency,s.source ORDER BY s.currency,s.source`, pgts(period.From), pgts(period.To), channel, category)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []ExternalCurrencyValue{}
	for rows.Next() {
		var value ExternalCurrencyValue
		var total, evidenceAmount pgtype.Text
		if err = rows.Scan(&value.Currency, &value.Source, &value.OrdersObserved, &total, &value.PaymentEvidenceCount, &evidenceAmount); err != nil {
			return nil, err
		}
		if total.Valid {
			v := total.String
			value.MarketplaceTotal = &v
		}
		if evidenceAmount.Valid {
			v := evidenceAmount.String
			value.PaymentEvidenceAmount = &v
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

// largestRemainderShares turns a set of non-negative amounts into whole percentages that sum
// to 100. Each row takes its floor, and the leftover points go to the rows with the largest
// fractional parts, ties broken by position — which is the stable channel order the query
// already returns. When there is no money to split, every share is zero rather than a made-up
// even split.
func largestRemainderShares(values []int64) []int64 {
	shares := make([]int64, len(values))
	if len(values) == 0 {
		return shares
	}
	var total int64
	for _, v := range values {
		total += v
	}
	if total <= 0 {
		return shares
	}
	type remainder struct {
		index int
		part  int64
	}
	parts := make([]remainder, 0, len(values))
	var used int64
	for i, v := range values {
		scaled := v * 100
		shares[i] = scaled / total
		used += shares[i]
		parts = append(parts, remainder{index: i, part: scaled % total})
	}
	leftover := int64(100) - used
	sort.SliceStable(parts, func(a, b int) bool { return parts[a].part > parts[b].part })
	for k := int64(0); k < leftover && k < int64(len(parts)); k++ {
		shares[parts[k].index]++
	}
	return shares
}

func summaryMetricsAverage(row dbgen.ReportOrderTotalsRow) int64 {
	live := row.OrderCount - row.CancelledOrders
	if live <= 0 {
		return 0
	}
	return row.NonCancelledOrderValueMinor / live
}

func toInventory(row dbgen.ReportInventoryHealthRow) InventoryHealth {
	return InventoryHealth{
		VariantCount:  row.VariantCount,
		OnHand:        row.OnHand,
		Reserved:      row.Reserved,
		OutOfStock:    row.OutOfStock,
		LowStock:      row.LowStock,
		WithOpenHolds: row.WithOpenHolds,
	}
}

func toSync(row dbgen.ReportSyncHealthRow) SyncHealth {
	return SyncHealth{
		EventCount:       row.EventCount,
		Delivered:        row.Delivered,
		Pending:          row.Pending,
		Failed:           row.Failed,
		Dead:             row.Dead,
		DeadBeforePeriod: row.DeadBeforePeriod,
	}
}

func toDrift(row dbgen.ReportListingDriftRow) ListingDrift {
	return ListingDrift{
		ListingCount:   row.ListingCount,
		Drifted:        row.Drifted,
		AwaitingReport: row.AwaitingReport,
		Unlisted:       row.Unlisted,
		BehindCore:     row.BehindCore,
		ATSBasis:       row.AtsBasis,
		LegacyBasis:    row.LegacyBasis,
	}
}

func (s *Service) Summary(ctx context.Context, period Period, filter Filter) (Summary, error) {
	if s == nil || s.repo == nil {
		return Summary{}, ErrInconsistent
	}
	if err := ctx.Err(); err != nil {
		return Summary{}, err
	}
	return s.repo.summarize(ctx, period, filter)
}
