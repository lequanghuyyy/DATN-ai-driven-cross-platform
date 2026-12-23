package onboarding

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type SessionHandler struct {
	Service Sessions
	Timeout time.Duration
}

func (h SessionHandler) context(r *http.Request) (context.Context, context.CancelFunc) {
	d := h.Timeout
	if d <= 0 {
		d = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), d)
}
func sessionHTTPError(w http.ResponseWriter, e error) {
	status, code, message := 503, "ONBOARDING_UNAVAILABLE", "Onboarding is unavailable"
	switch {
	case errors.Is(e, ErrHistoryProtected):
		status, code, message = 409, "ONBOARDING_HISTORY_PROTECTED", "Check the current session history, pending imports and handoffs"
	case errors.Is(e, ErrOrderWorkflowRequired):
		status, code, message = 409, "ORDER_WORKFLOW_REQUIRED", "Use the separate order workflow; product scans do not provide history or cutover coverage"
	case errors.Is(e, ErrSessionBusy):
		code, message = "ONBOARDING_BUSY", "Connection state is being updated; retry the same command"
		w.Header().Set("Retry-After", "1")
	case errors.Is(e, ErrSessionInvalid):
		status, code, message = 400, "VALIDATION_ERROR", "Invalid onboarding request"
	case errors.Is(e, ErrSessionForbidden):
		status, code, message = 403, "ONBOARDING_FORBIDDEN", "No permission for this shop"
	case errors.Is(e, ErrSessionNotFound):
		status, code, message = 404, "ONBOARDING_NOT_FOUND", "Session not found in this scope"
	case errors.Is(e, ErrSingleShop):
		status, code, message = 409, "ONBOARDING_SINGLE_SHOP_REQUIRED", "Exactly one Core shop must be established"
	case errors.Is(e, ErrSessionStale):
		status, code, message = 409, "ONBOARDING_STALE_REVISION", "Reload the session revision"
	case errors.Is(e, ErrSessionActive):
		status, code, message = 409, "ONBOARDING_ACTIVE_SESSION", "A selected channel already has an open scan; continue or cancel that scan before starting another"
	case errors.Is(e, ErrSessionConflict):
		status, code, message = 409, "ONBOARDING_CONFLICT", "Idempotency payload, active scope or state conflicts"
	case errors.Is(e, ErrConnectionChanged):
		status, code, message = 409, "ONBOARDING_CONNECTION_CHANGED", "Create a fresh session after connection changes"
	case errors.Is(e, ErrSessionExpired):
		status, code, message = 409, "ONBOARDING_EXPIRED", "The session or command window expired"
	}
	httpjson.WriteError(w, status, code, message)
}
func (h SessionHandler) principal(w http.ResponseWriter, r *http.Request, write bool) (auth.Principal, bool) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication required")
		return p, false
	}
	if write && p.Role != auth.RoleAdmin {
		sessionHTTPError(w, ErrSessionForbidden)
		return p, false
	}
	if h.Service == nil {
		sessionHTTPError(w, ErrSessionUnavailable)
		return p, false
	}
	return p, true
}
func (h SessionHandler) Create(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var input CreateSession
	if !httpjson.Object(w, r, &input, map[string]bool{"shop_id": true, "channel_ids": true, "auto_group": true, "orders_from": true, "orders_to": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, e := h.Service.Create(ctx, p.ID, r.Header.Get("Idempotency-Key"), input)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	if !result.Repeated {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
	}
	_ = httpjson.Encode(w, result)
}
func (h SessionHandler) Get(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, e := h.Service.Get(ctx, p.ID, r.URL.Query().Get("shop_id"), chi.URLParam(r, "sessionID"))
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, result)
}
func (h SessionHandler) List(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	limit := 20
	var e error
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, e = strconv.Atoi(raw)
		if e != nil {
			sessionHTTPError(w, ErrSessionInvalid)
			return
		}
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, e := h.Service.List(ctx, p.ID, r.URL.Query().Get("shop_id"), r.URL.Query().Get("after"), limit)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, result)
}
func (h SessionHandler) Action(operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := h.principal(w, r, true)
		if !ok {
			return
		}
		var input SessionCommand
		if !httpjson.Object(w, r, &input, map[string]bool{"shop_id": true, "expected_revision": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
			return
		}
		ctx, cancel := h.context(r)
		defer cancel()
		result, e := h.Service.Command(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), operation, input)
		if e != nil {
			sessionHTTPError(w, e)
			return
		}
		_ = httpjson.Encode(w, result)
	}
}
