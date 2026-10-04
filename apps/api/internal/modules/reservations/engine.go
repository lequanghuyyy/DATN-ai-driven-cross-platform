package reservations

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// TxEngine runs the sell invariant on a transaction the CALLER owns.
//
// Service uses it internally; orders.Service uses it to hold and sell every line of a
// multi-line order inside one transaction. There is deliberately no second copy of this
// logic: the balance check, the deadline rule and the reservation transitions are the
// hardest code in this repository, and duplicating them is how the two paths would
// drift apart.
//
// The caller owns lock ordering. Every call that locks a balance row must do so in
// ascending variant_id order (see LockBalances). Locking two variants in different
// orders is a textbook deadlock, and no single-variant caller can get it wrong on its own.
type TxEngine struct {
	q *dbgen.Queries
}

// NewTxEngine binds the engine to a caller-owned transaction.
func NewTxEngine(q *dbgen.Queries) *TxEngine { return &TxEngine{q: q} }

// LockBalances takes the write lock for each variant and returns them by variant id.
//
// The ordering happens HERE, in Go, not in SQL. "SELECT ... ORDER BY variant_id FOR
// UPDATE" does not guarantee lock acquisition order: PostgreSQL is free to place the sort
// either before or after the LockRows node depending on the plan shape, so two concurrent
// multi-line orders can still deadlock. An explicit loop makes the order observable and
// reuses a query that is already proven under the contention suite.
//
// A missing balance row is an integrity error, never a zero-stock record.
func (e *TxEngine) LockBalances(ctx context.Context, variantIDs []string) (map[string]inventory.Balance, error) {
	return e.lockBalances(ctx, variantIDs, true)
}

// lockBalancesRelaxed is LockBalances without the reserved-versus-ACTIVE-reservations
// check. Confirm needs it: it must lock the balance BEFORE the reservation row, and that
// ordering means it cannot distinguish "balance is inconsistent" from "row is already
// terminal" until it has read the row. It runs the skipped check itself afterwards via
// VerifyHold.
func (e *TxEngine) lockBalancesRelaxed(ctx context.Context, variantIDs []string) (map[string]inventory.Balance, error) {
	return e.lockBalances(ctx, variantIDs, false)
}

// LockExpiredBalances locks a set of variants in the canonical ascending order WITHOUT the
// reserved-versus-ACTIVE-holds check, for a caller that is about to RELEASE holds rather
// than create them.
//
// The sweeper needs this from the opposite direction to Confirm. A batch of due holds is
// by definition not yet reflected in any ACTIVE total that matches `reserved`, because
// releasing them is precisely what is about to happen — a strict lock would reject every
// batch the sweeper exists to release.
func (e *TxEngine) LockExpiredBalances(ctx context.Context, variantIDs []string) (map[string]inventory.Balance, error) {
	return e.lockBalances(ctx, variantIDs, false)
}

func (e *TxEngine) lockBalances(ctx context.Context, variantIDs []string, verifyHold bool) (map[string]inventory.Balance, error) {
	ids := append([]string(nil), variantIDs...)
	sort.Strings(ids)
	locked := make(map[string]inventory.Balance, len(ids))
	for _, id := range ids {
		if _, seen := locked[id]; seen {
			continue
		}
		balance, err := lockBalance(ctx, e.q, id, verifyHold)
		if err != nil {
			return nil, err
		}
		locked[id] = balance
	}
	return locked, nil
}

// VerifyHold runs the reserved-versus-ACTIVE-reservations check that a relaxed lock
// skipped. Call it once the caller has resolved the reservation state.
func (e *TxEngine) VerifyHold(ctx context.Context, variantID string) (inventory.Balance, error) {
	return lockBalance(ctx, e.q, variantID, true)
}

// balanceForSell returns the balance as of right now.
//
// The caller MUST already hold this variant's balance lock, so this is a refresh of a
// row the transaction owns, not a new acquisition — it cannot create a lock cycle. It
// has to happen here rather than being passed in: an order holds and then sells inside
// one transaction, so any snapshot taken before the Hold is stale, and a stale reserved
// makes a brand-new hold look like it is not covered by anything.
func (e *TxEngine) balanceForSell(ctx context.Context, variantID string) (inventory.Balance, error) {
	return lockBalance(ctx, e.q, variantID, true)
}

// Hold reserves quantity for one variant and returns the new ACTIVE reservation.
//
// The caller must already hold that variant's balance lock. The reservation row is
// inserted AFTER the lock is acquired, so a caller that blocks on a lock does not yet
// own a row that could expire underneath it.
func (e *TxEngine) Hold(ctx context.Context, variantID, orderID string, quantity int64, ttl time.Duration) (Reservation, error) {
	b, err := lockBalance(ctx, e.q, variantID, true)
	if err != nil {
		return Reservation{}, err
	}
	available, err := b.AvailableToSell()
	if err != nil {
		return Reservation{}, err
	}
	if quantity > available {
		return Reservation{}, ErrInsufficientStock
	}
	changed, err := e.q.IncreaseReserved(ctx, dbgen.IncreaseReservedParams{VariantID: variantID, Quantity: int32(quantity)})
	if err != nil {
		return Reservation{}, err
	}
	if changed != 1 {
		return Reservation{}, ErrInsufficientStock
	}
	raw, err := e.q.InsertReservation(ctx, dbgen.InsertReservationParams{
		VariantID:  variantID,
		OrderID:    orderID,
		Quantity:   int32(quantity),
		TTLSeconds: int32(ttl / time.Second),
	})
	if err != nil {
		return Reservation{}, err
	}
	r, err := decodeReservation(raw)
	if err != nil {
		return Reservation{}, err
	}
	if _, err := lockBalance(ctx, e.q, variantID, true); err != nil {
		return Reservation{}, err
	}
	return r, nil
}

