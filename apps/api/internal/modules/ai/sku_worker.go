package ai

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// SKUWorkerReport is what one pass did. It exists so a run can be tested and logged without reading the database.
type SKUWorkerReport struct {
	Period      time.Time
	Published   int
	Skipped     int
	Failed      int
	Provisional int
	Frozen      int
}

// RunSKUForecastPass publishes the forecast of the current 08:00 period for every SKU that shares stock across two
// or more channels, then updates provisional labels and freezes the ones that are 48 hours old. It is idempotent: a
// second pass in the same period changes nothing, and a SKU whose forecast is already stored is left alone.
func (s *Service) RunSKUForecastPass(ctx context.Context) (SKUWorkerReport, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return SKUWorkerReport{}, ErrInconsistent
	}
	now := s.now().UTC()
	cutoff := skuCutoff(now)
	report := SKUWorkerReport{Period: cutoff}
	// A pass that starts well after 08:00 still publishes, but the row says so: its inputs are as of the cutoff,
	// not as of the moment it ran, and nobody should read it as an on-time forecast.
	catchUp := now.After(cutoff.Add(skuApprovalWindow))
	ids, err := s.repo.queries.SKUForecastCandidates(ctx)
	if err != nil {
		return report, err
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		in, err := s.gatherSKUInputs(ctx, id, cutoff)
		if err != nil {
			report.Failed++
			slog.Warn("sku forecast inputs failed", "variant_id", id, "error", err.Error())
			continue
		}
		if len(in.listings) < 2 || len(in.listings) > SKUMaxListings || in.quotaUnknown {
			report.Skipped++
			continue
		}
		if _, err := s.ensureSKUForecast(ctx, in, catchUp); err != nil {
			report.Failed++
			if !errors.Is(err, errSKUForecastUnavailable) {
				slog.Warn("sku forecast publish failed", "variant_id", id, "error", err.Error())
			}
			continue
		}
		report.Published++
	}
	pending, err := s.repo.queries.SKUForecastsToLabel(ctx, dbgen.SKUForecastsToLabelParams{Now: pgtype.Timestamptz{Time: now, Valid: true}, RowLimit: 500})
	if err != nil {
		return report, err
	}
	for _, f := range pending {
		var variant, row pgtype.UUID
		if variant.Scan(f.VariantID) != nil || row.Scan(f.ID) != nil {
			continue
		}
		units, err := s.repo.queries.SKUUnitsInPeriod(ctx, dbgen.SKUUnitsInPeriodParams{VariantID: variant, ChannelCodes: f.ChannelCodes, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd})
		if err != nil {
			report.Failed++
			continue
		}
		if f.Freeze {
			err = s.repo.queries.FreezeSKUForecastLabel(ctx, dbgen.FreezeSKUForecastLabelParams{Units: units, ID: row})
			report.Frozen++
		} else {
			err = s.repo.queries.SetSKUForecastProvisional(ctx, dbgen.SetSKUForecastProvisionalParams{Units: units, ID: row})
			report.Provisional++
		}
		if err != nil {
			report.Failed++
		}
	}
	return report, nil
}

// RunSKUForecastWorker runs a pass at start and then every interval until ctx ends.
func (s *Service) RunSKUForecastWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	run := func() {
		r, err := s.RunSKUForecastPass(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("sku forecast pass failed", "error", err.Error())
			return
		}
		if r.Published+r.Failed+r.Frozen > 0 {
			slog.Info("sku forecast pass", "period", r.Period.Format(time.RFC3339), "published", r.Published, "skipped", r.Skipped, "failed", r.Failed, "provisional", r.Provisional, "frozen", r.Frozen)
		}
	}
	run()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
