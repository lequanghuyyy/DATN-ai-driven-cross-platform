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
	SKU    string `json:"sku"`
	Delta  int32  `json:"delta"`
	Reason string `json:"reason"`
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
	adjustment   Adjustment
	onHandBefore int64
	replay       bool
}

// AdjustService owns the transaction for POST /api/v1/inventory/adjust.
type AdjustService struct{ pool *pgxpool.Pool }

func NewAdjustService(pool *pgxpool.Pool) *AdjustService { return &AdjustService{pool: pool} }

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
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Adjustment{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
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
		result, err = apply(ctx, q, input)
		if err != nil {
			return Adjustment{}, err
		}
		var actorID pgtype.UUID
		if principal, ok := auth.PrincipalFromContext(ctx); ok {
			_ = actorID.Scan(principal.ID)
		}
		if _, err := q.InsertInventoryAdjustment(ctx, dbgen.InsertInventoryAdjustmentParams{
			VariantID:       result.adjustment.VariantID,
			RequestKey:      key,
			Delta:           input.Delta,
			OnHandBefore:    result.onHandBefore,
			OnHandAfter:     result.adjustment.OnHand,
			Reserved:        result.adjustment.Reserved,
			SafetyBuffer:    result.adjustment.SafetyBuffer,
			AvailableToSell: result.adjustment.AvailableToSell,
			Reason:          input.Reason,
			ActorUserID:     actorID,
		}); err != nil {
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
	// A commit failure is ambiguous. The caller must retry with the SAME key only.
	if err := tx.Commit(ctx); err != nil {
		return Adjustment{}, err
	}
	return result.adjustment, nil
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
		return adjustOutcome{}, ErrInconsistent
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
	return adjustOutcome{adjustment: Adjustment{
		VariantID: variant.VariantID, SKU: input.SKU, Balance: b,
		AvailableToSell: ats, Version: int64(row.Version),
	}, onHandBefore: row.OnHand - int64(input.Delta)}, nil
}
