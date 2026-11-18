package reservations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// The reads live in their own file because they are not part of the write lifecycle. Every
// method here is a plain SELECT outside any transaction: nothing in a read needs a lock, and
// opening a transaction to take one would only add ways for an audit page to block a sale.

// Get reads one hold for auditing.
//
// The read is deliberately outside the idempotency machinery. That machinery exists so a
// retry of a WRITE cannot apply it twice, and its mechanism is a UNIQUE claim inserted before
// the work. There is no retry hazard in reading a row, and inserting a claim row per audit
// read would grow inventory_commands without bound for no benefit.
func (s *Service) Get(ctx context.Context, reservationID string) (ReservationView, error) {
	if s == nil || s.pool == nil {
		return ReservationView{}, ErrUnavailable
	}
	if !validUUID(reservationID) {
		return ReservationView{}, ErrValidation
	}
	row, err := dbgen.New(s.pool).GetReservation(ctx, strings.ToLower(reservationID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ReservationView{}, ErrNotFound
	}
	if err != nil {
		return ReservationView{}, err
	}
	return toView(row), nil
}

// List walks the hold ledger newest first.
//
// Keyset, never OFFSET, for the reason every other list in this API uses one: a page window
// that shifts under the reader turns "what happened next" into a different question on each
// page. Here the shift is not hypothetical — the sweeper is actively expiring rows while a
// walk is in progress, and EXPIRED rows sort into a different part of the ordering than ACTIVE
// ones once their updated_at moves. An offset walk over that would skip and repeat.
func (s *Service) List(ctx context.Context, page ListParams) (ReservationList, error) {
	if s == nil || s.pool == nil {
		return ReservationList{}, ErrUnavailable
	}
	page, err := page.normalized()
	if err != nil {
		return ReservationList{}, err
	}
	args := dbgen.ListReservationsParams{PageLimit: int32(page.Limit)}
	// A cursor is a validated (created_at, id) pair. Absent means "start from the newest",
	// which the keyset predicate expresses as the maximum possible timestamp and the maximum
	// uuid. Anything that fails to decode is a 400, never a silent reset to page 1 — a reset
	// cursor makes page 2 look like page 1 and hides rows forever.
	if page.Cursor == "" {
		args.CursorCreatedAt = pgtype.Timestamptz{Time: time.Unix(1<<40, 0).UTC(), Valid: true}
		args.CursorID = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	} else {
		createdAt, id, err := cursor.DecodeTime(page.Cursor)
		if err != nil {
			return ReservationList{}, err
		}
		args.CursorCreatedAt = pgtype.Timestamptz{Time: createdAt, Valid: true}
		args.CursorID = id
	}
	if len(page.Status) > 0 {
		args.StatusFilter = page.Status
	}
	if page.VariantID != "" {
		args.VariantFilter = pgtype.Text{String: page.VariantID, Valid: true}
	}
	if page.OrderID != "" {
		args.OrderFilter = pgtype.Text{String: page.OrderID, Valid: true}
	}
	rows, err := dbgen.New(s.pool).ListReservations(ctx, args)
	if err != nil {
		return ReservationList{}, err
	}
	list := ReservationList{Reservations: make([]ReservationView, 0, len(rows))}
	if page.VariantID != "" {
		activeCount, err := dbgen.New(s.pool).CountActiveReservationsByVariant(ctx, page.VariantID)
		if err != nil {
			return ReservationList{}, err
		}
		list.ActiveCount = &activeCount
	}
	for _, row := range rows {
		list.Reservations = append(list.Reservations, toListView(row))
	}
	// A full page means there may be more. The cursor resumes strictly after the LAST row
	// returned, which is why the keyset order must be total — created_at alone is not, because
	// one order's lines are held in a single transaction and share a timestamp.
	if len(rows) == page.Limit {
		last := rows[len(rows)-1]
		if last.CreatedAt.Valid {
			list.NextCursor = cursor.Encode(last.CreatedAt.Time.UTC().Format(time.RFC3339Nano), last.ID)
		}
	}
	return list, nil
}

func toView(row dbgen.GetReservationRow) ReservationView {
	return toViewOf(row.ID, row.RVariantID, row.SKU, row.ROrderID, row.Quantity, row.Status,
		row.CreatedAt, row.ExpiresAt, row.UpdatedAt, row.ConfirmedAt,
		row.IsDue, row.IsHeld, row.HasOrder, row.OrderReference)
}

func toListView(row dbgen.ListReservationsRow) ReservationView {
	return toViewOf(row.ID, row.RVariantID, row.SKU, row.ROrderID, row.Quantity, row.Status,
		row.CreatedAt, row.ExpiresAt, row.UpdatedAt, row.ConfirmedAt,
		row.IsDue, row.IsHeld, row.HasOrder, row.OrderReference)
}

// toViewOf is shared because sqlc gives Get and List distinct row types with identical fields.
// Duplicating the mapping would be two places to forget a column — and the last time a field
// was added to a view and not to the list mapper, the audit page and the ledger page silently
// disagreed about the same row.
func toViewOf(id, variantID, sku, orderID string, quantity int32, status string,
	createdAt, expiresAt, updatedAt, confirmedAt pgtype.Timestamptz,
	isDue, isHeld, hasOrder bool, orderReference pgtype.Text) ReservationView {
	view := ReservationView{
		Reservation: Reservation{
			ID: id, VariantID: variantID, OrderID: orderID, Quantity: quantity,
			Status: status,
		},
		SKU: sku, IsDue: isDue, IsHeld: isHeld, HasOrder: hasOrder,
	}
	if createdAt.Valid {
		view.CreatedAt = createdAt.Time.UTC()
	}
	if expiresAt.Valid {
		view.ExpiresAt = expiresAt.Time.UTC()
	}
	if updatedAt.Valid {
		view.UpdatedAt = updatedAt.Time.UTC()
	}
	if confirmedAt.Valid {
		ts := confirmedAt.Time.UTC()
		view.ConfirmedAt = &ts
	}
	if orderReference.Valid {
		ref := orderReference.String
		view.OrderReference = &ref
	}
	return view
}
