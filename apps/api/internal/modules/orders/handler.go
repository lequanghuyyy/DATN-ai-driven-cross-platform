package orders

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

type Commands interface {
	Create(context.Context, string, CreateRequest) (Order, error)
	Get(context.Context, string) (Order, error)
	List(context.Context, ListParams) (OrderList, error)
	Transition(context.Context, string, string, TransitionRequest) (Order, error)
}

type HistoryReader interface {
	History(context.Context, string) (OrderHistory, error)
}

type PaymentWriter interface {
	ConfirmPayment(context.Context, string, string, PaymentConfirmRequest) (Order, error)
}

type Exporter interface {
	Export(context.Context, ListParams, []string, io.Writer) error
}

type BulkWriter interface {
	BulkShip(context.Context, string, BulkShipRequest) (BulkShipResult, error)
}

type ReturnManager interface {
	Returns(context.Context, string) (ReturnsSummary, error)
	CreateReturn(context.Context, string, string, ReturnCreateRequest) (OrderReturn, error)
	ReceiveReturn(context.Context, string, string) (OrderReturn, error)
	InspectReturn(context.Context, string, string, ReturnInspectRequest) (OrderReturn, error)
	CloseReturn(context.Context, string, string, string, ReturnCloseRequest) (OrderReturn, error)
}

type ReturnReceiverWithQuantities interface {
	ReceiveReturnWithInput(context.Context, string, string, ReturnReceiveRequest) (OrderReturn, error)
}

type Handler struct {
	Service            Commands
	History            HistoryReader
	Payments           PaymentWriter
	Exporter           Exporter
	Bulk               BulkWriter
	Returns            ReturnManager
	OperationalRecords OperationalRecordManager
	Timeout            time.Duration
}

func (h Handler) ConfirmPayment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Supply one Idempotency-Key")
		return
	}
	var input PaymentConfirmRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"note": true, "transaction_reference": true, "confirm_received": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	if h.Payments == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Manual payment confirmation is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	order, err := h.Payments.ConfirmPayment(ctx, chi.URLParam(r, "orderId"), keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid order id or payment note")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "Order was not found")
	case errors.Is(err, ErrStateConflict):
		httpjson.WriteError(w, 409, "STATE_CONFLICT", "Payment is already recorded or the order is cancelled")
	case errors.Is(err, ErrIdempotencyConflict):
		httpjson.WriteError(w, 409, "IDEMPOTENCY_CONFLICT", "This key was used with a different payment confirmation")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Payment could not be recorded; retry only with the same key")
	default:
		_ = httpjson.Encode(w, order)
	}
}

func (h Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	if h.Exporter == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order export is unavailable")
		return
	}
	page, err := listParams(r)
	if err != nil {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid export filters")
		return
	}
	page.Cursor = "" // Export always covers the complete filtered result set.
	ids := r.URL.Query()["ids"]
	if len(ids) > 500 {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "At most 500 selected orders can be exported at once")
		return
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !validUUID(id) {
			httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Selected order IDs must be UUIDs")
			return
		}
		id = strings.ToLower(id)
		if seen[id] {
			httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Selected order IDs must not repeat")
			return
		}
		seen[id] = true
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=orders.csv")
	w.Header().Set("Cache-Control", "no-store")
	tracked := &exportResponseWriter{ResponseWriter: w}
	if err := h.Exporter.Export(r.Context(), page, ids, tracked); err != nil && !tracked.wrote {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order export could not be read")
		return
	}
}

type exportResponseWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *exportResponseWriter) WriteHeader(status int) {
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}
func (w *exportResponseWriter) Write(data []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(data)
}

func (h Handler) BulkShip(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Supply one Idempotency-Key")
		return
	}
	var input BulkShipRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"order_ids": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	if h.Bulk == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Bulk fulfillment is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Bulk.BulkShip(ctx, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Provide 1-50 distinct order UUIDs")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "One or more selected orders were not found")
	case errors.Is(err, ErrStateConflict):
		httpjson.WriteError(w, 409, "STATE_CONFLICT", "Every selected order must still be packed; no order was changed")
	case errors.Is(err, ErrIdempotencyConflict):
		httpjson.WriteError(w, 409, "IDEMPOTENCY_CONFLICT", "This key was used with a different batch")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Bulk transition failed; retry only with the same key")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) ListReturns(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.Returns == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order returns are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Returns.Returns(ctx, chi.URLParam(r, "orderId"))
	writeReturnResult(w, result, err)
}
func (h Handler) CreateReturn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	var input ReturnCreateRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"reason": true, "items": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	if h.Returns == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order returns are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	ret, err := h.Returns.CreateReturn(ctx, chi.URLParam(r, "orderId"), key, input)
	if err != nil {
		writeReturnResult(w, ret, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = httpjson.Encode(w, ret)
}
func (h Handler) ReceiveReturn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	if h.Returns == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order returns are unavailable")
		return
	}
	var input ReturnReceiveRequest
	hasBody := r.ContentLength != 0
	if hasBody {
		if !httpjson.Object(w, r, &input, map[string]bool{"items": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
			return
		}
		input.Explicit = true
	}
	ctx, cancel := h.context(r)
	defer cancel()
	var ret OrderReturn
	var err error
	if hasBody {
		receiver, ok := h.Returns.(ReturnReceiverWithQuantities)
		if !ok {
			httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Return quantity intake is unavailable")
			return
		}
		ret, err = receiver.ReceiveReturnWithInput(ctx, chi.URLParam(r, "returnId"), key, input)
	} else {
		ret, err = h.Returns.ReceiveReturn(ctx, chi.URLParam(r, "returnId"), key)
	}
	writeReturnResult(w, ret, err)
}
func (h Handler) InspectReturn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	var input ReturnInspectRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"items": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	if h.Returns == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order returns are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	ret, err := h.Returns.InspectReturn(ctx, chi.URLParam(r, "returnId"), key, input)
	writeReturnResult(w, ret, err)
}

