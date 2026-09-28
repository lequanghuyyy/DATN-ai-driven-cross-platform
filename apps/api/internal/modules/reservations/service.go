package reservations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// The service owns the transaction; all queries below use that same transaction.
// No marketplace, email or AI dependencies are available in this package.
type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type outcome struct {
	reservation Reservation
	expired     bool
}

func (s *Service) execute(ctx context.Context, operation, key, hash string, action func(pgx.Tx, *dbgen.Queries) (outcome, error)) (Reservation, error) {
	if s == nil || s.pool == nil {
		return Reservation{}, ErrUnavailable
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Reservation{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	// INSERT's unique conflict waits for the winning transaction. No committed result
	// can exist without the corresponding stock/reservation change, or vice versa.
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{Operation: operation, RequestKey: key, Fingerprint: hash})
	if err != nil {
		return Reservation{}, err
	}
	var result outcome
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: operation, RequestKey: key})
		if err != nil {
			return Reservation{}, err
		}
		if saved.Fingerprint != hash {
			return Reservation{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 && saved.HttpStatus != 410 {
			return Reservation{}, inventory.ErrInconsistent
		}
		result.reservation, err = decodeReservation(saved.Response)
		if err != nil {
			return Reservation{}, err
		}
		result.expired = saved.HttpStatus == 410
	} else {
		result, err = action(tx, q)
		if err != nil {
			return Reservation{}, err
		}
		body, err := json.Marshal(result.reservation)
		if err != nil {
			return Reservation{}, err
		}
		status := int16(200)
		if result.expired {
			status = 410
		}
		changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{Operation: operation, RequestKey: key, HttpStatus: status, Response: body})
		if err != nil {
			return Reservation{}, err
		}
		if changed != 1 {
			return Reservation{}, inventory.ErrInconsistent
		}
	}
	// A commit failure can be ambiguous: the caller must retry ONLY with the same key.
	// Never automatically replay a write with a new key or blindly retry a transaction.
	if err := tx.Commit(ctx); err != nil {
		return Reservation{}, err
	}
	if result.expired {
		return result.reservation, ErrExpired
	}
	return result.reservation, nil
}

// lockBalance serializes all writers of a variant. Even expired ACTIVE rows remain
// included in reserved until their explicit/lazy expiry transition releases them.
func lockBalance(ctx context.Context, q *dbgen.Queries, variantID string) (inventory.Balance, error) {
	row, err := q.LockReservationBalance(ctx, variantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return inventory.Balance{}, inventory.ErrInconsistent
	}
	if err != nil {
		return inventory.Balance{}, err
	}
	b := inventory.Balance{OnHand: int64(row.OnHand), Reserved: int64(row.Reserved), SafetyBuffer: int64(row.SafetyBuffer)}
	if _, err := b.AvailableToSell(); err != nil || row.Version <= 0 {
		return b, inventory.ErrInconsistent
	}
	held, err := q.ActiveReservedQuantity(ctx, variantID)
	if err != nil {
		return b, err
	}
	if held != b.Reserved {
		return b, inventory.ErrInconsistent
	}
	return b, nil
}

