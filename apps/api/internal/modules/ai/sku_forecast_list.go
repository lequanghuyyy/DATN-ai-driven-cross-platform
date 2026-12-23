package ai

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// SKUForecastRow includes the published number, alternative forecasts and the sales once known.
type SKUForecastRow struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	*SKUForecastResult
}

// SKUForecastPeriod is every stored forecast of one 08:00 → 08:00 period.
type SKUForecastPeriod struct {
	Date         string           `json:"date"`
	PeriodStart  string           `json:"period_start"`
	PeriodEnd    string           `json:"period_end"`
	Current      bool             `json:"current"`
	PreviousDate string           `json:"previous_date"`
	NextDate     string           `json:"next_date,omitempty"`
	Items        []SKUForecastRow `json:"items"`
}

// skuMaxListedForecasts bounds one page; a shop with more SKUs than this pages with offset.
const skuMaxListedForecasts = 500

// SKUHistoryPoint is one 08:00 → 08:00 period of a variant: the units sold on its participating listings and, when one
// was published for that period, the stored 24-hour forecast.
type SKUHistoryPoint struct {
	Date string `json:"date"`
	// Sold counts non-cancelled orders on the participating listings. For the period still running it is the count so
	// far, and Partial says so.
	Sold     float64            `json:"sold"`
	Partial  bool               `json:"partial,omitempty"`
	Target   bool               `json:"target,omitempty"`
	Forecast *SKUForecastResult `json:"forecast,omitempty"`
}

// SKUForecastHistory is what the 24-hour forecast of one period was computed from (the periods before it, exactly as
// the forecast reads them) followed by the period itself.
type SKUForecastHistory struct {
	DemoBatch   string            `json:"demo_batch,omitempty"`
	VariantID   string            `json:"variant_id"`
	SKU         string            `json:"sku"`
	Date        string            `json:"date"`
	PeriodStart string            `json:"period_start"`
	PeriodEnd   string            `json:"period_end"`
	Current     bool              `json:"current"`
	Points      []SKUHistoryPoint `json:"points"`
}

// skuPeriodFor turns a calendar date (Asia/Ho_Chi_Minh, the day the period opens at 08:00) into that period's start.
// Empty means the period running now; a period that has not opened yet is a validation error.
func (s *Service) skuPeriodFor(date string) (start time.Time, current bool, err error) {
	now := skuCutoff(s.now())
	if date = strings.TrimSpace(date); date == "" {
		return now, true, nil
	}
	day, err := time.ParseInLocation("2006-01-02", date, vnZone)
	if err != nil {
		return time.Time{}, false, ErrValidation
	}
	start = time.Date(day.Year(), day.Month(), day.Day(), skuPeriodHour, 0, 0, 0, vnZone)
	if start.After(now) {
		return time.Time{}, false, ErrValidation
	}
	return start, start.Equal(now), nil
}

// SKUForecastHistory reads, for one variant, the sales history the 24-hour forecast of a period was computed from and
// every forecast stored over that history. It only reads; history before the variant's first order is not returned,
// because those days are unknown rather than zero.
func (s *Service) SKUForecastHistory(ctx context.Context, variantID, date string) (SKUForecastHistory, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return SKUForecastHistory{}, ErrInconsistent
	}
	start, current, err := s.skuPeriodFor(date)
	if err != nil {
		return SKUForecastHistory{}, err
	}
	in, err := s.gatherSKUInputs(ctx, strings.TrimSpace(variantID), start)
	if err != nil {
		return SKUForecastHistory{}, err
	}
	row, err := s.repo.queries.GetSKUForecastByPeriod(ctx, dbgen.GetSKUForecastByPeriodParams{
		VariantID: in.variant, PeriodStart: pgtype.Timestamptz{Time: start, Valid: true}})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SKUForecastHistory{}, err
	}
	if s.operationalScope && err == nil && (!sameStrings(row.ListingIds, in.listingIDs) || !sameStrings(row.ChannelCodes, in.channelCodes)) {
		return SKUForecastHistory{}, ErrSKUStale
	}
	if err == nil && len(row.ChannelCodes) > 0 && !sameStrings(row.ChannelCodes, in.channelCodes) {
		in = &skuInputs{variant: in.variant, variantID: in.variantID, sku: in.sku, cutoff: start, channelCodes: row.ChannelCodes, perChannel: map[string][]float64{}}
		if err := s.loadSKUHistory(ctx, in); err != nil {
			return SKUForecastHistory{}, err
		}
	}
	since := start.AddDate(0, 0, -in.n)
	rows, err := s.repo.queries.ListSKUForecastsForVariant(ctx, dbgen.ListSKUForecastsForVariantParams{
		VariantID: in.variant, Since: pgtype.Timestamptz{Time: since, Valid: true}, Until: pgtype.Timestamptz{Time: start, Valid: true},
	})
	if err != nil {
		return SKUForecastHistory{}, err
	}
	stored := make(map[string]*SKUForecastResult, len(rows))
	for _, r := range rows {
		if !r.PeriodStart.Valid || s.operationalScope && (!sameStrings(r.ListingIds, in.listingIDs) || !sameStrings(r.ChannelCodes, in.channelCodes)) {
			continue
		}
		stored[r.PeriodStart.Time.In(vnZone).Format("2006-01-02")] = forecastView(dbgen.GetSKUForecastByPeriodRow{
			ID: r.ID, VariantID: r.VariantID, PeriodStart: r.PeriodStart, PeriodEnd: r.PeriodEnd, Status: r.Status, Method: r.Method,
			Expected: r.Expected, P10: r.P10, P50: r.P50, P90: r.P90, PeriodsUsable: r.PeriodsUsable, LowConfidence: r.LowConfidence,
			Shadow: r.Shadow, CatchUp: r.CatchUp, ActualProvisional: r.ActualProvisional, ActualUnits: r.ActualUnits, LabeledAt: r.LabeledAt,
		})
	}
	out := SKUForecastHistory{DemoBatch: in.demoBatch,
		VariantID: in.variantID, SKU: in.sku, Date: start.Format("2006-01-02"), Current: current,
		PeriodStart: start.Format(time.RFC3339), PeriodEnd: start.Add(24 * time.Hour).Format(time.RFC3339),
		Points: make([]SKUHistoryPoint, 0, in.n+1),
	}
	for i := 0; i < in.n; i++ {
		key := since.AddDate(0, 0, i).Format("2006-01-02")
		out.Points = append(out.Points, SKUHistoryPoint{Date: key, Sold: in.total[i], Forecast: stored[key]})
	}
	sold, err := s.skuPeriodSold(ctx, in, start)
	if err != nil {
		return SKUForecastHistory{}, err
	}
	out.Points = append(out.Points, SKUHistoryPoint{Date: out.Date, Sold: sold, Partial: current, Target: true, Forecast: stored[out.Date]})
	return out, nil
}

