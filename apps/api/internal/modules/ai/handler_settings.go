package ai

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// Settings answers "which method does each feature use, and what else could it use". Readable by staff;
// changing it is administrator-only (see SetSetting).
func (h Handler) Settings(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI settings storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	settings, err := h.Service.Settings(ctx)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "AI_FAILED", "AI settings could not be read")
		return
	}
	_ = httpjson.Encode(w, settings)
}

type setSettingRequest struct {
	Option string         `json:"option"`
	Params map[string]any `json:"params"`
}

// SetSetting saves one feature's method. Administrators only; the history row records who.
func (h Handler) SetSetting(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI settings storage is unavailable")
		return
	}
	var request setSettingRequest
	if !httpjson.Object(w, r, &request, map[string]bool{"option": true, "params": true}, fail) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(r)
	defer cancel()
	updated, err := h.Service.SetSelection(ctx, chi.URLParam(r, "feature"), request.Option, request.Params, principal.User.ID)
	switch {
	case errors.Is(err, ErrUnknownFeature):
		fail(http.StatusNotFound, "AI_FEATURE_NOT_FOUND", "There is no such AI feature")
	case errors.Is(err, ErrUnknownOption):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "That option does not exist for this feature")
	case errors.Is(err, ErrBadParams):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "The parameters are not valid for this option")
	case errors.Is(err, ErrOptionUnavailable):
		fail(http.StatusConflict, "AI_OPTION_UNAVAILABLE", "This deployment cannot run that option")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI settings storage is unavailable")
	case err != nil:
		fail(http.StatusInternalServerError, "AI_FAILED", "The setting could not be saved")
	default:
		_ = httpjson.Encode(w, updated)
	}
}

// SettingHistory lists changes, newest first.
func (h Handler) SettingHistory(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI settings storage is unavailable")
		return
	}
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	ctx, cancel := h.context(r)
	defer cancel()
	events, err := h.Service.SettingHistory(ctx, strings.TrimSpace(r.URL.Query().Get("feature")), limit)
	switch {
	case errors.Is(err, ErrUnknownFeature):
		httpjson.WriteError(w, http.StatusNotFound, "AI_FEATURE_NOT_FOUND", "There is no such AI feature")
	case err != nil:
		httpjson.WriteError(w, http.StatusInternalServerError, "AI_FAILED", "The history could not be read")
	default:
		_ = httpjson.Encode(w, map[string]any{"events": events})
	}
}

type proposalRequest struct {
	VariantID string `json:"variant_id"`
	Strategy  string `json:"strategy"`
}

// ProposeAllocation computes an advisory split of one variant's stock between its channels. It does not change
// stock; the answer carries the body to send to the allocation preview if the seller wants to look at it as a plan.
func (h Handler) ProposeAllocation(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI storage is unavailable")
		return
	}
	var request proposalRequest
	if !httpjson.Object(w, r, &request, map[string]bool{"variant_id": true, "strategy": true}, fail) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Service.ProposeAllocation(ctx, request.VariantID, request.Strategy, principal.User.ID)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "variant_id must be a valid variant id")
	case errors.Is(err, ErrUnknownOption):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "strategy must be "+AllocationFixed+", "+AllocationRecentShare+" or "+AllocationRecencyWeights)
	case errors.Is(err, ErrVariantNotFound):
		fail(http.StatusNotFound, "VARIANT_NOT_FOUND", "The variant was not found")
	case errors.Is(err, ErrProposalRejected):
		// The guard refused its own proposal. That is reported as a failure, never shown as advice.
		fail(http.StatusUnprocessableEntity, "AI_PROPOSAL_REJECTED", "The proposal failed its safety checks and was not produced")
	case errors.Is(err, context.DeadlineExceeded):
		fail(http.StatusGatewayTimeout, "AI_TIMEOUT", "The proposal took too long")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI storage is unavailable")
	case err != nil:
		fail(http.StatusInternalServerError, "AI_FAILED", "The proposal could not be produced")
	default:
		_ = httpjson.Encode(w, result)
	}
}

// ChannelProfiles returns the measured delivery behaviour of every channel that delivered anything.
func (h Handler) ChannelProfiles(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI storage is unavailable")
		return
	}
	days := profileBaselineDays
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 90 {
			httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "days must be between 1 and 90")
			return
		}
		days = parsed
	}
	ctx, cancel := h.context(r)
	defer cancel()
	now := time.Now().UTC()
	profiles, err := h.Service.ChannelProfiles(ctx, time.Duration(days)*24*time.Hour, now)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "AI_FAILED", "Channel profiles could not be read")
		return
	}
	list := make([]ChannelProfile, 0, len(profiles))
	for _, profile := range profiles {
		list = append(list, profile)
	}
	sortProfiles(list)
	_ = httpjson.Encode(w, map[string]any{
		"window_days": days, "generated_at": now, "min_latency_samples": profileMinLatencySamples, "channels": list,
		"note": "Measured on the delivery log of the channels in this deployment; latency covers delivered updates only.",
	})
}

