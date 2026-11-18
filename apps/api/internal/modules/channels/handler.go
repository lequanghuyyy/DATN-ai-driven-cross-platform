package channels

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// Reader is the whole surface. There is no Writer, and that is a decision rather than an
// omission: creating a channel and importing a listing are integration tasks that belong to
// the adapter work with the sandbox credentials, not to a route this API exposes today.
type Reader interface {
	List(context.Context, ListParams) (ChannelList, error)
	Get(context.Context, string) (Channel, error)
	Mappings(context.Context, string, ListParams) (MappingList, error)
	Products(context.Context, string, ProductParams) (ProductPage, error)
	OrderIngestion(context.Context, string, OrderIngestionParams) (OrderIngestionPage, error)
	Activity(context.Context, string, ActivityParams) (ActivityPage, error)
	ActivityDetail(context.Context, string, string) (Activity, error)
	Settings(context.Context, string) (ConnectorSettings, error)
}

type OrderPoller interface {
	PollChannel(context.Context, string) (int, error)
}

type Handler struct {
	Reader       Reader
	Pollers      map[string]OrderPoller
	PollRequests OrderPollRequester
	Timeout      time.Duration
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	page, err := pageParams(r)
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid limit or cursor")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	list, err := h.Reader.List(ctx, page)
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		fail(400, "VALIDATION_ERROR", "Invalid limit or cursor")
	case errors.Is(err, ErrInconsistent):
		fail(503, "CHANNELS_INCONSISTENT", "Channel state needs reconciliation")
	case err != nil:
		// Never return the DB driver error, SQL, or connection string to the client.
		fail(503, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

func (h Handler) Read(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	channel, err := h.Reader.Get(ctx, chi.URLParam(r, "channelId"))
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Channel id must be a UUID")
	case errors.Is(err, ErrNotFound):
		fail(404, "CHANNEL_NOT_FOUND", "Channel was not found")
	case errors.Is(err, ErrInconsistent):
		fail(503, "CHANNELS_INCONSISTENT", "Channel state needs reconciliation")
	case err != nil:
		fail(503, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
	default:
		_ = httpjson.Encode(w, channel)
	}
}

// Mappings is the reconciliation ledger. It carries both sides of every comparison, because a
// screen that shows only the core's number cannot answer the only question it exists for:
// does the channel agree.
func (h Handler) Mappings(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if h.Reader == nil {
		fail(503, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	page, err := pageParams(r)
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid limit or cursor")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	list, err := h.Reader.Mappings(ctx, chi.URLParam(r, "channelId"), page)
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		fail(400, "VALIDATION_ERROR", "Channel id must be a UUID; limit or cursor is invalid")
	case errors.Is(err, ErrNotFound):
		fail(404, "CHANNEL_NOT_FOUND", "Channel was not found")
	case errors.Is(err, ErrInconsistent):
		fail(503, "CHANNELS_INCONSISTENT", "Channel state needs reconciliation")
	case err != nil:
		fail(503, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

func (h Handler) Products(w http.ResponseWriter, r *http.Request) {
	if h.Reader == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	page, err := pageParams(r)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid limit or cursor")
		return
	}
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "all"
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Reader.Products(ctx, chi.URLParam(r, "channelId"), ProductParams{Cursor: page.Cursor, Limit: page.Limit, Search: r.URL.Query().Get("q"), State: state})
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid product filter, channel id, limit, or cursor")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "CHANNEL_NOT_FOUND", "Channel was not found")
	case errors.Is(err, ErrInconsistent):
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNELS_INCONSISTENT", "Channel state needs reconciliation")
	case err != nil:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNEL_PRODUCTS_UNAVAILABLE", "Could not read channel products")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) OrderIngestion(w http.ResponseWriter, r *http.Request) {
	if h.Reader == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	page, err := pageParams(r)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid limit or cursor")
		return
	}
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "all"
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Reader.OrderIngestion(ctx, chi.URLParam(r, "channelId"), OrderIngestionParams{Cursor: page.Cursor, Limit: page.Limit, State: state})
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid order status, channel id, limit, or cursor")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "CHANNEL_NOT_FOUND", "Channel was not found")
	case err != nil:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNEL_ORDER_INGESTION_UNAVAILABLE", "Could not read order ingestion records")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) Activity(w http.ResponseWriter, r *http.Request) {
	if h.Reader == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	page, err := pageParams(r)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid limit or cursor")
		return
	}
	params := ActivityParams{Cursor: page.Cursor, Limit: page.Limit, Domain: r.URL.Query().Get("domain"), State: r.URL.Query().Get("state"), ProductID: r.URL.Query().Get("product_id"), Query: r.URL.Query().Get("q")}
	if raw := r.URL.Query().Get("since"); raw != "" {
		value, parseErr := time.Parse(time.RFC3339Nano, raw)
		if parseErr != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "since must be an RFC3339 timestamp")
			return
		}
		params.Since = &value
	}
	if raw := r.URL.Query().Get("until"); raw != "" {
		value, parseErr := time.Parse(time.RFC3339Nano, raw)
		if parseErr != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "until must be an RFC3339 timestamp")
			return
		}
		params.Until = &value
	}
	if params.Since != nil && params.Until != nil && !params.Since.Before(*params.Until) {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "since must be earlier than until")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Reader.Activity(ctx, chi.URLParam(r, "channelId"), params)
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, cursor.ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid activity filter or cursor")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "CHANNEL_NOT_FOUND", "Channel was not found")
	case err != nil:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNEL_ACTIVITY_UNAVAILABLE", "Could not read channel activity")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) ActivityDetail(w http.ResponseWriter, r *http.Request) {
	if h.Reader == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Reader.ActivityDetail(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "activityId"))
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid activity id")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "ACTIVITY_NOT_FOUND", "Activity was not found")
	case err != nil:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNEL_ACTIVITY_UNAVAILABLE", "Could not read activity detail")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (h Handler) Settings(w http.ResponseWriter, r *http.Request) {
	if h.Reader == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	result, err := h.Reader.Settings(ctx, chi.URLParam(r, "channelId"))
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid channel id")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "CHANNEL_NOT_FOUND", "Channel was not found")
	case err != nil:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNEL_SETTINGS_UNAVAILABLE", "Could not read channel settings")
	default:
		_ = httpjson.Encode(w, result)
	}
}

