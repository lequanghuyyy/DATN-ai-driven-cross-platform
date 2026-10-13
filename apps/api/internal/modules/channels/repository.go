package channels

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Repository is read-only by construction. A channel is a fact about the shop's topology;
// changing one is an integration task with its own transaction, not a field edit.
type Repository struct {
	db      dbgen.DBTX
	queries *dbgen.Queries
}

func NewRepository(db dbgen.DBTX) *Repository {
	return &Repository{db: db, queries: dbgen.New(db)}
}

func (r *Repository) List(ctx context.Context, page ListParams) (ChannelList, error) {
	if r == nil || dbgen.Missing(r.db) {
		return ChannelList{}, ErrInconsistent
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListChannelsParams{PageLimit: int32(limit)}
	if page.Cursor == "" {
		args.CursorCode = pgxText("")
		args.CursorID = pgxText("00000000-0000-0000-0000-000000000000")
	} else {
		code, id, err := cursor.DecodeString(page.Cursor)
		if err != nil {
			return ChannelList{}, err
		}
		args.CursorCode = pgxText(code)
		args.CursorID = pgxText(id)
	}
	rows, err := r.queries.ListChannels(ctx, args)
	if err != nil {
		return ChannelList{}, err
	}
	list := ChannelList{Channels: make([]Channel, 0, len(rows))}
	for _, row := range rows {
		list.Channels = append(list.Channels, toChannel(row))
	}
	if len(rows) == limit {
		last := rows[len(rows)-1]
		list.NextCursor = cursor.Encode(last.Code, last.ID)
	}
	return list, nil
}

func (r *Repository) Get(ctx context.Context, channelID string) (Channel, error) {
	if r == nil || dbgen.Missing(r.db) {
		return Channel{}, ErrInconsistent
	}
	if !uuidPattern.MatchString(channelID) {
		return Channel{}, ErrValidation
	}
	row, err := r.queries.GetChannel(ctx, strings.ToLower(channelID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Channel{}, ErrNotFound
	}
	if err != nil {
		return Channel{}, err
	}
	return toChannel(dbgen.ListChannelsRow{
		ID: row.ID, Code: row.Code, Name: row.Name, Type: row.Type,
		Environment: row.Environment, Status: row.Status, LastSyncAt: row.LastSyncAt,
		LastError: row.LastError, MappingCount: row.MappingCount,
	}), nil
}

// Mappings is the reconciliation surface: every mapped SKU with what the core holds, what we
// last sent, and what the channel last reported.
func (r *Repository) Mappings(ctx context.Context, channelID string, page ListParams) (MappingList, error) {
	if r == nil || dbgen.Missing(r.db) {
		return MappingList{}, ErrInconsistent
	}
	if !uuidPattern.MatchString(channelID) {
		return MappingList{}, ErrValidation
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListChannelMappingsParams{PageLimit: int32(limit)}
	if page.Cursor == "" {
		args.CursorID = pgxText("")
		args.CursorExternalSKU = pgxText("")
	} else {
		sku, id, err := cursor.DecodeString(page.Cursor)
		if err != nil {
			return MappingList{}, err
		}
		args.CursorExternalSKU = pgxText(sku)
		args.CursorID = pgxText(id)
	}
	rows, err := r.queries.ListChannelMappings(ctx, args)
	if err != nil {
		return MappingList{}, err
	}
	list := MappingList{Mappings: make([]Mapping, 0, len(rows))}
	for _, row := range rows {
		m := toMapping(row)
		// The cursor walk is scoped to one channel, but the query is not: without this the
		// second page of channel A could resume inside channel B, whose external SKUs sort
		// nearby, and hand back rows for a channel nobody asked about.
		if m.ChannelID != strings.ToLower(channelID) {
			break
		}
		list.Mappings = append(list.Mappings, m)
	}
	if len(rows) == limit {
		last := rows[len(rows)-1]
		list.NextCursor = cursor.Encode(last.ExternalSKU, last.ID)
	}
	return list, nil
}

func toChannel(row dbgen.ListChannelsRow) Channel {
	c := Channel{
		ID: row.ID, Code: row.Code, Name: row.Name, Type: row.Type,
		Environment: row.Environment, Status: row.Status, MappingCount: row.MappingCount,
	}
	if row.LastError.Valid {
		c.LastError = row.LastError.String
	}
	if row.LastSyncAt.Valid {
		c.LastSync = row.LastSyncAt.Time.UTC().Format(time.RFC3339Nano)
	}
	return c
}

func toMapping(row dbgen.ListChannelMappingsRow) Mapping {
	m := Mapping{
		ID: row.ID, ChannelID: row.ChannelID, VariantID: row.VariantID,
		ExternalSKU: row.ExternalSKU, CanonicalSKU: row.CanonicalSKU,
		Listed: row.Listed, VariantIsActive: row.IsActive, PushedVersion: row.PushedVersion,
	}
	if row.ExternalProductID.Valid {
		m.ExternalProduct = row.ExternalProductID.String
	}
	if row.ExternalVariantID.Valid {
		m.ExternalVariant = row.ExternalVariantID.String
	}
	m.PushedOnHand = int8Ptr(row.PushedOnHand)
	m.ReportedOnHand = int8Ptr(row.ReportedOnHand)
	m.CoreOnHand = int8Ptr(row.CoreOnHand)
	m.CoreReserved = int8Ptr(row.CoreReserved)
	m.CoreSafetyBuffer = int8Ptr(row.CoreSafetyBuffer)
	m.CoreVersion = int8Ptr(row.CoreVersion)
	m.Drifted, m.PushState = classify(m)
	return m
}

func int8Ptr(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

// classify is the one definition of "is this listing in sync", in one place, on the server.
//
// It answers two independent questions and returns them separately, because a listing can be
// in three of the four interesting states at once:
//
//   - Drifted is whether the channel's own answer disagrees with the core or with what was
//     pushed to it. That is the fact a reconciliation acts on.
//   - PushState is whether the delivery is up to date. A listing that is late is not yet
//     wrong; a listing that is wrong may or may not also be late, and an operator fixes the
//     two with different actions.
//
// The order below is the one thing that must not change: an unlisted or never-pushed listing
// is reported as such before anything is compared, because "nothing has been sent yet" is
// not disagreement and filing it as drift would bury the listing that really disagrees.
func classify(m Mapping) (bool, string) {
	if !m.Listed {
		return false, PushNever
	}
	if m.ReportedOnHand == nil {
		if m.PushedOnHand == nil {
			return false, PushNever
		}
		// Pushed, but the channel has not said what it holds. Unknown is not drift: there is
		// nothing to disagree with yet.
		return false, PushUnknown
	}
	drifted := false
	if m.CoreOnHand != nil && *m.ReportedOnHand != *m.CoreOnHand {
		drifted = true
	}
	if m.PushedOnHand != nil && *m.ReportedOnHand != *m.PushedOnHand {
		drifted = true
	}
	// Late is judged on VERSION, not on timestamps: two pushes can leave the database in
	// either order, and only the monotonic balance version knows which one is newer.
	if m.CoreVersion != nil && *m.CoreVersion > m.PushedVersion {
		return drifted, PushSuperseded
	}
	if drifted {
		// The delivery is current and the channel still disagrees. The push_state stays
		// "current" because the push DID land; it is the channel's own number that is wrong.
		return true, PushCurrent
	}
	return false, PushCurrent
}

// DecodePageLimit is the shared parse so every channel route refuses the same inputs.
func DecodePageLimit(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 100 {
		return 0, ErrValidation
	}
	return limit, nil
}

func pgxText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
