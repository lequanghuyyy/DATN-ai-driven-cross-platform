package lazada

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (h Handler) ProductImages(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	state, err := h.Repo.ProductImageState(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"))
	if err != nil {
		h.imageError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, state)
}

// PrepareProductImages uploads only private Core bytes with UploadImage. It records the
// resulting Lazada URL and never changes Core product data, inventory or publication state.
func (h Handler) PrepareProductImages(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 90*time.Second)
	defer cancel()
	state, err := h.Repo.PrepareProductImages(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"), h.Client)
	if err != nil {
		h.imageError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.write(w, state)
}

func (h Handler) imageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidProductSpec):
		h.fail(w, http.StatusBadRequest, "PRODUCT_ID_INVALID")
	case errors.Is(err, pgx.ErrNoRows):
		h.fail(w, http.StatusNotFound, "PRODUCT_NOT_FOUND")
	case errors.Is(err, ErrNotConnected):
		h.fail(w, http.StatusConflict, "NOT_CONNECTED")
	case errors.Is(err, ErrRemote):
		h.fail(w, http.StatusBadGateway, "LAZADA_IMAGE_UNAVAILABLE")
	default:
		h.fail(w, http.StatusBadGateway, "IMAGE_PREPARATION_FAILED")
	}
}