// PollOrders creates a durable request. The existing connector poller consumes it with its
// normal checkpoint, deduplication, and overlap lock; the HTTP request never owns the poll.
func (h Handler) PollOrders(w http.ResponseWriter, r *http.Request) {
	if h.Reader == nil || h.PollRequests == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "ORDER_POLL_UNAVAILABLE", "Manual order polling is unavailable")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication is required")
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) == 0 || len(key) > 128 || !orderPollKeyPattern.MatchString(key) {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "A valid Idempotency-Key is required")
		return
	}
	if principal.Role != auth.RoleAdmin {
		httpjson.WriteError(w, http.StatusForbidden, "FORBIDDEN", "Only administrators can request order polling")
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	channel, err := h.Reader.Get(ctx, chi.URLParam(r, "channelId"))
	if errors.Is(err, ErrValidation) {
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid channel id")
		return
	}
	if errors.Is(err, ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "CHANNEL_NOT_FOUND", "Channel was not found")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "CHANNELS_UNAVAILABLE", "Channel storage is unavailable")
		return
	}
	if replayReader, supported := h.PollRequests.(OrderPollReplayReader); supported {
		request, found, replayErr := replayReader.ReadOrderPollRequest(ctx, channel.ID, key)
		if replayErr != nil {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "ORDER_POLL_UNAVAILABLE", "Could not read the existing poll request")
			return
		}
		if found {
			w.WriteHeader(http.StatusAccepted)
			_ = httpjson.Encode(w, request)
			return
		}
	}
	if channel.Status != StatusConnected {
		httpjson.WriteError(w, http.StatusConflict, "CHANNEL_NOT_READY", "Verify the channel connection before polling orders")
		return
	}
	if h.Pollers[channel.Code] == nil {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "ORDER_POLL_UNSUPPORTED", "Manual order polling is not implemented for this connector")
		return
	}
	request, err := h.PollRequests.RequestOrderPoll(ctx, channel.ID, key, principal.User.ID)
	switch {
	case errors.Is(err, ErrValidation):
		httpjson.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid channel, actor or idempotency key")
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "CHANNEL_NOT_FOUND", "Channel was not found")
	case errors.Is(err, ErrPollConflict):
		httpjson.WriteError(w, http.StatusConflict, "ORDER_POLL_CONFLICT", "A poll is already queued or this channel was polled recently")
	case err != nil:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "ORDER_POLL_UNAVAILABLE", "Could not queue the order poll")
	default:
		w.WriteHeader(http.StatusAccepted)
		_ = httpjson.Encode(w, request)
	}
}

func (h Handler) context(r *http.Request) (ctx context.Context, cancel func()) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return context.WithTimeout(r.Context(), timeout)
}

// pageParams reads the query string. An unparseable limit is a client error, not a
// silently-applied default, for the same reason as the product and order routes: a caller
// asking for 1000 rows and receiving 25 concludes there are 25.
func pageParams(r *http.Request) (ListParams, error) {
	query := r.URL.Query()
	page := ListParams{Cursor: query.Get("cursor"), IssueCursor: query.Get("issue_cursor")}
	limit, err := DecodePageLimit(query.Get("limit"))
	if err != nil {
		return page, err
	}
	page.Limit = limit
	return page, nil
}
