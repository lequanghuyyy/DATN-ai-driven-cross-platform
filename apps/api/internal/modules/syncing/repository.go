package syncing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

// Repository is the read side. It holds the handle it was built with rather than only the
// generated queries, so it can tell a usable database from a nil pool boxed into an interface
// — see dbgen.Missing.
type Repository struct {
	db      dbgen.DBTX
	queries *dbgen.Queries
}

func NewRepository(db dbgen.DBTX) *Repository {
	return &Repository{db: db, queries: dbgen.New(db)}
}

// List walks the event log newest first. The cursor is the identity id, which is strictly
// increasing, so a page boundary can neither repeat nor skip a row.
func (r *Repository) List(ctx context.Context, page ListParams) (EventList, error) {
	if r == nil || dbgen.Missing(r.db) {
		return EventList{}, ErrUnavailable
	}
	limit, args, err := page.Args()
	if err != nil {
		return EventList{}, err
	}
	rows, err := r.queries.ListSyncEvents(ctx, args)
	if err != nil {
		return EventList{}, err
	}
	list := EventList{Events: make([]Event, 0, len(rows))}
	for _, row := range rows {
		event, err := toEvent(row)
		if err != nil {
			// A row whose snapshots will not decode is not rendered as an event with empty
			// numbers. Returning the error keeps a corrupt history from being read as a
			// real one that happened to have no before or after.
			return EventList{}, err
		}
		list.Events = append(list.Events, event)
	}
	if len(rows) == limit {
		list.NextCursor = encodeIDCursor(rows[len(rows)-1].ID)
	}
	return list, nil
}

