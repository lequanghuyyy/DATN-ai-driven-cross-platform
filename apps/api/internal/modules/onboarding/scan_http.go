package onboarding

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type ScanQueries interface {
	Snapshots(context.Context, string, string, string, string, string, int) (SnapshotPage, error)
	RetrySource(context.Context, string, string, string, int64, ...string) error
}

func (h SessionHandler) Snapshots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	queries, ok := h.Service.(ScanQueries)
	if !ok {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil {
			sessionHTTPError(w, ErrSessionInvalid)
			return
		}
		limit = n
	}
	ctx, cancel := h.context(r)
	defer cancel()
	page, e := queries.Snapshots(ctx, principal.ID, r.URL.Query().Get("shop_id"), chi.URLParam(r, "sessionID"), chi.URLParam(r, "scopeID"), r.URL.Query().Get("after"), limit)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, page)
}
func (h SessionHandler) RetrySource(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	queries, ok := h.Service.(ScanQueries)
	if !ok {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !sessionKey.MatchString(key) {
		sessionHTTPError(w, ErrSessionInvalid)
		return
	}
	var input SessionCommand
	if !httpjson.Object(w, r, &input, map[string]bool{"shop_id": true, "expected_revision": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	revision, e := revisionNumber(input.ExpectedRevision)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	// Check the requested shop before resolving the source; the command cannot
	// use a valid source UUID from another shop to bypass the URL/body scope.
	if _, e = h.Service.Get(ctx, principal.ID, input.ShopID, chi.URLParam(r, "sessionID")); e != nil {
		sessionHTTPError(w, e)
		return
	}
	e = queries.RetrySource(ctx, principal.ID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "scopeID"), revision, key)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, map[string]string{"scope_id": chi.URLParam(r, "scopeID"), "status": "QUEUED"})
}
