package receiving

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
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

func (h Handler) CloseShort(w http.ResponseWriter, r *http.Request) {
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

	var input CloseShortReceiptRequest
	allowed := map[string]bool{
		"reason":           true,
		"expected_version": true,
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

	receipt, err := h.Service.CloseShort(ctx, receiptID, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case errors.Is(err, ErrInvalidStatus):
		fail(http.StatusConflict, "STATE_CONFLICT", err.Error())
	case errors.Is(err, ErrStaleReceipt):
		fail(http.StatusConflict, "STALE_RECEIPT", err.Error())
	case errors.Is(err, ErrIdempotencyConflict):
		fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "This key was used with a different close short command")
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

func (h Handler) ListRejections(w http.ResponseWriter, r *http.Request) {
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

	rejections, err := h.Service.ListRejections(ctx, receiptID)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, rejections)
	}
}

func (h Handler) HandleRejectionAction(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	rejectionID := chi.URLParam(r, "rejectionId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) || rejectionID == "" || !uuidPattern.MatchString(rejectionID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt or rejection not found")
		return
	}

	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !receiptNumberPattern.MatchString(keys[0]) {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}

	var input RejectionActionRequest
	allowed := map[string]bool{
		"action_type":                true,
		"quantity":                   true,
		"accepted_quantity":          true,
		"rejected_quantity":          true,
		"rejection_reason":           true,
		"note":                       true,
		"expected_inventory_version": true,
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

	rejection, err := h.Service.HandleRejectionAction(ctx, receiptID, rejectionID, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt or rejection not found")
	case errors.Is(err, ErrInvalidStatus):
		fail(http.StatusConflict, "STATE_CONFLICT", err.Error())
	case errors.Is(err, ErrStaleInventory):
		fail(http.StatusConflict, "STALE_INVENTORY", err.Error())
	case errors.Is(err, ErrIdempotencyConflict):
		fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "This key was used with a different rejection action command")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INCONSISTENT_STATE", "Data inconsistency detected")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable; retry with the same idempotency key")
	default:
		_ = httpjson.Encode(w, rejection)
	}
}

func (h Handler) ListAttachments(w http.ResponseWriter, r *http.Request) {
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

	attachments, err := h.Service.ListAttachments(ctx, receiptID)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		_ = httpjson.Encode(w, attachments)
	}
}

func (h Handler) UploadAttachment(w http.ResponseWriter, r *http.Request) {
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

	if r.ContentLength > MaxAttachmentBytes+1024*1024 {
		fail(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "Attachment exceeds 10 MB limit")
		return
	}

	contentType := r.Header.Get("Content-Type")
	var fileName string
	var description string
	var fileBytes []byte

	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(MaxAttachmentBytes); err != nil {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Failed to parse multipart form")
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		file, header, err := r.FormFile("file")
		if err != nil {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "File field 'file' is required")
			return
		}
		defer file.Close()

		fileName = header.Filename
		description = r.FormValue("description")
		data, err := io.ReadAll(io.LimitReader(file, MaxAttachmentBytes+1))
		if err != nil {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Failed to read uploaded file")
			return
		}
		if len(data) > MaxAttachmentBytes {
			fail(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "Attachment exceeds 10 MB limit")
			return
		}
		fileBytes = data
	} else {
		fileName = r.Header.Get("X-File-Name")
		if fileName == "" {
			fileName = "attachment"
		}
		description = r.Header.Get("X-Description")
		data, err := io.ReadAll(io.LimitReader(r.Body, MaxAttachmentBytes+1))
		if err != nil {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Failed to read request body")
			return
		}
		if len(data) > MaxAttachmentBytes {
			fail(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "Attachment exceeds 10 MB limit")
			return
		}
		fileBytes = data
	}

	ctx, cancel := h.context(r)
	defer cancel()

	attachment, err := h.Service.UploadAttachment(ctx, receiptID, fileName, description, fileBytes)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrFileTooLarge):
		fail(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", err.Error())
	case errors.Is(err, ErrUnsupportedMedia):
		fail(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Only PDF, JPEG, and PNG files are supported")
	case errors.Is(err, ErrAttachmentLimit):
		fail(http.StatusConflict, "ATTACHMENT_LIMIT_REACHED", "Receipt cannot have more than 20 attachments")
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case errors.Is(err, ErrInvalidStatus):
		fail(http.StatusConflict, "STATE_CONFLICT", err.Error())
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = httpjson.Encode(w, attachment)
	}
}

func (h Handler) GetAttachmentContent(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		httpjson.WriteError(w, status, code, message)
	}

	receiptID := chi.URLParam(r, "receiptId")
	attachmentID := chi.URLParam(r, "attachmentId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) || attachmentID == "" || !uuidPattern.MatchString(attachmentID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Attachment not found")
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	content, err := h.Service.GetAttachmentContent(ctx, receiptID, attachmentID)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Attachment not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		w.Header().Set("Content-Type", content.MimeType)
		w.Header().Set("Content-Length", strconv.Itoa(len(content.Bytes)))
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", content.FileName))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content.Bytes)
	}
}

func (h Handler) DeleteAttachment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }

	receiptID := chi.URLParam(r, "receiptId")
	attachmentID := chi.URLParam(r, "attachmentId")
	if receiptID == "" || !uuidPattern.MatchString(receiptID) || attachmentID == "" || !uuidPattern.MatchString(attachmentID) {
		fail(http.StatusNotFound, "NOT_FOUND", "Attachment not found")
		return
	}

	if h.Service == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receiving operations are not enabled")
		return
	}

	ctx, cancel := h.context(r)
	defer cancel()

	err := h.Service.DeleteAttachment(ctx, receiptID, attachmentID)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Attachment not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Storage unavailable")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		httpjson.WriteError(w, status, code, message)
	}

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

	data, err := h.Service.ExportCSV(ctx, receiptID)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "NOT_FOUND", "Receipt not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Failed to generate CSV export")
	default:
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"receipt-%s.csv\"", receiptID))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}
