package posquota

import (
	"context"
	"errors"
	"math"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Repository struct{ db dbgen.DBTX }

func NewRepository(db dbgen.DBTX) *Repository { return &Repository{db: db} }

func (r *Repository) ready() bool { return r != nil && !dbgen.Missing(r.db) }

func (r *Repository) Get(ctx context.Context, variantID string) (State, error) {
	if !r.ready() {
		return State{}, ErrInconsistent
	}
	if !uuidPattern.MatchString(variantID) {
		return State{}, ErrValidation
	}
	return readState(ctx, r.db, variantID, false)
}

// Lock reads a quota row for update. Call it only on a caller-owned transaction, after
// locking inventory_balances for the same variant.
func (r *Repository) Lock(ctx context.Context, variantID string) (State, error) {
	if !r.ready() {
		return State{}, ErrInconsistent
	}
	if !uuidPattern.MatchString(variantID) {
		return State{}, ErrValidation
	}
	return readState(ctx, r.db, variantID, true)
}

// SetDesired changes only the requested state. It never grants POS selling rights.
// The caller owns the transaction; expectedRevision prevents stale UI or worker writes.
func (r *Repository) SetDesired(ctx context.Context, variantID string, expectedRevision int64,
	desiredMode Mode, desiredQuota int64, correlationID, actorUserID string) (State, error) {
	return r.setDesired(ctx, variantID, expectedRevision, desiredMode, desiredQuota, correlationID, actorUserID, 0)
}

// A deferred return consumes the order's refund credit when requested, even
// though POS must wait for plan verification before selling the unit again.
func (r *Repository) setDesired(ctx context.Context, variantID string, expectedRevision int64,
	desiredMode Mode, desiredQuota int64, correlationID, actorUserID string, deferredReturn int64) (State, error) {
	if !r.ready() || !uuidPattern.MatchString(variantID) || expectedRevision < 1 || !validMode(desiredMode) ||
		desiredQuota < 0 || (desiredMode == Shared && desiredQuota != 0) ||
		(correlationID != "" && !uuidPattern.MatchString(correlationID)) ||
		(actorUserID != "" && !uuidPattern.MatchString(actorUserID)) {
		return State{}, ErrValidation
	}
	state, err := r.Lock(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	if state.Revision != expectedRevision {
		return State{}, ErrRevisionConflict
	}
	if state.DesiredMode == desiredMode && state.DesiredQuota == desiredQuota &&
		(state.TransitionState == Pending || state.Mode == desiredMode &&
			(desiredMode == Shared || state.ActiveQuota == desiredQuota && state.RemainingQuota == desiredQuota)) {
		return state, nil
	}
	pending := state.Mode != desiredMode || (desiredMode == Dedicated &&
		(state.ActiveQuota != desiredQuota || state.RemainingQuota != desiredQuota))
	transition := Stable
	if pending {
		transition = Pending
	}
	updated := state
	updated.DesiredMode, updated.DesiredQuota, updated.TransitionState = desiredMode, desiredQuota, transition
	updated.Revision = state.Revision + 1
	tag, err := r.db.Exec(ctx, `UPDATE variant_pos_allocations SET desired_mode=$2,desired_quota=$3,
		transition_state=$4,revision=$5,requested_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid AND revision=$6`, variantID, string(desiredMode), desiredQuota, string(transition),
		updated.Revision, state.Revision)
	if err != nil {
		return State{}, err
	}
	if tag.RowsAffected() != 1 {
		return State{}, ErrRevisionConflict
	}
	if err := r.audit(ctx, updated, "requested", deferredReturn, correlationID, actorUserID); err != nil {
		return State{}, err
	}
	return updated, nil
}

// CheckSale validates a POS cart line while its balance lock is already held. Orders calls
// this for every unique variant before it writes any stock movement; Consume repeats the
// budget check after Core has recorded the sale.
func (r *Repository) CheckSale(ctx context.Context, variantID string, quantity int64) (State, error) {
	if !r.ready() || !uuidPattern.MatchString(variantID) || quantity < 1 {
		return State{}, ErrValidation
	}
	ats, _, err := r.lockCoreATS(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	state, err := r.Lock(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	if state.TransitionState == Pending {
		return State{}, ErrTransitionPending
	}
	if state.Mode == Shared {
		return state, nil
	}
	if state.RemainingQuota < quantity {
		return State{}, ErrQuotaExceeded
	}
	approved, observed, missing, err := r.onlineQuantities(ctx, variantID, 0)
	if err != nil {
		return State{}, err
	}
	if missing > 0 {
		return State{}, ErrRemoteNotObserved
	}
	maxOnline := approved
	if observed > maxOnline {
		maxOnline = observed
	}
	if maxOnline > ats || state.RemainingQuota > ats-maxOnline {
		return State{}, ErrOnlineBudgetConflict
	}
	return state, nil
}

// Consume deducts dedicated POS rights in the same transaction as the sale. Call after the
// inventory balance is locked and the POS sale has reduced Core ATS; any error must roll back
// that sale as well.
func (r *Repository) Consume(ctx context.Context, variantID string, quantity int64, correlationID string) (State, error) {
	if !r.ready() || !uuidPattern.MatchString(variantID) || quantity < 1 || !uuidPattern.MatchString(correlationID) {
		return State{}, ErrValidation
	}
	ats, _, err := r.lockCoreATS(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	state, err := r.Lock(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	if state.TransitionState == Pending {
		return State{}, ErrTransitionPending
	}
	if state.Mode == Shared {
		return state, nil
	}
	if state.RemainingQuota < quantity {
		return State{}, ErrQuotaExceeded
	}
	approved, observed, missing, err := r.onlineQuantities(ctx, variantID, 0)
	if err != nil {
		return State{}, err
	}
	if missing > 0 {
		return State{}, ErrRemoteNotObserved
	}
	maxOnline := approved
	if observed > maxOnline {
		maxOnline = observed
	}
	if maxOnline > ats {
		return State{}, ErrOnlineBudgetConflict
	}
	if ats > math.MaxInt64-quantity || state.RemainingQuota > ats+quantity-maxOnline {
		return State{}, ErrOnlineBudgetConflict
	}
	remaining := state.RemainingQuota - quantity
	allowed := ats - maxOnline
	if remaining > allowed {
		return State{}, ErrOnlineBudgetConflict
	}
	state.RemainingQuota, state.Revision = remaining, state.Revision+1
	tag, err := r.db.Exec(ctx, `UPDATE variant_pos_allocations SET remaining_quota=$2,revision=$3,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid AND revision=$4`, variantID, remaining, state.Revision, state.Revision-1)
	if err != nil {
		return State{}, err
	}
	if tag.RowsAffected() != 1 {
		return State{}, ErrRevisionConflict
	}
	if err := r.audit(ctx, state, "consumed", quantity, correlationID, ""); err != nil {
		return State{}, err
	}
	return state, nil
}

// Restore only grants POS rights immediately when online exposure leaves room.
// A cancellation that replenishes the grant during an automatic reallocation
// can reserve the return for verification by the replacement plan.
func (r *Repository) Restore(ctx context.Context, variantID string, quantity int64, correlationID string) (State, error) {
	if !r.ready() || !uuidPattern.MatchString(variantID) || quantity < 1 || !uuidPattern.MatchString(correlationID) {
		return State{}, ErrValidation
	}
	ats, _, err := r.lockCoreATS(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	state, err := r.Lock(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	if state.Mode == Shared {
		return state, nil
	}
	if state.TransitionState == Pending {
		return state, nil
	}
	approved, observed, missing, err := r.onlineQuantities(ctx, variantID, 0)
	if err != nil {
		return State{}, err
	}
	var netConsumed int64
	if err := r.db.QueryRow(ctx, `SELECT COALESCE(sum(CASE event_type WHEN 'consumed' THEN quantity
		WHEN 'restored' THEN -quantity WHEN 'requested' THEN -quantity ELSE 0 END),0)::bigint
		FROM variant_pos_allocation_events WHERE variant_id=$1::uuid AND correlation_id=$2`,
		variantID, correlationID).Scan(&netConsumed); err != nil {
		return State{}, err
	}
	if netConsumed <= 0 {
		return state, nil
	}
	restored := quantity
	if restored > netConsumed {
		restored = netConsumed
	}
	if room := state.ActiveQuota - state.RemainingQuota; restored > room {
		restored = room
	}
	maxOnline := max(approved, observed)
	if restored > 0 && state.RemainingQuota+restored == state.ActiveQuota && ats >= state.ActiveQuota &&
		(missing > 0 || maxOnline > ats-state.ActiveQuota) {
		// SetDesired can replenish the entire quota only. Never restore units
		// consumed by a different order, or override a seller's manual plan.
		var inflight bool
		if err := r.db.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM allocation_plans p JOIN variant_allocation_state s USING (variant_id)
			JOIN inventory_balances b USING (variant_id)
			WHERE p.variant_id=$1::uuid AND p.plan_kind IN ('core_sync','core_reallocation')
			  AND p.status IN ('applying','paused') AND p.pos_revision=$2
			  AND p.base_allocation_revision=s.current_revision AND p.core_version<b.version
			  AND s.stock_mode='split')`, variantID, state.Revision).Scan(&inflight); err != nil {
			return State{}, err
		}
		if inflight {
			return r.setDesired(ctx, variantID, state.Revision, Dedicated, state.ActiveQuota, correlationID, "", restored)
		}
	}
	if missing > 0 || maxOnline > ats || state.RemainingQuota > ats-maxOnline {
		return state, nil
	}
	if room := ats - maxOnline - state.RemainingQuota; restored > room {
		restored = room
	}
	if restored == 0 {
		return state, nil
	}
	state.RemainingQuota += restored
	state.Revision++
	tag, err := r.db.Exec(ctx, `UPDATE variant_pos_allocations SET remaining_quota=$2,revision=$3,updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid AND revision=$4`, variantID, state.RemainingQuota, state.Revision, state.Revision-1)
	if err != nil {
		return State{}, err
	}
	if tag.RowsAffected() != 1 {
		return State{}, ErrRevisionConflict
	}
	if err := r.audit(ctx, state, "restored", restored, correlationID, ""); err != nil {
		return State{}, err
	}
	return state, nil
}

// ApplyVerifiedPlan commits a requested quota transition only after the matching allocation
// plan has read back every listed remote quantity. Stable dedicated quotas are reduced after
// a Core stock loss when the verified online allocation leaves less room for POS.
func (r *Repository) ApplyVerifiedPlan(ctx context.Context, variantID, planID string, expectedRevision, coreVersion int64) (State, error) {
	if !r.ready() || !uuidPattern.MatchString(variantID) || !uuidPattern.MatchString(planID) || expectedRevision < 1 || coreVersion < 1 {
		return State{}, ErrValidation
	}
	ats, liveVersion, err := r.lockCoreATS(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	if liveVersion != coreVersion {
		return State{}, ErrRevisionConflict
	}
	state, err := r.Lock(ctx, variantID)
	if err != nil {
		return State{}, err
	}
	if state.Revision != expectedRevision {
		return State{}, ErrRevisionConflict
	}
	var snapshotRevision, snapshotRemaining, snapshotBudget, snapshotATS, snapshotTargetQuota int64
	var snapshotTargetMode string
	var planReady bool
	if err := r.db.QueryRow(ctx, `SELECT p.pos_revision,p.pos_remaining,p.online_budget,p.available_to_sell,
		p.pos_target_mode,p.pos_target_quota,
		(p.core_version=$3 AND p.status='applying' AND p.execution_phase='final_verification'
		 AND p.allocation_revision=(SELECT current_revision FROM variant_allocation_state WHERE variant_id=p.variant_id)
		 AND NOT EXISTS(SELECT 1 FROM allocation_execution_steps s WHERE s.plan_id=p.id AND s.final_verified_at IS NULL))
		FROM allocation_plans p WHERE p.id=$1::uuid AND p.variant_id=$2::uuid`, planID, variantID, coreVersion).
		Scan(&snapshotRevision, &snapshotRemaining, &snapshotBudget, &snapshotATS, &snapshotTargetMode,
			&snapshotTargetQuota, &planReady); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return State{}, ErrRevisionConflict
		}
		return State{}, err
	}
	budget, err := state.OnlineBudget(ats)
	if err != nil || snapshotRevision != state.Revision || snapshotTargetMode != string(state.DesiredMode) ||
		snapshotTargetQuota != state.DesiredQuota || snapshotRemaining != state.PlanningRemaining() ||
		snapshotATS != ats || snapshotBudget != budget || !planReady {
		return State{}, ErrRevisionConflict
	}
	var currentCoreVersion int64
	if err := r.db.QueryRow(ctx, `SELECT core_version FROM variant_allocation_state WHERE variant_id=$1::uuid`, variantID).Scan(&currentCoreVersion); err != nil {
		return State{}, err
	}
	if currentCoreVersion != coreVersion {
		return State{}, ErrRevisionConflict
	}
	approved, observed, missing, err := r.onlinePlanQuantities(ctx, variantID, coreVersion, planID)
	if err != nil {
		return State{}, err
	}
	if missing > 0 {
		return State{}, ErrRemoteNotObserved
	}
	maxOnline := approved
	if observed > maxOnline {
		maxOnline = observed
	}
	if maxOnline > ats {
		return State{}, ErrOnlineBudgetConflict
	}
	if state.TransitionState == Pending {
		if state.DesiredMode == Shared {
			state.Mode, state.ActiveQuota, state.RemainingQuota = Shared, 0, 0
		} else {
			if state.DesiredQuota > ats {
				return State{}, ErrCoreQuotaExceeded
			}
			state.Mode, state.ActiveQuota, state.RemainingQuota = Dedicated, state.DesiredQuota, state.DesiredQuota
		}
		state.TransitionState = Stable
		state.Revision++
		if err := state.Validate(); err != nil {
			return State{}, err
		}
		newBudget, _ := state.OnlineBudget(ats)
		if state.RemainingQuota > ats || maxOnline > newBudget {
			return State{}, ErrOnlineBudgetConflict
		}
		tag, err := r.db.Exec(ctx, `UPDATE variant_pos_allocations SET mode=$2,active_quota=$3,remaining_quota=$4,
			transition_state='stable',revision=$5,activated_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE variant_id=$1::uuid AND revision=$6`, variantID, string(state.Mode), state.ActiveQuota,
			state.RemainingQuota, state.Revision, state.Revision-1)
		if err != nil {
			return State{}, err
		}
		if tag.RowsAffected() != 1 {
			return State{}, ErrRevisionConflict
		}
		if err := r.audit(ctx, state, "activated", state.RemainingQuota, planID, ""); err != nil {
			return State{}, err
		}
		return state, nil
	}
	if state.Mode == Dedicated {
		allowed := ats - maxOnline
		if allowed < 0 {
			allowed = 0
		}
		if state.RemainingQuota > allowed {
			state.RemainingQuota = allowed
			state.Revision++
			tag, err := r.db.Exec(ctx, `UPDATE variant_pos_allocations SET remaining_quota=$2,revision=$3,updated_at=clock_timestamp()
				WHERE variant_id=$1::uuid AND revision=$4`, variantID, allowed, state.Revision, state.Revision-1)
			if err != nil {
				return State{}, err
			}
			if tag.RowsAffected() != 1 {
				return State{}, ErrRevisionConflict
			}
			if err := r.audit(ctx, state, "reconciled", 0, planID, ""); err != nil {
				return State{}, err
			}
		}
	}
	return state, nil
}

func readState(ctx context.Context, db dbgen.DBTX, variantID string, lock bool) (State, error) {
	query := `SELECT variant_id::text,mode,desired_mode,desired_quota,active_quota,remaining_quota,revision,transition_state
		FROM variant_pos_allocations WHERE variant_id=$1::uuid`
	if lock {
		query += ` FOR UPDATE`
	}
	var s State
	var mode, desiredMode, transition string
	err := db.QueryRow(ctx, query, variantID).Scan(&s.VariantID, &mode, &desiredMode, &s.DesiredQuota,
		&s.ActiveQuota, &s.RemainingQuota, &s.Revision, &transition)
	if errors.Is(err, pgx.ErrNoRows) {
		return State{}, ErrNotFound
	}
	if err != nil {
		return State{}, err
	}
	s.Mode, s.DesiredMode, s.TransitionState = Mode(mode), Mode(desiredMode), TransitionState(transition)
	if err := s.Validate(); err != nil {
		return State{}, err
	}
	return s, nil
}

func (r *Repository) lockCoreATS(ctx context.Context, variantID string) (ats, version int64, err error) {
	var onHand, reserved, buffer int64
	err = r.db.QueryRow(ctx, `SELECT on_hand,reserved,safety_buffer,version FROM inventory_balances
		WHERE variant_id=$1::uuid FOR UPDATE`, variantID).Scan(&onHand, &reserved, &buffer, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, ErrNotFound
	}
	if err != nil {
		return 0, 0, err
	}
	if onHand < 0 || reserved < 0 || buffer < 0 || reserved > onHand || buffer > onHand-reserved || version < 1 {
		return 0, 0, ErrInconsistent
	}
	return onHand - reserved - buffer, version, nil
}

// onlineQuantities is how much stock the online listings are entitled to (approved) and show (observed). Listings
// that each hold their own part add up. Listings in shared stock mode all show the same units, so there the largest
// one is the whole online commitment.
func (r *Repository) onlineQuantities(ctx context.Context, variantID string, coreVersion int64) (approved, observed, missing int64, err error) {
	// A split listing's last verified quantity may predate a sale that
	// already reduced Core ATS. Count that sale once, only at its source
	// and only until the next projection or read-back. Later observations
	// and shared, missing or inconsistent baselines retain the full guard.
	err = r.db.QueryRow(ctx, `SELECT COALESCE(CASE WHEN bool_or(s.stock_mode='shared') THEN max(l.target_quantity) ELSE sum(l.target_quantity-recent.sold) END,0)::bigint,
		COALESCE(CASE WHEN bool_or(s.stock_mode='shared') THEN max(l.reported_quantity) ELSE sum(l.reported_quantity-recent.sold) END,0)::bigint,
		count(*) FILTER (WHERE l.target_quantity IS NULL OR l.reported_quantity IS NULL OR
			($2<>0 AND l.target_version IS DISTINCT FROM $2) OR
			l.target_allocation_revision<>COALESCE(s.current_revision,0))::bigint
		FROM channel_listings l LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
		CROSS JOIN LATERAL (
			SELECT CASE WHEN s.stock_mode='split' AND l.allocation_state='participating'
				AND l.target_version=s.core_version AND l.pushed_version=s.core_version
				AND l.reported_quantity=l.target_quantity AND l.pushed_quantity=l.target_quantity
				THEN LEAST(l.target_quantity,GREATEST(0,COALESCE(sum(
					(e.before->>'on_hand')::bigint-(e.after->>'on_hand')::bigint),0)))
				ELSE 0 END AS sold
			FROM sync_events e
			WHERE e.variant_id=l.variant_id AND e.channel_id=l.channel_id AND e.source='orders'
				AND e.operation IN ('sold','restored') AND e.version>s.core_version
				AND e.occurred_at>l.reported_at
		) recent
		WHERE l.variant_id=$1::uuid AND l.listed
		AND NOT (legacy_hm_first_publication(l.variant_id,NULL) AND EXISTS (
			SELECT FROM channels c WHERE c.id=l.channel_id AND c.environment='simulated' AND c.code IN ('hm-demo-a','hm-demo-b')))`, variantID, coreVersion).
		Scan(&approved, &observed, &missing)
	return
}

func (r *Repository) onlinePlanQuantities(ctx context.Context, variantID string, coreVersion int64, planID string) (approved, observed, missing int64, err error) {
	err = r.db.QueryRow(ctx, `SELECT COALESCE(CASE WHEN bool_or(s.stock_mode='shared') THEN max(l.target_quantity) ELSE sum(l.target_quantity) END,0)::bigint,
		COALESCE(CASE WHEN bool_or(s.stock_mode='shared') THEN max(l.reported_quantity) ELSE sum(l.reported_quantity) END,0)::bigint,
		count(*) FILTER (WHERE l.target_quantity IS NULL OR l.reported_quantity IS NULL OR
			($2<>0 AND l.target_version IS DISTINCT FROM $2) OR
			l.target_allocation_revision<>COALESCE(s.current_revision,0))::bigint
		FROM channel_listings l LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
		WHERE l.variant_id=$1::uuid AND l.listed AND EXISTS (
			SELECT 1 FROM allocation_plan_items i WHERE i.plan_id=$3::uuid AND i.listing_id=l.id)`, variantID, coreVersion, planID).
		Scan(&approved, &observed, &missing)
	return
}

func (r *Repository) audit(ctx context.Context, state State, eventType string, quantity int64, correlationID, actorUserID string) error {
	_, err := r.db.Exec(ctx, `INSERT INTO variant_pos_allocation_events
		(variant_id,revision,event_type,mode,desired_mode,desired_quota,active_quota,remaining_quota,quantity,
		 correlation_id,actor_user_id)
		VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),NULLIF($11,'')::uuid)`,
		state.VariantID, state.Revision, eventType, string(state.Mode), string(state.DesiredMode), state.DesiredQuota,
		state.ActiveQuota, state.RemainingQuota, quantity, correlationID, actorUserID)
	return err
}

// ReserveBeforePublication is only for a SKU with no online exposure. Once
// listed, increases must go through ApplyVerifiedPlan after remote decreases.
// The caller owns the transaction and locks the product and variant first.
func (r *Repository) ReserveBeforePublication(ctx context.Context, variantID string, revision, quantity int64, actor string) error {
	if quantity < 0 || revision < 1 || !uuidPattern.MatchString(actor) {
		return ErrValidation
	}
	ats, _, err := r.lockCoreATS(ctx, variantID)
	if err != nil {
		return err
	}
	state, err := r.Lock(ctx, variantID)
	if err != nil {
		return err
	}
	if state.Revision != revision || state.TransitionState != Stable {
		return ErrRevisionConflict
	}
	var safe bool
	err = r.db.QueryRow(ctx, `SELECT can_reserve_before_publication($1::uuid)`, variantID).Scan(&safe)
	if err != nil {
		return err
	}
	if !safe || quantity > ats {
		return ErrOnlineBudgetConflict
	}
	mode := Dedicated
	if quantity == 0 {
		mode = Shared
	}
	state, err = r.SetDesired(ctx, variantID, revision, mode, quantity, "", actor)
	if err != nil || state.TransitionState == Stable {
		return err
	}
	tag, err := r.db.Exec(ctx, `UPDATE variant_pos_allocations SET mode=desired_mode, active_quota=desired_quota,
        remaining_quota=desired_quota, transition_state='stable',revision=revision+1,
        activated_at=clock_timestamp(),updated_at=clock_timestamp()
        WHERE variant_id=$1::uuid AND revision=$2`, variantID, state.Revision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrRevisionConflict
	}
	state.Mode, state.ActiveQuota, state.RemainingQuota, state.TransitionState = mode, quantity, quantity, Stable
	state.Revision++
	return r.audit(ctx, state, "activated", quantity, "", actor)
}
