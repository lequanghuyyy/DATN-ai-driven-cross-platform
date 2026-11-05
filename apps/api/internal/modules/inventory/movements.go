package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

var (
	ErrInvalidMovementCursor = errors.New("invalid inventory movement cursor")
	ErrInvalidMovementFilter = errors.New("invalid inventory movement filter")
)

type MovementSnapshot struct {
	OnHand          *int64 `json:"on_hand,omitempty"`
	Reserved        *int64 `json:"reserved,omitempty"`
	SafetyBuffer    *int64 `json:"safety_buffer,omitempty"`
	AvailableToSell *int64 `json:"available_to_sell,omitempty"`
}

type InventoryMovement struct {
	ID              string            `json:"id"`
	VariantID       string            `json:"variant_id"`
	SKU             string            `json:"sku"`
	Operation       string            `json:"operation"`
	Source          string            `json:"source"`
	Kind            string            `json:"kind"`
	OnHandDelta     *int64            `json:"on_hand_delta,omitempty"`
	ReservedDelta   *int64            `json:"reserved_delta,omitempty"`
	Before          *MovementSnapshot `json:"before,omitempty"`
	After           *MovementSnapshot `json:"after,omitempty"`
	SnapshotState   string            `json:"snapshot_state"`
	Version         *int64            `json:"version,omitempty"`
	CorrelationID   *string           `json:"correlation_id,omitempty"`
	Reason          *string           `json:"reason,omitempty"`
	ActorEmail      *string           `json:"actor_email,omitempty"`
	SourceReference *string           `json:"source_reference,omitempty"`
	SourceType      *string           `json:"source_type,omitempty"`
	SourceHref      *string           `json:"source_href,omitempty"`
	OccurredAt      time.Time         `json:"occurred_at"`
}

type InventoryMovementPage struct {
	Items      []InventoryMovement `json:"items"`
	NextCursor string              `json:"next_cursor,omitempty"`
}

type MovementParams struct {
	Limit          int
	Cursor         string
	Kind           string
	OperationGroup string
	From           *time.Time
	To             *time.Time
}

type MovementReader interface {
	ListForSKU(context.Context, string, MovementParams) (InventoryMovementPage, error)
}

type MovementRepository struct{ pool *pgxpool.Pool }

func NewMovementRepository(pool *pgxpool.Pool) *MovementRepository {
	return &MovementRepository{pool: pool}
}

