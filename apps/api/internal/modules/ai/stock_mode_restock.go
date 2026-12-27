package ai

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// WithRestockAllocation is wired only when the automatic inventory worker runs.
func (s *Service) WithRestockAllocation() *Service {
	s.restockEnabled = !s.hmDemo && s.skuLocal() != nil
	return s
}

func (s *Service) restockSnapshot(tx pgx.Tx) *Service {
	return &Service{repo: NewRepository(tx), now: s.now, operationalScope: s.operationalScope, restockEnabled: s.restockEnabled}
}

// PrepareRestockForecast fills a missing period through AI-01, using the same
// eligibility and history checks as the morning run. No sales are simulated.
func (s *Service) PrepareRestockForecast(ctx context.Context, variantID string) (bool, error) {
	selected, _ := s.selection(ctx, FeatureStockMode)
	if !s.restockEnabled || selected != StockModeRestock && selected != StockModeAuto {
		return false, nil
	}
	now := s.now()
	cutoff := skuCutoff(now)
	in, err := s.gatherSKUInputs(ctx, variantID, cutoff)
	if errors.Is(err, ErrSKUStale) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if in.sellers() < 2 || len(in.listings) > SKUMaxListings || in.n < skuMinCommon {
		return false, nil
	}
	row, err := s.ensureSKUForecast(ctx, in, !now.Before(cutoff.Add(skuApprovalWindow)))
	return row.Status == "ok", err
}

// PlanRestock consumes only the current published forecast. With missing data,
// opt-out or a changed listing scope, Core continues its usual stock sync.
func (s *Service) PlanRestock(ctx context.Context, tx pgx.Tx, variantID string) (*syncing.RestockAllocation, error) {
	if !s.restockEnabled {
		return nil, nil
	}
	snapshot := s.restockSnapshot(tx)
	now := s.now()
	cutoff := skuCutoff(now)
	var variant pgtype.UUID
	if err := variant.Scan(variantID); err != nil {
		return nil, err
	}
	row, err := snapshot.repo.queries.GetSKUForecastByPeriod(ctx, dbgen.GetSKUForecastByPeriodParams{
		VariantID: variant, PeriodStart: pgtype.Timestamptz{Time: cutoff, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, syncing.ErrRestockForecastMissing
	}
	if err != nil {
		return nil, err
	}
	if row.Status != "ok" || !row.PeriodEnd.Time.After(now) {
		return nil, nil
	}
	env := snapshot.loadStockModeEnv(ctx, now)
	if env.selected != StockModeRestock && env.selected != StockModeAuto {
		return nil, nil
	}
	in, err := snapshot.gatherSKUInputs(ctx, variantID, cutoff)
	if errors.Is(err, ErrSKUStale) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// The balance version has advanced, but the previous allocation must
	// still agree with the last reported and pushed quantities.
	for _, l := range in.listings {
		if !l.RestockReady {
			return nil, nil
		}
	}
	in.notInSync = false
	// A new supply starts a fresh decision. Do not keep yesterday's split
	// on a near tie when both risks have fallen to zero. Score the exact
	// forecast quotas that will be applied, including an AI-managed counter.
	env.restock = true
	mode, reason, detail := buildStockModeAdvice(in, row, env, in.currentMode() == StockModeSplit)
	if reason != StockModeReasonRule {
		return nil, nil
	}
	plan := &syncing.RestockAllocation{Mode: mode}
	plan.Before, plan.After = detail.targets(mode)
	if mode == StockModeSplit {
		plan.Policy, err = syncing.NewQuotaPolicy(stockModeWeights(in, detail))
		if err != nil {
			return nil, nil
		}
	}
	if counter := in.counterTarget(mode, detail.Counter); counter != nil {
		plan.CounterRevision, plan.CounterMode, plan.CounterQuota = &counter.Revision, &counter.Mode, &counter.Quota
	}
	data, err := json.Marshal(detail)
	if err != nil {
		return nil, err
	}
	// One decision is shown per period. Replace its snapshot even on a
	// second delivery that day. Earlier plans retain their own audit trail.
	plan.Record = func(ctx context.Context, tx pgx.Tx, planID string) error {
		_, err := tx.Exec(ctx, `INSERT INTO ai_sku_mode_decisions
            (variant_id,period_start,forecast_id,strategy,mode_at_decision,recommended_mode,reason,detail,
             status,applied_by,applied_at,plan_id,attempts)
            VALUES ($1::uuid,$2,$3::uuid,$4,$5,$6,$7,$8::jsonb,'submitted','auto',clock_timestamp(),$9::uuid,1)
            ON CONFLICT (variant_id,period_start) DO UPDATE SET
                forecast_id=excluded.forecast_id,strategy=excluded.strategy,mode_at_decision=excluded.mode_at_decision,
                recommended_mode=excluded.recommended_mode,reason=excluded.reason,detail=excluded.detail,
                status='submitted',applied_by='auto',applied_user=NULL,applied_at=excluded.applied_at,
                plan_id=excluded.plan_id,attempts=1,last_error=NULL,updated_at=clock_timestamp()`,
			variant, cutoff, row.ID, StockModeStrategy, in.currentMode(), mode, reason, data, planID)
		return err
	}
	return plan, nil
}

// RestockStillValid runs under the allocation lock just before activation.
// A new period, changed settings or listing membership supersede the preview.
func (s *Service) RestockStillValid(ctx context.Context, tx pgx.Tx, variantID, planID string) (bool, error) {
	selected, _ := s.restockSnapshot(tx).selection(ctx, FeatureStockMode)
	if !s.restockEnabled || selected != StockModeRestock && selected != StockModeAuto {
		return false, nil
	}
	var valid bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
        SELECT FROM ai_sku_mode_decisions d
        JOIN allocation_plans p ON p.id=d.plan_id
        JOIN variant_allocation_state a ON a.variant_id=d.variant_id
        WHERE d.variant_id=$1::uuid AND p.id=$2::uuid AND d.period_start=$3
          AND p.membership_revision=a.membership_revision
          AND NOT EXISTS (SELECT FROM ai_feature_settings f WHERE f.feature='stock_mode' AND f.updated_at>p.created_at)
    )`, variantID, planID, skuCutoff(s.now())).Scan(&valid)
	return valid, err
}