// ProposeSKUTransfer answers POST /api/v1/ai/sku-transfer/proposals: one SKU, one 24-hour period, at most one pair
// of listings exchanging quota. Advice only; nothing here writes stock or a channel.
func (h Handler) ProposeSKUTransfer(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI storage is unavailable")
		return
	}
	var request struct {
		VariantID string `json:"variant_id"`
	}
	if !httpjson.Object(w, r, &request, map[string]bool{"variant_id": true}, fail) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Service.ProposeSKUTransfer(ctx, request.VariantID, principal.User.ID)
	switch {
	case errors.Is(err, ErrSKUStale):
		h.skuFail(w, err)
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "variant_id must be a valid variant id")
	case errors.Is(err, ErrVariantNotFound):
		fail(http.StatusNotFound, "VARIANT_NOT_FOUND", "The variant was not found")
	case errors.Is(err, context.DeadlineExceeded):
		fail(http.StatusGatewayTimeout, "AI_TIMEOUT", "The advice took too long")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI storage is unavailable")
	case err != nil:
		fail(http.StatusInternalServerError, "AI_FAILED", "The advice could not be produced")
	default:
		w.Header().Set("Cache-Control", "no-store")
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) skuFail(w http.ResponseWriter, err error) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "The request is not valid")
	case errors.Is(err, ErrSKUNotFound), errors.Is(err, ErrVariantNotFound):
		fail(http.StatusNotFound, "SKU_TRANSFER_NOT_FOUND", "The proposal was not found")
	case errors.Is(err, ErrSKUStale):
		fail(http.StatusConflict, "SKU_TRANSFER_STALE", "Stock, quotas or sales changed since this advice; ask for new advice")
	case errors.Is(err, ErrSKUConflict):
		fail(http.StatusConflict, "SKU_TRANSFER_CONFLICT", "This proposal can no longer be changed this way")
	case errors.Is(err, context.DeadlineExceeded):
		fail(http.StatusGatewayTimeout, "AI_TIMEOUT", "The request took too long")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI storage is unavailable")
	default:
		fail(http.StatusInternalServerError, "AI_FAILED", "The request could not be completed")
	}
}

// stockModeFail maps the stock-mode errors to HTTP. Conflicts say what the caller can do next.
func (h Handler) stockModeFail(w http.ResponseWriter, err error) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	switch {
	case errors.Is(err, ErrStockModeNotFound), errors.Is(err, ErrVariantNotFound):
		fail(http.StatusNotFound, "STOCK_MODE_NOT_FOUND", "There is no stock mode advice for this product in the current period")
	case errors.Is(err, ErrStockModeBusy):
		fail(http.StatusConflict, "STOCK_MODE_BUSY", "A stock mode change for this product is still running")
	case errors.Is(err, ErrStockModeBlocked):
		fail(http.StatusConflict, "STOCK_MODE_BLOCKED", "The allocation plan has issues; open the allocation screen for this product to see them")
	case errors.Is(err, ErrSKUStale):
		fail(http.StatusConflict, "STOCK_MODE_STALE", "Stock or listings changed since this advice; recompute it and try again")
	case errors.Is(err, ErrStockModeOff):
		fail(http.StatusConflict, "STOCK_MODE_OFF", "Stock mode advice is switched off in the AI settings")
	case errors.Is(err, ErrStockModeUnavailable):
		fail(http.StatusServiceUnavailable, "STOCK_MODE_UNAVAILABLE", "This deployment cannot change stock modes")
	default:
		h.skuFail(w, err)
	}
}

// ListStockModes answers GET /api/v1/ai/stock-mode?date=&limit=&offset=: per SKU, shared or split stock for one
// 08:00 period, with the figures behind the advice. Read-only.
func (h Handler) ListStockModes(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	query := r.URL.Query()
	limit, offset := stockModeMaxListed, 0
	for name, target := range map[string]*int{"limit": &limit, "offset": &offset} {
		if v := query.Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				h.skuFail(w, ErrValidation)
				return
			}
			*target = n
		}
	}
	ctx, cancel := h.context(r)
	defer cancel()
	report, err := h.Service.listStockModes(ctx, query.Get("date"), limit, offset, true)
	if err != nil {
		h.stockModeFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, report)
}

// RefreshStockModes answers POST /api/v1/ai/stock-mode/refresh: recompute the advice of the running period from the
// stock as it is now. It changes advice nobody applied yet and nothing else.
func (h Handler) RefreshStockModes(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	report, err := h.Service.RefreshStockModes(ctx)
	if err != nil {
		h.stockModeFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, report)
}

