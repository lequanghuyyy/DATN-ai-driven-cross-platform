package onboarding

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type HistoricalHandler struct{ Service HistoricalImports }

func (h HistoricalHandler) command(w http.ResponseWriter, r *http.Request, action string) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication required")
		return
	}
	if p.Role != "ADMIN" {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	if h.Service == nil {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	session := chi.URLParam(r, "sessionID")
	var out any
	var e error
	switch action {
	case "backfill":
		var in HistoricalBackfillInput
		if !reviewObject(w, r, &in) {
			return
		}
		out, e = h.Service.Backfill(ctx, p.ID, session, r.Header.Get("Idempotency-Key"), in)
	case "resume":
		var in HistoricalResumeInput
		if !reviewObject(w, r, &in) {
			return
		}
		out, e = h.Service.ResumeHistory(ctx, p.ID, session, chi.URLParam(r, "jobID"), in)
	case "link":
		var in HistoricalLineLinkInput
		if !reviewObject(w, r, &in) {
			return
		}
		out, e = h.Service.LinkHistoricalLine(ctx, p.ID, session, chi.URLParam(r, "registryID"), in)
	}
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, out)
}
func (h HistoricalHandler) Backfill(w http.ResponseWriter, r *http.Request) {
	h.command(w, r, "backfill")
}
func (h HistoricalHandler) Resume(w http.ResponseWriter, r *http.Request) { h.command(w, r, "resume") }
func (h HistoricalHandler) Link(w http.ResponseWriter, r *http.Request)   { h.command(w, r, "link") }
func (h HistoricalHandler) Report(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication required")
		return
	}
	if h.Service == nil {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	limit, e := reviewLimit(r)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	out, e := h.Service.HistoryReport(ctx, p.ID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "jobID"), r.URL.Query().Get("shop_id"), r.URL.Query().Get("after"), limit)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, out)
}
