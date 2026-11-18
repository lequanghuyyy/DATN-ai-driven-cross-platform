package receiving

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type SKUReceipt struct {
	ID               string     `json:"id"`
	ReceiptNumber    string     `json:"receipt_number"`
	SupplierName     string     `json:"supplier_name"`
	Status           string     `json:"status"`
	CreatedAt        time.Time  `json:"created_at"`
	ReceivedAt       *time.Time `json:"received_at,omitempty"`
	ExpectedQuantity int32      `json:"expected_quantity"`
	AcceptedQuantity int32      `json:"accepted_quantity"`
	RejectedQuantity int32      `json:"rejected_quantity"`
	PendingQuantity  int32      `json:"pending_quantity"`
}

type SKUReceiptPage struct {
	Items      []SKUReceipt `json:"items"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

type SKUReceiptParams struct {
	Limit  int
	Cursor string
	Status string
}

type SKUReader interface {
	ListForSKU(context.Context, string, SKUReceiptParams) (SKUReceiptPage, error)
}

func (s *Service) ListForSKU(ctx context.Context, sku string, params SKUReceiptParams) (SKUReceiptPage, error) {
	if s == nil || s.pool == nil {
		return SKUReceiptPage{}, ErrUnavailable
	}
	if inventory.ValidateSKU(sku) != nil {
		return SKUReceiptPage{}, ErrValidation
	}
	limit := params.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	status := params.Status
	if status == "" {
		status = "all"
	}
	if status != "all" && status != "open" && status != "history" {
		return SKUReceiptPage{}, ErrValidation
	}
	cursorTime := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	cursorID := "ffffffff-ffff-ffff-ffff-ffffffffffff"
	if params.Cursor != "" {
		t, id, err := cursor.DecodeTime(params.Cursor)
		if err != nil {
			return SKUReceiptPage{}, ErrValidation
		}
		cursorTime, cursorID = t, id
	}
	var cursorCreatedAt pgtype.Timestamptz
	if err := cursorCreatedAt.Scan(cursorTime); err != nil {
		return SKUReceiptPage{}, err
	}
	rows, err := s.pool.Query(ctx, `
SELECT r.id::text, r.receipt_number, r.supplier_name, r.status,
       r.created_at, r.received_at, i.expected_quantity, i.accepted_quantity,
       i.rejected_quantity,
       CASE WHEN r.status IN ('DRAFT','PARTIALLY_RECEIVED')
            THEN GREATEST(i.expected_quantity-i.received_quantity,0) ELSE 0 END::integer AS pending_quantity
FROM receipt_items i
JOIN receipts r ON r.id=i.receipt_id
JOIN product_variants v ON v.id=i.variant_id
WHERE v.sku=$1
  AND (r.created_at, r.id) < ($2::timestamptz, $3::uuid)
  AND ($4::text='all'
       OR ($4::text='open' AND r.status IN ('DRAFT','PARTIALLY_RECEIVED'))
       OR ($4::text='history' AND r.status IN ('RECEIVED','CLOSED_SHORT','CANCELLED')))
ORDER BY r.created_at DESC, r.id DESC
LIMIT $5`, sku, cursorCreatedAt, cursorID, status, limit+1)
	if err != nil {
		return SKUReceiptPage{}, err
	}
	defer rows.Close()
	items := make([]SKUReceipt, 0, limit)
	for rows.Next() {
		if len(items) == limit {
			last := items[len(items)-1]
			page := SKUReceiptPage{Items: items, NextCursor: cursor.Encode(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)}
			return page, nil
		}
		var item SKUReceipt
		var receivedAt pgtype.Timestamptz
		if err := rows.Scan(&item.ID, &item.ReceiptNumber, &item.SupplierName, &item.Status,
			&item.CreatedAt, &receivedAt, &item.ExpectedQuantity, &item.AcceptedQuantity,
			&item.RejectedQuantity, &item.PendingQuantity); err != nil {
			return SKUReceiptPage{}, err
		}
		item.CreatedAt = item.CreatedAt.UTC()
		if receivedAt.Valid {
			t := receivedAt.Time.UTC()
			item.ReceivedAt = &t
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return SKUReceiptPage{}, err
	}
	return SKUReceiptPage{Items: items}, nil
}

type SKUHandler struct {
	Reader  SKUReader
	Timeout time.Duration
}

func (h SKUHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	sku := chi.URLParam(r, "sku")
	if inventory.ValidateSKU(sku) != nil {
		fail(http.StatusBadRequest, "INVALID_SKU", "Use a canonical SKU of 1-64 uppercase letters, digits, dot, dash or underscore")
		return
	}
	if h.Reader == nil {
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receipt history is unavailable")
		return
	}
	params := SKUReceiptParams{Limit: 20, Cursor: r.URL.Query().Get("cursor"), Status: r.URL.Query().Get("status")}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid receipt history limit")
			return
		}
		params.Limit = parsed
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	page, err := h.Reader.ListForSKU(ctx, sku, params)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid receipt status or cursor")
	case err != nil:
		fail(http.StatusServiceUnavailable, "RECEIVING_UNAVAILABLE", "Receipt history is unavailable")
	default:
		_ = httpjson.Encode(w, page)
	}
}
