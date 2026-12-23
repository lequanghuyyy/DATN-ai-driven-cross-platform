package ai

import (
	"context"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// StockModeApproval binds a seller's confirmation to the period and rows they saw.
// The server derives quantities from the stored decision, never from client-supplied weights.
type StockModeApproval struct {
	PeriodStart time.Time            `json:"period_start"`
	Items       []StockModeSelection `json:"items"`
}

type StockModeSelection struct {
	VariantID       string `json:"variant_id"`
	DecisionID      string `json:"decision_id"`
	UpdatedAt       string `json:"updated_at"`
	CurrentMode     string `json:"current_mode"`
	RecommendedMode string `json:"recommended_mode"`
}

func (a StockModeApproval) validate(now time.Time) error {
	if a.PeriodStart.IsZero() || len(a.Items) == 0 || len(a.Items) > stockModeApplyBatch {
		return ErrValidation
	}
	if !a.PeriodStart.Equal(skuCutoff(now)) {
		return ErrSKUStale
	}
	variants := make(map[string]bool, len(a.Items))
	decisions := make(map[string]bool, len(a.Items))
	for _, item := range a.Items {
		id, decision := strings.ToLower(item.VariantID), strings.ToLower(item.DecisionID)
		if !uuidPattern.MatchString(id) || !uuidPattern.MatchString(decision) || variants[id] || decisions[decision] {
			return ErrValidation
		}
		if _, err := time.Parse(time.RFC3339Nano, item.UpdatedAt); err != nil {
			return ErrValidation
		}
		if !(item.CurrentMode == StockModeShared && item.RecommendedMode == StockModeSplit ||
			item.CurrentMode == StockModeSplit && (item.RecommendedMode == StockModeShared || item.RecommendedMode == StockModeSplit)) {
			return ErrValidation
		}
		variants[id], decisions[decision] = true, true
	}
	return nil
}

func (pick StockModeSelection) matches(item StockModeItem) bool {
	return strings.EqualFold(pick.VariantID, item.VariantID) && strings.EqualFold(pick.DecisionID, item.ID) &&
		pick.UpdatedAt == item.UpdatedAt && pick.CurrentMode == item.CurrentMode &&
		pick.RecommendedMode == item.RecommendedMode && item.Reason == StockModeReasonRule &&
		(item.CurrentMode != item.RecommendedMode || item.Resplit)
}

func (s *Service) ApplyStockMode(ctx context.Context, variantID, actor string, approval StockModeApproval) (StockModeItem, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return StockModeItem{}, ErrInconsistent
	}
	if err := approval.validate(s.now()); err != nil {
		return StockModeItem{}, err
	}
	if len(approval.Items) != 1 || !strings.EqualFold(approval.Items[0].VariantID, variantID) {
		return StockModeItem{}, ErrValidation
	}
	return s.applyStockMode(ctx, variantID, actor, approval.PeriodStart, &approval.Items[0])
}

// ApplySelectedStockModes validates the complete selection before doing any work.
// A later stock conflict is isolated to its SKU and explicitly reported to the seller.
func (s *Service) ApplySelectedStockModes(ctx context.Context, actor string, approval StockModeApproval) (StockModeApplyAll, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return StockModeApplyAll{}, ErrInconsistent
	}
	if err := approval.validate(s.now()); err != nil {
		return StockModeApplyAll{}, err
	}
	if selected, _ := s.selection(ctx, FeatureStockMode); selected == StockModeOff {
		return StockModeApplyAll{}, ErrStockModeOff
	}
	if s.modeApplier == nil {
		return StockModeApplyAll{}, ErrStockModeUnavailable
	}
	out := StockModeApplyAll{Requested: len(approval.Items), Failed: []StockModeFailed{}}
	for _, pick := range approval.Items {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if _, err := s.applyStockMode(ctx, pick.VariantID, actor, approval.PeriodStart, &pick); err != nil {
			out.Failed = append(out.Failed, StockModeFailed{VariantID: pick.VariantID, Error: stockModeErrorCode(err)})
			continue
		}
		out.Submitted++
	}
	date := approval.PeriodStart.In(vnZone).Format("2006-01-02")
	report, err := s.ListStockModes(ctx, date, stockModeMaxListed, 0)
	out.Report = report
	return out, err
}
