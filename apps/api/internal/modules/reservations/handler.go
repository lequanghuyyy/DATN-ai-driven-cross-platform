package reservations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
)

type Commands interface {
	Reserve(context.Context, string, ReserveRequest) (Reservation, error)
	Confirm(context.Context, string, ConfirmRequest) (Reservation, error)
	Release(context.Context, string, LifecycleRequest) (Reservation, error)
	Cancel(context.Context, string, LifecycleRequest) (Reservation, error)
	Expire(context.Context, string, LifecycleRequest) (Reservation, error)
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
func decodeCommand(w http.ResponseWriter, r *http.Request, target any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || (r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity") {
		writeError(w, 415, "UNSUPPORTED_MEDIA_TYPE", "Use application/json without content encoding")
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16*1024))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			writeError(w, 413, "PAYLOAD_TOO_LARGE", "Command body exceeds 16 KiB")
		} else {
			writeError(w, 400, "VALIDATION_ERROR", "Cannot read JSON command")
		}
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		writeError(w, 400, "VALIDATION_ERROR", "Expected one JSON object")
		return false
	}
	keys := map[string]bool{}
	allowed := map[string]bool{}
	switch target.(type) {
	case *ReserveRequest:
		allowed = map[string]bool{"sku": true, "order_id": true, "quantity": true, "ttl_seconds": true}
	case *ConfirmRequest, *LifecycleRequest:
		allowed = map[string]bool{"reservation_id": true}
	default:
		writeError(w, 400, "VALIDATION_ERROR", "Unsupported command")
		return false
	}
	for d.More() {
		token, err = d.Token()
		name, ok := token.(string)
		if err != nil || !ok || keys[name] || !allowed[name] {
			writeError(w, 400, "VALIDATION_ERROR", "Unknown or duplicate JSON field")
			return false
		}
		keys[name] = true
		var value json.RawMessage
		if d.Decode(&value) != nil || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			writeError(w, 400, "VALIDATION_ERROR", "Fields cannot be null")
			return false
		}
	}
	if _, err = d.Token(); err != nil {
		writeError(w, 400, "VALIDATION_ERROR", "Invalid JSON object")
		return false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		writeError(w, 400, "VALIDATION_ERROR", "Expected only one JSON object")
		return false
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil {
		writeError(w, 400, "VALIDATION_ERROR", "Unknown field or invalid field type")
		return false
	}
	return true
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
