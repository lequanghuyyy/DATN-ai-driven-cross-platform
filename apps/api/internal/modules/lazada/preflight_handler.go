package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (h Handler) ProductPreflight(w http.ResponseWriter, req *http.Request) {
	var spec ProductSpec
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		h.fail(w, http.StatusBadRequest, "PRODUCT_SPEC_INVALID")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		h.fail(w, http.StatusBadRequest, "PRODUCT_SPEC_INVALID")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 45*time.Second)
	defer cancel()
	result, err := h.Repo.PreflightProduct(ctx, chi.URLParam(req, "channelId"), chi.URLParam(req, "productId"), spec, h.Client)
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