func (r *Repository) Get(ctx context.Context, eventID string) (Event, error) {
	if r == nil || dbgen.Missing(r.db) {
		return Event{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(eventID) {
		return Event{}, ErrValidation
	}
	row, err := r.queries.GetSyncEvent(ctx, strings.ToLower(eventID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, ErrNotFound
	}
	if err != nil {
		return Event{}, err
	}
	return toEvent(dbgen.ListSyncEventsRow{
		ID: row.ID, EventID: row.EventID, ChannelID: row.ChannelID,
		VariantID: row.VariantID, SKU: row.SKU, Operation: row.Operation, Source: row.Source,
		Before: row.Before, After: row.After, Version: row.Version,
		CorrelationID: row.CorrelationID, OccurredAt: row.OccurredAt,
		State: row.State, Attempts: row.Attempts, LastError: row.LastError,
		DeliveredAt: row.DeliveredAt, ChannelCode: row.ChannelCode,
		DeliveredChannels: row.DeliveredChannels,
	})
}

func (r *Repository) Jobs(ctx context.Context, page ListParams) (JobList, error) {
	if r == nil || dbgen.Missing(r.db) {
		return JobList{}, ErrUnavailable
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListSyncJobsParams{PageLimit: int32(limit), StatusFilter: pgtype.Text{}}
	if page.State != "" {
		if !jobState(page.State) {
			return JobList{}, ErrValidation
		}
		args.StatusFilter = pgtype.Text{String: page.State, Valid: true}
	}
	if page.ChannelID != "" {
		if !uuidPattern.MatchString(page.ChannelID) {
			return JobList{}, ErrValidation
		}
		args.ChannelFilter = pgtype.Text{String: strings.ToLower(page.ChannelID), Valid: true}
	}
	if page.Cursor != "" {
		queuedAt, id, err := cursor.DecodeTime(page.Cursor)
		if err != nil {
			return JobList{}, err
		}
		args.CursorQueuedAt = pgtype.Timestamptz{Time: queuedAt, Valid: true}
		args.CursorID = pgtype.Text{String: id, Valid: true}
	}
	rows, err := r.queries.ListSyncJobs(ctx, args)
	if err != nil {
		return JobList{}, err
	}
	list := JobList{Jobs: make([]Job, 0, len(rows))}
	for _, row := range rows {
		list.Jobs = append(list.Jobs, toJob(row))
	}
	if len(rows) == limit {
		last := rows[len(rows)-1]
		list.NextCursor = cursor.Encode(
			last.QueuedAt.Time.UTC().Format(time.RFC3339Nano), last.ID)
	}
	return list, nil
}

// Metrics counts rows rather than tracking counters in memory, so a restarted process reports
// the same numbers as the one before it.
func (r *Repository) Metrics(ctx context.Context, channelID string) (Metrics, error) {
	if r == nil || dbgen.Missing(r.db) {
		return Metrics{}, ErrUnavailable
	}
	filter := pgtype.Text{}
	if channelID != "" {
		if !uuidPattern.MatchString(channelID) {
			return Metrics{}, ErrValidation
		}
		filter = pgtype.Text{String: strings.ToLower(channelID), Valid: true}
	}
	states, err := r.queries.CountSyncEventsByState(ctx, filter)
	if err != nil {
		return Metrics{}, err
	}
	latency, err := r.queries.SyncLatencyPercentiles(ctx, filter)
	if err != nil {
		return Metrics{}, err
	}
	m := Metrics{
		ByState:   make(map[string]int64, len(states)),
		Delivered: latency.Delivered, P50MS: latency.P50Ms, P95MS: latency.P95Ms,
		MaxMS: latency.MaxMs,
	}
	if channelID != "" {
		m.ChannelID = strings.ToLower(channelID)
	}
	for _, row := range states {
		m.ByState[row.State] = row.Total
	}
	return m, nil
}

// Args normalises one page request into query parameters.
func (p ListParams) Args() (int, dbgen.ListSyncEventsParams, error) {
	limit := p.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListSyncEventsParams{PageLimit: int32(limit), StateFilter: pgtype.Text{}}
	if p.State != "" {
		if !stateValues[p.State] {
			return 0, args, ErrValidation
		}
		args.StateFilter = pgtype.Text{String: p.State, Valid: true}
	}
	if p.ChannelID != "" {
		if !uuidPattern.MatchString(p.ChannelID) {
			return 0, args, ErrValidation
		}
		args.ChannelFilter = pgtype.Text{String: strings.ToLower(p.ChannelID), Valid: true}
	}
	if p.Cursor != "" {
		id, err := decodeIDCursor(p.Cursor)
		if err != nil {
			return 0, args, err
		}
		args.CursorID = pgtype.Int8{Int64: id, Valid: true}
	}
	return limit, args, nil
}

// encodeIDCursor and decodeIDCursor handle the event walk's integer keyset.
//
// The shared cursor package is for (timestamp, uuid) and (text, uuid) keys, and forcing a
// bigint identity through it would mean a cursor whose id half is a number where every other
// cursor's is a UUID — readable, but only by a future maintainer who notices. These two are
// small on purpose: opaque to a client, and REJECTED rather than reset when unreadable,
// because a silently-reset cursor makes page 2 look like page 1 and hides rows forever.
func encodeIDCursor(id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte("i" + strconv.FormatInt(id, 10)))
}

func decodeIDCursor(value string) (int64, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return 0, cursor.ErrInvalid
	}
	key, ok := strings.CutPrefix(string(raw), "i")
	if !ok {
		return 0, cursor.ErrInvalid
	}
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil || id < 0 {
		return 0, cursor.ErrInvalid
	}
	return id, nil
}

func jobState(v string) bool {
	switch v {
	case "queued", "running", "succeeded", "failed", "dead", "superseded":
		return true
	}
	return false
}

// text renders a nullable uuid column. A NULL is the empty string, which is the shape the
// JSON tags already declare with omitempty: a core-originated event has no channel and no
// correlation, and that absence has to be visible as an absent field rather than as a string
// of zeros that looks like a real id.
func text(v pgtype.UUID) string {
	if !v.Valid {
		return ""
	}
	return uuidText(v.Bytes[:])
}

func toEvent(row dbgen.ListSyncEventsRow) (Event, error) {
	before, err := outbox.DecodeSnapshot(row.Before)
	if err != nil {
		return Event{}, ErrInconsistent
	}
	after, err := outbox.DecodeSnapshot(row.After)
	if err != nil {
		return Event{}, ErrInconsistent
	}
	if !stateValues[row.State] {
		return Event{}, ErrInconsistent
	}
	e := Event{
		ID: row.ID, EventID: text(row.EventID), Channel: row.ChannelCode.String,
		Variant: row.VariantID, SKU: row.SKU, Operation: row.Operation, Source: row.Source,
		Before: before, After: after, Version: row.Version,
		Correlation: text(row.CorrelationID), State: row.State, Attempts: row.Attempts,
	}
	e.DeliveredChannels = decodeChannelCodes(row.DeliveredChannels)
	if !row.OccurredAt.Valid {
		return Event{}, ErrInconsistent
	}
	e.OccurredAt = row.OccurredAt.Time.UTC().Format(time.RFC3339Nano)
	if row.DeliveredAt.Valid {
		e.DeliveredAt = row.DeliveredAt.Time.UTC().Format(time.RFC3339Nano)
	}
	if row.LastError.Valid {
		e.LastError = row.LastError.String
	}
	// The state and its timestamp are linked by a CHECK in the schema. Re-asserting it here
	// means a hand-edited row cannot reach a client as a delivered event with no delivery
	// time, which is the one combination a reconciliation report would misread as proof.
	if (row.State == StateDelivered) != row.DeliveredAt.Valid {
		return Event{}, ErrInconsistent
	}
	if after.AvailableToSell != after.OnHand-after.Reserved-after.SafetyBuffer {
		return Event{}, ErrInconsistent
	}
	return e, nil
}

func toJob(row dbgen.ListSyncJobsRow) Job {
	j := Job{
		ID: row.ID, ChannelID: row.ChannelID, ChannelCode: row.ChannelCode,
		Kind: row.Kind, Status: row.Status, Attempts: row.Attempts,
	}
	if row.EventID.Valid {
		if row.EventID.Valid {
			j.EventID = uuidText(row.EventID.Bytes[:])
		}
	}
	if row.LastError.Valid {
		j.LastError = row.LastError.String
	}
	if row.LatencyMs.Valid {
		ms := row.LatencyMs.Int64
		j.LatencyMS = &ms
	}
	j.QueuedAt = stamp(row.QueuedAt)
	j.StartedAt = stamp(row.StartedAt)
	j.FinishedAt = stamp(row.FinishedAt)
	return j
}

func stamp(v pgtype.Timestamptz) string {
	if !v.Valid {
		return ""
	}
	return v.Time.UTC().Format(time.RFC3339Nano)
}

// decodeChannelCodes reads the jsonb_agg the query returns.
//
// sqlc types an untyped jsonb aggregate as interface{}, so what arrives is whatever the pgx
// JSON codec produced for it — in practice []any of string — and every plausible shape is
// accepted rather than betting on one. A value that decodes to nothing yields an empty list,
// never an error: the list is a convenience over the job rows, and a Sync Center that
// refused to render an event because a convenience column was unreadable would trade a real
// screen for a decorative one. The authoritative answer is always GET /api/v1/sync-jobs.
func decodeChannelCodes(raw any) []string {
	codes := []string{}
	switch value := raw.(type) {
	case nil:
		return codes
	case []byte:
		if json.Unmarshal(value, &codes) != nil {
			return []string{}
		}
	case string:
		if json.Unmarshal([]byte(value), &codes) != nil {
			return []string{}
		}
	case []any:
		for _, item := range value {
			code, ok := item.(string)
			if !ok {
				return []string{}
			}
			codes = append(codes, code)
		}
	default:
		return codes
	}
	if codes == nil {
		return []string{}
	}
	return codes
}
