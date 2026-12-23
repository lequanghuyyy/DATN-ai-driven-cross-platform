package onboarding

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type CatalogHandler struct{ Service Catalogs }

func catalogHTTPError(w http.ResponseWriter, e error) {
	var problem *CatalogProblem
	if errors.As(e, &problem) {
		// Structured decision IDs identify the part requiring review; no native
		// payload, credentials or network error is exposed.
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusConflict)
		_ = httpjson.Encode(w, map[string]any{"error": map[string]any{"code": problem.Code, "message": "Reload the affected catalog decisions", "decision_ids": problem.DecisionIDs}})
		return
	}
	reviewHTTPError(w, e)
}
func (h CatalogHandler) command(w http.ResponseWriter, r *http.Request, commit bool) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		sessionHTTPError(w, ErrSessionForbidden)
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
	ctx, cancel := context.WithTimeout(r.Context(), catalogDeadline)
	defer cancel()
	if commit {
		var in CatalogCommitInput
		if !reviewObject(w, r, &in) {
			return
		}
		out, e := h.Service.CatalogCommit(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
		if e != nil {
			catalogHTTPError(w, e)
			return
		}
		_ = httpjson.Encode(w, out)
	} else {
		var in CatalogPreviewInput
		if !reviewObject(w, r, &in) {
			return
		}
		out, e := h.Service.CatalogPreview(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
		if e != nil {
			catalogHTTPError(w, e)
			return
		}
		_ = httpjson.Encode(w, out)
	}
}
func (h CatalogHandler) Preview(w http.ResponseWriter, r *http.Request) { h.command(w, r, false) }
func (h CatalogHandler) Commit(w http.ResponseWriter, r *http.Request)  { h.command(w, r, true) }
func (h CatalogHandler) Batches(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	if h.Service == nil {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	limit, e := reviewLimit(r)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), catalogDeadline)
	defer cancel()
	out, e := h.Service.CatalogBatches(ctx, p.ID, r.URL.Query().Get("shop_id"), chi.URLParam(r, "sessionID"), r.URL.Query().Get("after"), limit)
	if e != nil {
		catalogHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
