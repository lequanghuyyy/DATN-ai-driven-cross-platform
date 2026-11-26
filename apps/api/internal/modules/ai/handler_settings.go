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
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "strategy must be fixed, recent_share or forecast_risk")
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
