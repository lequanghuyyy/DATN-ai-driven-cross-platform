package onboarding

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type CutoverHandler struct{ Service Cutovers }

func (h CutoverHandler) serve(w http.ResponseWriter, r *http.Request, read bool) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	var out CutoverPreview
	var e error
	if read {
		out, e = h.Service.CutoverRead(ctx, p.ID, chi.URLParam(r, "sessionID"), chi.URLParam(r, "previewID"), r.URL.Query().Get("shop_id"))
	} else {
		var input struct {
			ShopID           string         `json:"shop_id"`
			ExpectedRevision string         `json:"expected_revision"`
			Counts           []CutoverCount `json:"counts"`
			Targets          []struct {
				ListingID       string          `json:"listing_id"`
				Quantity        json.RawMessage `json:"quantity"`
				TikiZeroConsent bool            `json:"tiki_zero_consent"`
			} `json:"targets"`
		}
		if !reviewObject(w, r, &input) {
			return
		}
		in := CutoverInput{ShopID: input.ShopID, ExpectedRevision: input.ExpectedRevision, Counts: input.Counts, Targets: []CutoverTargetInput{}}
		for _, target := range input.Targets {
			var q *int64
			if json.Unmarshal(target.Quantity, &q) != nil || q == nil {
				sessionHTTPError(w, ErrSessionInvalid)
				return
			}
			in.Targets = append(in.Targets, CutoverTargetInput{ListingID: target.ListingID, Quantity: *q, TikiZeroConsent: target.TikiZeroConsent})
		}
		out, e = h.Service.CutoverPreview(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	}
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
func (h CutoverHandler) Preview(w http.ResponseWriter, r *http.Request) { h.serve(w, r, false) }
func (h CutoverHandler) Read(w http.ResponseWriter, r *http.Request)    { h.serve(w, r, true) }
