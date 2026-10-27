package ai

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Handler struct {
	Service *Service
	Timeout time.Duration
}

func (h Handler) Recommend(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "Forecast storage is unavailable")
		return
	}
	query := r.URL.Query()
	filter := Filter{Category: strings.TrimSpace(query.Get("category"))}
	if raw := strings.TrimSpace(query.Get("horizon_days")); raw != "" {
		horizon, err := strconv.Atoi(raw)
		if err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "horizon_days must be a whole number of days")
			return
		}
		filter.Horizon = horizon
	}
	ctx, cancel := h.context(r)
	defer cancel()
	recommendation, err := h.Service.Recommend(ctx, filter)
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "horizon_days must be between 1 and 90")
	case errors.Is(err, ErrInconsistent):
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "Forecast storage is unavailable")
	case errors.Is(err, ErrProviderFailed):
		// 502, not 200 with an empty list. A caller that cannot tell "the model said
		// nothing" from "the model could not be reached" will treat the outage as a quiet week.
		httpjson.WriteError(w, http.StatusBadGateway, "AI_PROVIDER_FAILED", "The forecast provider could not be reached")
	case errors.Is(err, ErrInvalidResponse):
		httpjson.WriteError(w, http.StatusBadGateway, "AI_PROVIDER_INVALID", "The forecast provider returned an unusable response")
	case errors.Is(err, context.DeadlineExceeded):
		httpjson.WriteError(w, http.StatusGatewayTimeout, "AI_TIMEOUT", "The forecast provider took too long")
	case err != nil:
		httpjson.WriteError(w, http.StatusInternalServerError, "AI_FAILED", "Forecast could not be produced")
	default:
		_ = httpjson.Encode(w, recommendation)
	}
}

// SyncHealth reads each channel's recent delivery log and returns the Sync Health Monitor's verdict. Read-only: an
// alarm is information for a person and never triggers a retry, a pause or a stock change.
func (h Handler) SyncHealth(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "Sync health storage is unavailable")
		return
	}
	query := r.URL.Query()
	minutes := 0
	if raw := strings.TrimSpace(query.Get("minutes")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "minutes must be a whole number")
			return
		}
		minutes = parsed
	}
	ctx, cancel := h.context(r)
	defer cancel()
	report, err := h.Service.SyncHealth(ctx, minutes, strings.TrimSpace(query.Get("channel")))
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "minutes must be between 5 and 240")
	case errors.Is(err, ErrInconsistent):
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "Sync health storage is unavailable")
	case errors.Is(err, ErrProviderFailed):
		httpjson.WriteError(w, http.StatusBadGateway, "AI_PROVIDER_FAILED", "The sync health monitor could not be reached")
	case errors.Is(err, ErrInvalidResponse):
		httpjson.WriteError(w, http.StatusBadGateway, "AI_PROVIDER_INVALID", "The sync health monitor returned an unusable response")
	case errors.Is(err, context.DeadlineExceeded):
		httpjson.WriteError(w, http.StatusGatewayTimeout, "AI_TIMEOUT", "The sync health monitor took too long")
	case err != nil:
		httpjson.WriteError(w, http.StatusInternalServerError, "AI_FAILED", "Sync health could not be produced")
	default:
		w.Header().Set("Cache-Control", "no-store")
		_ = httpjson.Encode(w, report)
	}
}

func (h Handler) context(r *http.Request) (context.Context, func()) {
	// Longer than the read handlers' five seconds by design: this is the one route whose work
	// includes an outbound call, and it happens outside any transaction, so nothing is
	// blocked while it waits.
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

// Features answers "which model does this capability use, and what else could it use".
//
// It is a separate route from the forecast because it must be readable when there is no
// forecast to read. A caller that had to make a successful prediction call in order to learn
// that predictions are unavailable cannot render the state it needs to explain.
func (h Handler) Features(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "Forecast storage is unavailable")
		return
	}
	_ = httpjson.Encode(w, h.Service.Registry())
}
