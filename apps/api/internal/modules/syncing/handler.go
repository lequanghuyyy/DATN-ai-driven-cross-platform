package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// Reader is the Sync Center's whole surface: the event log, the job log and the measurement.
type Reader interface {
	List(context.Context, ListParams) (EventList, error)
	Get(context.Context, string) (Event, error)
	Jobs(context.Context, ListParams) (JobList, error)
	Metrics(context.Context, string) (Metrics, error)
}

type Retryer interface {
	RequestRetry(context.Context, string, string, string, string, string) (RetryRequest, error)
}

type HistoryReader interface {
	RetryHistory(context.Context, string) ([]RetryHistoryEntry, error)
}

type InventoryReconciler interface {
	ReconcileListing(context.Context, string, string) (ReconciliationResult, error)
}

type InventoryResyncer interface {
	RequestInventoryResync(context.Context, string, string, string, string, ...ResyncExpectation) (InventoryResyncRequest, error)
	ProductInventory(context.Context, string, string) ([]ProductInventoryRow, error)
}

type AllocationPreviewer interface {
	PreviewAllocation(context.Context, AllocationPreviewRequest) (AllocationPlanPreview, error)
}

type AllocationExecutor interface {
	StartAllocation(context.Context, string) (AllocationExecution, error)
	GetAllocationExecution(context.Context, string) (AllocationExecution, error)
}

func (h Handler) ProductInventory(w http.ResponseWriter, r *http.Request) {
	if h.InventoryWriter == nil {
		httpjson.WriteError(w, 503, "INVENTORY_RESYNC_UNAVAILABLE", "Inventory is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	items, err := h.InventoryWriter.ProductInventory(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "productId"))
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, 400, "VALIDATION_ERROR", "Invalid channel or product identity")
	case err != nil:
		httpjson.WriteError(w, 503, "INVENTORY_UNAVAILABLE", "Product inventory is unavailable")
	default:
		_ = httpjson.Encode(w, map[string]any{"items": items})
	}
}

type Handler struct {
	Reader          Reader
	Retryer         Retryer
	History         HistoryReader
	Inventory       InventoryReconciler
	InventoryWriter InventoryResyncer
	Allocation      AllocationPreviewer
	AllocationRun   AllocationExecutor
	Hub             *Hub
	Timeout         time.Duration
}