func (s *Service) Reserve(ctx context.Context, key string, input ReserveRequest) (Reservation, error) {
	if !keyPattern.MatchString(key) {
		return Reservation{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Reservation{}, err
	}
	hash, err := fingerprint(input)
	if err != nil {
		return Reservation{}, err
	}
	return s.execute(ctx, "reserve", key, hash, func(_ pgx.Tx, q *dbgen.Queries) (outcome, error) {
		variant, err := q.LookupReservableVariant(ctx, input.SKU)
		if errors.Is(err, pgx.ErrNoRows) {
			return outcome{}, inventory.ErrNotFound
		}
		if err != nil {
			return outcome{}, err
		}
		if !variant.IsActive {
			return outcome{}, ErrStateConflict
		}
		b, err := lockBalance(ctx, q, variant.VariantID)
		if err != nil {
			return outcome{}, err
		}
		available, _ := b.AvailableToSell()
		if input.Quantity > available {
			return outcome{}, ErrInsufficientStock
		}
		changed, err := q.IncreaseReserved(ctx, dbgen.IncreaseReservedParams{VariantID: variant.VariantID, Quantity: int32(input.Quantity)})
		if err != nil {
			return outcome{}, err
		}
		if changed != 1 {
			return outcome{}, ErrInsufficientStock
		}
		raw, err := q.InsertReservation(ctx, dbgen.InsertReservationParams{VariantID: variant.VariantID, OrderID: input.OrderID, Quantity: int32(input.Quantity), TTLSeconds: *input.TTLSeconds})
		if err != nil {
			return outcome{}, err
		}
		r, err := decodeReservation(raw)
		if err != nil {
			return outcome{}, err
		}
		if _, err := lockBalance(ctx, q, variant.VariantID); err != nil {
			return outcome{}, err
		}
		return outcome{reservation: r}, nil
	})
}

func (s *Service) Confirm(ctx context.Context, key string, input ConfirmRequest) (Reservation, error) {
	if !keyPattern.MatchString(key) || !validUUID(input.ReservationID) {
		return Reservation{}, ErrValidation
	}
	input.ReservationID = strings.ToLower(input.ReservationID)
	hash, err := fingerprint(input)
	if err != nil {
		return Reservation{}, err
	}
	return s.execute(ctx, "sell", key, hash, func(_ pgx.Tx, q *dbgen.Queries) (outcome, error) {
		// Identity lookup is non-locking. Variant/quantity are immutable in this API.
		// Every state transition must lock balance BEFORE locking the reservation row.
		variantID, err := q.ReservationVariantID(ctx, input.ReservationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return outcome{}, ErrNotFound
		}
		if err != nil {
			return outcome{}, err
		}
		b, err := lockBalance(ctx, q, variantID)
		if err != nil {
			return outcome{}, err
		}
		raw, err := q.LockReservation(ctx, input.ReservationID)
		if err != nil {
			return outcome{}, err
		}
		r, err := decodeReservation(raw)
		if err != nil {
			return outcome{}, err
		}
		if r.VariantID != variantID {
			return outcome{}, inventory.ErrInconsistent
		}
		switch r.Status {
		case "CONFIRMED":
			return outcome{reservation: r}, nil
		case "EXPIRED":
			return outcome{reservation: r, expired: true}, nil
		case "ACTIVE":
		default:
			return outcome{}, ErrStateConflict
		}
		// clock_timestamp is read AFTER both locks, not the transaction's start time.
		clock, err := q.ReservationClock(ctx)
		if err != nil {
			return outcome{}, err
		}
		if !clock.Valid {
			return outcome{}, inventory.ErrInconsistent
		}
		if b.Reserved < int64(r.Quantity) || b.OnHand < int64(r.Quantity) {
			return outcome{}, inventory.ErrInconsistent
		}
		expired := !clock.Time.Before(r.ExpiresAt)
		var changed int64
		if expired {
			changed, err = q.ReleaseExpiredQuantity(ctx, dbgen.ReleaseExpiredQuantityParams{VariantID: variantID, Quantity: r.Quantity})
		} else {
			// No ATS check: this reservation already owns quantity in reserved.
			changed, err = q.SellReserved(ctx, dbgen.SellReservedParams{VariantID: variantID, Quantity: r.Quantity})
		}
		if err != nil {
			return outcome{}, err
		}
		if changed != 1 {
			return outcome{}, inventory.ErrInconsistent
		}
		if expired {
			raw, err = q.MarkReservationExpired(ctx, dbgen.MarkReservationExpiredParams{ReservationID: r.ID, DecidedAt: clock})
		} else {
			raw, err = q.MarkReservationConfirmed(ctx, dbgen.MarkReservationConfirmedParams{ReservationID: r.ID, DecidedAt: clock})
		}
		if err != nil {
			return outcome{}, err
		}
		r, err = decodeReservation(raw)
		if err != nil {
			return outcome{}, err
		}
		if _, err := lockBalance(ctx, q, variantID); err != nil {
			return outcome{}, err
		}
		// Lazy expiry MUST COMMIT release + EXPIRED before reporting HTTP 410.
		return outcome{reservation: r, expired: expired}, nil
	})
}


// Release returns held quantity without changing physical on_hand.
// Cancel has the same balance effect but records a distinct terminal reason/state.
// Expire is an explicit expiry transition intended for a future sweeper and tests.
// All three use the same balance -> reservation lock order as Confirm.
func (s *Service) Release(ctx context.Context, key string, input LifecycleRequest) (Reservation, error) {
	return s.transition(ctx, "release", "RELEASED", key, input)
}

func (s *Service) Cancel(ctx context.Context, key string, input LifecycleRequest) (Reservation, error) {
	return s.transition(ctx, "cancel", "CANCELLED", key, input)
}

func (s *Service) Expire(ctx context.Context, key string, input LifecycleRequest) (Reservation, error) {
	return s.transition(ctx, "expire", "EXPIRED", key, input)
}

func markLifecycleState(ctx context.Context, tx pgx.Tx, reservationID, status string, decidedAt time.Time) ([]byte, error) {
	const statement = `
UPDATE reservations
SET status = $1::text, updated_at = $2::timestamptz
WHERE id = $3::text::uuid
  AND status = 'ACTIVE'
  AND (
    ($1::text = 'EXPIRED' AND expires_at <= $2::timestamptz)
    OR ($1::text IN ('RELEASED','CANCELLED') AND expires_at > $2::timestamptz)
  )
RETURNING to_jsonb(reservations)::jsonb`
	var raw []byte
	err := tx.QueryRow(ctx, statement, status, decidedAt, reservationID).Scan(&raw)
	return raw, err
}

func (s *Service) transition(ctx context.Context, operation, target, key string, input LifecycleRequest) (Reservation, error) {
	if !keyPattern.MatchString(key) {
		return Reservation{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Reservation{}, err
	}
	hash, err := fingerprint(input)
	if err != nil {
		return Reservation{}, err
	}
	return s.execute(ctx, operation, key, hash, func(tx pgx.Tx, q *dbgen.Queries) (outcome, error) {
		variantID, err := q.ReservationVariantID(ctx, input.ReservationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return outcome{}, ErrNotFound
		}
		if err != nil {
			return outcome{}, err
		}
		b, err := lockBalance(ctx, q, variantID)
		if err != nil {
			return outcome{}, err
		}
		raw, err := q.LockReservation(ctx, input.ReservationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return outcome{}, ErrNotFound
		}
		if err != nil {
			return outcome{}, err
		}
		r, err := decodeReservation(raw)
		if err != nil {
			return outcome{}, err
		}
		if r.VariantID != variantID {
			return outcome{}, inventory.ErrInconsistent
		}

		switch r.Status {
		case target:
			// Same terminal action with another idempotency key is still a no-op success.
			return outcome{reservation: r}, nil
		case "EXPIRED":
			if target == "EXPIRED" {
				return outcome{reservation: r}, nil
			}
			return outcome{reservation: r, expired: true}, nil
		case "ACTIVE":
		default:
			return outcome{}, ErrStateConflict
		}

		clock, err := q.ReservationClock(ctx)
		if err != nil {
			return outcome{}, err
		}
		if !clock.Valid {
			return outcome{}, inventory.ErrInconsistent
		}
		due := !clock.Time.Before(r.ExpiresAt)
		if target == "EXPIRED" && !due {
			return outcome{}, ErrStateConflict
		}
		finalStatus := target
		reportExpired := false
		if target != "EXPIRED" && due {
			// TTL wins at the deadline even when a release/cancel request was already waiting.
			finalStatus = "EXPIRED"
			reportExpired = true
		}
		if b.Reserved < int64(r.Quantity) {
			return outcome{}, inventory.ErrInconsistent
		}
		changed, err := q.ReleaseExpiredQuantity(ctx, dbgen.ReleaseExpiredQuantityParams{
			VariantID: variantID,
			Quantity:  r.Quantity,
		})
		if err != nil {
			return outcome{}, err
		}
		if changed != 1 {
			return outcome{}, inventory.ErrInconsistent
		}
		raw, err = markLifecycleState(ctx, tx, r.ID, finalStatus, clock.Time)
		if errors.Is(err, pgx.ErrNoRows) {
			return outcome{}, inventory.ErrInconsistent
		}
		if err != nil {
			return outcome{}, err
		}
		r, err = decodeReservation(raw)
		if err != nil {
			return outcome{}, err
		}
		if _, err := lockBalance(ctx, q, variantID); err != nil {
			return outcome{}, err
		}
		return outcome{reservation: r, expired: reportExpired}, nil
	})
}