func readStockModeApproval(w http.ResponseWriter, r *http.Request, approval *StockModeApproval) bool {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	// Up to 200 reviewed rows with two UUIDs and a timestamp each.
	return httpjson.ObjectWithLimit(w, r, approval, map[string]bool{"period_start": true, "items": true}, fail, 64<<10)
}

// ApplyStockMode accepts exactly the approved snapshot for the SKU in the URL.
func (h Handler) ApplyStockMode(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	var approval StockModeApproval
	if !readStockModeApproval(w, r, &approval) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	item, err := h.Service.ApplyStockMode(ctx, chi.URLParam(r, "variantId"), principal.User.ID, approval)
	if err != nil {
		h.stockModeFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, item)
}

// ApplySelectedStockModes has its own route so old servers cannot treat a selection as a request to apply everything.
func (h Handler) ApplySelectedStockModes(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	var approval StockModeApproval
	if !readStockModeApproval(w, r, &approval) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	result, err := h.Service.ApplySelectedStockModes(ctx, principal.User.ID, approval)
	if err != nil {
		h.stockModeFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, result)
}

// GetSKUTransfer answers GET /api/v1/ai/sku-transfer/proposals/{id}: the advice exactly as it was shown, plus its status.
func (h Handler) GetSKUTransfer(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Service.GetSKUTransfer(ctx, chi.URLParam(r, "id"))
	if err != nil {
		h.skuFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, result)
}

// ListSKUTransfers answers GET /api/v1/ai/sku-transfer/proposals?variant_id=&limit=&offset=.
func (h Handler) ListSKUTransfers(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	limit, offset := 20, 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			h.skuFail(w, ErrValidation)
			return
		}
		limit = n
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			h.skuFail(w, ErrValidation)
			return
		}
		offset = n
	}
	ctx, cancel := h.context(r)
	defer cancel()
	items, err := h.Service.ListSKUTransfers(ctx, r.URL.Query().Get("variant_id"), limit, offset)
	if err != nil {
		h.skuFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, map[string]any{"items": items})
}

// ListSKUForecasts answers GET /api/v1/ai/sku-forecasts: the stored 24-hour forecasts of one period, with the units
// sold once known. Read-only; a past day with no stored forecast stays empty rather than being forecast after the fact.
func (h Handler) ListSKUForecasts(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	query := r.URL.Query()
	limit, offset := skuMaxListedForecasts, 0
	for name, target := range map[string]*int{"limit": &limit, "offset": &offset} {
		if v := query.Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				h.skuFail(w, ErrValidation)
				return
			}
			*target = n
		}
	}
	ctx, cancel := h.context(r)
	defer cancel()
	period, err := h.Service.ListSKUForecasts(ctx, query.Get("date"), limit, offset)
	if err != nil {
		h.skuFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, period)
}

// SKUForecastHistory answers GET /api/v1/ai/sku-forecasts/history?variant_id=&date=: the sales history one 24-hour
// forecast was computed from, with the forecasts stored over it. Read-only.
func (h Handler) SKUForecastHistory(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	query := r.URL.Query()
	if strings.TrimSpace(query.Get("variant_id")) == "" {
		h.skuFail(w, ErrValidation)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	history, err := h.Service.SKUForecastHistory(ctx, query.Get("variant_id"), query.Get("date"))
	if err != nil {
		h.skuFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, history)
}

// RejectSKUTransfer answers POST /api/v1/ai/sku-transfer/proposals/{id}/reject.
func (h Handler) RejectSKUTransfer(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	var request struct {
		Reason string `json:"reason"`
	}
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if !httpjson.Object(w, r, &request, map[string]bool{"reason": true}, fail) {
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := h.context(r)
	defer cancel()
	if err := h.Service.RejectSKUTransfer(ctx, chi.URLParam(r, "id"), principal.User.ID, request.Reason); err != nil {
		h.skuFail(w, err)
		return
	}
	result, err := h.Service.GetSKUTransfer(ctx, chi.URLParam(r, "id"))
	if err != nil {
		h.skuFail(w, err)
		return
	}
	_ = httpjson.Encode(w, result)
}

// PreviewSKUTransfer answers POST /api/v1/ai/sku-transfer/proposals/{id}/preview. It returns the same allocation plan
// the inventory screen shows; executing it still goes through the administrator-only allocation execute endpoint.
func (h Handler) PreviewSKUTransfer(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		h.skuFail(w, ErrInconsistent)
		return
	}
	principal, _ := auth.PrincipalFromContext(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	plan, err := h.Service.PreviewSKUTransfer(ctx, chi.URLParam(r, "id"), principal.User.ID)
	if err != nil {
		h.skuFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, plan)
}