func (h Handler) CancelReturn(w http.ResponseWriter, r *http.Request) {
	h.closeReturn(w, r, "cancelled")
}
func (h Handler) RejectReturn(w http.ResponseWriter, r *http.Request) {
	h.closeReturn(w, r, "rejected")
}
func (h Handler) closeReturn(w http.ResponseWriter, r *http.Request, target string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	var input ReturnCloseRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"reason": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	if h.Returns == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order returns are unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	ret, err := h.Returns.CloseReturn(ctx, chi.URLParam(r, "returnId"), key, target, input)
	writeReturnResult(w, ret, err)
}
func idempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Supply one Idempotency-Key")
		return "", false
	}
	return keys[0], true
}
func writeReturnResult(w http.ResponseWriter, value any, err error) {
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid return data or quantity")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "Order or return was not found")
	case errors.Is(err, ErrStateConflict):
		httpjson.WriteError(w, 409, "STATE_CONFLICT", "Return is not eligible in its current state or exceeds the remaining quantity")
	case errors.Is(err, ErrIdempotencyConflict):
		httpjson.WriteError(w, 409, "IDEMPOTENCY_CONFLICT", "This key was used with a different return request")
	case errors.Is(err, inventory.ErrInconsistent):
		httpjson.WriteError(w, 503, "INVENTORY_INCONSISTENT", "Inventory needs reconciliation")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Return operation could not be completed")
	default:
		_ = httpjson.Encode(w, value)
	}
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input CreateRequest
	allowed := map[string]bool{
		"reference": true, "external_id": true, "channel_code": true,
		"customer_name": true, "customer_phone": true, "customer_email": true,
		"recipient_name": true, "recipient_phone": true, "delivery_address": true,
		"delivery_note": true, "delivery_method": true, "lines": true,
		"discount_minor": true, "discount_reason": true,
		"payment_method": true, "cash_received_minor": true,
	}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if h.Service == nil {
		fail(503, "ORDERS_UNAVAILABLE", "Order writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	order, err := h.Service.Create(ctx, keys[0], input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Invalid reference, channel or line list")
	case errors.Is(err, inventory.ErrInvalidSKU):
		fail(400, "VALIDATION_ERROR", "Invalid canonical SKU in lines")
	case errors.Is(err, inventory.ErrNotFound):
		fail(404, "SKU_NOT_FOUND", "A canonical SKU in this order was not found")
	case errors.Is(err, reservations.ErrInsufficientStock):
		fail(409, "INSUFFICIENT_STOCK", "Available stock is insufficient for one or more lines")
	case errors.Is(err, posquota.ErrQuotaExceeded):
		fail(409, "POS_QUOTA_INSUFFICIENT", "POS quota is insufficient for one or more lines")
	case errors.Is(err, posquota.ErrTransitionPending):
		fail(409, "POS_ALLOCATION_TRANSITIONING", "POS allocation is changing; wait for remote inventory verification")
	case errors.Is(err, posquota.ErrOnlineBudgetConflict), errors.Is(err, posquota.ErrRemoteNotObserved),
		errors.Is(err, posquota.ErrCoreQuotaExceeded), errors.Is(err, posquota.ErrRevisionConflict), errors.Is(err, posquota.ErrNotFound):
		fail(409, "POS_ALLOCATION_NOT_READY", "POS allocation is not safe to use yet; reconcile the inventory allocation")
	case errors.Is(err, posquota.ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "POS allocation state needs reconciliation")
	case errors.Is(err, ErrStateConflict):
		fail(409, "STATE_CONFLICT", "A line is inactive or has no price")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different order")
	case errors.Is(err, ErrDuplicateReference):
		fail(409, "DUPLICATE_REFERENCE", "That reference is already on another order; mint a new one")
	case errors.Is(err, inventory.ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		fail(503, "ORDERS_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = httpjson.Encode(w, order)
	}
}

func (h Handler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Service == nil {
		fail(503, "ORDERS_UNAVAILABLE", "Order storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	order, err := h.Service.Get(ctx, chi.URLParam(r, "orderId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Order id must be a UUID")
	case errors.Is(err, ErrNotFound):
		fail(404, "ORDER_NOT_FOUND", "Order was not found")
	case errors.Is(err, inventory.ErrInconsistent):
		fail(503, "ORDERS_INCONSISTENT", "Order state needs reconciliation")
	case err != nil:
		fail(503, "ORDERS_UNAVAILABLE", "Order storage is unavailable")
	default:
		_ = httpjson.Encode(w, order)
	}
}

// ReadHistory exposes only persisted lifecycle events. It does not infer missing steps from
// the current order status, and it does not invent actors for rows written before actors were
// captured.
func (h Handler) ReadHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.History == nil {
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order history is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	history, err := h.History.History(ctx, chi.URLParam(r, "orderId"))
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Order id must be a UUID")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, 404, "ORDER_NOT_FOUND", "Order was not found")
	case err != nil:
		httpjson.WriteError(w, 503, "ORDERS_UNAVAILABLE", "Order history is unavailable")
	default:
		_ = httpjson.Encode(w, history)
	}
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Service == nil {
		fail(503, "ORDERS_UNAVAILABLE", "Order storage is unavailable")
		return
	}
	page, err := listParams(r)
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid status, channel, limit or cursor")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	list, err := h.Service.List(ctx, page)
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		fail(400, "VALIDATION_ERROR", "Invalid status, channel, limit or cursor")
	case errors.Is(err, inventory.ErrInconsistent):
		fail(503, "ORDERS_INCONSISTENT", "Order state needs reconciliation")
	case err != nil:
		fail(503, "ORDERS_UNAVAILABLE", "Order storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

// Update moves an order along its lifecycle.
//
// The Idempotency-Key is required, not optional, for the same reason Create requires one: a
// cancellation puts real stock back on the shelf, and a retried request that applied it
// twice would invent inventory. It carries the ORDER id in its fingerprint, so the same key
// cannot be replayed against a different order.
func (h Handler) Update(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		fail(400, "VALIDATION_ERROR", "Supply one Idempotency-Key of 1-128 letters, digits, dot, dash, colon or underscore")
		return
	}
	var input TransitionRequest
	allowed := map[string]bool{"status": true, "reason": true}
	if !httpjson.Object(w, r, &input, allowed, func(status int, code, message string) {
		httpjson.WriteError(w, status, code, message)
	}) {
		return
	}
	if h.Service == nil {
		fail(503, "ORDERS_UNAVAILABLE", "Order writes are not enabled")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	order, err := h.Service.Transition(ctx, chi.URLParam(r, "orderId"), keys[0], input)
	var mErr MarketplaceCancellationError
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Order id must be a UUID; status must be one of confirmed, packed, shipped, delivered or cancelled, and cancelling requires a reason")
	case errors.Is(err, ErrNotFound):
		fail(404, "ORDER_NOT_FOUND", "Order was not found")
	case errors.As(err, &mErr):
		fail(409, "MARKETPLACE_CANCELLATION_BLOCKED", mErr.Error())
	case errors.Is(err, ErrStateConflict):
		fail(409, "STATE_CONFLICT", "This order cannot move to that status from where it is now")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different order or status")
	case errors.Is(err, inventory.ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		fail(503, "ORDERS_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = httpjson.Encode(w, order)
	}
}

func (h Handler) context(r *http.Request) (context.Context, func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

// listParams reads the query string. An unparseable limit is a client error, not a
// silently-applied default — a caller asking for 1000 rows and receiving 25 would
// conclude there are only 25 orders.
func listParams(r *http.Request) (ListParams, error) {
	query := r.URL.Query()
	page := ListParams{
		Status: query.Get("status"), Channel: query.Get("channel"), Cursor: query.Get("cursor"),
		Fulfillment: query.Get("fulfillment_status"), Query: strings.TrimSpace(query.Get("q")),
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return page, ErrValidation
		}
		page.Limit = limit
	}
	if page.Status != "" && !orderStatusPattern.MatchString(page.Status) {
		return page, ErrValidation
	}
	if page.Channel != "" && !channelPattern.MatchString(page.Channel) {
		return page, ErrValidation
	}
	if page.Fulfillment != "" && !fulfillmentStatusPattern.MatchString(page.Fulfillment) {
		return page, ErrValidation
	}
	if len(page.Query) > 256 {
		return page, ErrValidation
	}
	if raw := query.Get("placed_from"); raw != "" {
		parsed, err := parseOrderDate(raw)
		if err != nil {
			return page, ErrValidation
		}
		page.PlacedFrom = &parsed
	}
	if raw := query.Get("placed_to"); raw != "" {
		parsed, err := parseOrderDate(raw)
		if err != nil {
			return page, ErrValidation
		}
		page.PlacedTo = &parsed
	}
	if page.PlacedFrom != nil && page.PlacedTo != nil && !page.PlacedFrom.Before(*page.PlacedTo) {
		return page, ErrValidation
	}
	return page, nil
}

// Date-only values are UTC calendar dates. Timestamps must include their timezone, so a
// boundary never inherits the server machine's local zone. placed_to is an exclusive bound.
func parseOrderDate(value string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed.UTC(), nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, ErrValidation
	}
	return parsed.UTC(), nil
}
