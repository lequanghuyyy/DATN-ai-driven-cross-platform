package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

var (
	ErrAdjustValidation    = errors.New("invalid stock adjustment")
	ErrInsufficientBuffer  = errors.New("adjustment would strand reserved or safety buffer")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different input")
	ErrUnavailable         = errors.New("inventory storage unavailable")
)

// AdjustRequest moves physical stock. Delta is signed: positive is a receipt, negative is
// an issue.
//
// Reason is the operator's justification and it is REQUIRED, bounded, and stored. This
// endpoint is one of only two routes in the whole API that write on_hand with no reservation
// behind it, so it is also the one a person has to be able to explain afterwards: an unexplained
// 40-unit drop is indistinguishable from a bug until you have the sentence that came with it.
//
// It rides on the inventory_commands row written alongside, which is what keeps this from
// becoming a second source of truth. That row previously held only a SHA-256 fingerprint —
// which proves a replay carried the same reason and nothing more — so the text itself was
// never written anywhere. Migration 00012 adds the column; this is the writer that fills it.
type AdjustRequest struct {
	SKU             string `json:"sku"`
	Delta           int32  `json:"delta"`
	Reason          string `json:"reason"`
	ExpectedVersion int64  `json:"expected_version"`
}

// maxReasonLength bounds the justification at the column width, so an unbounded blob cannot be
// written into the one table that is deliberately never pruned (see migration 00011).
const maxReasonLength = 500

// Adjustment is the post-state of one variant's balance.
type Adjustment struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	Balance
	AvailableToSell int64 `json:"available_to_sell"`
	Version         int64 `json:"version"`
}

type adjustOutcome struct {
	adjustment Adjustment
	replay     bool
	// before is the balance as it stood immediately BEFORE this adjustment. AdjustOnHand
	// returns both ends of the transition from one statement; keeping the before half here
	// is the only way the outbox can report a real transition. Reading it again afterwards
	// would return the AFTER state and write a number into the audit trail that the balance
	// never held.
	before Balance
	// beforeATS is carried beside it rather than recomputed at the call site, because the
	// call site has no way to tell a real zero from an unchecked one.
	beforeATS int64
}

// AdjustService owns the transaction for POST /api/v1/inventory/adjust.
type AdjustService struct {
	pool *pgxpool.Pool
	// events builds the transactional outbox for this call's transaction handle. Nil means
	// no outbox, which is what every caller that only wants the balance gets.
	//
	// An adjustment is the one route that moves on_hand with no reservation behind it, which
	// makes it the one most worth telling the channels about: a goods receipt that nobody
	// pushes to a storefront leaves the shop selling stock it has already sold.
	events func(*dbgen.Queries) outbox.Recorder
}

func NewAdjustService(pool *pgxpool.Pool) *AdjustService { return &AdjustService{pool: pool} }

// WithEvents returns a copy of the service that records every adjustment it makes.
func (s *AdjustService) WithEvents(factory func(*dbgen.Queries) outbox.Recorder) *AdjustService {
	if s == nil {
		return nil
	}
	copied := *s
	copied.events = factory
	return &copied
}

