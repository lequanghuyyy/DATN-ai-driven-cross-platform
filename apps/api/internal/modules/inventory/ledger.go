package inventory

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

const (
	defaultLedgerLimit = 50
	maxLedgerLimit     = 100
)

// AdjustmentLedgerEntry is the server-owned history of manual stock movements.
// Actor attribution remains absent from the historical adjustment schema; authorization is
// enforced before this reader or its writer runs.
type AdjustmentLedgerEntry struct {
	ID              int64     `json:"id"`
	VariantID       string    `json:"variant_id"`
	SKU             string    `json:"sku"`
	Event           string    `json:"event"`
	Delta           int64     `json:"delta"`
	OnHandBefore    int64     `json:"on_hand_before"`
	OnHandAfter     int64     `json:"on_hand_after"`
	Reserved        int64     `json:"reserved"`
	SafetyBuffer    int64     `json:"safety_buffer"`
	AvailableToSell int64     `json:"available_to_sell"`
	Reason          string    `json:"reason"`
	CreatedAt       time.Time `json:"created_at"`
}

type AdjustmentLedger struct {
	Items []AdjustmentLedgerEntry `json:"items"`
}

type LedgerReader interface {
	Ledger(context.Context, string, int) (AdjustmentLedger, error)
}

func (r *Repository) Ledger(ctx context.Context, sku string, limit int) (AdjustmentLedger, error) {
	if !r.ready() {
		return AdjustmentLedger{}, ErrUnavailable
	}
	variantID, err := r.queries.InventoryVariantID(ctx, sku)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdjustmentLedger{}, ErrNotFound
	}
	if err != nil {
		return AdjustmentLedger{}, err
	}
	if limit <= 0 || limit > maxLedgerLimit {
		limit = defaultLedgerLimit
	}
	rows, err := r.queries.ListInventoryAdjustments(ctx, dbgen.ListInventoryAdjustmentsParams{VariantID: variantID, PageLimit: int32(limit)})
	if err != nil {
		return AdjustmentLedger{}, err
	}
	items := make([]AdjustmentLedgerEntry, 0, len(rows))
	for _, row := range rows {
		if !row.CreatedAt.Valid || row.Reason == "" {
			return AdjustmentLedger{}, ErrInconsistent
		}
		items = append(items, AdjustmentLedgerEntry{
			ID: row.ID, VariantID: row.VariantID, SKU: sku, Event: "adjustment",
			Delta: row.Delta, OnHandBefore: row.OnHandBefore, OnHandAfter: row.OnHandAfter,
			Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer,
			AvailableToSell: row.AvailableToSell, Reason: row.Reason,
			CreatedAt: row.CreatedAt.Time,
		})
	}
	return AdjustmentLedger{Items: items}, nil
}

type LedgerHandler struct {
	Reader  LedgerReader
	Timeout time.Duration
}

func (h LedgerHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { writeError(w, status, code, message) }
	sku := chi.URLParam(r, "sku")
	if ValidateSKU(sku) != nil {
		fail(http.StatusBadRequest, "INVALID_SKU", "Use a canonical SKU of 1-64 uppercase letters, digits, dot, dash or underscore")
		return
	}
	if h.Reader == nil {
		fail(http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
		return
	}
	limit := defaultLedgerLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxLedgerLimit {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid ledger limit")
			return
		}
		limit = parsed
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	ledger, err := h.Reader.Ledger(ctx, sku, limit)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "SKU_NOT_FOUND", "Canonical SKU was not found")
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		fail(http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
	default:
		_ = httpjson.Encode(w, ledger)
	}
}
