package products

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

type Reader interface {
	List(context.Context, ListParams) (ProductList, error)
	Get(context.Context, string) (Detail, error)
}

// Writer is the status writer, kept separate from Reader so that the read surface can be
// wired in an environment where writes are switched off. A single interface holding both
// would make "catalogue readable, lifecycle frozen" inexpressible, and this API's whole
// safety posture is that those are two different deployments.
type Writer interface {
	Transition(context.Context, string, string, TransitionProductRequest) (Detail, error)
}

type Handler struct {
	Reader  Reader
	Writer  Writer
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

// Update moves a product along its lifecycle.
//
// The Idempotency-Key is required even though a status change moves no stock. A lost
// acknowledgement and a retry would otherwise come back 409, which tells the operator their
// archive "failed" about a product that is already archived — the exact dead end this API
// refuses to build for orders.
func (h Handler) Update(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input TransitionProductRequest
	allowed := map[string]bool{"status": true}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if h.Writer == nil {
		fail(503, "PRODUCTS_UNAVAILABLE", "Product writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	detail, err := h.Writer.Transition(ctx, chi.URLParam(r, "productId"), keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Product id must be a UUID; status must be one of active, draft, archived or out_of_stock")
	case errors.Is(err, ErrNotFound):
		fail(404, "PRODUCT_NOT_FOUND", "Product was not found")
	case errors.Is(err, ErrWithheld):
		fail(409, "STOCK_STILL_SELLABLE", "This product still has sellable stock; sell it down before marking it out of stock")
	case errors.Is(err, ErrStateConflict):
		fail(409, "STATE_CONFLICT", "This product cannot move to that status from where it is now")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different product or status")
	case errors.Is(err, ErrInconsistent):
		fail(503, "PRODUCTS_INCONSISTENT", "Product state needs reconciliation")
	case err != nil:
		fail(503, "PRODUCTS_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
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
