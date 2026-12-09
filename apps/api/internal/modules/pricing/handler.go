package pricing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type Handler struct {
	Service *Service
	Timeout time.Duration
}

func (h Handler) timeout() time.Duration {
	if h.Timeout > 0 {
		return h.Timeout
	}
	return 5 * time.Second
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.List(ctx, chi.URLParam(r, "productId"))
	if err != nil {
		h.writeListError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h Handler) writeListError(w http.ResponseWriter, err error) {
	if err == ErrInvalid {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_INVALID", "message": "Review the product ID."}})
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_UNAVAILABLE", "message": "Could not load channel prices."}})
}

func (h Handler) Set(w http.ResponseWriter, r *http.Request) {
	var input SetPriceRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_INVALID", "message": "Review the channel price and currency."}})
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Set(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "channelId"), chi.URLParam(r, "variantId"), key, input)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (h Handler) Reconcile(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	if err := h.Service.Reconcile(ctx, chi.URLParam(r, "productId"), chi.URLParam(r, "channelId"), chi.URLParam(r, "variantId")); err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "reconciling"})
}

func (h Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == ErrInvalid:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_INVALID", "message": "Review the channel price, currency, and revision."}})
	case err == ErrNotFound:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_NOT_FOUND", "message": "The product, variant, or connected channel was not found."}})
	case err == ErrForbidden:
		writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_ADMIN_REQUIRED", "message": "An administrator is required to change channel prices."}})
	case err == ErrDisabled:
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_WRITES_DISABLED", "message": "Product price writes are disabled for this channel."}})
	case err == ErrConflict:
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_REVISION_CONFLICT", "message": "The channel price changed. Reload it and try again."}})
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"code": "CHANNEL_PRICE_UNAVAILABLE", "message": "Could not save the channel price."}})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
