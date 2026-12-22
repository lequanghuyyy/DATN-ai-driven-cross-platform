// Package outbox is the transactional outbox: the one place a stock change is recorded for
// the rest of the system to hear about.
//
// It lives under platform rather than inside a module for one reason: the reservation engine
// is the code that moves stock, and the sync module is the code that delivers the news. If the
// event type belonged to either of them, the other would import it and the two would be one
// package split in half. Everything here is an interface plus one SQL implementation, so
// reservations depends on the concept and not on the delivery machinery — which is also what
// lets a test assert "this sale emitted exactly one event" with no worker running.
//
// The rule the whole package exists to enforce: the event is written in the SAME transaction
// as the change, or not at all. A Recorder that returns an error aborts the caller's
// transaction, and callers do not swallow it. Emitting after the commit loses the event in
// the window where the process dies, and that window is exactly the one a sale lands in.
package outbox

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

// ErrInvalidEvent is returned for an event that could not be written and should never have
// been built. It is deliberately a distinct error: a caller that gets it has a bug in its
// own event construction, while a caller that gets a storage error should just roll back.
var ErrInvalidEvent = errors.New("invalid outbox event")

// Operation names. These are the words a Sync Center shows, so they are verbs about the
// STOCK, not about the code that changed it: an order line that confirms is "sold", the same
// line arriving from a channel is also "sold", and the reader can tell them apart by source.
const (
	OpReserved  = "reserved"
	OpSold      = "sold"
	OpReleased  = "released"
	OpCancelled = "cancelled"
	OpExpired   = "expired"
	OpAdjusted  = "adjusted"
	OpRestored  = "restored"
	OpListed    = "listed"
	OpDelisted  = "delisted"
	OpReceived  = "received"
	OpResync    = "resync"
)

// Source names. "pos" and "orders" are separate because they answer different questions: a
// POS screen is what the cashier did, "orders" is the same action seen by the sync layer, and
// conflating them would make the channel-attribution numbers unreadable.
const (
	SourcePOS         = "pos"
	SourceOrders      = "orders"
	SourceAdjust      = "adjust"
	SourceReservation = "reservation"
	SourceChannel     = "channel"
	SourceSweeper     = "sweeper"
	SourceAdmin       = "admin"
	SourceReceiving   = "receiving"
)

// Snapshot is the four canonical stock numbers at one instant.
//
// The JSON field names are the API's, not Go's, because these bytes are persisted and
// returned to a client as-is. Renaming them is a breaking change to stored history.
type Snapshot struct {
	OnHand          int64  `json:"on_hand"`
	Reserved        int64  `json:"reserved"`
	SafetyBuffer    int64  `json:"safety_buffer"`
	AvailableToSell int64  `json:"available_to_sell"`
	PreviewTarget   *int64 `json:"preview_target,omitempty"`
}

// Event is one stock change, addressed to nobody in particular.
//
// ChannelID is empty for a change the CORE made. That is not a gap: the whole point of the
// Sync Center is to show what the core did that a channel has not yet been told, and an event
// that could only exist once it had a channel would be unable to express exactly that.
type Event struct {
	ChannelID     string
	VariantID     string
	SKU           string
	Operation     string
	Source        string
	Before        Snapshot
	After         Snapshot
	Version       int64
	CorrelationID string
}

// MembershipChange is a durable allocation signal for a listing entering or leaving
// allocation. It carries the current Core snapshot for the Sync Center, but its independent
// revision—not Version—determines whether allocation has processed the change.
type MembershipChange struct {
	// Published is only set by a verified publish, never by imports or mapping repairs.
	Published     bool
	ChannelID     string
	VariantID     string
	ListingID     string // Optional exact listing; callers invalidating mappings set this before changing it.
	SKU           string
	Operation     string
	Source        string
	CorrelationID string
}

