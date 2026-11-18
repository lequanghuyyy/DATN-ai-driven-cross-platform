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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

// The service owns the transaction; all queries below use that same transaction.
// No marketplace, email or AI dependencies are available in this package.
type Service struct {
	pool *pgxpool.Pool
	// events builds the outbox for a transaction handle. Nil means no outbox, which is what
	// every caller that only cares about the reservation lifecycle gets.
	//
	// It is a factory taking the transaction rather than a Recorder for the reason that
	// matters most here: a Recorder bound to a pool would write through a DIFFERENT
	// connection, and could commit an event for a transaction that then rolls back.
	events func(*dbgen.Queries) outbox.Recorder
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// WithEvents returns a service that records every stock change it makes.
//
// It returns a copy rather than mutating, because a service is shared by every HTTP request
// and flipping its recorder on at runtime would mean a sale could commit with or without an
// event depending on which request happened to run first.
func (s *Service) WithEvents(factory func(*dbgen.Queries) outbox.Recorder) *Service {
	if s == nil {
		return nil
	}
	copied := *s
	copied.events = factory
	return &copied
}

func (s *Service) engine(q *dbgen.Queries) *TxEngine {
	if s.events == nil {
		return NewTxEngine(q)
	}
	return NewTxEngineRecording(q, s.events(q))
}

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
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: operation, RequestKey: key, Fingerprint: hash,
		// A hold is not a human decision needing justification — the reservation row IS the
		// record, and inventory_commands_reason_not_blank would reject a blank one anyway.
		// "adjust" is the one operation that carries a reason; see inventory/adjust.go.
		Reason: "",
	})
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

// Reserve holds quantity for one SKU. The balance check and reservation transition are
// delegated to TxEngine so that the single-SKU path and the order path cannot diverge.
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
	return s.execute(ctx, "reserve", key, hash, func(tx pgx.Tx, q *dbgen.Queries) (outcome, error) {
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
		engine := s.engine(q)
		if _, err := engine.LockBalances(ctx, []string{variant.VariantID}); err != nil {
			return outcome{}, err
		}
		if err := guardStandaloneSale(ctx, tx, variant.VariantID); err != nil {
			return outcome{}, err
		}
		r, err := engine.Hold(ctx, variant.VariantID, input.OrderID, input.Quantity,
			time.Duration(*input.TTLSeconds)*time.Second)
		if errors.Is(err, ErrExpired) {
			return outcome{reservation: r, expired: true}, nil
		}
		if err != nil {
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
	return s.execute(ctx, "sell", key, hash, func(tx pgx.Tx, q *dbgen.Queries) (outcome, error) {
		// Identity lookup is non-locking. Variant/quantity are immutable in this API.
		// Active sells lock Core balance, then POS allocation, then the reservation row.
		variantID, err := q.ReservationVariantID(ctx, input.ReservationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return outcome{}, ErrNotFound
		}
		if err != nil {
			return outcome{}, err
		}
		engine := s.engine(q)
		// Lock order is NOT negotiable: balance first, then POS allocation, then the reservation row.
		// lockBalance() itself reads reservations while holding the balance lock, so
		// taking the reservation lock first creates a real cycle — the confirmation
		// and expiry contention tests deadlock the moment it is reversed.
		//
		// The hold self-consistency check is deferred rather than dropped: the caller
		// asked "can this reservation be confirmed", and TestTerminalStatesCannotBeConfirmed
		// requires ErrStateConflict to win over ErrInconsistent when reserved and the
		// ACTIVE rows disagree. Sell re-reads the balance with its check switched back on
		// once the state is known, so the check is neither skipped nor duplicated.
		if _, err := engine.lockBalancesRelaxed(ctx, []string{variantID}); err != nil {
			return outcome{}, err
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM reservations WHERE id=$1::uuid`, input.ReservationID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
			return outcome{}, ErrNotFound
		} else if err != nil {
			return outcome{}, err
		}
		if status == "ACTIVE" {
			if err := guardStandaloneSale(ctx, tx, variantID); err != nil {
				return outcome{}, err
			}
		}
		// A replayed key or a row that already reached a terminal state is a no-op
		// success, not a failure.
		existing, err := q.LockReservation(ctx, input.ReservationID)
		if err != nil {
			return outcome{}, err
		}
		current, err := decodeReservation(existing)
		if err != nil {
			return outcome{}, err
		}
		if current.VariantID != variantID {
			return outcome{}, inventory.ErrInconsistent
		}
		switch current.Status {
		case "CONFIRMED":
			return outcome{reservation: current}, nil
		case "EXPIRED":
			return outcome{reservation: current, expired: true}, nil
		}
		r, err := engine.Sell(ctx, input.ReservationID)
		if errors.Is(err, ErrExpired) {
			return outcome{reservation: r, expired: true}, nil
		}
		if err != nil {
			return outcome{}, err
		}
		return outcome{reservation: r}, nil
	})
}

// The reservation endpoints have no POS order identity, so they cannot consume a
// dedicated POS grant. SHARED variants retain the legacy reservation lifecycle.
func guardStandaloneSale(ctx context.Context, tx pgx.Tx, variantID string) error {
	state, err := posquota.NewRepository(tx).Lock(ctx, variantID)
	if err != nil {
		return err
	}
	if state.TransitionState == posquota.Pending {
		return posquota.ErrTransitionPending
	}
	if state.Mode == posquota.Dedicated {
		return posquota.ErrCheckoutRequired
	}
	return nil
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
		b, beforeVersion, err := lockBalance(ctx, q, variantID, true)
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
		after, afterVersion, err := lockBalance(ctx, q, variantID, true)
		if err != nil {
			return outcome{}, err
		}
		// The event names what actually happened, not what was asked for. A release that
		// arrived past its deadline performs an expiry, and logging it as a release would
		// make the Sync Center's history contradict the reservation ledger directly above it.
		recorded := outbox.OpReleased
		switch {
		case finalStatus == "CANCELLED":
			recorded = outbox.OpCancelled
		case finalStatus == "EXPIRED":
			recorded = outbox.OpExpired
		}
		// The recorder is built HERE, from the transaction handle, rather than being held on
		// the service: an event written through a different connection could commit when this
		// transaction rolls back, which is the one thing the outbox cannot allow.
		var recorder outbox.Recorder = outbox.NewSQLRecorder(q)
		if s.events != nil {
			recorder = s.events(q)
		}
		if err := NewTxEngineRecording(q, recorder).record(ctx, variantID, r.ID, recorded,
			outbox.SourceReservation, b, beforeVersion, after, afterVersion); err != nil {
			return outcome{}, err
		}
		return outcome{reservation: r, expired: reportExpired}, nil
	})
}
