package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type scenarioStarter interface {
	StartScenarioAllocation(context.Context, string, syncing.ScenarioCheck) (syncing.AllocationExecution, error)
}
type scenarioApproval struct {
	skus     []string
	plans    syncing.AllocationPreviewer
	executor scenarioStarter
}

func (h *ScenarioHandler) EnableApproval(skus []string, plans syncing.AllocationPreviewer, executor scenarioStarter) {
	if len(skus) > 0 && plans != nil && executor != nil {
		h.approval = &scenarioApproval{skus, plans, executor}
	}
}

func (a *scenarioApproval) allowed(v scenarioVariant) bool {
	if a == nil || !slices.Contains(a.skus, v.SKU) || v.Virtual || !v.verified || v.Blocked != "" || v.Budget <= 0 || len(v.Channels) < 2 || len(v.Channels) > SKUMaxListings {
		return false
	}
	environments := map[string]string{"shopify": "sandbox", "woocommerce": "development", "lazada": "production", "tiki": "production"}
	for _, channel := range v.Channels {
		expected, ok := environments[channel.Code]
		if !ok || channel.Environment != expected {
			return false
		}
		delete(environments, channel.Code)
	}
	return true
}

func actionable(r scenarioResult) bool {
	return r.Input.SimulatedReceipt == 0 && r.Reason == StockModeReasonRule && r.Forecast != nil && isStockModeRelease(r.Forecast) &&
		(r.Recommendation != r.Variant.Mode || r.Detail.Resplit)
}

// This binds the displayed simulation to a fresh server computation. It grants no permission.
func reviewKey(r scenarioResult) string {
	b, _ := json.Marshal([]any{r.Input, r.Forecast, r.Recommendation, r.Detail})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

type scenarioPlanRequest struct {
	Input     scenarioInput `json:"input"`
	ReviewKey string        `json:"review_key"`
	Restore   bool          `json:"restore_shared"`
}

type scenarioReview struct {
	Actor    string `json:"actor"`
	SKU      string `json:"sku"`
	Version  string `json:"snapshot_version"`
	Mode     string `json:"mode"`
	Previous string `json:"previous"`
	Source   string `json:"source"`
	Target   string `json:"target_date,omitempty"`
	Key      string `json:"review_key,omitempty"`
}

type scenarioConfirmation struct {
	PlanID     string `json:"plan_id"`
	SKU        string `json:"confirm_sku"`
	Mode       string `json:"confirm_mode"`
	Production bool   `json:"confirm_production"`
}

func (h *ScenarioHandler) approvalRequest(w http.ResponseWriter, r *http.Request, body any) (string, bool) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if h.approval == nil || !ok || p.Role != auth.RoleAdmin || p.ID == "" {
		httpjson.WriteError(w, 403, "FORBIDDEN", "Chức năng duyệt PA3 chưa bật hoặc bạn không có quyền.")
		return "", false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	d.DisallowUnknownFields()
	if d.Decode(body) != nil || d.Decode(new(any)) != io.EOF {
		httpjson.WriteError(w, 400, "INVALID_SCENARIO", "Yêu cầu không hợp lệ.")
		return "", false
	}
	return p.ID, true
}

func approvalFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errScenarioAccess):
		readFailure(w, err)
	case errors.Is(err, ErrValidation), errors.Is(err, syncing.ErrValidation):
		httpjson.WriteError(w, 400, "INVALID_SCENARIO", "Kiểm tra lại SKU, chế độ tồn và dữ liệu kịch bản.")
	case errors.Is(err, syncing.ErrAllocationPlanConflict), errors.Is(err, syncing.ErrNotFound):
		httpjson.WriteError(w, 409, "SCENARIO_CHANGED", "Kế hoạch đã cũ hoặc dữ liệu đã thay đổi. Tải lại kho và tạo kế hoạch mới.")
	case errors.Is(err, syncing.ErrAllocationPlanBlocked):
		httpjson.WriteError(w, 409, "SCENARIO_BLOCKED", "Không đủ điều kiện áp dụng cho SKU này. Kiểm tra quyền ghi, liên kết và đơn đang chờ.")
	default:
		httpjson.WriteError(w, 503, "SCENARIO_UNAVAILABLE", "Chưa xác minh được trạng thái. Kiểm tra kế hoạch trước khi thử lại.")
	}
}