type membershipEventQuerier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// RecordMembershipChange writes the listing signal and increments its per-variant revision
// on the caller's transaction. Retrying the same correlated business command is idempotent.
// The state-row lock serializes revisions across concurrent transactions; sync_events.id is
// deliberately not used as an ordering cursor.
func RecordMembershipChange(ctx context.Context, q membershipEventQuerier, change MembershipChange) error {
	if q == nil || change.ChannelID == "" || change.VariantID == "" || change.SKU == "" ||
		(change.Operation != OpListed && change.Operation != OpDelisted) || !validMembershipSource(change.Source) {
		return ErrInvalidEvent
	}
	if err := writegate.Check(ctx, q, writegate.Target{ChannelID: change.ChannelID, VariantID: change.VariantID, ListingID: change.ListingID}); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `INSERT INTO variant_allocation_state(variant_id)
		VALUES($1::uuid) ON CONFLICT(variant_id) DO NOTHING`, change.VariantID); err != nil {
		return err
	}
	var currentRevision int64
	if err := q.QueryRow(ctx, `SELECT membership_revision FROM variant_allocation_state
		WHERE variant_id=$1::uuid FOR UPDATE`, change.VariantID).Scan(&currentRevision); err != nil {
		return err
	}
	if change.CorrelationID != "" {
		var existingRevision int64
		err := q.QueryRow(ctx, `SELECT membership_revision FROM sync_events
			WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND operation=$3
			AND correlation_id=$4::uuid AND membership_revision IS NOT NULL`,
			change.ChannelID, change.VariantID, change.Operation, change.CorrelationID).Scan(&existingRevision)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	var retireDemo bool
	if change.Published && change.Operation == OpListed {
		// Locking the variant above serializes two channels published at once.
		// Draft creation and mapping changes never reach this branch.
		if err := q.QueryRow(ctx, `SELECT legacy_hm_first_publication($1,$2)
			AND EXISTS (SELECT FROM channel_listings l JOIN channels c ON c.id=l.channel_id
				WHERE l.variant_id=$1 AND l.channel_id=$2 AND l.listed AND l.allocation_state='joining'
				AND c.environment<>'simulated')`, change.VariantID, change.ChannelID).Scan(&retireDemo); err != nil {
			return err
		}
	}
	if change.Published && change.Operation == OpListed && currentRevision == 0 {
		if _, err := q.Exec(ctx, `UPDATE variant_allocation_state SET stock_mode='shared'
            WHERE variant_id=$1::uuid AND (first_publication_shared($1::uuid,$2::uuid) OR $3::boolean)
            AND EXISTS (SELECT FROM channel_listings WHERE variant_id=$1::uuid AND channel_id=$2::uuid
                AND listed AND allocation_state='joining')
            AND NOT EXISTS (
                SELECT FROM channel_publication_workflows w
                JOIN product_variants v ON v.product_id=w.product_id AND v.id=$1::uuid
                JOIN channel_publication_workflow_channels c ON c.workflow_id=w.id AND c.channel_id=$2::uuid
                LEFT JOIN channel_publication_workflow_variants selected ON selected.workflow_id=w.id AND selected.variant_id=v.id
                WHERE w.state IN ('queued','preparing','publishing','allocating')
                AND selected.confirmed_policy_type IS DISTINCT FROM 'shared')`, change.VariantID, change.ChannelID, retireDemo); err != nil {
			return err
		}
	}
	if retireDemo {
		// Keep listing IDs, simulator observations and orders for research.
		if _, err := q.Exec(ctx, `UPDATE channel_listings l SET listed=false,allocation_state='excluded',
			target_quantity=NULL,target_at=NULL,pushed_quantity=NULL,reported_quantity=NULL,
			pushed_on_hand=NULL,reported_on_hand=NULL,updated_at=clock_timestamp()
			FROM channels c WHERE l.channel_id=c.id AND l.variant_id=$1 AND c.environment='simulated'
				AND c.code IN ('hm-demo-a','hm-demo-b') AND l.listed`, change.VariantID); err != nil {
			return err
		}
	}
	var revision int64
	if err := q.QueryRow(ctx, `UPDATE variant_allocation_state
		SET membership_revision=membership_revision+1,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid RETURNING membership_revision`, change.VariantID).Scan(&revision); err != nil {
		return err
	}
	var version, onHand, reserved, safetyBuffer int64
	if err := q.QueryRow(ctx, `SELECT version,on_hand,reserved,safety_buffer FROM inventory_balances
		WHERE variant_id=$1::uuid`, change.VariantID).Scan(&version, &onHand, &reserved, &safetyBuffer); err != nil {
		return err
	}
	if onHand < 0 || reserved < 0 || safetyBuffer < 0 || reserved > onHand || safetyBuffer > onHand-reserved {
		return ErrInvalidEvent
	}
	snapshot, err := json.Marshal(Snapshot{OnHand: onHand, Reserved: reserved, SafetyBuffer: safetyBuffer,
		AvailableToSell: onHand - reserved - safetyBuffer})
	if err != nil {
		return err
	}
	if change.Published && change.Operation == OpListed {
		if _, err := q.Exec(ctx, `INSERT INTO verified_stock_publications(variant_id,first_channel_id,core_version)
			SELECT l.variant_id,l.channel_id,$3 FROM channel_listings l JOIN channels c ON c.id=l.channel_id
			WHERE l.variant_id=$1 AND l.channel_id=$2 AND l.listed AND l.allocation_state='joining'
				AND c.environment<>'simulated' AND c.status='connected'
			ON CONFLICT(variant_id) DO NOTHING`, change.VariantID, change.ChannelID, version); err != nil {
			return err
		}
	}
	_, err = q.Exec(ctx, `INSERT INTO sync_events
		(channel_id,variant_id,sku,operation,source,before,after,version,correlation_id,membership_revision)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,$6::jsonb,$6::jsonb,$7,NULLIF($8,'')::uuid,$9)`,
		change.ChannelID, change.VariantID, change.SKU, change.Operation, change.Source, snapshot,
		version, change.CorrelationID, revision)
	return err
}

