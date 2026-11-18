// Package syncing serves and delivers the stock-change stream.
//
// Three things live here and they are deliberately in one package because they are one
// mechanism seen from three sides: the outbox rows a transaction wrote, the queue that pushes
// them to channels, and the measurement of how long that took.
//
// The package is named syncing rather than sync so that this file can still reach the
// standard library's sync without an alias, which is the kind of collision that makes a
// reviewer stop reading.
package syncing

import (
	"errors"
	"regexp"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

var (
	ErrValidation        = errors.New("invalid sync query")
	ErrNotFound          = errors.New("sync event not found")
	ErrInconsistent      = errors.New("sync state is inconsistent")
	ErrUnavailable       = errors.New("sync storage unavailable")
	ErrRetryConflict     = errors.New("sync retry state conflict")
	ErrResyncConflict    = errors.New("inventory resync conflicts with current state")
	ErrResyncUnavailable = errors.New("inventory resync is unavailable")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// skuPattern is inventory.ValidateSKU's rule restated, because the sync package must not
// import the inventory module for one regexp and the two must not be able to drift.
var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)

// Delivery states. They are the CHECK on sync_events.state, restated in Go because the reader
// has to validate a row it did not write and a value the database cannot store must never
// reach a client as if it could.
const (
	StatePending   = "pending"
	StateDelivered = "delivered"
	StateFailed    = "failed"
	StateDead      = "dead"
)

var stateValues = map[string]bool{
	StatePending: true, StateDelivered: true, StateFailed: true, StateDead: true,
}

// Event is one recorded stock change, exactly as it happened.
type Event struct {
	ID        int64           `json:"id"`
	EventID   string          `json:"event_id"`
	Channel   string          `json:"channel_code,omitempty"`
	Variant   string          `json:"variant_id"`
	SKU       string          `json:"sku"`
	Operation string          `json:"operation"`
	Source    string          `json:"source"`
	Before    outbox.Snapshot `json:"before"`
	After     outbox.Snapshot `json:"after"`
	Version   int64           `json:"version"`
	// Correlation is the order or reservation that caused this, when one did. It is what
	// lets a Sync Center row be traced back to the sale that produced it.
	Correlation string `json:"correlation_id,omitempty"`
	OccurredAt  string `json:"occurred_at"`
	State       string `json:"state"`
	Attempts    int32  `json:"attempts"`
	LastError   string `json:"last_error,omitempty"`
	DeliveredAt string `json:"delivered_at,omitempty"`
	// DeliveredChannels are the channels that acknowledged this event, read back from the
	// delivery jobs rather than stored on the event.
	//
	// It is a list rather than a single channel because an event is ONE core change and the
	// channels it reached is a property of the delivery. Without it a Sync Center can show
	// that a sale was recorded and still be unable to answer the only question the screen
	// exists for: did the shop hear about it?
	DeliveredChannels []string `json:"delivered_channels"`
}

type EventList struct {
	Events []Event `json:"events"`
	// NextCursor is empty when the page was not full, i.e. there is nothing more to walk.
	NextCursor string `json:"next_cursor,omitempty"`
}

// Job is one attempt to get an event to one channel.
type Job struct {
	ID               string `json:"id"`
	ChannelID        string `json:"channel_id"`
	ChannelCode      string `json:"channel_code"`
	SKU              string `json:"sku,omitempty"`
	Operation        string `json:"operation,omitempty"`
	RetryRequestedBy string `json:"retry_requested_by,omitempty"`
	EventID          string `json:"event_id,omitempty"`
	Kind             string `json:"kind"`
	Status           string `json:"status"`
	Attempts         int32  `json:"attempts"`
	LastError        string `json:"last_error,omitempty"`
	// LatencyMS is measured from the core's commit to this channel's acknowledgement, and is
	// NULL for a job that has not finished. Reporting zero for an unfinished job would make
	// a stalled queue look like the fastest one in the system.
	LatencyMS     *int64 `json:"latency_ms,omitempty"`
	QueuedAt      string `json:"queued_at"`
	StartedAt     string `json:"started_at,omitempty"`
	FinishedAt    string `json:"finished_at,omitempty"`
	LastAttemptAt string `json:"last_attempt_at,omitempty"`
	NextAttemptAt string `json:"next_attempt_at,omitempty"`
}

type JobList struct {
	Jobs       []Job  `json:"jobs"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// RetryRequest is the durable acceptance receipt for an operator retry. Accepted means
// queued; only a later read can report that a channel actually acknowledged the snapshot.
type RetryRequest struct {
	ID          string `json:"id"`
	EventID     string `json:"event_id"`
	Status      string `json:"status"`
	Repeated    bool   `json:"repeated"`
	RequestedAt string `json:"requested_at"`
}

type RetryHistoryEntry struct {
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	JobID         string `json:"job_id,omitempty"`
	ChannelCode   string `json:"channel_code,omitempty"`
	RequestedBy   string `json:"requested_by,omitempty"`
	Reason        string `json:"reason,omitempty"`
	CorrelationID string `json:"correlation_id,omitempty"`
	Status        string `json:"status"`
	Error         string `json:"error,omitempty"`
	Attempt       int32  `json:"attempt"`
	StartedAt     string `json:"started_at"`
	FinishedAt    string `json:"finished_at,omitempty"`
}

// ReconciliationResult is an audit-only comparison for one exact remote listing. Core stock
// and marketplace inventory are never changed by the manual reconciliation endpoint.
type ReconciliationResult struct {
	ID                 string `json:"id"`
	ChannelID          string `json:"channel_id"`
	ListingID          string `json:"listing_id"`
	VariantID          string `json:"variant_id"`
	CanonicalSKU       string `json:"canonical_sku"`
	State              string `json:"state"`
	Action             string `json:"action"`
	VerificationStatus string `json:"verification_status"`
	CoreATS            int64  `json:"core_ats"`
	ExpectedQuantity   int64  `json:"expected_quantity"`
	RemoteQuantity     *int64 `json:"remote_quantity,omitempty"`
	CoreVersion        int64  `json:"core_version"`
	AttemptCount       int32  `json:"attempt_count"`
	ErrorCode          string `json:"error_code,omitempty"`
	Retryable          bool   `json:"retryable"`
	StartedAt          string `json:"started_at"`
	CompletedAt        string `json:"completed_at"`
}

// InventoryResyncRequest is the durable receipt for one operator-requested listing resync.
// Its job is created in the same transaction as the outbox event; accepted never means the
// marketplace has acknowledged the write.
type InventoryResyncRequest struct {
	ID          string `json:"id"`
	EventID     string `json:"event_id"`
	JobID       string `json:"job_id"`
	ChannelID   string `json:"channel_id"`
	ListingID   string `json:"listing_id"`
	VariantID   string `json:"variant_id"`
	CoreVersion int64  `json:"core_version"`
	Status      string `json:"status"`
	Repeated    bool   `json:"repeated"`
	RequestedAt string `json:"requested_at"`
}

// Metrics is what a reconciliation report quotes. Every number here is counted in SQL from
// rows that actually exist; none of it is derived from a count the API kept in memory.
type Metrics struct {
	ByState      map[string]int64 `json:"events_by_state"`
	JobsByStatus map[string]int64 `json:"jobs_by_status"`
	// Delivered counts channel jobs that acknowledged a push, not outbox events whose
	// processing completed with every target superseded. P50MS and P95MS cover those same
	// acknowledgements, and exclude queued work rather than counting it as instant.
	Delivered int64 `json:"delivered"`
	P50MS     int64 `json:"sync_latency_p50_ms"`
	P95MS     int64 `json:"sync_latency_p95_ms"`
	MaxMS     int64 `json:"sync_latency_max_ms"`
	// ChannelID is echoed so a filtered metric cannot be mistaken for a whole-shop one.
	ChannelID string `json:"channel_id,omitempty"`
}

type ListParams struct {
	Cursor string
	Limit  int
	State  string
	// ChannelID filters to one channel. It is a filter and not a partition: an event with no
	// channel is the core's own change and belongs to no channel, so a channel-filtered
	// query correctly excludes it.
	ChannelID  string
	ErrorsOnly bool
}

// uuidText renders the 16 bytes pgx hands back for a uuid column. google/uuid is already an
// indirect dependency of the pgx stack, but this stays dependency-free on purpose: the value
// is already a validated uuid that PostgreSQL produced, and the only question is how to
// print it.
func uuidText(b []byte) string {
	const hex = "0123456789abcdef"
	if len(b) != 16 {
		return ""
	}
	out := make([]byte, 0, 36)
	for i, c := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[c>>4], hex[c&0x0f])
	}
	return string(out)
}

// parseUUID is the inverse of uuidText, used where a uuid has to go back into a typed column.
// It returns false rather than a zero uuid for anything malformed, so a caller cannot write a
// nil id into a row that a CHECK expects to be a real one.
func parseUUID(v string) ([16]byte, bool) {
	var out [16]byte
	if len(v) != 36 {
		return out, false
	}
	hex := func(c byte) (byte, bool) {
		switch {
		case c >= '0' && c <= '9':
			return c - '0', true
		case c >= 'a' && c <= 'f':
			return c - 'a' + 10, true
		case c >= 'A' && c <= 'F':
			return c - 'A' + 10, true
		}
		return 0, false
	}
	positions := []int{0, 2, 4, 6, 9, 11, 14, 16, 19, 21, 24, 26, 28, 30, 32, 34}
	for i, pos := range positions {
		hi, ok1 := hex(v[pos])
		lo, ok2 := hex(v[pos+1])
		if !ok1 || !ok2 {
			return out, false
		}
		out[i] = hi<<4 | lo
	}
	return out, true
}
