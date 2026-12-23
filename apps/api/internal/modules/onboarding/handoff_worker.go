package onboarding

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrHandoffCrash = errors.New("simulated cutover process death")

type HandoffWorker struct {
	Service  *HandoffService
	Provider HandoffProvider
	Readers  map[string]NativeReader
	// Tests may stop at a durable boundary to simulate process death. Production
	// leaves this nil; it never changes the operation's authorization.
	Boundary func(string) error
}

func NewHandoffWorker(s *HandoffService, p HandoffProvider, readers map[string]NativeReader) *HandoffWorker {
	return &HandoffWorker{Service: s, Provider: p, Readers: readers}
}
func (w *HandoffWorker) Run(ctx context.Context) error {
	for {
		e := w.RunOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil && !errors.Is(e, ErrNoJob) {
			return e
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
func (w *HandoffWorker) claim(ctx context.Context) (handoffRecord, error) {
	var zero handoffRecord
	if w == nil || w.Service == nil || w.Service.pool == nil {
		return zero, ErrSessionUnavailable
	}
	tx, e := w.Service.pool.Begin(ctx)
	if e != nil {
		return zero, e
	}
	defer rollbackSession(tx)
	var id string
	e = tx.QueryRow(ctx, `SELECT id::text FROM onboarding_cutover_executions WHERE (status='QUEUED' AND available_at<=clock_timestamp() OR status='RUNNING' AND lease_until<clock_timestamp()) ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		return zero, ErrNoJob
	}
	if e != nil {
		return zero, e
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET status='RUNNING',lease_token=$2::uuid,lease_until=clock_timestamp()+interval '45 seconds',revision=revision+1 WHERE id=$1::uuid`, id, newSessionID())
	if e != nil {
		return zero, e
	}
	r, e := readHandoffTx(ctx, tx, id, false)
	if e != nil {
		return zero, e
	}
	return r, tx.Commit(ctx)
}
func (w *HandoffWorker) checkpoint(ctx context.Context, r handoffRecord, phase string, data handoffData) error {
	tx, e := w.Service.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if e = w.authorized(ctx, tx, r); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET phase=$3,data=$4,status=CASE WHEN $3='DONE' THEN 'VERIFIED' ELSE 'QUEUED' END,lease_token=NULL,lease_until=NULL,revision=revision+1,updated_at=clock_timestamp(),safe_reason='' WHERE id=$1::uuid AND lease_token=$2::uuid`, r.View.ID, r.Token, phase, handoffJSON(data))
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	if e = handoffAudit(ctx, tx, r.View.ID, r.Actor, "CHECKPOINT_"+phase, map[string]any{"control_receipt": data.Control.ReceiptID}); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (w *HandoffWorker) authorized(ctx context.Context, tx pgx.Tx, r handoffRecord) error {
	if e := w.Service.authority(ctx, tx, r.Actor, r.View.SessionID, r.View.ShopID); e != nil {
		return e
	}
	var okay bool
	e := tx.QueryRow(ctx, `SELECT lease_token=$2::uuid AND lease_until>clock_timestamp() AND status='RUNNING' AND window_from<=clock_timestamp() AND window_to>clock_timestamp() FROM onboarding_cutover_executions WHERE id=$1::uuid`, r.View.ID, r.Token).Scan(&okay)
	if e != nil {
		return e
	}
	if !okay {
		return ErrLeaseLost
	}
	for _, src := range r.Data.Sources {
		var revisionOkay bool
		if e := tx.QueryRow(ctx, `SELECT revision=$2 AND status<>'CANCELLED' AND expires_at>clock_timestamp() FROM onboarding_sessions WHERE id=$1::uuid`, src.SessionID, src.SessionRevision).Scan(&revisionOkay); e != nil {
			return e
		}
		if !revisionOkay {
			return ErrSessionStale
		}
		current, e := captureConnection(ctx, tx, src.ShopID, src.ChannelID)
		if e != nil {
			return e
		}
		key, e := stableOrderKey(ctx, tx, current)
		if e != nil {
			return e
		}
		if current.Generation != src.Generation || current.Hash != src.IdentityHash || key != src.AccountKey || current.Environment != src.Environment {
			return ErrConnectionChanged
		}
	}
	for _, row := range r.Data.Rows {
		proof, e := handoffCoreProof(ctx, tx, row.VariantID)
		if e != nil {
			return e
		}
		if proof != r.Data.CoreProof[row.VariantID] {
			return ErrSessionStale
		}
		for _, t := range row.Targets {
			b, e := handoffInventoryBinding(ctx, tx, t)
			if e != nil {
				return e
			}
			if b != r.Data.InventoryBindings[t.ListingID] {
				return ErrOrderIdentity
			}
		}
	}
	return handoffHardRules(ctx, tx, r.Data)
}
func (w *HandoffWorker) guard(ctx context.Context, r handoffRecord, full bool) error {
	tx, e := w.Service.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if e = w.authorized(ctx, tx, r); e != nil {
		return e
	}
	if full {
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
	}
	return tx.Commit(ctx)
}
func handoffTargets(d handoffData) []CutoverTarget {
	out := []CutoverTarget{}
	for _, row := range d.Rows {
		out = append(out, row.Targets...)
	}
	return out
}
func (w *HandoffWorker) scope(r handoffRecord, full bool) HandoffScope {
	return HandoffScope{ControlReceipt: r.Data.Control.ReceiptID, ExecutionID: r.View.ID, ActorID: r.Actor, ShopID: r.View.ShopID, SessionID: r.View.SessionID, LeaseToken: r.Token, WindowFrom: r.View.WindowFrom, WindowTo: r.View.WindowTo, Targets: handoffTargets(r.Data), InventoryBindings: r.Data.InventoryBindings, ObservationTime: func(ctx context.Context) (time.Time, error) {
		var now time.Time
		e := w.Service.pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)
		return now, e
	}, Guard: func(ctx context.Context) error { return w.guard(ctx, r, full) }}
}
func validHandoffControl(c HandoffControl, s HandoffScope) bool {
	if !c.Verified || c.ReceiptID == "" || len(c.ReceiptID) > 256 || c.Until.Before(s.WindowTo) || len(c.ListingIDs) != len(s.Targets) {
		return false
	}
	ids := map[string]bool{}
	for _, id := range c.ListingIDs {
		if ids[id] {
			return false
		}
		ids[id] = true
	}
	for _, t := range s.Targets {
		if !ids[t.ListingID] {
			return false
		}
	}
	return true
}
func (w *HandoffWorker) observe(ctx context.Context, r handoffRecord, t CutoverTarget, full bool) (HandoffObservation, error) {
	var zero HandoffObservation
	if w.Provider == nil {
		return zero, ErrSessionUnavailable
	}
	scope := w.scope(r, full)
	if e := scope.Guard(ctx); e != nil {
		return zero, e
	}
	if e := w.Provider.VerifyControl(ctx, scope, r.Data.Control); e != nil {
		return zero, e
	}
	started, e := scope.ObservationTime(ctx)
	if e != nil {
		return zero, e
	}
	o, e := w.Provider.Observe(ctx, scope, t)
	if e != nil {
		return zero, e
	}
	var now time.Time
	if e = w.Service.pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
		return zero, e
	}
	if o.ListingID != t.ListingID || o.ProductID != t.ProductID || o.VariantID != t.VariantID || o.SKU != t.SKU || o.AccountKey != t.AccountKey || o.Generation != t.Generation || o.RemoteSKU != r.Data.InventoryBindings[t.ListingID].RemoteSKU || o.InventoryScope != r.Data.InventoryBindings[t.ListingID].Scope || o.Policy != r.Data.InventoryBindings[t.ListingID].Policy || o.Quantity < 0 || o.ReceiptID == "" || len(o.ReceiptID) > 256 || o.ObservedAt.Before(started) || o.ObservedAt.After(now) {
		return zero, ErrOrderIdentity
	}
	return o, nil
}
func (w *HandoffWorker) fail(ctx context.Context, r handoffRecord, e error, unconfigured bool) error {
	reason := "CUTOVER_RECONCILIATION_REQUIRED"
	var blocked *handoffBlocked
	if errors.As(e, &blocked) {
		reason = blocked.Code
	}
	switch {
	case errors.Is(e, ErrSessionForbidden):
		reason = "AUTHORITY_REVOKED"
	case errors.Is(e, ErrSessionStale):
		reason = "CUTOVER_EVIDENCE_CHANGED"
	case errors.Is(e, ErrConnectionChanged):
		reason = "CONNECTION_CHANGED"
	case errors.Is(e, context.DeadlineExceeded):
		reason = "REMOTE_OUTCOME_UNKNOWN"
	case errors.Is(e, ErrLeaseLost):
		reason = "LEASE_OR_WINDOW_EXPIRED"
	}
	if unconfigured {
		reason = "CHECKOUT_CONTROL_UNAVAILABLE"
	}
	tx, err := w.Service.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollbackSession(tx)
	tag, err := tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET status=$3,safe_reason=$4,lease_token=NULL,lease_until=NULL,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1::uuid AND lease_token=$2::uuid`, r.View.ID, r.Token, map[bool]string{true: "BLOCKED", false: "PARTIAL"}[unconfigured], reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	if unconfigured && !r.View.CoreApplied {
		if _, err = tx.Exec(ctx, `DELETE FROM onboarding_cutover_write_fences WHERE execution_id=$1::uuid`, r.View.ID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM onboarding_cutover_variant_claims WHERE execution_id=$1::uuid`, r.View.ID); err != nil {
			return err
		}
	}
	if err = handoffAudit(ctx, tx, r.View.ID, r.Actor, "PARTIAL", map[string]string{"phase": r.View.Phase, "reason": reason}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (w *HandoffWorker) boundary(name string) error {
	if w.Boundary != nil {
		return w.Boundary(name)
	}
	return nil
}
func (w *HandoffWorker) RunOnce(ctx context.Context) error {
	r, e := w.claim(ctx)
	if e != nil {
		return e
	}
	if e = w.boundary("CLAIM_" + r.View.Phase); e != nil {
		return e
	}
	stepCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if w.Provider == nil {
		return w.fail(ctx, r, ErrSessionUnavailable, true)
	}
	full := r.View.Phase != "REFRESH"
	if e = w.guard(stepCtx, r, full); e != nil {
		return w.fail(ctx, r, e, false)
	}
	next := ""
	data := r.Data
	switch r.View.Phase {
	case "QUIESCE":
		scope := w.scope(r, true)
		var c HandoffControl
		c, e = w.Provider.Quiesce(stepCtx, scope)
		if e == nil && !validHandoffControl(c, scope) {
			e = ErrOrderIdentity
		}
		if e == nil {
			data.Control = c
			next = "REFRESH"
		}
	case "REFRESH":
		e = w.refresh(stepCtx, &r)
		data = r.Data
		if e == nil {
			e = w.guard(stepCtx, r, true)
		}
		next = "DECREASE"
	case "DECREASE":
		e = w.remotePhase(stepCtx, r, "DECREASE")
		next = "CORE"
	case "CORE":
		e = w.applyCore(stepCtx, r)
		if e == nil {
			return w.boundary("CORE_COMMITTED")
		}
	case "INCREASE":
		e = w.remotePhase(stepCtx, r, "INCREASE")
		next = "VERIFY"
	case "VERIFY":
		e = w.verifyFinal(stepCtx, r)
		next = "ACTIVATE"
	case "ACTIVATE":
		e = w.activate(stepCtx, r)
		if e == nil {
			return w.boundary("ACTIVATED")
		}
	case "RELEASE":
		// Release must observe the operation's own receipt and be idempotent if a
		// previous attempt released checkout before the process lost its reply.
		e = w.Provider.Release(stepCtx, w.scope(r, false), r.Data.Control)
		if e == nil {
			e = w.boundary("CHECKOUT_RELEASED")
		}
		if e == nil {
			e = w.finish(stepCtx, r)
		}
		if e == nil {
			return w.boundary("FINISHED")
		}
	default:
		e = fmt.Errorf("invalid cutover phase")
	}
	if e != nil {
		if errors.Is(e, ErrHandoffCrash) {
			return e
		}
		return w.fail(ctx, r, e, false)
	}
	if e = w.boundary("AFTER_" + r.View.Phase); e != nil {
		return e
	}
	return w.checkpoint(ctx, r, next, data)
}
