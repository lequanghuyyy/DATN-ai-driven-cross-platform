package reports

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// Handler serves the analytics screen. One route, because every panel on that screen is a
// view over the same period: issuing eight requests would let the panels disagree with each
// other if one of them was served from a slower read.
type Handler struct {
	Service *Service
	Timeout time.Duration
	// Now is injectable so a test can pin the window instead of asserting against the wall
	// clock and going flaky at midnight.
	Now func() time.Time
}

func (h Handler) Summary(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "REPORTS_UNAVAILABLE", "Report storage is unavailable")
		return
	}
	query := r.URL.Query()
	periodKey := query.Get("period")
	if periodKey == "" {
		periodKey = "7d"
	}
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	period, err := Periods(periodKey, now())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "period must be one of 7d, 30d, 90d")
		return
	}
	filter := Filter{
		Channel:  strings.TrimSpace(query.Get("channel")),
		Category: strings.TrimSpace(query.Get("category")),
	}
	ctx, cancel := h.context(r)
	defer cancel()
	summary, err := h.Service.Summary(ctx, period, filter)
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid report query")
	case errors.Is(err, ErrInconsistent):
		httpjson.WriteError(w, http.StatusServiceUnavailable, "REPORTS_UNAVAILABLE", "Report storage is unavailable")
	case errors.Is(err, context.DeadlineExceeded):
		httpjson.WriteError(w, http.StatusGatewayTimeout, "REPORTS_TIMEOUT", "Report took too long")
	case err != nil:
		httpjson.WriteError(w, http.StatusInternalServerError, "REPORTS_FAILED", "Report could not be produced")
	default:
		_ = httpjson.Encode(w, summary)
	}
}

func (h Handler) context(r *http.Request) (ctx context.Context, cancel func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}