// skuPeriodSold counts the units of one period on the variant's participating listings, the scope the forecast covers.
func (s *Service) skuPeriodSold(ctx context.Context, in *skuInputs, start time.Time) (float64, error) {
	if !in.hasOrders {
		return 0, nil
	}
	rows, err := s.repo.queries.VariantChannelPeriodUnits(ctx, dbgen.VariantChannelPeriodUnitsParams{VariantID: in.variant,
		Since: pgtype.Timestamptz{Time: start, Valid: true}, Until: pgtype.Timestamptz{Time: start.Add(24 * time.Hour), Valid: true}})
	if err != nil {
		return 0, err
	}
	scope := make(map[string]bool, len(in.channelCodes))
	for _, code := range in.channelCodes {
		scope[code] = true
	}
	var sold float64
	for _, r := range rows {
		if scope[r.ChannelCode] {
			sold += float64(r.Units)
		}
	}
	return sold, nil
}

// ListSKUForecasts reads the stored forecasts of one period. date is the calendar day (Asia/Ho_Chi_Minh) on which the
// period opens at 08:00; empty means the period running now. It only reads: it never computes or stores a forecast,
// so looking at a past day cannot create one after the fact.
func (s *Service) ListSKUForecasts(ctx context.Context, date string, limit, offset int) (SKUForecastPeriod, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return SKUForecastPeriod{}, ErrInconsistent
	}
	if limit <= 0 || limit > skuMaxListedForecasts || offset < 0 {
		return SKUForecastPeriod{}, ErrValidation
	}
	// A period that has not opened yet has no forecast by design; asking for one is a mistake, not an empty day.
	start, current, err := s.skuPeriodFor(date)
	if err != nil {
		return SKUForecastPeriod{}, err
	}
	var period pgtype.Timestamptz
	if err := period.Scan(start.UTC()); err != nil {
		return SKUForecastPeriod{}, err
	}
	scope, err := s.operational(ctx)
	if err != nil {
		return SKUForecastPeriod{}, err
	}
	valid := scope.ids(false, true)
	count, skip := limit, offset
	if scope != nil {
		count, skip = len(valid), 0
	}
	rows, err := s.repo.queries.ListSKUForecasts(ctx, dbgen.ListSKUForecastsParams{ScopeIds: valid, PeriodStart: period, RowLimit: int32(count), RowOffset: int32(skip)})
	if err != nil {
		return SKUForecastPeriod{}, err
	}
	if scope != nil {
		if current {
			rows = scope.currentForecasts(rows, offset, limit)
		} else {
			filtered := rows[:0]
			for _, r := range rows {
				if scope[r.VariantID].matches(r.ListingIds, r.ChannelCodes, start) {
					filtered = append(filtered, r)
				}
			}
			rows = filtered[min(offset, len(filtered)):min(offset+limit, len(filtered))]
		}
	}
	out := SKUForecastPeriod{
		Date:         start.Format("2006-01-02"),
		PeriodStart:  start.Format(time.RFC3339),
		PeriodEnd:    start.Add(24 * time.Hour).Format(time.RFC3339),
		Current:      current,
		PreviousDate: start.AddDate(0, 0, -1).Format("2006-01-02"),
		Items:        make([]SKUForecastRow, 0, len(rows)),
	}
	if !out.Current {
		out.NextDate = start.AddDate(0, 0, 1).Format("2006-01-02")
	}
	for _, r := range rows {
		view := forecastView(dbgen.GetSKUForecastByPeriodRow{
			ID: r.ID, VariantID: r.VariantID, PeriodStart: r.PeriodStart, PeriodEnd: r.PeriodEnd, Status: r.Status, Method: r.Method,
			Expected: r.Expected, P10: r.P10, P50: r.P50, P90: r.P90, PeriodsUsable: r.PeriodsUsable, LowConfidence: r.LowConfidence,
			Shadow: r.Shadow, CatchUp: r.CatchUp, ActualProvisional: r.ActualProvisional, ActualUnits: r.ActualUnits, LabeledAt: r.LabeledAt,
		})
		if scope != nil && r.ID == "" {
			view.Error = scope[r.VariantID].reason
			if view.Error == "" {
				view.Error = SKUBlockScopeChange
			}
		}
		out.Items = append(out.Items, SKUForecastRow{VariantID: r.VariantID, SKU: r.SKU, SKUForecastResult: view})
	}
	return out, nil
}
