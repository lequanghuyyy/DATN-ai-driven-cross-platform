package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// maxAbsDelta bounds one adjustment. Large enough for a real stocktake, small enough
// that a mistyped digit cannot wipe out a variant.
const maxAbsDelta = 100000

func (r AdjustRequest) normalized() (AdjustRequest, error) {
	if err := ValidateSKU(r.SKU); err != nil {
		return r, ErrAdjustValidation
	}
	if r.Delta == 0 {
		// A zero delta is almost always a client that forgot to compute the difference.
		// Refusing it keeps "no-op" out of the audit trail.
		return r, ErrAdjustValidation
	}
	if r.ExpectedVersion < 1 {
		return r, ErrAdjustValidation
	}
	if r.Delta > maxAbsDelta || r.Delta < -maxAbsDelta {
		return r, ErrAdjustValidation
	}
	r.Reason = text(r.Reason, maxReasonLength)
	// Required, and required for a specific reason: an adjustment is the only write in this
	// API that can remove stock with nothing else explaining it. Requiring it here rather than
	// trusting the client is what makes the stored reason a statement about the move instead
	// of a statement about the caller's diligence.
	//
	// Trimming happens first, so "   " is rejected as blank rather than stored as an empty
	// justification — the same thing inventory_commands_reason_not_blank refuses in the
	// database, enforced here so the client gets a 400 instead of a CHECK violation.
	if r.Reason == "" {
		return r, ErrAdjustValidation
	}
	return r, nil
}

// text trims a free-text field and clips it to the column width.
//
// It counts RUNES, not bytes, because these fields hold Vietnamese. "Nhập " is 4 runes and
// 9 bytes, so a byte-counting clip of a 500-character reason lands inside a multi-byte
// character — and PostgreSQL rejects the resulting invalid UTF-8 with SQLSTATE 22021 before
// the audit row is ever written. A Vietnamese operator writing a long stocktake note would
// have had the whole movement refused over a limit they never saw.
//
// The trailing TrimSpace matters for the same reason: a clip can leave whitespace at the
// boundary, and a reason ending in whitespace is one normalization away from being blank.
func text(value string, limit int) string {
	trimmed := strings.TrimSpace(value)
	if utf8.RuneCountInString(trimmed) > limit {
		trimmed = strings.TrimSpace(string([]rune(trimmed)[:limit]))
	}
	return trimmed
}

func fingerprint(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

type Adjuster interface {
	Adjust(context.Context, string, AdjustRequest) (Adjustment, error)
}

type AdjustHandler struct {
	Service Adjuster
	Timeout time.Duration
}

func (h AdjustHandler) Adjust(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input AdjustRequest
	allowed := map[string]bool{"sku": true, "delta": true, "reason": true, "expected_version": true}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		writeError(w, status, code, message)
	}) {
		return
	}
	if h.Service == nil {
		fail(503, "INVENTORY_UNAVAILABLE", "Stock adjustments are not enabled")
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	adjustment, err := h.Service.Adjust(ctx, keys[0], input)
	switch {
	case errors.Is(err, ErrInvalidSKU), errors.Is(err, ErrAdjustValidation):
		fail(400, "VALIDATION_ERROR", "Invalid SKU, delta or reason; delta must be between -100000 and 100000 and not zero, and reason is required")
	case errors.Is(err, ErrNotFound):
		fail(404, "SKU_NOT_FOUND", "Canonical SKU was not found")
	case errors.Is(err, ErrInsufficientBuffer):
		fail(409, "INSUFFICIENT_BUFFER", "Adjustment would push stock below reserved plus safety buffer")
	case errors.Is(err, ErrInactiveSKU):
		fail(409, "INACTIVE_SKU", "Activate the product and SKU before adjusting stock")
	case errors.Is(err, ErrStaleInventory):
		fail(409, "STALE_INVENTORY", "Stock changed while the adjustment form was open; refresh and review the new quantity")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different command")
	case errors.Is(err, ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		fail(503, "INVENTORY_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = httpjson.Encode(w, adjustment)
	}
}
