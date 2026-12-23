package onboarding

import (
	"context"
	"fmt"
	"time"
)

func handoffTransition(t CutoverTarget, observed int64) int64 {
	if t.Platform == "tiki" {
		return 0
	}
	if t.Proposed != nil && *t.Proposed < observed {
		return *t.Proposed
	}
	return observed
}
func (w *HandoffWorker) remotePhase(ctx context.Context, r handoffRecord, phase string) error {
	for _, t := range handoffTargets(r.Data) {
		if !t.InWriteScope {
			continue
		}
		if t.Proposed == nil {
			return ErrSessionInvalid
		}
		target := *t.Proposed
		before := handoffTransition(t, r.Data.InitialObserved[t.ListingID])
		if phase == "DECREASE" {
			target = before
			before = r.Data.InitialObserved[t.ListingID]
		}
		if e := w.guard(ctx, r, true); e != nil {
			return e
		}
		_, e := w.Service.pool.Exec(ctx, `INSERT INTO onboarding_cutover_steps(execution_id,listing_id,phase,target_quantity,expected_before) VALUES($1::uuid,$2::uuid,$3,$4,$5) ON CONFLICT DO NOTHING`, r.View.ID, t.ListingID, phase, target, before)
		if e != nil {
			return e
		}
		var status string
		var savedTarget, savedBefore int64
		e = w.Service.pool.QueryRow(ctx, `SELECT status,target_quantity,expected_before FROM onboarding_cutover_steps WHERE execution_id=$1::uuid AND listing_id=$2::uuid AND phase=$3`, r.View.ID, t.ListingID, phase).Scan(&status, &savedTarget, &savedBefore)
		if e != nil {
			return e
		}
		if savedTarget != target || savedBefore != before {
			return ErrSessionStale
		}
		o, e := w.observe(ctx, r, t, true)
		if e != nil {
			return e
		}
		if o.Quantity != target {
			if status == "VERIFIED" || o.Quantity != before {
				return ErrSessionStale
			}
			if phase == "INCREASE" {
				if e = w.verifyDecreases(ctx, r, t.ListingID); e != nil {
					return e
				}
			}
			tag, e := w.Service.pool.Exec(ctx, `UPDATE onboarding_cutover_steps SET status='SENDING',attempts=attempts+1,updated_at=clock_timestamp() WHERE execution_id=$1::uuid AND listing_id=$2::uuid AND phase=$3 AND EXISTS(SELECT 1 FROM onboarding_cutover_executions e WHERE e.id=execution_id AND e.lease_token=$4::uuid AND e.lease_until>clock_timestamp())`, r.View.ID, t.ListingID, phase, r.Token)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return ErrLeaseLost
			}
			if e = w.boundary("BEFORE_WRITE_" + phase); e != nil {
				return e
			}
			scope := w.scope(r, true)
			if e = scope.Guard(ctx); e != nil {
				return e
			}
			if e = w.Provider.VerifyControl(ctx, scope, r.Data.Control); e != nil {
				return e
			}
			key := "cutover:" + sessionHash([]any{r.View.ID, r.View.PreviewID, t.ListingID, phase, target})
			if e = w.Provider.SetQuantity(ctx, scope, t, target, key); e != nil {
				cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
				_, _ = w.Service.pool.Exec(cleanup, `UPDATE onboarding_cutover_steps SET status='UNKNOWN',updated_at=clock_timestamp() WHERE execution_id=$1::uuid AND listing_id=$2::uuid AND phase=$3 AND status='SENDING'`, r.View.ID, t.ListingID, phase)
				cancel()
				return e
			}
			if e = w.boundary("AFTER_WRITE_" + phase); e != nil {
				return e
			}
			o, e = w.observe(ctx, r, t, true)
			if e != nil {
				return e
			}
			if o.Quantity != target {
				return ErrSessionStale
			}
		}
		tx, e := w.Service.pool.Begin(ctx)
		if e != nil {
			return e
		}
		if e = w.authorized(ctx, tx, r); e != nil {
			rollbackSession(tx)
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE onboarding_cutover_steps SET status='VERIFIED',observed_quantity=$4,receipt=$5,updated_at=clock_timestamp() WHERE execution_id=$1::uuid AND listing_id=$2::uuid AND phase=$3`, r.View.ID, t.ListingID, phase, o.Quantity, handoffJSON(o))
		if e == nil {
			e = handoffAudit(ctx, tx, r.View.ID, r.Actor, "VERIFIED_"+phase, o)
		}
		if e != nil {
			rollbackSession(tx)
			return e
		}
		if e = tx.Commit(ctx); e != nil {
			return e
		}
		if e = w.boundary("VERIFIED_" + phase); e != nil {
			return e
		}
	}
	return nil
}
func (w *HandoffWorker) verifyDecreases(ctx context.Context, r handoffRecord, current string) error {
	for _, t := range handoffTargets(r.Data) {
		expected := r.Data.InitialObserved[t.ListingID]
		if t.InWriteScope {
			var status string
			e := w.Service.pool.QueryRow(ctx, `SELECT status,target_quantity FROM onboarding_cutover_steps WHERE execution_id=$1::uuid AND listing_id=$2::uuid AND phase='DECREASE'`, r.View.ID, t.ListingID).Scan(&status, &expected)
			if e != nil {
				return e
			}
			if status != "VERIFIED" {
				return ErrSessionStale
			}
			var increased bool
			e = w.Service.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_cutover_steps WHERE execution_id=$1::uuid AND listing_id=$2::uuid AND phase='INCREASE' AND status='VERIFIED')`, r.View.ID, t.ListingID).Scan(&increased)
			if e != nil {
				return e
			}
			if increased && t.Proposed != nil {
				expected = *t.Proposed
			}
		}
		o, e := w.observe(ctx, r, t, true)
		if e != nil {
			return e
		}
		if o.Quantity != expected {
			return ErrSessionStale
		}
	}
	return nil
}
func (w *HandoffWorker) verifyFinal(ctx context.Context, r handoffRecord) error {
	for _, t := range handoffTargets(r.Data) {
		expected := r.Data.InitialObserved[t.ListingID]
		if t.InWriteScope {
			var status string
			if e := w.Service.pool.QueryRow(ctx, `SELECT status,target_quantity FROM onboarding_cutover_steps WHERE execution_id=$1::uuid AND listing_id=$2::uuid AND phase='INCREASE'`, r.View.ID, t.ListingID).Scan(&status, &expected); e != nil {
				return e
			}
			if status != "VERIFIED" {
				return ErrSessionStale
			}
		}
		o, e := w.observe(ctx, r, t, true)
		if e != nil {
			return e
		}
		if o.Quantity != expected {
			return fmt.Errorf("final readback mismatch")
		}
	}
	return nil
}
func (w *HandoffWorker) finish(ctx context.Context, r handoffRecord) error {
	tx, e := w.Service.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if e = w.authorized(ctx, tx, r); e != nil {
		return e
	}
	for _, row := range r.Data.Rows {
		if _, e = tx.Exec(ctx, `SELECT 1 FROM inventory_balances WHERE variant_id=$1::uuid FOR UPDATE`, row.VariantID); e != nil {
			return e
		}
	}
	var now time.Time
	if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
		return e
	}
	loaded, e := loadCutover(ctx, tx, r.View.SessionID, r.Data.Input, now)
	if e != nil {
		return e
	}
	if sessionHash(loaded.Rows) != r.Expected {
		return ErrSessionStale
	}
	if _, e = tx.Exec(ctx, `UPDATE sync_events SET state='delivered',delivered_at=clock_timestamp(),lease_until=NULL,last_error=NULL WHERE cutover_execution_id=$1::uuid AND state IN ('pending','failed')`, r.View.ID); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `DELETE FROM onboarding_cutover_write_fences WHERE execution_id=$1::uuid`, r.View.ID); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `DELETE FROM onboarding_cutover_variant_claims WHERE execution_id=$1::uuid`, r.View.ID); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET phase='DONE',status='VERIFIED',lease_token=NULL,lease_until=NULL,safe_reason='',revision=revision+1,updated_at=clock_timestamp() WHERE id=$1::uuid AND lease_token=$2::uuid`, r.View.ID, r.Token)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	if e = handoffAudit(ctx, tx, r.View.ID, r.Actor, "VERIFIED", map[string]any{"core_applied": r.View.CoreApplied, "checkout_released": true}); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