// Adjust applies a signed delta to on_hand.
//
// An issue may never push on_hand below reserved + safety_buffer. Doing so would strand
// other customers' holds — they would be holding stock that physically no longer exists.
// The conditional UPDATE returns no rows in that case, which surfaces as a clean 409
// rather than the database's raw CHECK violation.
//
// Every write goes through the inventory_commands claim first, so a replayed
// Idempotency-Key returns the stored response without applying the delta a second time.
func (s *AdjustService) Adjust(ctx context.Context, key string, input AdjustRequest) (Adjustment, error) {
	if s == nil || s.pool == nil {
		return Adjustment{}, ErrUnavailable
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Adjustment{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	result, err := s.AdjustTx(ctx, tx, key, input)
	if err != nil {
		return Adjustment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Adjustment{}, err
	}
	return result, nil
}

// AdjustTx applies the same audited/idempotent Core command in a caller-owned
// transaction. The caller must commit the command, ledger and outbox together.
func (s *AdjustService) AdjustTx(ctx context.Context, tx pgx.Tx, key string, input AdjustRequest) (Adjustment, error) {
	if s == nil || tx == nil {
		return Adjustment{}, ErrUnavailable
	}
	if !keyPattern.MatchString(key) {
		return Adjustment{}, ErrAdjustValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Adjustment{}, err
	}
	hash, err := fingerprint(input)
	if err != nil {
		return Adjustment{}, err
	}
	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: "adjust", RequestKey: key, Fingerprint: hash,
		// Written on the CLAIM, not on the completion. That is what makes the reason part of
		// the same atomic unit as the stock movement: if the delta rolls back, this row does
		// too, so the audit trail can never show a justification for a movement that did not
		// happen — or a movement with no justification at all.
		//
		// input.normalized() has already guaranteed this is non-blank and within the column
		// width, so an empty string here (the other eight operations) stores SQL NULL while a
		// real adjustment stores the operator's sentence.
		Reason: input.Reason,
	})
	if err != nil {
		return Adjustment{}, err
	}
	var result adjustOutcome
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: "adjust", RequestKey: key})
		if err != nil {
			return Adjustment{}, err
		}
		if saved.Fingerprint != hash {
			return Adjustment{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return Adjustment{}, ErrInconsistent
		}
		if err := json.Unmarshal(saved.Response, &result.adjustment); err != nil {
			return Adjustment{}, ErrInconsistent
		}
		result.replay = true
	} else {
		if err := assertExpectedVersion(ctx, q, input.SKU, input.ExpectedVersion); err != nil {
			return Adjustment{}, err
		}
		result, err = apply(ctx, q, input)
		if err != nil {
			return Adjustment{}, err
		}
		// The adjustment ledger row is written in the SAME transaction as the stock movement,
		// not after the commit. A separate write would let a crash leave stock moved with no
		// ledger entry, which is the one state nobody can later reconstruct.
		var actorID pgtype.UUID
		if principal, ok := auth.PrincipalFromContext(ctx); ok {
			// A principal without a parseable ID stores NULL rather than a zero UUID: the
			// ledger is still true about what moved, and the actor is honestly unknown.
			_ = actorID.Scan(principal.ID)
		}
		if _, err := q.InsertInventoryAdjustment(ctx, dbgen.InsertInventoryAdjustmentParams{
			VariantID:       result.adjustment.VariantID,
			RequestKey:      key,
			Delta:           input.Delta,
			OnHandBefore:    result.before.OnHand,
			OnHandAfter:     result.adjustment.OnHand,
			Reserved:        result.adjustment.Reserved,
			SafetyBuffer:    result.adjustment.SafetyBuffer,
			AvailableToSell: result.adjustment.AvailableToSell,
			Reason:          input.Reason,
			ActorUserID:     actorID,
			BatchID:         pgtype.UUID{},
		}); err != nil {
			return Adjustment{}, err
		}
		// Recorded inside this transaction, never after the commit: an event written once the
		// transaction is closed describes a change that may never have happened.
		if err := s.record(ctx, q, input, result); err != nil {
			return Adjustment{}, err
		}
		body, err := json.Marshal(result.adjustment)
		if err != nil {
			return Adjustment{}, err
		}
		changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
			Operation: "adjust", RequestKey: key, HttpStatus: 200, Response: body,
		})
		if err != nil {
			return Adjustment{}, err
		}
		if changed != 1 {
			return Adjustment{}, ErrInconsistent
		}
	}
	return result.adjustment, nil
}