// Sell converts an ACTIVE hold into a real decrement of on_hand.
//
// The caller must already hold the variant's balance lock; Sell re-reads that row rather
// than taking it, so the numbers it checks are the ones in effect at this instant. The
// deadline is decided by the database clock read AFTER the locks, never by process time.
// ATS is deliberately not re-checked: this hold already owns its quantity in reserved.
func (e *TxEngine) Sell(ctx context.Context, reservationID string) (Reservation, error) {
	raw, err := e.q.LockReservation(ctx, reservationID)
	if err != nil {
		return Reservation{}, err
	}
	r, err := decodeReservation(raw)
	if err != nil {
		return Reservation{}, err
	}
	// The state verdict comes FIRST. A row that already reached a terminal state is
	// answered from the state alone; only an ACTIVE hold is checked against the balance.
	// Checking reserved/on_hand against quantity before this point made a RELEASED or
	// CANCELLED row report ErrInconsistent instead of ErrStateConflict whenever reserved
	// no longer covered it, which is exactly what
	// TestTerminalStatesCannotBeConfirmed sets up.
	switch r.Status {
	case "CONFIRMED":
		return r, nil
	case "EXPIRED":
		return r, ErrExpired
	case "ACTIVE":
	default:
		return Reservation{}, ErrStateConflict
	}
	// Read the balance only after the state is known, so a terminal row still answers
	// from its state alone.
	b, err := e.balanceForSell(ctx, r.VariantID)
	if err != nil {
		return Reservation{}, err
	}
	if b.Reserved < int64(r.Quantity) || b.OnHand < int64(r.Quantity) {
		return r, inventory.ErrInconsistent
	}
	// clock_timestamp is read AFTER both locks, not the transaction's start time.
	clock, err := e.q.ReservationClock(ctx)
	if err != nil {
		return Reservation{}, err
	}
	if !clock.Valid {
		return Reservation{}, inventory.ErrInconsistent
	}
	expired := !clock.Time.Before(r.ExpiresAt)
	if expired {
		changed, err := e.q.ReleaseExpiredQuantity(ctx, dbgen.ReleaseExpiredQuantityParams{VariantID: r.VariantID, Quantity: r.Quantity})
		if err != nil {
			return Reservation{}, err
		}
		if changed != 1 {
			return Reservation{}, inventory.ErrInconsistent
		}
		raw, err = e.q.MarkReservationExpired(ctx, dbgen.MarkReservationExpiredParams{ReservationID: r.ID, DecidedAt: clock})
		if err != nil {
			return Reservation{}, err
		}
	} else {
		changed, err := e.q.SellReserved(ctx, dbgen.SellReservedParams{VariantID: r.VariantID, Quantity: r.Quantity})
		if err != nil {
			return Reservation{}, err
		}
		if changed != 1 {
			return Reservation{}, inventory.ErrInconsistent
		}
		raw, err = e.q.MarkReservationConfirmed(ctx, dbgen.MarkReservationConfirmedParams{ReservationID: r.ID, DecidedAt: clock})
		if err != nil {
			return Reservation{}, err
		}
	}
	sold, err := decodeReservation(raw)
	if err != nil {
		return Reservation{}, err
	}
	if _, err := lockBalance(ctx, e.q, r.VariantID, true); err != nil {
		return Reservation{}, err
	}
	// Lazy expiry MUST COMMIT the release + EXPIRED transition before the caller is told.
	if expired {
		return sold, ErrExpired
	}
	return sold, nil
}

// lockBalance serializes all writers of a variant. Even expired ACTIVE rows remain
// included in reserved until their explicit/lazy expiry transition releases them.
//
// verifyHold is the one check that compares reserved against the sum of ACTIVE
// reservations. It is skipped only when the caller has already locked the reservation
// row and needs the state verdict to win over this self-consistency check — see
// TestTerminalStatesCannotBeConfirmed, which deliberately leaves reserved=0 behind an
// ACTIVE row and still expects ErrStateConflict rather than ErrInconsistent. The caller
// is responsible for running this check itself once the state has been resolved.
func lockBalance(ctx context.Context, q *dbgen.Queries, variantID string, verifyHold bool) (inventory.Balance, error) {
	row, err := q.LockReservationBalance(ctx, variantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return inventory.Balance{}, inventory.ErrInconsistent
	}
	if err != nil {
		return inventory.Balance{}, err
	}
	// No conversion: inventory_balances columns are bigint (migration 00013), so the row
	// types already match inventory.Balance. The int64(...) casts that used to be here
	// existed only to widen the int32 columns; leaving them would imply a narrowing that
	// no longer happens anywhere.
	b := inventory.Balance{OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer}
	if _, err := b.AvailableToSell(); err != nil || row.Version <= 0 {
		return b, inventory.ErrInconsistent
	}
	held, err := q.ActiveReservedQuantity(ctx, variantID)
	if err != nil {
		return b, err
	}
	if verifyHold && held != b.Reserved {
		return b, inventory.ErrInconsistent
	}
	return b, nil
}
