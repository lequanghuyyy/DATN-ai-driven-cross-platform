package onboarding

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type ReviewHandler struct{ Service Reviews }

func reviewHTTPError(w http.ResponseWriter, e error) {
	if errors.Is(e, ErrReviewEvidence) {
		httpjson.WriteError(w, 409, "REVIEW_EVIDENCE_CHANGED", "Reload snapshots and rebuild candidates")
		return
	}
	if errors.Is(e, ErrReviewGroup) {
		httpjson.WriteError(w, 409, "REVIEW_IDENTITY_CONFLICT", "Group conflicts or identity verification is incomplete")
		return
	}
	sessionHTTPError(w, e)
}
func (h ReviewHandler) principal(w http.ResponseWriter, r *http.Request, write bool) (auth.Principal, bool) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, 401, "UNAUTHENTICATED", "Authentication required")
		return p, false
	}
	if write && p.Role != auth.RoleAdmin {
		reviewHTTPError(w, ErrSessionForbidden)
		return p, false
	}
	if h.Service == nil {
		reviewHTTPError(w, ErrSessionUnavailable)
		return p, false
	}
	return p, true
}
func reviewContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 8*time.Second)
}
func reviewObject(w http.ResponseWriter, r *http.Request, out any, extra ...string) bool {
	media, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || media != "application/json" || r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity" {
		httpjson.WriteError(w, 415, "UNSUPPORTED_MEDIA_TYPE", "Use application/json without content encoding")
		return false
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if e != nil {
		var large *http.MaxBytesError
		if errors.As(e, &large) {
			httpjson.WriteError(w, 413, "PAYLOAD_TOO_LARGE", "Review command exceeds 64 KiB")
		} else {
			httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid review body")
		}
		return false
	}
	if len(bytes.TrimSpace(b)) == 0 || bytes.TrimSpace(b)[0] != '{' || strictMatcherJSON(b, out) != nil {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid, duplicate or unknown review field")
		return false
	}
	return true
}
func reviewLimit(r *http.Request) (int, error) {
	if r.URL.Query().Get("limit") == "" {
		return 20, nil
	}
	v, e := strconv.Atoi(r.URL.Query().Get("limit"))
	if e != nil || v < 1 || v > 100 {
		return 0, ErrSessionInvalid
	}
	return v, nil
}
func (h ReviewHandler) Build(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var in ReviewBuildInput
	if !reviewObject(w, r, &in, "source_ids") {
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Build(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h ReviewHandler) Candidates(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	limit, e := reviewLimit(r)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Candidates(ctx, p.ID, r.URL.Query().Get("shop_id"), chi.URLParam(r, "sessionID"), r.URL.Query().Get("after"), r.URL.Query().Get("source_id"), r.URL.Query().Get("outcome"), limit)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h ReviewHandler) Decide(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var in ReviewDecisionInput
	if !reviewObject(w, r, &in, "action", "choices", "supersedes_ids") {
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Decide(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h ReviewHandler) Decisions(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	limit, e := reviewLimit(r)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Decisions(ctx, p.ID, r.URL.Query().Get("shop_id"), chi.URLParam(r, "sessionID"), r.URL.Query().Get("after"), limit)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h ReviewHandler) Preview(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var in ReviewPreviewInput
	if !reviewObject(w, r, &in, "decision_ids") {
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Preview(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h ReviewHandler) Approve(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var in ReviewApproveInput
	if !reviewObject(w, r, &in, "decision_ids", "preview_id", "digest", "confirm_catalog_only") {
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Approve(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h ReviewHandler) Curate(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var in ReviewCurateInput
	if !reviewObject(w, r, &in, "decision_ids") {
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Curate(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h ReviewHandler) Feedback(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	limit, e := reviewLimit(r)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	ctx, cancel := reviewContext(r)
	defer cancel()
	out, e := h.Service.Feedback(ctx, p.ID, r.URL.Query().Get("shop_id"), chi.URLParam(r, "sessionID"), r.URL.Query().Get("after"), limit)
	if e != nil {
		reviewHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
