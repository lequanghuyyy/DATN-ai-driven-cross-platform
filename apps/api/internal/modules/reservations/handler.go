package reservations

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Commands interface {
	Reserve(context.Context, string, ReserveRequest) (Reservation, error)
	Confirm(context.Context, string, ConfirmRequest) (Reservation, error)
	Release(context.Context, string, LifecycleRequest) (Reservation, error)
	Cancel(context.Context, string, LifecycleRequest) (Reservation, error)
	Expire(context.Context, string, LifecycleRequest) (Reservation, error)
}

// Reader is the audit surface. Separate from Commands because the read routes stay available
// when writes are disabled: with APP_ENV=production the write routes are not registered at
// all, and an operator asking "why is this stock held" still needs an answer. Registering
// reads behind the same production gate as the writes would hide the ledger at exactly the
// moment somebody most needs to read it.
type Reader interface {
	Get(context.Context, string) (ReservationView, error)
	List(context.Context, ListParams) (ReservationList, error)
}

type Handler struct {
	Service Commands
	Timeout time.Duration
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message, "request_id": w.Header().Get("X-Request-ID")}})
}

// Flat command objects only. Reject duplicate keys rather than silently using the
// final value; quantities/UUIDs are decoded into concrete types, not float maps.
// The decoder itself now lives in httpjson so the order and adjust routes enforce
// byte-for-byte the same rules; TestCommandBodyValidation below still guards it.
func decodeCommand(w http.ResponseWriter, r *http.Request, target any) bool {
	var allowed map[string]bool
	switch target.(type) {
	case *ReserveRequest:
		allowed = map[string]bool{"sku": true, "order_id": true, "quantity": true, "ttl_seconds": true}
	case *ConfirmRequest, *LifecycleRequest:
		allowed = map[string]bool{"reservation_id": true}
	default:
		writeError(w, 400, "VALIDATION_ERROR", "Unsupported command")
		return false
	}
	return httpjson.Object(w, r, target, allowed, func(status int, code, message string) {
		writeError(w, status, code, message)
	})
}