func (h Handler) StartAllocation(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.AllocationRun == nil {
		fail(http.StatusServiceUnavailable, "ALLOCATION_EXECUTION_UNAVAILABLE", "Allocation execution is unavailable")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		fail(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication is required")
		return
	}
	if principal.Role != auth.RoleAdmin {
		fail(http.StatusForbidden, "FORBIDDEN", "Only administrators can execute an allocation plan")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.AllocationRun.StartAllocation(ctx, chi.URLParam(r, "planId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Allocation plan id is invalid")
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "ALLOCATION_PLAN_NOT_FOUND", "Allocation plan was not found")
	case errors.Is(err, ErrAllocationPlanBlocked):
		fail(http.StatusConflict, "ALLOCATION_PLAN_BLOCKED", "The allocation plan has unresolved prerequisites")
	case errors.Is(err, ErrAllocationPlanConflict):
		fail(http.StatusConflict, "ALLOCATION_PLAN_STALE", "The allocation plan is stale or no longer executable")
	case err != nil:
		fail(http.StatusServiceUnavailable, "ALLOCATION_EXECUTION_FAILED", "The allocation plan could not be queued")
	default:
		w.WriteHeader(http.StatusAccepted)
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) ReadAllocationExecution(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.AllocationRun == nil {
		fail(http.StatusServiceUnavailable, "ALLOCATION_EXECUTION_UNAVAILABLE", "Allocation execution is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.AllocationRun.GetAllocationExecution(ctx, chi.URLParam(r, "planId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Allocation plan id is invalid")
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "ALLOCATION_PLAN_NOT_FOUND", "Allocation plan was not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "ALLOCATION_EXECUTION_UNAVAILABLE", "Allocation execution state is unavailable")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) PreviewAllocation(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Allocation == nil {
		fail(http.StatusServiceUnavailable, "ALLOCATION_PREVIEW_UNAVAILABLE", "Allocation preview is unavailable")
		return
	}
	var request AllocationPreviewRequest
	if !httpjson.Object(w, r, &request, map[string]bool{
		"variant_id": true, "listing_ids": true, "weights": true, "stock_mode": true, "pos_revision": true,
		"desired_pos_mode": true, "desired_pos_quota": true, "adjustment": true,
	}, fail) {
		return
	}
	if request.DesiredPOSMode != nil || request.DesiredPOSQuota != nil {
		principal, ok := auth.PrincipalFromContext(r.Context())
		if !ok || principal.Role != auth.RoleAdmin {
			fail(http.StatusForbidden, "FORBIDDEN", "Only administrators can change a POS quota")
			return
		}
		request.ActorUserID = principal.User.ID
	}
	request.Interactive = true
	// A preview independently reads every selected channel before opening its DB transaction.
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	plan, err := h.Allocation.PreviewAllocation(ctx, request)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Provide a valid variant, listing set, and allocation policy")
	case errors.Is(err, posquota.ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Provide a valid POS mode, quota, and revision")
	case errors.Is(err, posquota.ErrRevisionConflict):
		fail(http.StatusConflict, "POS_ALLOCATION_STALE", "The POS quota changed; refresh the allocation preview")
	case errors.Is(err, ErrAllocationPlanConflict):
		fail(http.StatusConflict, "PLAN_STALE", "Inventory allocation changed; refresh before adjusting")
	case errors.Is(err, posquota.ErrNotFound):
		fail(http.StatusNotFound, "POS_ALLOCATION_NOT_FOUND", "The POS allocation was not found for this variant")
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "ALLOCATION_INPUT_NOT_FOUND", "The Core variant or one of its listings was not found")
	case err != nil:
		fail(http.StatusServiceUnavailable, "ALLOCATION_PREVIEW_FAILED", "Allocation preview could not be saved")
	default:
		_ = httpjson.Encode(w, plan)
	}
}

func (h Handler) ReconcileListing(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Inventory == nil {
		fail(http.StatusServiceUnavailable, "INVENTORY_RECONCILIATION_UNAVAILABLE", "Read-only inventory reconciliation is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Inventory.ReconcileListing(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "listingId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Channel or listing identity is invalid")
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "LISTING_NOT_FOUND", "Channel listing was not found")
	case errors.Is(err, ErrUnavailable):
		fail(http.StatusServiceUnavailable, "INVENTORY_RECONCILIATION_UNAVAILABLE", "A remote inventory reader is not available for this channel")
	case err != nil:
		fail(http.StatusServiceUnavailable, "INVENTORY_RECONCILIATION_FAILED", "Inventory could not be reconciled")
	default:
		_ = httpjson.Encode(w, result)
	}
}

// RequestInventoryResync accepts an explicit, idempotent write request. The service only
// commits an event and a queued job; the existing inventory dispatcher performs the write and
// records its independent read-back.
func (h Handler) RequestInventoryResync(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.InventoryWriter == nil {
		fail(http.StatusServiceUnavailable, "INVENTORY_RESYNC_UNAVAILABLE", "Inventory resync is not available for this channel")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		fail(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication is required")
		return
	}
	if principal.Role != auth.RoleAdmin {
		fail(http.StatusForbidden, "FORBIDDEN", "Only administrators can request inventory resync")
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) == 0 || len(key) > 128 || !idempotencyKeyPattern.MatchString(key) {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "A valid Idempotency-Key is required")
		return
	}
	var expected []ResyncExpectation
	quantityHeader, versionHeader := r.Header.Get("X-Preview-Quantity"), r.Header.Get("X-Preview-Version")
	if quantityHeader != "" || versionHeader != "" {
		quantity, quantityErr := strconv.ParseInt(quantityHeader, 10, 64)
		version, versionErr := strconv.ParseInt(versionHeader, 10, 64)
		if quantityErr != nil || versionErr != nil || quantity < 0 || version < 1 {
			fail(http.StatusBadRequest, "VALIDATION_ERROR", "A valid preview quantity and Core version are required")
			return
		}
		expected = append(expected, ResyncExpectation{Quantity: quantity, CoreVersion: version})
	}
	ctx, cancel := h.context(r)
	defer cancel()
	request, err := h.InventoryWriter.RequestInventoryResync(ctx, chi.URLParam(r, "channelId"),
		chi.URLParam(r, "listingId"), key, principal.User.ID, expected...)
	switch {
	case errors.Is(err, ErrValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid channel, listing, actor or idempotency key")
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "LISTING_NOT_FOUND", "A verified active listing was not found for this channel")
	case errors.Is(err, ErrResyncConflict):
		fail(http.StatusConflict, "INVENTORY_RESYNC_CONFLICT", "The listing is disconnected, stale, or already has a resync in progress")
	case errors.Is(err, ErrResyncUnavailable):
		fail(http.StatusServiceUnavailable, "INVENTORY_RESYNC_UNAVAILABLE", "Inventory writes are disabled or the connector is unavailable")
	case err != nil:
		fail(http.StatusServiceUnavailable, "INVENTORY_RESYNC_UNAVAILABLE", "Could not queue inventory resync")
	default:
		w.WriteHeader(http.StatusAccepted)
		_ = httpjson.Encode(w, request)
	}
}

func (h Handler) RetryHistory(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.History == nil {
		fail(503, "SYNC_UNAVAILABLE", "Sync retry history is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	items, err := h.History.RetryHistory(ctx, chi.URLParam(r, "eventId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Event id must be a UUID")
	case errors.Is(err, ErrNotFound):
		fail(404, "SYNC_EVENT_NOT_FOUND", "Sync event was not found")
	case err != nil:
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
	default:
		_ = httpjson.Encode(w, map[string]any{"attempts": items})
	}
}

type retryInput struct {
	Reason string `json:"reason"`
}

// Retry accepts an operator request to redeliver the already committed outbox snapshot.
// The route is admin-only and CSRF protected by transport middleware; the handler still
// requires an authenticated principal and a request idempotency key.
func (h Handler) Retry(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Retryer == nil {
		fail(503, "SYNC_UNAVAILABLE", "Sync retry is unavailable")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		fail(401, "UNAUTHENTICATED", "Authentication is required")
		return
	}
	if principal.Role != auth.RoleAdmin {
		fail(403, "FORBIDDEN", "Only administrators can retry sync delivery")
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) == 0 || len(key) > 128 || !idempotencyKeyPattern.MatchString(key) {
		fail(400, "VALIDATION_ERROR", "A valid Idempotency-Key is required")
		return
	}
	var input retryInput
	if !httpjson.Object(w, r, &input, map[string]bool{"reason": true}, func(status int, code, message string) { fail(status, code, message) }) {
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	request, err := h.Retryer.RequestRetry(ctx, chi.URLParam(r, "eventId"), key,
		principal.User.ID, input.Reason, r.Header.Get("X-Request-ID"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Invalid event, retry key or reason")
	case errors.Is(err, ErrNotFound):
		fail(404, "SYNC_EVENT_NOT_FOUND", "Sync event was not found")
	case errors.Is(err, ErrRetryConflict):
		fail(409, "SYNC_RETRY_CONFLICT", "This event is not retryable in its current state")
	case err != nil:
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
	default:
		w.WriteHeader(http.StatusAccepted)
		_ = httpjson.Encode(w, request)
	}
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
		return
	}
	page, err := listParams(r)
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid state, channel, limit or cursor")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	list, err := h.Reader.List(ctx, page)
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		fail(400, "VALIDATION_ERROR", "Invalid state, channel, limit or cursor")
	case errors.Is(err, ErrInconsistent):
		// A damaged history row is the server's problem, not a bad request, and it must read
		// the same here as on the single-event route.
		fail(503, "SYNC_INCONSISTENT", "Sync history needs reconciliation")
	case err != nil:
		// Never return the DB driver error, SQL, or connection string to the client.
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

func (h Handler) Read(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	event, err := h.Reader.Get(ctx, chi.URLParam(r, "eventId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Event id must be a UUID")
	case errors.Is(err, ErrNotFound):
		fail(404, "SYNC_EVENT_NOT_FOUND", "Sync event was not found")
	case errors.Is(err, ErrInconsistent):
		fail(503, "SYNC_INCONSISTENT", "Sync history needs reconciliation")
	case err != nil:
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
	default:
		_ = httpjson.Encode(w, event)
	}
}

func (h Handler) Jobs(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
		return
	}
	page, err := listParams(r)
	if err == nil {
		page.State = r.URL.Query().Get("status")
	}
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid status, channel, limit or cursor")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	list, err := h.Reader.Jobs(ctx, page)
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		fail(400, "VALIDATION_ERROR", "Invalid status, channel, limit or cursor")
	case err != nil:
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

// Metrics is the number a reconciliation report quotes. It is a separate route rather than a
// field on the list because a Sync Center that computed latency from the page it happens to
// be holding would report the latency of whatever it was displaying, not of the system.
func (h Handler) Metrics(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	metrics, err := h.Reader.Metrics(ctx, r.URL.Query().Get("channel_id"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Channel id must be a UUID")
	case err != nil:
		fail(503, "SYNC_UNAVAILABLE", "Sync storage is unavailable")
	default:
		_ = httpjson.Encode(w, metrics)
	}
}

// Stream is the SSE endpoint. It pushes committed events, which is what makes the Sync Center
// update without polling.
//
// The snapshot-then-stream order is deliberate. A client that connects and receives only new
// events would miss everything that happened while it was disconnected, and a client that
// receives only a snapshot would never learn about anything. So the first frame is always the
// current state and later frames are deltas.
//
// Every drop is announced. A client whose buffer overflowed is told it dropped frames rather
// than being handed a gap it cannot see, because "the Sync Center looks complete" and "the
// Sync Center is missing three events" are indistinguishable otherwise.
func (h Handler) Stream(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Hub == nil {
		fail(503, "SYNC_STREAM_UNAVAILABLE", "Event stream is not enabled")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(503, "SYNC_STREAM_UNAVAILABLE", "Event stream is not supported by this connection")
		return
	}
	// The server sets a 15s WriteTimeout for every route, which is right for a request that
	// answers once and wrong for a stream that is supposed to stay open: the write would fail
	// mid-stream and the client would see a truncated response with no error. Clearing the
	// deadline for THIS connection is the supported way to say so.
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Time{}); err != nil {
		fail(503, "SYNC_STREAM_UNAVAILABLE", "This connection cannot hold a stream open")
		return
	}
	sub, admitted := h.Hub.TrySubscribe()
	if !admitted {
		w.Header().Set("Retry-After", "30")
		fail(503, "SYNC_STREAM_FULL", "Too many open event streams; retry shortly")
		return
	}
	defer h.Hub.Unsubscribe(sub)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	// Proxies that buffer would defeat the point of a stream, and Nginx buffers text/event-stream
	// by default. The header is the documented way to turn that off.
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	flusher.Flush()

	// Clearing the connection-wide deadline is necessary but not sufficient: one stalled
	// client must not pin this goroutine forever on a single Write. Every frame gets its own
	// bounded deadline, and the next frame extends it again.
	const writeTimeout = 10 * time.Second
	beginWrite := func() bool {
		return controller.SetWriteDeadline(time.Now().Add(writeTimeout)) == nil
	}

	if !beginWrite() {
		return
	}
	fmtFrame(w, "ready", map[string]any{"at": time.Now().UTC().Format(time.RFC3339Nano)})
	flusher.Flush()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			// A comment frame is the keep-alive. Without it an idle stream is indistinguishable
			// from a dead one to every proxy and load balancer in between.
			if !beginWrite() {
				return
			}
			if _, err := w.Write([]byte(": keep-alive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case frame, open := <-sub:
			if !open || !beginWrite() {
				return
			}
			switch frame.Kind {
			case FrameDropped:
				fmtFrame(w, "dropped", map[string]any{"count": frame.Count})
			case FrameChange:
				fmtFrame(w, "change", frame.Change)
			default:
				fmtFrame(w, "event", frame.Event)
			}
			flusher.Flush()
		}
	}
}

func fmtFrame(w http.ResponseWriter, name string, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = w.Write([]byte("event: " + name + "\ndata: " + string(body) + "\n\n"))
}

func (h Handler) context(r *http.Request) (ctx context.Context, cancel func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

func listParams(r *http.Request) (ListParams, error) {
	query := r.URL.Query()
	page := ListParams{
		Cursor:    query.Get("cursor"),
		State:     query.Get("state"),
		ChannelID: query.Get("channel_id"),
	}
	if raw := query.Get("errors_only"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return page, ErrValidation
		}
		page.ErrorsOnly = value
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return page, ErrValidation
		}
		page.Limit = limit
	}
	return page, nil
}

// FrameKind distinguishes a delivered event from a committed change and from a notification
// that frames were lost.
type FrameKind int

const (
	FrameEvent FrameKind = iota
	FrameDropped
	// FrameChange announces a change that is already committed but has not necessarily been
	// delivered to a channel. Reading pages use it to re-read their snapshot; the Sync Center
	// still waits for FrameEvent before claiming a delivery happened.
	FrameChange
)

type Frame struct {
	Kind   FrameKind
	Event  Event
	Change Change
	Count  int
}

// Change is the deliberately small payload behind a "re-read this" notification. It is not a
// substitute for the API row: it names the domains and, when known, the entity so a page can
// ignore a change to a different SKU or order instead of refetching everything.
type Change struct {
	Entity    string   `json:"entity"`
	Domains   []string `json:"domains"`
	SKU       string   `json:"sku,omitempty"`
	VariantID string   `json:"variant_id,omitempty"`
	OrderID   string   `json:"order_id,omitempty"`
	EventID   string   `json:"event_id,omitempty"`
	Operation string   `json:"operation,omitempty"`
	Version   int64    `json:"version,omitempty"`
	At        string   `json:"at"`
}

// Hub fans committed events out to connected Sync Centers.
//
// It is in-memory and deliberately lossy-with-notification rather than durable: the events
// themselves are durable in sync_events, so the worst a slow client can suffer is that it is
// told to re-read rather than that it is quietly given a hole. A durable hub would be a second
// source of truth about what a client has seen, which is exactly the kind of state this
// project has been careful not to invent.
type Hub struct {
	mu                 sync.Mutex
	next               uint64
	subs               map[uint64]chan Frame
	dropped            map[uint64]int
	connectionsTotal   uint64
	droppedFramesTotal uint64
	// Buffer is how many frames one slow client may fall behind before it is told to
	// re-read. Deep enough for a burst of a day's events, shallow enough that the goroutine
	// feeding it cannot grow without bound.
	Buffer int
	// MaxSubscribers caps open streams. Each one holds a goroutine and a Buffer-frame channel,
	// so an unbounded number of connections was an unbounded amount of memory.
	MaxSubscribers int
}

const defaultMaxSubscribers = 200

func NewHub() *Hub {
	return &Hub{subs: map[uint64]chan Frame{}, dropped: map[uint64]int{}, Buffer: 256, MaxSubscribers: defaultMaxSubscribers}
}

// TrySubscribe is Subscribe that refuses once MaxSubscribers streams are open.
func (h *Hub) TrySubscribe() (<-chan Frame, bool) {
	h.mu.Lock()
	limit := h.MaxSubscribers
	if limit <= 0 {
		limit = defaultMaxSubscribers
	}
	full := len(h.subs) >= limit
	h.mu.Unlock()
	if full {
		return nil, false
	}
	return h.Subscribe(), true
}

func (h *Hub) Subscribe() <-chan Frame {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	id := h.next
	h.connectionsTotal++
	ch := make(chan Frame, h.Buffer)
	h.subs[id] = ch
	return ch
}

func (h *Hub) Unsubscribe(ch <-chan Frame) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, candidate := range h.subs {
		if (<-chan Frame)(candidate) == ch {
			delete(h.subs, id)
			delete(h.dropped, id)
			close(candidate)
			return
		}
	}
}

// Publish hands an event to every connected client.
//
// A subscriber whose buffer is full is NOT blocked on and then dropped silently: it gets a
// FrameDropped marker queued the moment there is room, so its next read is a full re-read
// rather than a plausible-looking gap.
func (h *Hub) Publish(event Event) {
	h.publishFrame(Frame{Kind: FrameEvent, Event: event})
}

// PublishChange tells connected readers that committed data changed. It is separate from
// Publish because a change is not a delivery: the same Sync Center must still show the event as
// pending until the dispatcher says a channel acknowledged it.
func (h *Hub) PublishChange(change Change) {
	h.publishFrame(Frame{Kind: FrameChange, Change: change})
}

func (h *Hub) publishFrame(frame Frame) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, ch := range h.subs {
		// A pending drop is more important than the newest frame: the marker tells the reader
		// to re-read everything it missed. Sending the new frame first and clearing the count
		// would make the gap look complete.
		if missed := h.dropped[id]; missed > 0 {
			missed++ // the current frame is also replaced by this resync marker
			h.droppedFramesTotal++
			select {
			case ch <- Frame{Kind: FrameDropped, Count: missed}:
				delete(h.dropped, id)
			default:
				h.dropped[id] = missed
			}
			continue
		}
		select {
		case ch <- frame:
		default:
			h.dropped[id] = 1
			h.droppedFramesTotal++
			select {
			case ch <- Frame{Kind: FrameDropped, Count: 1}:
				delete(h.dropped, id)
			default:
			}
		}
	}
}

// Subscribers is the live connection count for operational health and lifecycle checks.
func (h *Hub) Subscribers() int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// ConnectionStats reports monotonic stream-open and dropped-frame totals without exposing
// payloads or authentication details.
func (h *Hub) ConnectionStats() (opened, dropped uint64) {
	if h == nil {
		return 0, 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connectionsTotal, h.droppedFramesTotal
}
