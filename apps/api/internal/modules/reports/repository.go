package reports

import (
	"context"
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
	totals, err := r.queries.ReportOrderTotals(ctx, dbgen.ReportOrderTotalsParams{
		FromAt: pgts(period.From),
		ToAt:   pgts(period.To),
	})
	if err != nil {
		return Summary{}, err
	}
	daily, err := r.queries.ReportSalesByDay(ctx, dbgen.ReportSalesByDayParams{
		FromAt: pgts(period.From),
		ToAt:   pgts(period.To),
	})
	if err != nil {
		return Summary{}, err
	}
	skus, err := r.queries.ReportTopSkus(ctx, dbgen.ReportTopSkusParams{
		FromAt:         pgts(period.From),
		ToAt:           pgts(period.To),
		ChannelFilter:  pgtext(filter.Channel),
		CategoryFilter: pgtext(filter.Category),
		RowLimit:       20,
	})
	if err != nil {
		return Summary{}, err
	}
	channels, err := r.queries.ReportChannelShares(ctx, dbgen.ReportChannelSharesParams{
		FromAt:        pgts(period.From),
		ToAt:          pgts(period.To),
		ChannelFilter: pgtext(filter.Channel),
	})
	if err != nil {
		return Summary{}, err
	}
	inventory, err := r.queries.ReportInventoryHealth(ctx, pgtext(filter.Category))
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
			OrderCount:      totals.OrderCount,
			CancelledOrders: totals.CancelledOrders,
			RefundedOrders:  totals.RefundedOrders,
			UnitsGross:      totals.UnitsGross,
			UnitsSold:       totals.UnitsSold,
			UnitsCancelled:  totals.UnitsCancelled,
			GrossMinor:      totals.GrossMinor,
			NetMinor:        totals.NetMinor,
			Currency:        "VND",
		},
		SalesByDay:        make([]DayBucket, 0, len(daily)),
		TopSkus:           make([]SkuRow, 0, len(skus)),
		Channels:          make([]ChannelShare, 0, len(channels)),
		Inventory:         toInventory(inventory),
		AverageOrderValue: summaryMetricsAverage(totals),
		Sync:              toSync(sync),
		Drift:             toDrift(drift),
		ChannelOptions:    make([]string, 0, len(channelRows)),
		CategoryOptions:   make([]string, 0, len(categoryRows)),
	}
	for _, row := range daily {
		summary.SalesByDay = append(summary.SalesByDay, DayBucket{
			Date:       row.Bucket.Time.UTC().Format("2006-01-02"),
			OrderCount: row.OrderCount,
			UnitsSold:  row.UnitsSold,
			NetMinor:   row.NetMinor,
		})
	}
	for _, row := range skus {
		summary.TopSkus = append(summary.TopSkus, SkuRow{
			SKU:        row.SKU,
			Name:       row.Name,
			Category:   row.Category,
			OrderCount: row.OrderCount,
			UnitsSold:  row.UnitsSold,
			NetMinor:   row.NetMinor,
		})
	}
	summary.ChannelOptions = append(summary.ChannelOptions, channelRows...)
	summary.CategoryOptions = append(summary.CategoryOptions, categoryRows...)
	// Shares are percentages of the rows returned, not of a grand total that may be filtered
	// out. Summed across the returned set they come to 100, which is what makes the bar
	// chart next to the table mean the same thing as the table.
	var channelNet int64
	for _, row := range channels {
		channelNet += row.NetMinor
	}
	for _, row := range channels {
		share := ChannelShare{
			ChannelCode: row.ChannelCode,
			OrderCount:  row.OrderCount,
			UnitsSold:   row.UnitsSold,
			NetMinor:    row.NetMinor,
		}
		if channelNet > 0 {
			share.SharePct = row.NetMinor * 100 / channelNet
		}
		summary.Channels = append(summary.Channels, share)
	}
	return summary, nil
}

func summaryMetricsAverage(row dbgen.ReportOrderTotalsRow) int64 {
	live := row.OrderCount - row.CancelledOrders
	if live <= 0 {
		return 0
	}
	return row.NetMinor / live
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