func assertExpectedVersion(ctx context.Context, q *dbgen.Queries, sku string, expected int64) error {
	variants, err := q.InventoryVariantsBySKUs(ctx, []string{sku})
	if err != nil {
		return err
	}
	if len(variants) != 1 {
		return ErrNotFound
	}
	variant := variants[0]
	if !variant.IsActive.Bool {
		return ErrInactiveSKU
	}
	if !variant.HasBalance || variant.Version < 1 {
		return ErrInconsistent
	}
	var id pgtype.UUID
	if err := id.Scan(variant.VariantID); err != nil {
		return ErrInconsistent
	}
	locked, err := q.LockInventoryBalancesByIDs(ctx, []pgtype.UUID{id})
	if err != nil {
		return err
	}
	if len(locked) != 1 {
		return ErrInconsistent
	}
	if locked[0].Version != expected {
		return ErrStaleInventory
	}
	return nil
}

// record writes the outbox event for one adjustment, from the before/after pair
// AdjustOnHand returned from a single statement.
func (s *AdjustService) record(ctx context.Context, q *dbgen.Queries, input AdjustRequest, result adjustOutcome) error {
	if s.events == nil {
		return nil
	}
	before, beforeATS, after := result.before, result.beforeATS, result.adjustment
	return s.events(q).Record(ctx, outbox.Event{
		VariantID: after.VariantID, SKU: input.SKU,
		Operation: outbox.OpAdjusted, Source: outbox.SourceAdjust,
		Before: outbox.Snapshot{
			OnHand: before.OnHand, Reserved: before.Reserved,
			SafetyBuffer: before.SafetyBuffer, AvailableToSell: beforeATS,
		},
		After: outbox.Snapshot{
			OnHand: after.OnHand, Reserved: after.Reserved,
			SafetyBuffer: after.SafetyBuffer, AvailableToSell: after.AvailableToSell,
		},
		Version: after.Version,
	})
}

func apply(ctx context.Context, q *dbgen.Queries, input AdjustRequest) (adjustOutcome, error) {
	variant, err := q.LookupReservableVariant(ctx, input.SKU)
	if errors.Is(err, pgx.ErrNoRows) {
		return adjustOutcome{}, ErrNotFound
	}
	if err != nil {
		return adjustOutcome{}, err
	}
	// The conditional UPDATE is what enforces the floor; the predicate below is only a
	// friendlier first rejection for an inactive product.
	if !variant.IsActive {
		return adjustOutcome{}, ErrInactiveSKU
	}
	row, err := q.AdjustOnHand(ctx, dbgen.AdjustOnHandParams{VariantID: variant.VariantID, Delta: input.Delta})
	if errors.Is(err, pgx.ErrNoRows) {
		return adjustOutcome{}, ErrInsufficientBuffer
	}
	if err != nil {
		return adjustOutcome{}, err
	}
	// No conversion: the balance columns are bigint (migration 00013), so these match the
	// int64 fields of Balance directly.
	b := Balance{OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer}
	ats, err := b.AvailableToSell()
	if err != nil || row.Version < 1 || ats != int64(row.AvailableToSell) {
		return adjustOutcome{}, ErrInconsistent
	}
	// The previous side of the same statement. Its NULLs are checked rather than read as
	// zeros: the CTE saw the row a moment ago, so a NULL means the row vanished between the
	// two halves of one statement, which the row lock makes impossible — and if it somehow
	// did, "previous stock was zero" would be a worse answer than refusing.
	if !row.PreviousOnHand.Valid || !row.PreviousReserved.Valid || !row.PreviousSafetyBuffer.Valid {
		return adjustOutcome{}, ErrInconsistent
	}
	previous := Balance{
		OnHand: row.PreviousOnHand.Int64, Reserved: row.PreviousReserved.Int64,
		SafetyBuffer: row.PreviousSafetyBuffer.Int64,
	}
	previousATS, err := previous.AvailableToSell()
	if err != nil {
		return adjustOutcome{}, ErrInconsistent
	}
	return adjustOutcome{adjustment: Adjustment{
		VariantID: variant.VariantID, SKU: input.SKU, Balance: b,
		AvailableToSell: ats, Version: int64(row.Version),
	}, before: previous, beforeATS: previousATS}, nil
}
