package products

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Reader interface {
	List(context.Context, ListParams) (ProductList, error)
	Get(context.Context, string) (Detail, error)
}

type Handler struct {
	Reader  Reader
	Timeout time.Duration
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
		return
	}
	page, err := listParams(r)
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid status, limit or cursor")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	list, err := h.Reader.List(ctx, page)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Invalid status, limit or cursor")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		// Never return the DB driver error, SQL, or connection string to the client.
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

func (h Handler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	detail, err := h.Reader.Get(ctx, chi.URLParam(r, "productId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Product id must be a UUID")
	case errors.Is(err, ErrNotFound):
		fail(404, "PRODUCT_NOT_FOUND", "Product was not found")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Product storage is unavailable")
	default:
		_ = httpjson.Encode(w, detail)
	}
}

func (h Handler) context(r *http.Request) (ctx context.Context, cancel func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

// listParams reads the query string. An unparseable limit is a client error, not a
// silently-applied default — a caller asking for 1000 rows and receiving 25 would
// conclude the catalogue has 25 products.
func listParams(r *http.Request) (ListParams, error) {
	query := r.URL.Query()
	page := ListParams{Status: query.Get("status"), Query: query.Get("q")}
	if raw := query.Get("cursor"); raw != "" {
		page.Cursor = raw
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return page, ErrValidation
		}
		page.Limit = limit
	}
	if page.Status != "" && !statusValues[page.Status] {
		return page, ErrValidation
	}
	return page, nil
}