func validMembershipSource(source string) bool {
	switch source {
	case SourcePOS, SourceOrders, SourceAdjust, SourceReservation, SourceChannel, SourceSweeper, SourceAdmin, SourceReceiving:
		return true
	default:
		return false
	}
}

// Recorder is what the stock movers depend on. It is an interface so the engine does not
// import the sync module, so a nil recorder is a legitimate "nobody is listening" in tests,
// and so an implementation can be swapped without touching the callers.
type Recorder interface {
	Record(context.Context, Event) error
}

// SQLRecorder writes to sync_events using the caller's transaction handle.
type SQLRecorder struct{ q *dbgen.Queries }

// NewSQLRecorder binds the outbox to a caller-owned transaction. The queries handle is the
// transaction's, so there is no path by which an event can commit separately from the change
// it describes.
func NewSQLRecorder(q *dbgen.Queries) *SQLRecorder { return &SQLRecorder{q: q} }

func (r *SQLRecorder) Record(ctx context.Context, e Event) error {
	if r == nil || r.q == nil || e.VariantID == "" || e.SKU == "" || e.Version < 0 {
		return ErrInvalidEvent
	}
	before, err := json.Marshal(e.Before)
	if err != nil {
		return err
	}
	after, err := json.Marshal(e.After)
	if err != nil {
		return err
	}
	_, err = r.q.AppendEvent(ctx, dbgen.AppendEventParams{
		ChannelID:     text(e.ChannelID),
		VariantID:     e.VariantID,
		SKU:           e.SKU,
		Operation:     e.Operation,
		Source:        e.Source,
		Before:        before,
		After:         after,
		Version:       e.Version,
		CorrelationID: text(e.CorrelationID),
	})
	return err
}

func text(v string) pgtype.Text { return pgtype.Text{String: v, Valid: v != ""} }

// DecodeSnapshot reads one side of an event back.
//
// It returns an error rather than a zero Snapshot for malformed bytes. A zero snapshot is a
// plausible-looking "this variant had no stock" and would render in a Sync Center as a real
// historical fact, which is the one thing an audit surface must never invent.
func DecodeSnapshot(raw []byte) (Snapshot, error) {
	var s Snapshot
	if len(raw) == 0 {
		return s, ErrInvalidEvent
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return Snapshot{}, err
	}
	for _, name := range []string{"on_hand", "reserved", "safety_buffer", "available_to_sell"} {
		if _, ok := fields[name]; !ok {
			return Snapshot{}, ErrInvalidEvent
		}
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return Snapshot{}, err
	}
	if s.OnHand < 0 || s.Reserved < 0 || s.SafetyBuffer < 0 || s.AvailableToSell < 0 ||
		s.Reserved > s.OnHand || s.SafetyBuffer > s.OnHand-s.Reserved ||
		s.AvailableToSell != s.OnHand-s.Reserved-s.SafetyBuffer {
		return Snapshot{}, ErrInvalidEvent
	}
	return s, nil
}
