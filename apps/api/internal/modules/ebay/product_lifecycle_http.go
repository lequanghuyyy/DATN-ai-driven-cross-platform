package ebay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

func (h Integration) ProductState(w http.ResponseWriter, r *http.Request) {
	service := NewProductLifecycle(h.Config, h.Pool)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	state, err := service.State(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "productId"))
	if err != nil {
		writeEbayProductActionError(w, err)
		return
	}
	h.write(w, http.StatusOK, state)
}

func (h Integration) ProductJobs(w http.ResponseWriter, r *http.Request) {
	service := NewProductLifecycle(h.Config, h.Pool)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	jobs, err := service.Jobs(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "productId"), 25)
	if err != nil {
		writeEbayProductActionError(w, err)
		return
	}
	h.write(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (h Integration) QueueProductAction(w http.ResponseWriter, r *http.Request) {
	service := NewProductLifecycle(h.Config, h.Pool)
	var input EbayProductActionInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_PRODUCT_ACTION_INVALID", "Review the eBay product fields and confirmation")
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || strings.TrimSpace(keys[0]) == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "IDEMPOTENCY_KEY_REQUIRED", "Provide one Idempotency-Key for this product action")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	job, err := service.Queue(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "productId"), strings.TrimSpace(keys[0]), input)
	if err != nil {
		writeEbayProductActionError(w, err)
		return
	}
	h.write(w, http.StatusAccepted, job)
}

func writeEbayProductActionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrProductLifecycleInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_PRODUCT_ACTION_INVALID", "Review the eBay product action fields")
	case errors.Is(err, ErrProductLifecycleActor):
		httpjson.WriteError(w, http.StatusForbidden, "EBAY_ADMIN_REQUIRED", "An administrator is required for eBay product writes")
	case errors.Is(err, ErrProductLifecycleNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "EBAY_PRODUCT_NOT_FOUND", "The eBay channel or Core product was not found")
	case errors.Is(err, ErrProductLifecycleStale):
		httpjson.WriteError(w, http.StatusConflict, "EBAY_PRODUCT_REVISION_STALE", "Core product changed; reload it and review the eBay product details")
	case errors.Is(err, ErrProductLifecycleNotReady):
		httpjson.WriteError(w, http.StatusConflict, "EBAY_PRODUCT_NOT_READY", "The seller, product, price, mapping, or listing state is not ready for this action")
	case errors.Is(err, ErrProductLifecycleDisabled):
		httpjson.WriteError(w, http.StatusConflict, "EBAY_PRODUCT_WRITES_DISABLED", "eBay Sandbox product writes are disabled in backend configuration")
	case errors.Is(err, ErrProductLifecycleConflict):
		httpjson.WriteError(w, http.StatusConflict, "EBAY_PRODUCT_ACTION_CONFLICT", "This eBay action conflicts with existing mapping or queued work")
	default:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_PRODUCT_ACTION_UNAVAILABLE", "Could not safely queue the eBay product action")
	}
}
