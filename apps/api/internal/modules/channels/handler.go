package channels

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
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
}

type Handler struct {
	Reader  Reader
	Timeout time.Duration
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