// Quantities are always derived from the server result, never from a submitted report.
func scenarioAllocation(ctx context.Context, p scenarioPlanRequest, v scenarioVariant, snap scenarioSnapshot, actor string, model scenarioForecaster) (syncing.AllocationPreviewRequest, error) {
	req := syncing.AllocationPreviewRequest{VariantID: v.ID, ActorUserID: actor, Interactive: true, StockModeAdvice: true, ReviewedBefore: map[string]int64{}, ReviewedAfter: map[string]int64{}}
	review := scenarioReview{Actor: actor, SKU: v.SKU, Version: v.Version, Previous: v.Mode, Mode: StockModeShared, Source: "restore_shared"}
	if p.Input.SKU != v.SKU || p.Input.Variant != v.ID || p.Input.Version != v.Version || snap.env.selected == StockModeOff {
		return req, syncing.ErrAllocationPlanConflict
	}
	if p.Input.SimulatedReceipt != 0 {
		return req, syncing.ErrAllocationPlanBlocked
	}
	if p.Restore {
		if !v.Restorable || v.Mode != StockModeSplit || p.ReviewKey != "" {
			return req, syncing.ErrAllocationPlanBlocked
		}
	} else {
		res, err := runScenario(ctx, p.Input, v, snap, model)
		if err != nil {
			return req, err
		}
		if !actionable(res) || p.ReviewKey != reviewKey(res) {
			return req, syncing.ErrAllocationPlanConflict
		}
		review.Mode, review.Key, review.Source, review.Target = res.Recommendation, p.ReviewKey, p.Input.Source, p.Input.Target
		if review.Mode == StockModeSplit {
			req.Weights = map[string]int64{}
			for _, ch := range res.Detail.Channels {
				if ch.QuotaIfSplit == nil || *ch.QuotaIfSplit < 0 {
					return req, ErrValidation
				}
				req.ReviewedAfter[ch.ListingID] = *ch.QuotaIfSplit
				if *ch.QuotaIfSplit > 0 {
					req.Weights[ch.Channel] = *ch.QuotaIfSplit
				}
			}
		}
	}
	req.StockMode = review.Mode
	for _, ch := range v.Channels {
		req.ListingIDs = append(req.ListingIDs, ch.Listing)
		req.ReviewedBefore[ch.Listing] = ch.Quota
		if req.StockMode == StockModeShared {
			req.ReviewedAfter[ch.Listing] = v.Budget
		}
	}
	req.ScenarioReview, _ = json.Marshal(review)
	return req, nil
}

func (h *ScenarioHandler) Prepare(w http.ResponseWriter, r *http.Request) {
	var p scenarioPlanRequest
	actor, ok := h.approvalRequest(w, r, &p)
	if !ok {
		return
	}
	if !uuidPattern.MatchString(p.Input.Variant) {
		approvalFailure(w, ErrValidation)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(75 * time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), 70*time.Second)
	defer cancel()
	snap, err := h.read(ctx, p.Input.Variant, true)
	if err != nil {
		readFailure(w, err)
		return
	}
	v := snap.lookup(p.Input.Variant, p.Input.Version)
	if v == nil {
		approvalFailure(w, syncing.ErrAllocationPlanConflict)
		return
	}
	if !h.approval.allowed(*v) {
		approvalFailure(w, syncing.ErrAllocationPlanBlocked)
		return
	}
	req, err := scenarioAllocation(ctx, p, *v, snap, actor, h.model)
	if err != nil {
		approvalFailure(w, err)
		return
	}
	plan, err := h.approval.plans.PreviewAllocation(ctx, req)
	if err != nil {
		approvalFailure(w, err)
		return
	}
	current, err := h.read(ctx, v.ID, false)
	if err != nil {
		readFailure(w, err)
		return
	}
	if current.lookup(v.ID, v.Version) == nil {
		approvalFailure(w, syncing.ErrAllocationPlanConflict)
		return
	}
	_ = httpjson.Encode(w, plan)
}

func (h *ScenarioHandler) Approve(w http.ResponseWriter, r *http.Request) {
	var c scenarioConfirmation
	actor, ok := h.approvalRequest(w, r, &c)
	if !ok {
		return
	}
	if !uuidPattern.MatchString(c.PlanID) || !c.Production || c.SKU == "" || (c.Mode != StockModeShared && c.Mode != StockModeSplit) {
		approvalFailure(w, ErrValidation)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, err := h.approval.executor.StartScenarioAllocation(ctx, c.PlanID, func(ctx context.Context, tx pgx.Tx, id string, raw json.RawMessage) error {
		var review scenarioReview
		if json.Unmarshal(raw, &review) != nil || review.Actor != actor || review.SKU != c.SKU || review.Mode != c.Mode {
			return errScenarioAccess
		}
		snap, err := loadScenario(ctx, tx, id, true)
		if err != nil {
			return err
		}
		v := snap.lookup(id, review.Version)
		if v == nil || !h.approval.allowed(*v) || snap.env.selected == StockModeOff || (review.Source == "restore_shared" && !v.Restorable) {
			return syncing.ErrAllocationPlanConflict
		}
		return nil
	})
	if err != nil {
		approvalFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	_ = httpjson.Encode(w, result)
}