func (r *MovementRepository) ListForSKU(ctx context.Context, sku string, params MovementParams) (InventoryMovementPage, error) {
	if r == nil || r.pool == nil {
		return InventoryMovementPage{}, errors.New("inventory movement storage unavailable")
	}
	if ValidateSKU(sku) != nil {
		return InventoryMovementPage{}, ErrInvalidSKU
	}
	limit := params.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if params.Kind != "" && params.Kind != "physical" && params.Kind != "reservation" {
		return InventoryMovementPage{}, ErrInvalidMovementFilter
	}
	if params.OperationGroup != "" && params.OperationGroup != "receipt" && params.OperationGroup != "sale" &&
		params.OperationGroup != "cancel_restore" && params.OperationGroup != "return" &&
		params.OperationGroup != "adjustment" && params.OperationGroup != "reservation" {
		return InventoryMovementPage{}, ErrInvalidMovementFilter
	}
	if params.From != nil && params.To != nil && params.From.After(*params.To) {
		return InventoryMovementPage{}, ErrInvalidMovementFilter
	}
	if params.Cursor != "" {
		if _, _, err := cursor.DecodeTime(params.Cursor); err != nil {
			return InventoryMovementPage{}, ErrInvalidMovementCursor
		}
	}

	var variantID string
	if err := r.pool.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE sku=$1`, sku).Scan(&variantID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return InventoryMovementPage{}, ErrNotFound
		}
		return InventoryMovementPage{}, err
	}

	cursorTime := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	cursorID := "ffffffff-ffff-ffff-ffff-ffffffffffff"
	if params.Cursor != "" {
		cursorTime, cursorID, _ = cursor.DecodeTime(params.Cursor)
	}
	var fromValue, toValue any
	if params.From != nil {
		fromValue = params.From.UTC()
	}
	if params.To != nil {
		toValue = params.To.UTC()
	}

	rows, err := r.pool.Query(ctx, movementQuery, variantID, cursorTime, cursorID, nullableText(params.Kind), fromValue, toValue, limit+1, nullableText(params.OperationGroup))
	if err != nil {
		return InventoryMovementPage{}, err
	}
	defer rows.Close()
	items := make([]InventoryMovement, 0, limit)
	for rows.Next() {
		if len(items) == limit {
			last := items[len(items)-1]
			return InventoryMovementPage{Items: items, NextCursor: cursor.Encode(last.OccurredAt.UTC().Format(time.RFC3339Nano), last.ID)}, nil
		}
		item, scanErr := scanMovement(rows)
		if scanErr != nil {
			return InventoryMovementPage{}, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return InventoryMovementPage{}, err
	}
	return InventoryMovementPage{Items: items}, nil
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func scanMovement(rows pgx.Rows) (InventoryMovement, error) {
	var item InventoryMovement
	var beforeJSON, afterJSON []byte
	var version, onHandDelta, reservedDelta pgtype.Int8
	var correlationID, reason, actorEmail, sourceReference, sourceType, sourceHref pgtype.Text
	if err := rows.Scan(&item.ID, &item.VariantID, &item.SKU, &item.Operation, &item.Source, &beforeJSON, &afterJSON,
		&version, &correlationID, &item.OccurredAt, &onHandDelta, &reservedDelta, &item.Kind,
		&reason, &actorEmail, &sourceReference, &sourceType, &sourceHref); err != nil {
		return InventoryMovement{}, err
	}
	item.OccurredAt = item.OccurredAt.UTC()
	if version.Valid {
		item.Version = &version.Int64
	}
	if onHandDelta.Valid {
		item.OnHandDelta = &onHandDelta.Int64
	}
	if reservedDelta.Valid {
		item.ReservedDelta = &reservedDelta.Int64
	}
	if correlationID.Valid {
		item.CorrelationID = &correlationID.String
	}
	if reason.Valid && strings.TrimSpace(reason.String) != "" {
		item.Reason = &reason.String
	}
	if actorEmail.Valid && strings.TrimSpace(actorEmail.String) != "" {
		item.ActorEmail = &actorEmail.String
	}
	if sourceReference.Valid && strings.TrimSpace(sourceReference.String) != "" {
		item.SourceReference = &sourceReference.String
	}
	if sourceType.Valid && sourceType.String != "" {
		item.SourceType = &sourceType.String
	}
	if sourceHref.Valid && sourceHref.String != "" {
		item.SourceHref = &sourceHref.String
	}
	var err error
	if len(beforeJSON) > 0 {
		item.Before, err = decodeMovementSnapshot(beforeJSON)
		if err != nil {
			return InventoryMovement{}, err
		}
	}
	if len(afterJSON) > 0 {
		item.After, err = decodeMovementSnapshot(afterJSON)
		if err != nil {
			return InventoryMovement{}, err
		}
	}
	switch {
	case item.Before == nil && item.After == nil:
		item.SnapshotState = "missing"
	case completeMovementSnapshot(item.Before) && completeMovementSnapshot(item.After):
		item.SnapshotState = "complete"
	default:
		item.SnapshotState = "partial"
	}
	return item, nil
}

func decodeMovementSnapshot(raw []byte) (*MovementSnapshot, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errors.New("invalid inventory movement snapshot")
	}
	var snapshot MovementSnapshot
	for key, target := range map[string]**int64{
		"on_hand": &snapshot.OnHand, "reserved": &snapshot.Reserved,
		"safety_buffer": &snapshot.SafetyBuffer, "available_to_sell": &snapshot.AvailableToSell,
	} {
		value, ok := fields[key]
		if !ok {
			continue
		}
		var number int64
		if err := json.Unmarshal(value, &number); err != nil || number < 0 {
			return nil, errors.New("invalid inventory movement snapshot value")
		}
		*target = &number
	}
	if snapshot.OnHand == nil && snapshot.Reserved == nil && snapshot.SafetyBuffer == nil && snapshot.AvailableToSell == nil {
		return nil, errors.New("empty inventory movement snapshot")
	}
	if completeMovementSnapshot(&snapshot) {
		encoded, _ := json.Marshal(snapshot)
		if _, err := outbox.DecodeSnapshot(encoded); err != nil {
			return nil, err
		}
	}
	return &snapshot, nil
}

func completeMovementSnapshot(snapshot *MovementSnapshot) bool {
	return snapshot != nil && snapshot.OnHand != nil && snapshot.Reserved != nil && snapshot.SafetyBuffer != nil && snapshot.AvailableToSell != nil
}

type MovementHandler struct {
	Reader  MovementReader
	Timeout time.Duration
}

func (h MovementHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	sku := chi.URLParam(r, "sku")
	if ValidateSKU(sku) != nil {
		fail(http.StatusBadRequest, "INVALID_SKU", "Use a canonical SKU of 1-64 uppercase letters, digits, dot, dash or underscore")
		return
	}
	if h.Reader == nil {
		fail(http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "Inventory movement history is unavailable")
		return
	}
	params := MovementParams{Limit: 20, Cursor: r.URL.Query().Get("cursor"), Kind: r.URL.Query().Get("kind"), OperationGroup: r.URL.Query().Get("operation_group")}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid inventory movement limit")
			return
		}
		params.Limit = limit
	}
	var err error
	if raw := r.URL.Query().Get("from"); raw != "" {
		var value time.Time
		value, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid movement start time")
			return
		}
		value = value.UTC()
		params.From = &value
	}
	if raw := r.URL.Query().Get("to"); raw != "" {
		var value time.Time
		value, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid movement end time")
			return
		}
		value = value.UTC()
		params.To = &value
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	page, err := h.Reader.ListForSKU(ctx, sku, params)
	switch {
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "SKU_NOT_FOUND", "Canonical SKU was not found")
	case errors.Is(err, ErrInvalidMovementCursor), errors.Is(err, ErrInvalidMovementFilter):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid movement cursor or filter")
	case err != nil:
		fail(http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "Inventory movement history is unavailable")
	default:
		_ = httpjson.Encode(w, page)
	}
}

const movementQuery = `
WITH movement_rows AS (
    SELECT e.event_id AS id, e.variant_id, e.sku, e.operation, e.source,
           e.before, e.after, NULLIF(e.version,0)::bigint AS version, e.correlation_id,
           e.occurred_at,
           ((e.after->>'on_hand')::bigint-(e.before->>'on_hand')::bigint) AS on_hand_delta,
           ((e.after->>'reserved')::bigint-(e.before->>'reserved')::bigint) AS reserved_delta,
           CASE WHEN e.after->>'on_hand' <> e.before->>'on_hand' THEN 'physical' ELSE 'reservation' END AS kind,
           COALESCE(NULLIF(ret_item.condition_note,''), ret.reason, adj.reason,
                    receipt_event.note, cancellation.reason) AS reason,
           COALESCE(adj_actor.email, receipt_event.actor_email, cancel_actor.email,
                    inspector.email, pos_actor.email) AS actor_email,
           COALESCE(receipt.receipt_number, order_row.reference) AS source_reference,
           CASE WHEN receipt.id IS NOT NULL THEN 'receipt'
                WHEN ret.id IS NOT NULL THEN 'return'
                WHEN order_row.id IS NOT NULL THEN 'order' END AS source_type,
           CASE WHEN receipt.id IS NOT NULL THEN '/receipts/'||receipt.id::text
                WHEN order_row.id IS NOT NULL THEN '/orders/'||order_row.id::text END AS source_href
    FROM sync_events e
    LEFT JOIN LATERAL (
        SELECT a.reason, a.actor_user_id
        FROM inventory_adjustments a
        WHERE e.source='adjust' AND a.variant_id=e.variant_id
          AND a.on_hand_before=(e.before->>'on_hand')::bigint
          AND a.on_hand_after=(e.after->>'on_hand')::bigint
        ORDER BY abs(extract(epoch FROM (a.created_at-e.occurred_at))), a.id DESC LIMIT 1
    ) adj ON true
    LEFT JOIN users adj_actor ON adj_actor.id=adj.actor_user_id
    LEFT JOIN receipts receipt ON receipt.id=e.correlation_id AND e.source='receiving'
    LEFT JOIN LATERAL (
        SELECT ev.note, ev.actor_email
        FROM receipt_event_items ei
        JOIN receipt_events ev ON ev.id=ei.event_id
        WHERE e.source='receiving' AND ev.receipt_id=e.correlation_id AND ei.variant_id=e.variant_id
          AND ei.on_hand_before=(e.before->>'on_hand')::bigint
          AND ei.on_hand_after=(e.after->>'on_hand')::bigint
        ORDER BY abs(extract(epoch FROM (ev.created_at-e.occurred_at))), ev.id DESC LIMIT 1
    ) receipt_event ON true
    LEFT JOIN reservations reservation_row ON reservation_row.id=e.correlation_id
    LEFT JOIN order_returns ret ON ret.id=e.correlation_id AND e.operation='restored'
    LEFT JOIN LATERAL (
        SELECT ri.condition_note
        FROM order_return_items ri
        JOIN order_items oi ON oi.id=ri.order_item_id
        WHERE ret.id IS NOT NULL AND ri.return_id=ret.id AND oi.variant_id=e.variant_id
        ORDER BY ri.id LIMIT 1
    ) ret_item ON true
    LEFT JOIN LATERAL (
        SELECT h.reason, h.actor_user_id
        FROM order_status_history h
        WHERE h.order_id=e.correlation_id AND h.to_status='cancelled'
          AND e.operation='restored'
        ORDER BY abs(extract(epoch FROM (h.changed_at-e.occurred_at))), h.id DESC LIMIT 1
    ) cancellation ON true
    LEFT JOIN users cancel_actor ON cancel_actor.id=cancellation.actor_user_id
    LEFT JOIN users inspector ON inspector.id=ret.inspected_by
    LEFT JOIN orders order_row ON order_row.id=CASE
        WHEN reservation_row.id IS NOT NULL THEN reservation_row.order_id
        WHEN ret.id IS NOT NULL THEN ret.order_id
        ELSE e.correlation_id END
    LEFT JOIN pos_payment_details pos_payment ON pos_payment.order_id=order_row.id
    LEFT JOIN users pos_actor ON pos_actor.id=pos_payment.actor_user_id
    WHERE (e.after->>'on_hand')::bigint <> (e.before->>'on_hand')::bigint
       OR (e.after->>'reserved')::bigint <> (e.before->>'reserved')::bigint

    UNION ALL
    SELECT ei.id, ei.variant_id, ei.sku, 'received'::text, 'receiving'::text,
           jsonb_build_object('on_hand',ei.on_hand_before), jsonb_build_object('on_hand',ei.on_hand_after),
           NULL::bigint, re.receipt_id, re.created_at, ei.accepted_quantity::bigint, 0::bigint,
           'physical'::text, NULLIF(re.note,''), NULLIF(re.actor_email,''), r.receipt_number,
           'receipt'::text, '/receipts/'||r.id::text
    FROM receipt_event_items ei
    JOIN receipt_events re ON re.id=ei.event_id
    JOIN receipts r ON r.id=re.receipt_id
    WHERE ei.accepted_quantity > 0
      AND NOT EXISTS (
          SELECT 1 FROM sync_events e
          WHERE e.source='receiving' AND e.operation='received' AND e.correlation_id=re.receipt_id
            AND e.variant_id=ei.variant_id
            AND e.before->>'on_hand'=ei.on_hand_before::text
            AND e.after->>'on_hand'=ei.on_hand_after::text
      )

    UNION ALL
    SELECT md5(r.id::text||':reserved')::uuid, r.variant_id, v.sku, 'reserved'::text, 'reservation'::text,
           NULL::jsonb, NULL::jsonb, NULL::bigint, r.order_id, r.created_at,
           0::bigint, r.quantity::bigint, 'reservation'::text, NULL::text, NULL::text,
           o.reference, CASE WHEN o.id IS NULL THEN NULL ELSE 'order' END,
           CASE WHEN o.id IS NULL THEN NULL ELSE '/orders/'||o.id::text END
    FROM reservations r
    JOIN product_variants v ON v.id=r.variant_id
    LEFT JOIN orders o ON o.id=r.order_id
    WHERE NOT EXISTS (
        SELECT 1 FROM sync_events e WHERE e.operation='reserved' AND e.correlation_id=r.order_id
          AND e.variant_id=r.variant_id
    )

    UNION ALL
    SELECT md5(r.id::text||':'||lower(r.status))::uuid, r.variant_id, v.sku,
           CASE r.status WHEN 'CONFIRMED' THEN 'sold' WHEN 'RELEASED' THEN 'released'
                WHEN 'CANCELLED' THEN 'cancelled' ELSE 'expired' END,
           'reservation'::text, NULL::jsonb, NULL::jsonb, NULL::bigint, r.order_id,
           CASE WHEN r.status='CONFIRMED' THEN r.confirmed_at ELSE r.updated_at END,
           CASE WHEN r.status='CONFIRMED' THEN -r.quantity::bigint ELSE 0::bigint END,
           -r.quantity::bigint,
           CASE WHEN r.status='CONFIRMED' THEN 'physical' ELSE 'reservation' END,
           NULL::text, NULL::text, o.reference, CASE WHEN o.id IS NULL THEN NULL ELSE 'order' END,
           CASE WHEN o.id IS NULL THEN NULL ELSE '/orders/'||o.id::text END
    FROM reservations r
    JOIN product_variants v ON v.id=r.variant_id
    LEFT JOIN orders o ON o.id=r.order_id
    WHERE r.status <> 'ACTIVE'
      AND NOT EXISTS (
          SELECT 1 FROM sync_events e
          WHERE e.variant_id=r.variant_id
            AND e.operation=CASE r.status WHEN 'CONFIRMED' THEN 'sold' WHEN 'RELEASED' THEN 'released'
                 WHEN 'CANCELLED' THEN 'cancelled' ELSE 'expired' END
            AND (e.correlation_id=r.id
                 OR (r.status='EXPIRED' AND e.source='sweeper' AND e.correlation_id IS NULL
                     AND abs(extract(epoch FROM (e.occurred_at-r.updated_at))) <= 2))
      )

    UNION ALL
    SELECT oi.id, oi.variant_id, oi.sku, 'sold'::text, 'orders'::text,
           NULL::jsonb, NULL::jsonb, NULL::bigint, oi.order_id, o.placed_at,
           -oi.quantity::bigint, NULL::bigint, 'physical'::text, NULL::text, actor.email,
           o.reference, 'order'::text, '/orders/'||o.id::text
    FROM order_items oi
    JOIN orders o ON o.id=oi.order_id
    LEFT JOIN pos_payment_details payment ON payment.order_id=o.id
    LEFT JOIN users actor ON actor.id=payment.actor_user_id
    WHERE NOT EXISTS (SELECT 1 FROM reservations r WHERE r.id=oi.reservation_id)
      AND NOT EXISTS (SELECT 1 FROM sync_events e WHERE e.variant_id=oi.variant_id
          AND e.operation='sold' AND e.correlation_id=oi.reservation_id)

    UNION ALL
    SELECT md5(oi.id::text||':cancel:'||h.id::text)::uuid, oi.variant_id, oi.sku,
           'restored'::text, 'orders'::text, NULL::jsonb, NULL::jsonb, NULL::bigint, oi.order_id,
           h.changed_at, oi.quantity::bigint, 0::bigint, 'physical'::text, h.reason,
           actor.email, o.reference, 'order'::text, '/orders/'||o.id::text
    FROM order_status_history h
    JOIN orders o ON o.id=h.order_id
    JOIN order_items oi ON oi.order_id=o.id
    LEFT JOIN users actor ON actor.id=h.actor_user_id
    WHERE h.to_status='cancelled'
      AND NOT EXISTS (SELECT 1 FROM sync_events e WHERE e.variant_id=oi.variant_id
          AND e.operation='restored' AND e.correlation_id=o.id)

    UNION ALL
    SELECT md5(ri.id::text||':return')::uuid, oi.variant_id, oi.sku,
           'restored'::text, 'orders'::text, NULL::jsonb, NULL::jsonb, NULL::bigint, ret.id,
           ret.inspected_at, ri.sellable_quantity::bigint, 0::bigint, 'physical'::text,
           COALESCE(NULLIF(ri.condition_note,''),NULLIF(ret.reason,'')), inspector.email,
           o.reference, 'return'::text, '/orders/'||o.id::text
    FROM order_return_items ri
    JOIN order_returns ret ON ret.id=ri.return_id AND ret.status='completed'
    JOIN order_items oi ON oi.id=ri.order_item_id
    JOIN orders o ON o.id=ret.order_id
    LEFT JOIN users inspector ON inspector.id=ret.inspected_by
    WHERE ri.sellable_quantity > 0
      AND NOT EXISTS (SELECT 1 FROM sync_events e WHERE e.variant_id=oi.variant_id
          AND e.operation='restored' AND e.correlation_id=ret.id)
)
SELECT id::text, variant_id::text, sku, operation, source, before, after, version,
       correlation_id::text, occurred_at, on_hand_delta, reserved_delta, kind,
       reason, actor_email, source_reference, source_type, source_href
FROM movement_rows
WHERE variant_id=$1::uuid
  AND ($4::text IS NULL OR kind=$4)
  AND ($5::timestamptz IS NULL OR occurred_at >= $5::timestamptz)
  AND ($6::timestamptz IS NULL OR occurred_at <= $6::timestamptz)
  AND (occurred_at,id) < ($2::timestamptz,$3::uuid)
  AND ($8::text IS NULL OR CASE $8
      WHEN 'receipt' THEN source_type='receipt'
      WHEN 'sale' THEN operation='sold'
      WHEN 'cancel_restore' THEN operation IN ('cancelled','released','expired') OR (operation='restored' AND source_type='order')
      WHEN 'return' THEN source_type='return'
      WHEN 'adjustment' THEN source='adjust' OR operation='adjusted'
      WHEN 'reservation' THEN kind='reservation'
      ELSE false END)
ORDER BY occurred_at DESC,id DESC
LIMIT $7`