func (h Handler) perform(w http.ResponseWriter, r *http.Request, confirm bool) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		writeError(w, 400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var reserveInput ReserveRequest
	var confirmInput ConfirmRequest
	if confirm {
		if !decodeCommand(w, r, &confirmInput) {
			return
		}
	} else {
		if !decodeCommand(w, r, &reserveInput) {
			return
		}
	}
	if h.Service == nil {
		writeError(w, 503, "INVENTORY_UNAVAILABLE", "Reservation writes are not enabled")
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	var result Reservation
	var err error
	if confirm {
		result, err = h.Service.Confirm(ctx, keys[0], confirmInput)
	} else {
		result, err = h.Service.Reserve(ctx, keys[0], reserveInput)
	}
	switch {
	case errors.Is(err, inventory.ErrInvalidSKU):
		writeError(w, 400, "INVALID_SKU", "Use a canonical uppercase SKU")
	case errors.Is(err, ErrValidation):
		writeError(w, 400, "VALIDATION_ERROR", "Invalid UUID, quantity or TTL")
	case errors.Is(err, inventory.ErrNotFound):
		writeError(w, 404, "SKU_NOT_FOUND", "Canonical SKU was not found")
	case errors.Is(err, ErrNotFound):
		writeError(w, 404, "RESERVATION_NOT_FOUND", "Reservation was not found")
	case errors.Is(err, ErrInsufficientStock):
		writeError(w, 409, "INSUFFICIENT_STOCK", "Available stock is insufficient")
	case errors.Is(err, posquota.ErrTransitionPending):
		writeError(w, 409, "POS_ALLOCATION_TRANSITIONING", "POS allocation is changing; wait for remote inventory verification")
	case errors.Is(err, posquota.ErrCheckoutRequired):
		writeError(w, 409, "POS_ORDER_REQUIRED", "Dedicated POS sales must use the order checkout endpoint")
	case errors.Is(err, posquota.ErrOnlineBudgetConflict), errors.Is(err, posquota.ErrRemoteNotObserved),
		errors.Is(err, posquota.ErrRevisionConflict), errors.Is(err, posquota.ErrNotFound):
		writeError(w, 409, "POS_ALLOCATION_NOT_READY", "POS allocation is not safe to use yet; reconcile the inventory allocation")
	case errors.Is(err, posquota.ErrInconsistent):
		writeError(w, 503, "INVENTORY_INCONSISTENT", "POS allocation state needs reconciliation")
	case errors.Is(err, ErrStateConflict):
		writeError(w, 409, "STATE_CONFLICT", "State does not permit this operation")
	case errors.Is(err, ErrIdempotencyConflict):
		writeError(w, 409, "IDEMPOTENCY_CONFLICT", "This key was used with a different command")
	case errors.Is(err, ErrExpired):
		writeError(w, 410, "RESERVATION_EXPIRED", "Reservation has expired")
	case errors.Is(err, inventory.ErrInconsistent):
		writeError(w, 503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		writeError(w, 503, "INVENTORY_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = json.NewEncoder(w).Encode(result)
	}
}

func (h Handler) Reserve(w http.ResponseWriter, r *http.Request) { h.perform(w, r, false) }
func (h Handler) Confirm(w http.ResponseWriter, r *http.Request) { h.perform(w, r, true) }

func (h Handler) performLifecycle(w http.ResponseWriter, r *http.Request, operation string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		writeError(w, 400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input LifecycleRequest
	if !decodeCommand(w, r, &input) {
		return
	}
	if h.Service == nil {
		writeError(w, 503, "INVENTORY_UNAVAILABLE", "Reservation writes are not enabled")
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	var result Reservation
	var err error
	switch operation {
	case "release":
		result, err = h.Service.Release(ctx, keys[0], input)
	case "cancel":
		result, err = h.Service.Cancel(ctx, keys[0], input)
	case "expire":
		result, err = h.Service.Expire(ctx, keys[0], input)
	default:
		err = ErrValidation
	}

	switch {
	case errors.Is(err, ErrValidation):
		writeError(w, 400, "VALIDATION_ERROR", "Invalid reservation UUID")
	case errors.Is(err, ErrNotFound):
		writeError(w, 404, "RESERVATION_NOT_FOUND", "Reservation was not found")
	case errors.Is(err, ErrStateConflict):
		writeError(w, 409, "STATE_CONFLICT", "State or deadline does not permit this operation")
	case errors.Is(err, ErrIdempotencyConflict):
		writeError(w, 409, "IDEMPOTENCY_CONFLICT", "This key was used with a different command")
	case errors.Is(err, ErrExpired):
		writeError(w, 410, "RESERVATION_EXPIRED", "Reservation has expired")
	case errors.Is(err, inventory.ErrInconsistent):
		writeError(w, 503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		writeError(w, 503, "INVENTORY_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = json.NewEncoder(w).Encode(result)
	}
}

func (h Handler) Release(w http.ResponseWriter, r *http.Request) {
	h.performLifecycle(w, r, "release")
}

func (h Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	h.performLifecycle(w, r, "cancel")
}

func (h Handler) Expire(w http.ResponseWriter, r *http.Request) {
	h.performLifecycle(w, r, "expire")
}

// ReadHandler serves the audit routes. It is its own type rather than a field on Handler so
// the router can register it from a nil-check on the READER alone: the two nil independently
// (a deployment with a read-only database replica, or one that has deliberately not enabled
// writes), and conflating them would mean one unavailable route silently disabling the other.
type ReadHandler struct {
	Reader  Reader
	Timeout time.Duration
}

func (h ReadHandler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "INVENTORY_UNAVAILABLE", "Reservation reads are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	view, err := h.Reader.Get(ctx, chi.URLParam(r, "reservationId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Reservation id must be a UUID")
	case errors.Is(err, ErrNotFound):
		fail(404, "RESERVATION_NOT_FOUND", "Reservation was not found")
	case errors.Is(err, inventory.ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		fail(503, "INVENTORY_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, view)
	}
}

func (h ReadHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "INVENTORY_UNAVAILABLE", "Reservation reads are not enabled")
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
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		fail(400, "VALIDATION_ERROR", "Invalid status, limit or cursor")
	case errors.Is(err, inventory.ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		fail(503, "INVENTORY_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

func (h ReadHandler) context(r *http.Request) (context.Context, func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

// listParams reads the query string.
//
// status is repeatable (?status=ACTIVE&status=EXPIRED) as well as comma-separated, because
// the question an operator asks is usually "what is stuck" which needs several values, and a
// comma-only form makes "ACTIVE,EXPIRED" the only way to ask it. An unknown status is a 400
// rather than a filter that silently matches nothing: a typo'd status returning an empty page
// reads as "no holds are stuck", which is the opposite of the truth.
func listParams(r *http.Request) (ListParams, error) {
	query := r.URL.Query()
	page := ListParams{
		Cursor:    query.Get("cursor"),
		VariantID: query.Get("variant_id"),
		OrderID:   query.Get("order_id"),
	}
	for _, raw := range query["status"] {
		for _, value := range strings.Split(raw, ",") {
			if value == "" {
				continue
			}
			if !validStatus(value) {
				return page, ErrValidation
			}
			page.Status = append(page.Status, value)
		}
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return page, ErrValidation
		}
		page.Limit = limit
	}
	// An unparseable limit is a client error rather than a silently-applied default: a caller
	// asking for 500 rows and receiving 25 would conclude there are only 25 holds.
	return page, nil
}
