package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

type Reader interface {
	Get(context.Context, string) (Snapshot, error)
}

type Handler struct {
	Reader  Reader
	Timeout time.Duration
}

func (h Handler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message, "request_id": w.Header().Get("X-Request-ID")}})
	}
	sku := chi.URLParam(r, "sku")
	if ValidateSKU(sku) != nil {
		fail(400, "INVALID_SKU", "Use a canonical SKU of 1-64 uppercase letters, digits, dot, dash or underscore")
		return
	}
	if h.Reader == nil {
		fail(503, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	snapshot, err := h.Reader.Get(ctx, sku)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(404, "SKU_NOT_FOUND", "Canonical SKU was not found")
	case errors.Is(err, ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		// Never return the DB driver error, SQL, or connection string to the client.
		fail(503, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
	default:
		_ = json.NewEncoder(w).Encode(snapshot)
	}
}
