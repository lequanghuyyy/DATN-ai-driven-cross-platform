package lazada

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// ProductPreflight reads the persisted specification; the request body is intentionally
// ignored so a caller cannot inject unsaved attributes, prices or image URLs.
func (h Handler) ProductPreflight(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 45*time.Second)
	defer cancel()
	result, err := h.Repo.PreflightProduct(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"), h.Client, h.Config.ProductWriteEnabled)
	switch {
	case errors.Is(err, ErrInvalidProductSpec):
		h.fail(w, http.StatusBadRequest, "PRODUCT_SPEC_INVALID")
	case errors.Is(err, pgx.ErrNoRows):
		h.fail(w, http.StatusNotFound, "PRODUCT_NOT_FOUND")
	case errors.Is(err, ErrNotConnected):
		h.fail(w, http.StatusConflict, "NOT_CONNECTED")
	case err != nil:
		h.fail(w, http.StatusBadGateway, "PRODUCT_PREFLIGHT_FAILED")
	default:
		w.Header().Set("Cache-Control", "no-store")
		h.write(w, result)
	}
}
