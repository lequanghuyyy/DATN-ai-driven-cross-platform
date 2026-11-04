package receiving

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Handler struct {
	Service Commands
	Timeout time.Duration
}

func (h Handler) context(r *http.Request) (context.Context, context.CancelFunc) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !receiptNumberPattern.MatchString(keys[0]) {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}

	var input CreateReceiptRequest
	allowed := map[string]bool{
		"receipt_number":   true,
		"supplier_name":    true,
		"reference_number": true,
		"note":             true,
		"items":            true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	receipt, err := h.Service.Create(ctx, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, ErrDuplicateNumber):
		fail(http.StatusConflict, "DUPLICATE_NUMBER", "Receipt number is already in use")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "This key was used with a different receipt creation command")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INCONSISTENT_STATE", "Data inconsistency detected")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable; retry with the same idempotency key")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = httpjson.Encode(w, receipt)
	}
}

func (h Handler) Get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	receipt, err := h.Service.Get(ctx, receiptID)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INCONSISTENT_STATE", "Receipt data is corrupted")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, receipt)
	}
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	query := ListReceiptsQuery{
		Limit:  limit,
		Cursor: r.URL.Query().Get("cursor"),
		Status: r.URL.Query().Get("status"),
		Query:  r.URL.Query().Get("query"),
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	page, err := h.Service.List(ctx, query)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, page)
	}
}

func (h Handler) Receive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
		return
	}

	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !receiptNumberPattern.MatchString(keys[0]) {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}

	var input ReceiveRequest
	allowed := map[string]bool{
		"note":  true,
		"items": true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	receipt, err := h.Service.Receive(ctx, receiptID, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, ErrInvalidStatus):
		fail(http.StatusConflict, "STATE_CONFLICT", err.Error())
	case errors.Is(err, ErrExcessQuantity):
		fail(http.StatusConflict, "EXCESS_QUANTITY", err.Error())
	case errors.Is(err, ErrStaleInventory):
		fail(http.StatusConflict, "STALE_INVENTORY", err.Error())
	case errors.Is(err, ErrIdempotencyConflict):
		fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "This key was used with a different receiving command")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INCONSISTENT_STATE", "Data inconsistency detected")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable; retry with the same idempotency key")
	default:
		_ = httpjson.Encode(w, receipt)
	}
}

func (h Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
		return
	}

	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !receiptNumberPattern.MatchString(keys[0]) {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}

	var input CancelReceiptRequest
	allowed := map[string]bool{
		"reason": true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	receipt, err := h.Service.Cancel(ctx, receiptID, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case errors.Is(err, ErrInvalidStatus):
		fail(http.StatusConflict, "STATE_CONFLICT", err.Error())
	case errors.Is(err, ErrIdempotencyConflict):
		fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "This key was used with a different cancel command")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INCONSISTENT_STATE", "Data inconsistency detected")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable; retry with the same idempotency key")
	default:
		_ = httpjson.Encode(w, receipt)
	}
}

func (h Handler) Update(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
		return
	}

	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !receiptNumberPattern.MatchString(keys[0]) {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}

	var input UpdateReceiptRequest
	allowed := map[string]bool{
		"supplier_name":    true,
		"reference_number": true,
		"note":             true,
		"expected_version": true,
		"items":            true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	receipt, err := h.Service.Update(ctx, receiptID, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, ErrInvalidStatus):
		fail(http.StatusConflict, "STATE_CONFLICT", err.Error())
	case errors.Is(err, ErrStaleReceipt):
		fail(http.StatusConflict, "STALE_RECEIPT", err.Error())
	case errors.Is(err, ErrIdempotencyConflict):
		fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "This key was used with a different update command")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INCONSISTENT_STATE", "Data inconsistency detected")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable; retry with the same idempotency key")
	default:
		_ = httpjson.Encode(w, receipt)
	}
}

func (h Handler) PreviewReceive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
		return
	}

	var input ReceiveRequest
	allowed := map[string]bool{
		"note":  true,
		"items": true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	preview, err := h.Service.PreviewReceive(ctx, receiptID, input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, preview)
	}
}

func (h Handler) ListAudit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	audit, err := h.Service.ListAudit(ctx, receiptID)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, audit)
	}
}
