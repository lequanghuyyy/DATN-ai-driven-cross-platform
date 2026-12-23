package onboarding

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type HandoffHandler struct{ Service Handoffs }

func (h HandoffHandler) serve(w http.ResponseWriter, r *http.Request, action string) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || p.Role != auth.RoleAdmin {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	if h.Service == nil {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	var out HandoffExecution
	var e error
	session := chi.URLParam(r, "sessionID")
	id := chi.URLParam(r, "executionID")
	switch action {
	case "confirm":
		var in HandoffConfirmInput
		if !reviewObject(w, r, &in) {
			return
		}
		out, e = h.Service.ConfirmHandoff(ctx, p.ID, session, r.Header.Get("Idempotency-Key"), in)
	case "resume":
		var in HandoffResumeInput
		if !reviewObject(w, r, &in) {
			return
		}
		out, e = h.Service.ResumeHandoff(ctx, p.ID, session, id, in)
	default:
		out, e = h.Service.ReadHandoff(ctx, p.ID, session, id, r.URL.Query().Get("shop_id"))
	}
	if e != nil {
		var blocked *handoffBlocked
		if errors.As(e, &blocked) {
			httpjson.WriteError(w, http.StatusConflict, blocked.Code, "Reconcile the source evidence before confirming cutover")
		} else {
			sessionHTTPError(w, e)
		}
		return
	}
	if action != "read" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
	}
	_ = httpjson.Encode(w, out)
}
func (h HandoffHandler) Confirm(w http.ResponseWriter, r *http.Request) { h.serve(w, r, "confirm") }
func (h HandoffHandler) Read(w http.ResponseWriter, r *http.Request)    { h.serve(w, r, "read") }
func (h HandoffHandler) Resume(w http.ResponseWriter, r *http.Request)  { h.serve(w, r, "resume") }
