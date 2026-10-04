package inventory

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// writeError is the shared JSON error envelope for both inventory routes.
func writeError(w http.ResponseWriter, status int, code, message string) {
	httpjson.WriteError(w, status, code, message)
}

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
	fail := func(status int, code, message string) { writeError(w, status, code, message) }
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
		_ = httpjson.Encode(w, snapshot)
	}
}
