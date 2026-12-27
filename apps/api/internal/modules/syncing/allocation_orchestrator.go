package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
)

var (
	ErrAllocationPlanConflict        = errors.New("allocation plan conflicts with current state")
	ErrAllocationPlanBlocked         = errors.New("allocation plan is not executable")
	errAllocationPlanStopped         = errors.New("allocation plan was paused or blocked")
	errAllocationVerificationPending = errors.New("allocation read-back is still pending")
)

type AllocationExecutionStarter interface {
	StartAllocation(context.Context, string) (AllocationExecution, error)
	GetAllocationExecution(context.Context, string) (AllocationExecution, error)
}

type AllocationExecution struct {
	PlanID             string                    `json:"plan_id"`
	VariantID          string                    `json:"variant_id"`
	CoreVersion        int64                     `json:"core_version"`
	BaseRevision       int64                     `json:"base_allocation_revision"`
	AllocationRevision int64                     `json:"allocation_revision"`
	Status             string                    `json:"status"`
	Phase              string                    `json:"phase"`
	CanExecute         bool                      `json:"can_execute"`
	LastError          string                    `json:"last_error,omitempty"`
	CreatedAt          string                    `json:"created_at"`
	StartedAt          string                    `json:"started_at,omitempty"`
	FinishedAt         string                    `json:"finished_at,omitempty"`
	Steps              []AllocationExecutionStep `json:"steps"`
}

type AllocationExecutionStep struct {
	ID                     string          `json:"id"`
	ListingID              string          `json:"listing_id"`
	ChannelCode            string          `json:"channel_code"`
	Direction              string          `json:"direction"`
	Status                 string          `json:"status"`
	BeforeQuantity         int64           `json:"before_quantity"`
	TargetQuantity         int64           `json:"target_quantity"`
	ObservedQuantity       *int64          `json:"observed_quantity,omitempty"`
	FinalObservedQuantity  *int64          `json:"final_observed_quantity,omitempty"`
	AttemptCount           int32           `json:"attempt_count"`
	LastError              string          `json:"last_error,omitempty"`
	FinalVerificationError string          `json:"final_verification_error,omitempty"`
	Evidence               json.RawMessage `json:"evidence"`
	StartedAt              string          `json:"started_at,omitempty"`
	VerifiedAt             string          `json:"verified_at,omitempty"`
	FinalVerifiedAt        string          `json:"final_verified_at,omitempty"`
}

type AllocationOrchestrator struct {
	pool            *pgxpool.Pool
	deliverer       Deliverer
	reader          StockReader
	capability      InventoryWriteCapability
	policy          *QuotaPolicy
	logger          *slog.Logger
	Interval        time.Duration
	Lease           time.Duration
	MaxAttempts     int32
	coreSyncEnabled bool
	restockPlanner  RestockPlanner
}

func NewAllocationOrchestrator(pool *pgxpool.Pool, deliverer Deliverer, reader StockReader, policy *QuotaPolicy, logger *slog.Logger) *AllocationOrchestrator {
	if logger == nil {
		logger = slog.Default()
	}
	if policy == nil {
		policy, _ = NewQuotaPolicy(nil)
	}
	capability, _ := deliverer.(InventoryWriteCapability)
	return &AllocationOrchestrator{pool: pool, deliverer: deliverer, reader: reader, capability: capability,
		policy: policy, logger: logger, Interval: 2 * time.Second, Lease: 30 * time.Second, MaxAttempts: 8,
		coreSyncEnabled: true}
}

// WithCoreSync controls automatic Core-change plans independently from explicit allocation
// plans. The server disables this when INVENTORY_SYNC_MODE=disabled while keeping explicit
// allocation execution available to administrative workflows.
func (o *AllocationOrchestrator) WithCoreSync(enabled bool) *AllocationOrchestrator {
	if o != nil {
		o.coreSyncEnabled = enabled
	}
	return o
}

// StartAllocation accepts an immutable preview exactly once. The variant lease orders this
// activation against in-flight inventory writes; the transaction is short and never spans an
// adapter call.
func (o *AllocationOrchestrator) StartAllocation(ctx context.Context, planID string) (AllocationExecution, error) {
	return o.startAllocation(ctx, planID, nil)
}

// A PA3 plan cannot be started through the generic inventory endpoint.
// Recheck the actor and snapshot after locking the variant and plan.
type ScenarioCheck func(context.Context, pgx.Tx, string, json.RawMessage) error

func (o *AllocationOrchestrator) StartScenarioAllocation(ctx context.Context, planID string, check ScenarioCheck) (AllocationExecution, error) {
	if check == nil {
		return AllocationExecution{}, ErrAllocationPlanBlocked
	}
	return o.startAllocation(ctx, planID, check)
}

func (o *AllocationOrchestrator) startAllocation(ctx context.Context, planID string, check ScenarioCheck) (AllocationExecution, error) {
	if o == nil || o.pool == nil || !uuidPattern.MatchString(planID) {
		return AllocationExecution{}, ErrValidation
	}
	planID = strings.ToLower(planID)
	var variantID string
	if err := o.pool.QueryRow(ctx, `SELECT variant_id::text FROM allocation_plans WHERE id=$1::uuid`, planID).Scan(&variantID); errors.Is(err, pgx.ErrNoRows) {
		return AllocationExecution{}, ErrNotFound
	} else if err != nil {
		return AllocationExecution{}, err
	}
	var startErr error
	allowed, gateErr := planWriteAllowed(ctx, o.pool, planID)
	if gateErr != nil {
		return AllocationExecution{}, gateErr
	}
	if !allowed {
		return AllocationExecution{}, ErrAllocationPlanBlocked
	}
	err := withAllocationVariantLease(ctx, o.pool, variantID, func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		tx, err := o.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		var status, planKind, planPolicyType, previewSource string
		var review json.RawMessage
		var fresh bool
		var baseRevision, allocationRevision, currentRevision, planCoreVersion, liveCoreVersion int64
		var planPOSRevision, planPOSExpectedRevision, planPOSRemaining, planOnlineBudget, planPOSTargetQuota int64
		var planPOSTargetMode string
		var planPOSTargetExplicit bool
		var planPOSActor pgtype.Text
		var canExecute bool
		var onHand, reserved, buffer int64
		if err := tx.QueryRow(ctx, `SELECT on_hand,reserved,safety_buffer,version FROM inventory_balances
			WHERE variant_id=$1::uuid FOR UPDATE`, variantID).Scan(&onHand, &reserved, &buffer, &liveCoreVersion); err != nil {
			return err
		}
		ats, err := snapshotATSFromValues(onHand, reserved, buffer, liveCoreVersion)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT status,base_allocation_revision,allocation_revision,can_execute,plan_kind,core_version,
			pos_revision,pos_expected_revision,pos_remaining,online_budget,pos_target_mode,pos_target_quota,pos_target_explicit,pos_actor_user_id::text,
			policy_type,preview_source,scenario_review,created_at>clock_timestamp()-interval '5 minutes'
			FROM allocation_plans WHERE id=$1::uuid AND variant_id=$2::uuid FOR UPDATE`, planID, variantID).
			Scan(&status, &baseRevision, &allocationRevision, &canExecute, &planKind, &planCoreVersion,
				&planPOSRevision, &planPOSExpectedRevision, &planPOSRemaining, &planOnlineBudget,
				&planPOSTargetMode, &planPOSTargetQuota, &planPOSTargetExplicit, &planPOSActor, &planPolicyType, &previewSource, &review, &fresh); err != nil {
			return err
		}
		if (review != nil) != (check != nil) {
			return ErrAllocationPlanBlocked
		}
		if check != nil && (!fresh || status != "projected") {
			return ErrAllocationPlanConflict
		}
		if status == "applying" {
			return tx.Commit(ctx)
		}
		if status != "projected" || !canExecute {
			if !canExecute {
				startErr = ErrAllocationPlanBlocked
			} else {
				startErr = ErrAllocationPlanConflict
			}
			return nil
		}
		if err := tx.QueryRow(ctx, `SELECT current_revision FROM variant_allocation_state WHERE variant_id=$1::uuid FOR UPDATE`, variantID).Scan(&currentRevision); errors.Is(err, pgx.ErrNoRows) {
			currentRevision = 0
		} else if err != nil {
			return err
		}
		if check != nil {
			if err := check(ctx, tx, variantID, review); err != nil {
				return err
			}
		}
		if currentRevision != baseRevision {
			startErr = ErrAllocationPlanConflict
			return nil
		}
		if liveCoreVersion != planCoreVersion {
			startErr = ErrAllocationPlanConflict
			return nil
		}
		if planKind == "core_reallocation" && previewSource == "ai_auto" {
			if o.restockPlanner == nil || !o.coreSyncEnabled || !fresh {
				return ErrAllocationPlanConflict
			}
			valid, err := o.restockPlanner.RestockStillValid(ctx, tx, variantID, planID)
			if err != nil {
				return err
			}
			if !valid {
				return ErrAllocationPlanConflict
			}
		}
		quota, err := posquota.NewRepository(tx).Lock(ctx, variantID)
		if err != nil {
			return err
		}
		if quota.Revision != planPOSExpectedRevision || planPOSRevision != planPOSExpectedRevision {
			startErr = ErrAllocationPlanConflict
			return nil
		}
		desired := quota
		if planPOSTargetExplicit {
			desired, err = quota.WithDesired(posquota.Mode(planPOSTargetMode), planPOSTargetQuota)
			if err != nil {
				startErr = ErrAllocationPlanConflict
				return nil
			}
		} else if quota.DesiredMode != posquota.Mode(planPOSTargetMode) || quota.DesiredQuota != planPOSTargetQuota {
			startErr = ErrAllocationPlanConflict
			return nil
		}
		budget, err := desired.OnlineBudget(ats)
		if err != nil || desired.PlanningRemaining() != planPOSRemaining || budget != planOnlineBudget {
			startErr = ErrAllocationPlanConflict
			return nil
		}
		// Parts add up; shared stock is the same units shown everywhere, so only the largest listing counts.
		var targetCount, targetTotal int64
		if err := tx.QueryRow(ctx, `SELECT count(*),COALESCE(CASE WHEN $2 THEN max(proposed_quantity) ELSE sum(proposed_quantity) END,0)::bigint
			FROM allocation_plan_items WHERE plan_id=$1::uuid`, planID, planPolicyType == policyTypeShared).Scan(&targetCount, &targetTotal); err != nil {
			return err
		}
		if targetCount == 0 || targetTotal > planOnlineBudget {
			startErr = ErrAllocationPlanBlocked
			return nil
		}
		if planPOSTargetExplicit {
			quotaRepo := posquota.NewRepository(tx)
			quota, err = quotaRepo.SetDesired(ctx, variantID, quota.Revision, desired.DesiredMode,
				desired.DesiredQuota, planID, planPOSActor.String)
			if err != nil {
				if errors.Is(err, posquota.ErrRevisionConflict) || errors.Is(err, posquota.ErrValidation) {
					startErr = ErrAllocationPlanConflict
					return nil
				}
				return err
			}
		}
		updatedPlan, err := tx.Exec(ctx, `UPDATE allocation_plans SET pos_revision=$2,updated_at=clock_timestamp()
			WHERE id=$1::uuid AND status='projected' AND pos_revision=$3 AND pos_expected_revision=$3`, planID, quota.Revision, planPOSExpectedRevision)
		if err != nil {
			return err
		}
		if updatedPlan.RowsAffected() != 1 {
			startErr = ErrAllocationPlanConflict
			return nil
		}
		var newerOpen bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM allocation_plans
			WHERE variant_id=$1::uuid AND id<>$2::uuid AND allocation_revision >= $3
			AND status IN ('applying','paused','blocked'))`, variantID, planID, allocationRevision).Scan(&newerOpen); err != nil {
			return err
		}
		if newerOpen {
			startErr = ErrAllocationPlanConflict
			return nil
		}
		if check != nil || planKind == "core_sync" || planKind == "core_reallocation" {
			var anotherOpen bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM allocation_plans
				WHERE variant_id=$1::uuid AND id<>$2::uuid AND status IN ('applying','paused','blocked'))`, variantID, planID).Scan(&anotherOpen); err != nil {
				return err
			}
			if anotherOpen {
				startErr = ErrAllocationPlanConflict
				return nil
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE allocation_execution_steps SET status='superseded',lease_token=NULL,lease_until=NULL,
			last_error='A newer allocation plan was activated',updated_at=clock_timestamp()
			WHERE plan_id IN (SELECT id FROM allocation_plans WHERE variant_id=$1::uuid AND id<>$2::uuid
				AND allocation_revision < $3 AND status IN ('applying','paused','blocked'))
				AND status NOT IN ('verified','superseded')`, variantID, planID, allocationRevision); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE allocation_plans SET status='superseded',execution_phase='blocked',
			last_error='A newer allocation plan was activated',finished_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE variant_id=$1::uuid AND id<>$2::uuid AND allocation_revision < $3
			AND status IN ('applying','paused','blocked','projected')`, variantID, planID, allocationRevision); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE channel_listings l SET allocation_state=CASE
			WHEN i.will_participate AND i.currently_participating THEN 'participating'
			WHEN i.will_participate THEN 'joining'
			WHEN i.currently_participating THEN 'leaving'
			ELSE 'excluded' END,updated_at=clock_timestamp()
			FROM allocation_plan_items i WHERE i.plan_id=$1::uuid AND l.id=i.listing_id`, planID); err != nil {
			return err
		}
		if err := updateAllocationPublicationState(ctx, tx, planID, "syncing"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE allocation_plans SET status='applying',execution_phase='checking_conditions',
			started_at=COALESCE(started_at,clock_timestamp()),finished_at=NULL,last_error=NULL,updated_at=clock_timestamp()
			WHERE id=$1::uuid AND status='projected'`, planID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
	if err != nil {
		return AllocationExecution{}, err
	}
	if startErr != nil {
		return AllocationExecution{}, startErr
	}
	return o.GetAllocationExecution(ctx, planID)
}

func (o *AllocationOrchestrator) GetAllocationExecution(ctx context.Context, planID string) (AllocationExecution, error) {
	if o == nil || o.pool == nil || !uuidPattern.MatchString(planID) {
		return AllocationExecution{}, ErrValidation
	}
	var result AllocationExecution
	var created, started, finished pgtype.Timestamptz
	var lastError pgtype.Text
	err := o.pool.QueryRow(ctx, `SELECT id::text,variant_id::text,core_version,base_allocation_revision,
		allocation_revision,status,execution_phase,can_execute,last_error,created_at,started_at,finished_at
		FROM allocation_plans WHERE id=$1::uuid`, strings.ToLower(planID)).
		Scan(&result.PlanID, &result.VariantID, &result.CoreVersion, &result.BaseRevision, &result.AllocationRevision,
			&result.Status, &result.Phase, &result.CanExecute, &lastError, &created, &started, &finished)
	if errors.Is(err, pgx.ErrNoRows) {
		return AllocationExecution{}, ErrNotFound
	}
	if err != nil {
		return AllocationExecution{}, err
	}
	result.LastError = lastError.String
	result.CreatedAt = created.Time.UTC().Format(time.RFC3339Nano)
	if started.Valid {
		result.StartedAt = started.Time.UTC().Format(time.RFC3339Nano)
	}
	if finished.Valid {
		result.FinishedAt = finished.Time.UTC().Format(time.RFC3339Nano)
	}
	rows, err := o.pool.Query(ctx, `SELECT s.id::text,s.listing_id::text,c.code,s.direction,s.status,
		s.before_quantity,s.target_quantity,s.observed_quantity,s.final_observed_quantity,s.attempt_count,
		s.last_error,s.final_verification_error,s.evidence,s.started_at,s.verified_at,s.final_verified_at
		FROM allocation_execution_steps s JOIN channel_listings l ON l.id=s.listing_id
		JOIN channels c ON c.id=l.channel_id WHERE s.plan_id=$1::uuid
		ORDER BY CASE s.direction WHEN 'decrease' THEN 0 WHEN 'unchanged' THEN 1 ELSE 2 END,c.code,s.listing_id`, result.PlanID)
	if err != nil {
		return AllocationExecution{}, err
	}
	defer rows.Close()
	result.Steps = []AllocationExecutionStep{}
	for rows.Next() {
		var step AllocationExecutionStep
		var observed, finalObserved pgtype.Int8
		var lastErr, finalErr pgtype.Text
		var evidence []byte
		var stepStarted, verifiedAt, finalVerifiedAt pgtype.Timestamptz
		if err := rows.Scan(&step.ID, &step.ListingID, &step.ChannelCode, &step.Direction, &step.Status,
			&step.BeforeQuantity, &step.TargetQuantity, &observed, &finalObserved, &step.AttemptCount,
			&lastErr, &finalErr, &evidence, &stepStarted, &verifiedAt, &finalVerifiedAt); err != nil {
			return AllocationExecution{}, err
		}
		step.ObservedQuantity, step.FinalObservedQuantity = nullableInt64(observed), nullableInt64(finalObserved)
		step.LastError = lastErr.String
		step.FinalVerificationError = finalErr.String
		step.Evidence = json.RawMessage(evidence)
		if stepStarted.Valid {
			step.StartedAt = stepStarted.Time.UTC().Format(time.RFC3339Nano)
		}
		if verifiedAt.Valid {
			step.VerifiedAt = verifiedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		if finalVerifiedAt.Valid {
			step.FinalVerifiedAt = finalVerifiedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		result.Steps = append(result.Steps, step)
	}
	return result, rows.Err()
}

// Run retries durable allocation work on a bounded interval. All progress is in PostgreSQL,
// so process restart only resumes reads and unfinished step states.
func (o *AllocationOrchestrator) Run(ctx context.Context) error {
	if o == nil || o.pool == nil || o.deliverer == nil || o.reader == nil || o.Interval <= 0 {
		return ErrUnavailable
	}
	ticker := time.NewTicker(o.Interval)
	defer ticker.Stop()
	for {
		if _, err := o.Step(ctx); err != nil && !errors.Is(err, context.Canceled) {
			o.logger.Error("allocation orchestration step failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Step advances one persisted plan phase or one listing step, making the worker deterministic
// for recovery and integration tests. Applying-plan execution always takes priority over new
// plan creation, even when automatic Core Sync is disabled.
//
// The outbox selector is the only source of new automatic Core Sync work. Projected plan
// activation and plan execution are unchanged. A projected plan is activated even when
// WithCoreSync(false) disables new discovery, so explicit workflow work is never stranded.
func (o *AllocationOrchestrator) Step(ctx context.Context) (int, error) {
	if o == nil || o.pool == nil || o.deliverer == nil || o.reader == nil {
		return 0, ErrUnavailable
	}
	planID, variantID, err := o.nextApplyingPlan(ctx)
	if err == nil {
		return o.executeApplyingPlan(ctx, planID, variantID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	return o.scheduleCoreSyncEvent(ctx)
}

// nextApplyingPlan selects the next durable applying plan whose current phase can make
// progress. An empty result means the executor has no work and the caller may create a plan.
func (o *AllocationOrchestrator) nextApplyingPlan(ctx context.Context) (string, string, error) {
	var planID, variantID string
	err := o.pool.QueryRow(ctx, `SELECT id::text,variant_id::text FROM allocation_plans
		WHERE status='applying'
		AND NOT (execution_phase='final_verification' AND EXISTS(
			SELECT 1 FROM allocation_execution_steps s WHERE s.plan_id=allocation_plans.id
			AND s.final_verification_error='FINAL_READ_DEFERRED' AND s.next_attempt_at>clock_timestamp()))
		AND (
			execution_phase IN ('checking_conditions','verifying_decreases','verifying_increases','final_verification')
			OR execution_phase NOT IN ('decreasing','increasing')
			OR (execution_phase='decreasing' AND (
				NOT EXISTS(SELECT 1 FROM allocation_execution_steps s WHERE s.plan_id=allocation_plans.id
					AND s.direction='decrease' AND s.status IN ('pending','in_progress','awaiting_verification'))
				OR EXISTS(SELECT 1 FROM allocation_execution_steps s WHERE s.plan_id=allocation_plans.id
					AND s.direction='decrease' AND s.status IN ('pending','in_progress','awaiting_verification')
					AND s.next_attempt_at<=clock_timestamp() AND (s.lease_until IS NULL OR s.lease_until<clock_timestamp()))))
			OR (execution_phase='increasing' AND (
				NOT EXISTS(SELECT 1 FROM allocation_execution_steps s WHERE s.plan_id=allocation_plans.id
					AND s.direction='increase' AND s.status IN ('pending','in_progress','awaiting_verification'))
				OR EXISTS(SELECT 1 FROM allocation_execution_steps s WHERE s.plan_id=allocation_plans.id
					AND s.direction='increase' AND s.status IN ('pending','in_progress','awaiting_verification')
					AND s.next_attempt_at<=clock_timestamp() AND (s.lease_until IS NULL OR s.lease_until<clock_timestamp())))))
		ORDER BY started_at,id LIMIT 1`).Scan(&planID, &variantID)
	return planID, variantID, err
}

// executeApplyingPlan advances one plan under the variant lease. Remote writes stay in
// advancePlan and remain governed by the persisted execution phase and step evidence.
func (o *AllocationOrchestrator) executeApplyingPlan(ctx context.Context, planID, variantID string) (int, error) {
	advanced := false
	err := withAllocationVariantLease(ctx, o.pool, variantID, func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		var inner error
		advanced, inner = o.advancePlan(ctx, verify, planID, variantID)
		return inner
	})
	if errors.Is(err, errAllocationPlanStopped) || errors.Is(err, errAllocationVerificationPending) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	if advanced {
		return 1, nil
	}
	return 0, nil
}

func withAllocationVariantLease(ctx context.Context, pool *pgxpool.Pool, variantID string, work func(func(context.Context) error) error) (workErr error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	locked := false
	defer func() {
		if locked {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			var unlocked bool
			unlockErr := conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended('inventory-allocation-variant:' || $1::text,0))`, variantID).Scan(&unlocked)
			cancel()
			if unlockErr != nil || !unlocked {
				if unlockErr == nil {
					unlockErr = errors.New("PostgreSQL reported that the variant lock was not owned")
				}
				workErr = errors.Join(workErr, fmt.Errorf("release allocation variant lease: %w", unlockErr))
			}
		}
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended('inventory-allocation-variant:' || $1::text,0))`, variantID); err != nil {
		return err
	}
	locked = true
	verify := func(verifyCtx context.Context) error {
		var owned bool
		if err := conn.QueryRow(verifyCtx, `SELECT EXISTS (SELECT 1 FROM pg_locks
			WHERE pid=pg_backend_pid() AND locktype='advisory' AND granted)`).Scan(&owned); err != nil {
			return errors.Join(errListingLeaseLost, err)
		}
		if !owned {
			return errListingLeaseLost
		}
		return nil
	}
	return work(verify)
}

type allocationPlanRun struct {
	scenario                                                                                                                bool
	id, variantID, status, phase, kind, policyType                                                                          string
	coreVersion, membershipRevision, baseRevision, allocationRevision, ats, onHand, posRevision, posRemaining, onlineBudget int64
}

type allocationRunItem struct {
	listingID, channelID, channelCode, environment, externalSKU, canonicalSKU                     string
	plannedState, allocationState, publicationState, quantityBasis                                string
	currentlyParticipating, willParticipate, listed, trackingReady, mappingVerified, writeEnabled bool
	reported, target                                                                              pgtype.Int8
	reportedAt                                                                                    pgtype.Timestamptz
	proposed, pushedVersion                                                                       int64
}

type allocationRunStep struct {
	id, listingID, direction, status string
	before, target                   int64
	ready                            bool
	attempts                         int32
}

func (o *AllocationOrchestrator) advancePlan(ctx context.Context, verifyLease func(context.Context) error, planID, variantID string) (bool, error) {
	plan, err := o.loadAllocationRun(ctx, planID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && plan.status != "applying") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if plan.variantID != variantID {
		return false, ErrInconsistent
	}
	if plan.phase == "checking_conditions" {
		return true, o.preparePlan(ctx, verifyLease, plan)
	}
	items, err := o.validateAllocationPlan(ctx, plan)
	if err != nil {
		return true, err
	}
	switch plan.phase {
	case "decreasing":
		step, found, err := o.nextAllocationStep(ctx, planID, "decrease")
		if err != nil {
			return false, err
		}
		if !found {
			return true, o.setPlanPhase(ctx, planID, "verifying_decreases")
		}
		if !step.ready {
			return false, nil
		}
		item, ok := findAllocationItem(items, step.listingID)
		if !ok {
			return true, o.pauseAllocationPlan(ctx, planID, "LISTING_REMOVED", "A listing in the plan no longer exists")
		}
		return true, o.processAllocationStep(ctx, verifyLease, plan, item, step)
	case "verifying_decreases":
		if err := o.verifyDirection(ctx, plan, items, "decrease"); err != nil {
			return true, err
		}
		return true, o.setPlanPhase(ctx, planID, "increasing")
	case "increasing":
		step, found, err := o.nextAllocationStep(ctx, planID, "increase")
		if err != nil {
			return false, err
		}
		if !found {
			return true, o.setPlanPhase(ctx, planID, "verifying_increases")
		}
		if !step.ready {
			return false, nil
		}
		item, ok := findAllocationItem(items, step.listingID)
		if !ok {
			return true, o.pauseAllocationPlan(ctx, planID, "LISTING_REMOVED", "A listing in the plan no longer exists")
		}
		return true, o.processAllocationStep(ctx, verifyLease, plan, item, step)
	case "verifying_increases":
		if err := o.verifyDirection(ctx, plan, items, "increase"); err != nil {
			return true, err
		}
		return true, o.setPlanPhase(ctx, planID, "final_verification")
	case "final_verification":
		return true, o.finalVerifyPlan(ctx, verifyLease, plan, items)
	default:
		return true, o.blockAllocationPlan(ctx, planID, "INVALID_PHASE", "Allocation plan has an invalid execution phase")
	}
}

func (o *AllocationOrchestrator) loadAllocationRun(ctx context.Context, planID string) (allocationPlanRun, error) {
	var plan allocationPlanRun
	err := o.pool.QueryRow(ctx, `SELECT p.id::text,p.variant_id::text,p.status,p.execution_phase,p.plan_kind,p.core_version,p.membership_revision,
		p.base_allocation_revision,p.allocation_revision,p.available_to_sell,b.on_hand,
		p.pos_revision,p.pos_remaining,p.online_budget,p.policy_type,p.scenario_review IS NOT NULL
		FROM allocation_plans p JOIN inventory_balances b ON b.variant_id=p.variant_id WHERE p.id=$1::uuid`, planID).
		Scan(&plan.id, &plan.variantID, &plan.status, &plan.phase, &plan.kind, &plan.coreVersion,
			&plan.membershipRevision, &plan.baseRevision, &plan.allocationRevision, &plan.ats, &plan.onHand,
			&plan.posRevision, &plan.posRemaining, &plan.onlineBudget, &plan.policyType, &plan.scenario)
	return plan, err
}

func (o *AllocationOrchestrator) preparePlan(ctx context.Context, verifyLease func(context.Context) error, plan allocationPlanRun) error {
	items, err := o.validateAllocationPlan(ctx, plan)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return o.blockAllocationPlan(ctx, plan.id, "EMPTY_PLAN", "Allocation plan contains no eligible listings")
	}
	observed := make(map[string]ChannelStockSnapshot, len(items))
	for _, item := range items {
		if err := verifyLease(ctx); err != nil {
			return err
		}
		var snapshot ChannelStockSnapshot
		identityMismatch, invalidQuantity, baselineEstablished := false, false, false
		err := withListingLease(ctx, o.pool, item.listingID, func(verifyListing func(context.Context) error) error {
			if err := verifyListing(ctx); err != nil {
				return err
			}
			var readErr error
			snapshot, readErr = o.reader.ReadStock(ctx, item.listingID)
			if readErr != nil {
				return readErr
			}
			if snapshot.ListingID != "" && snapshot.ListingID != item.listingID {
				identityMismatch = true
				return nil
			}
			if snapshot.Quantity < 0 {
				invalidQuantity = true
				return nil
			}
			if snapshot.Quantity == 0 && !item.reported.Valid && item.pushedVersion == 0 &&
				((item.plannedState == "joining" && (item.channelCode == "shopify" || item.channelCode == "lazada")) ||
					(item.plannedState == "continuing" && item.channelCode == "shopify")) {
				if snapshot.ListingID != item.listingID {
					identityMismatch = true
					return nil
				}
				if err := o.recordZeroPreflightBaseline(ctx, plan, item); err != nil {
					return err
				}
				baselineEstablished = true
				return nil
			}
			return nil
		})
		if err != nil {
			return o.pauseAllocationPlan(ctx, plan.id, "REMOTE_READ_UNVERIFIED", "A listing could not be read independently before allocation")
		}
		if identityMismatch {
			return o.blockAllocationPlan(ctx, plan.id, "REMOTE_IDENTITY_MISMATCH", "The adapter returned inventory for a different listing")
		}
		if invalidQuantity {
			return o.blockAllocationPlan(ctx, plan.id, "REMOTE_QUANTITY_INVALID", "A channel returned a negative inventory quantity")
		}
		observed[item.listingID] = snapshot
		if _, err := o.pool.Exec(ctx, `UPDATE allocation_plan_items SET preflight_observed_quantity=$3,
			preflight_observed_at=COALESCE($4::timestamptz,clock_timestamp())
			WHERE plan_id=$1::uuid AND listing_id=$2::uuid`, plan.id, item.listingID, snapshot.Quantity, nullableTime(snapshot.ObservedAt)); err != nil {
			return err
		}
		if item.reported.Valid {
			if snapshot.Quantity != item.reported.Int64 {
				if plan.scenario {
					return o.pauseAllocationPlan(ctx, plan.id, "REMOTE_CHANGED_AFTER_PREVIEW", "Channel quantity changed after PA3 approval")
				}
				// Recorded sales can precede a new allocation with a different replenishment target.
				if snapshot.Quantity < item.reported.Int64 {
					accounted, accountErr := o.coreSaleDecreaseMatches(ctx, plan, item, item.reported.Int64-snapshot.Quantity)
					if accountErr != nil {
						return accountErr
					}
					if accounted {
						continue
					}
				}
				if snapshot.Quantity > item.reported.Int64 {
					accounted, accountErr := o.coreIncreaseMatches(ctx, plan, item, snapshot, item.reported.Int64)
					if accountErr != nil {
						return accountErr
					}
					if accounted {
						continue
					}
				}
				return o.pauseAllocationPlan(ctx, plan.id, "REMOTE_CHANGED_AFTER_PREVIEW", "Remote inventory changed after the plan preview; refresh the plan")
			}
		} else if !baselineEstablished {
			return o.pauseAllocationPlan(ctx, plan.id, "REMOTE_BASELINE_UNKNOWN", "A listing has no verified baseline quantity; refresh or reconcile it before allocation")
		}
	}
	if err := verifyLease(ctx); err != nil {
		return err
	}
	tx, err := o.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var status, phase string
	if err := tx.QueryRow(ctx, `SELECT status,execution_phase FROM allocation_plans WHERE id=$1::uuid FOR UPDATE`, plan.id).Scan(&status, &phase); err != nil {
		return err
	}
	if status != "applying" || phase != "checking_conditions" {
		return nil
	}
	for _, item := range items {
		snapshot := observed[item.listingID]
		direction := "unchanged"
		if snapshot.Quantity > item.proposed {
			direction = "decrease"
		} else if snapshot.Quantity < item.proposed {
			direction = "increase"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO allocation_execution_steps(plan_id,listing_id,direction,before_quantity,target_quantity,evidence)
			VALUES($1::uuid,$2::uuid,$3,$4,$5,$6::jsonb) ON CONFLICT(plan_id,listing_id) DO NOTHING`,
			plan.id, item.listingID, direction, snapshot.Quantity, item.proposed, snapshotEvidence(snapshot)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE allocation_plans SET execution_phase='decreasing',updated_at=clock_timestamp()
		WHERE id=$1::uuid AND status='applying' AND execution_phase='checking_conditions'`, plan.id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// A verified zero is the first baseline only when Core has never pushed stock to this listing.
// Adapters still check order recovery and pending orders before increasing remote inventory.
func (o *AllocationOrchestrator) recordZeroPreflightBaseline(ctx context.Context, plan allocationPlanRun, item allocationRunItem) error {
	tag, err := o.pool.Exec(ctx, `UPDATE channel_listings l SET reported_quantity=0,reported_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c,product_variants v,products product,inventory_balances b,variant_allocation_state a,allocation_plans p
		WHERE l.id=$1::uuid AND l.variant_id=$2::uuid AND l.channel_id=$3::uuid
		AND c.id=l.channel_id AND c.code=$9 AND c.status='connected'
		AND ((c.code='shopify' AND c.environment='sandbox' AND l.inventory_tracking_enabled
			AND l.external_inventory_item_id IS NOT NULL AND l.external_location_id IS NOT NULL
			AND (l.allocation_state='joining' OR EXISTS(
				SELECT 1 FROM shopify_connections sc WHERE sc.channel_id=c.id AND sc.webhook_status='configured')))
			OR (c.code='lazada' AND c.environment='production' AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL))
		AND v.id=l.variant_id AND v.is_active AND product.id=v.product_id AND product.status='active'
		AND l.listed AND l.allocation_state=$10
		AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
		AND l.quantity_basis='ats' AND l.pushed_version=0
		AND l.pushed_quantity IS NULL AND l.pushed_at IS NULL
		AND (c.code<>'shopify' OR l.allocation_state='joining' OR EXISTS(
			SELECT 1 FROM shopify_order_poll_cursors pc WHERE pc.channel_id=c.id
			AND pc.last_successful_poll_at >= clock_timestamp()-interval '5 minutes' AND pc.last_error_code IS NULL))
		AND b.variant_id=v.id AND b.version=$4 AND a.variant_id=v.id AND a.current_revision=$5
		AND p.id=$6::uuid AND p.variant_id=v.id AND p.status='applying' AND p.core_version=$4 AND p.base_allocation_revision=$5
		AND p.allocation_revision=$7 AND l.target_version<=$4 AND l.target_allocation_revision<=$7
		AND l.reported_quantity IS NULL AND l.reported_at IS NULL
		AND EXISTS(SELECT 1 FROM allocation_plan_items i WHERE i.plan_id=p.id AND i.listing_id=l.id
			AND i.planned_state=$11 AND i.proposed_quantity=$8)`,
		item.listingID, plan.variantID, item.channelID, plan.coreVersion, plan.baseRevision, plan.id, plan.allocationRevision, item.proposed,
		item.channelCode, item.allocationState, item.plannedState)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var baselineMatches bool
	err = o.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		WHERE l.id=$1::uuid AND l.variant_id=$2::uuid AND l.channel_id=$3::uuid AND c.code=$4
		AND l.listed AND l.allocation_state=$5 AND l.reported_quantity=0 AND l.reported_at IS NOT NULL)`,
		item.listingID, plan.variantID, item.channelID, item.channelCode, item.allocationState).Scan(&baselineMatches)
	if err != nil {
		return err
	}
	if !baselineMatches {
		return ErrAllocationPlanConflict
	}
	return nil
}

func (o *AllocationOrchestrator) coreSaleDecreaseMatches(ctx context.Context, plan allocationPlanRun, item allocationRunItem, decrease int64) (bool, error) {
	if decrease < 1 || item.channelID == "" {
		return false, nil
	}
	var previousCoreVersion int64
	if err := o.pool.QueryRow(ctx, `SELECT COALESCE(core_version,0) FROM variant_allocation_state WHERE variant_id=$1::uuid`, plan.variantID).Scan(&previousCoreVersion); err != nil {
		return false, err
	}
	if previousCoreVersion >= plan.coreVersion {
		return false, nil
	}
	var accounted int64
	err := o.pool.QueryRow(ctx, `SELECT COALESCE(sum(oi.quantity),0)::bigint
		FROM sync_events e JOIN order_items oi ON oi.reservation_id=e.correlation_id
		WHERE e.variant_id=$1::uuid AND e.channel_id=$2::uuid AND e.operation='sold' AND e.source='orders'
		  AND e.version>$3 AND e.version<=$4`, plan.variantID, item.channelID, previousCoreVersion, plan.coreVersion).Scan(&accounted)
	return err == nil && accounted == decrease, err
}

// A Lazada unpaid order can release its hold before the order is cancelled.
// Keep Core's sale until cancellation. Only reclaim an exact, independently
// observed release, never credit stock to Core or infer an order transition.
func (o *AllocationOrchestrator) coreIncreaseMatches(ctx context.Context, plan allocationPlanRun, item allocationRunItem, snapshot ChannelStockSnapshot, reported int64) (bool, error) {
	increase := snapshot.Quantity - reported
	matched, err := o.coreCancellationIncreaseMatches(ctx, plan, item, increase)
	if err != nil || matched || !item.reportedAt.Valid || increase <= 0 || item.proposed > reported ||
		(plan.kind != "core_sync" && plan.kind != "core_reallocation") {
		return matched, err
	}
	withheld, hasWithheld := snapshot.QuantityStates["withhold_quantity"]
	occupied, hasOccupied := snapshot.QuantityStates["occupy_quantity"]
	if !hasWithheld || !hasOccupied || withheld != 0 || occupied != 0 {
		return false, nil
	}
	// The last verified baseline must be inside the hold window. A later
	// baseline cannot reuse the same receipt to justify another adjustment.
	err = o.pool.QueryRow(ctx, `SELECT COALESCE(sum(oi.quantity),0)=$5
 FROM lazada_order_receipts r JOIN orders ord ON ord.id=r.core_order_id AND ord.channel_id=r.channel_id
 JOIN order_items oi ON oi.order_id=ord.id AND oi.variant_id=$1::uuid
 JOIN channel_listings l ON l.channel_id=r.channel_id AND l.variant_id=oi.variant_id
 WHERE r.channel_id=$2::uuid AND l.id=$3::uuid AND r.native_status='unpaid' AND r.ingestion_status='processed'
 AND ord.status='placed' AND ord.payment_status='pending'
 AND r.last_remote_updated_at<=$4::timestamptz AND r.last_remote_updated_at+interval '30 minutes'>$4
 AND r.last_seen_at>=r.last_remote_updated_at+interval '30 minutes'
 AND r.last_seen_at>clock_timestamp()-interval '20 minutes'
 AND EXISTS(SELECT FROM sync_events e WHERE e.variant_id=oi.variant_id AND e.channel_id=l.channel_id
  AND e.correlation_id=oi.reservation_id AND e.operation='sold' AND e.source='orders' AND e.occurred_at<=$4 AND e.version<=$6)
 AND NOT EXISTS(SELECT FROM sync_events e WHERE e.variant_id=oi.variant_id AND e.channel_id=l.channel_id
  AND e.operation IN ('sold','restored') AND e.occurred_at>$4)`, plan.variantID, item.channelID, item.listingID, item.reportedAt.Time, increase, plan.coreVersion).Scan(&matched)
	return matched, err
}

func (o *AllocationOrchestrator) coreCancellationIncreaseMatches(ctx context.Context, plan allocationPlanRun, item allocationRunItem, increase int64) (bool, error) {
	if increase < 1 || item.channelID == "" || !item.reportedAt.Valid {
		return false, nil
	}
	var accounted int64
	var interveningSale bool
	err := o.pool.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum((e.after->>'on_hand')::bigint-(e.before->>'on_hand')::bigint)
			FROM sync_events e JOIN orders o ON o.id=e.correlation_id
			JOIN variant_allocation_state s ON s.variant_id=e.variant_id
			WHERE e.variant_id=$1::uuid AND o.channel_id=$2::uuid AND o.status='cancelled'
			  AND e.operation='restored' AND e.source='orders' AND e.occurred_at>$3
			  AND e.version>s.core_version AND e.version<=$4
			  AND (e.after->>'on_hand')::bigint-(e.before->>'on_hand')::bigint =
			      (SELECT COALESCE(sum(oi.quantity),0) FROM order_items oi
			       WHERE oi.order_id=o.id AND oi.variant_id=e.variant_id)),0)::bigint,
		EXISTS(SELECT 1 FROM sync_events e WHERE e.variant_id=$1::uuid AND e.channel_id=$2::uuid
			AND e.operation='sold' AND e.source='orders' AND e.occurred_at>$3 AND e.version<=$4)`,
		plan.variantID, item.channelID, item.reportedAt.Time, plan.coreVersion).Scan(&accounted, &interveningSale)
	return err == nil && !interveningSale && accounted == increase, err
}

func (o *AllocationOrchestrator) validateAllocationPlan(ctx context.Context, plan allocationPlanRun) ([]allocationRunItem, error) {
	var onHand, reserved, buffer, coreVersion, currentRevision, membershipRevision int64
	var variantActive, productActive bool
	err := o.pool.QueryRow(ctx, `SELECT b.on_hand,b.reserved,b.safety_buffer,b.version,v.is_active,(p.status='active'),
		COALESCE(s.current_revision,0), COALESCE(s.membership_revision,0)
		FROM product_variants v JOIN products p ON p.id=v.product_id
		JOIN inventory_balances b ON b.variant_id=v.id
		LEFT JOIN variant_allocation_state s ON s.variant_id=v.id WHERE v.id=$1::uuid`, plan.variantID).
		Scan(&onHand, &reserved, &buffer, &coreVersion, &variantActive, &productActive, &currentRevision, &membershipRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, o.pauseAllocationPlan(ctx, plan.id, "CORE_BALANCE_MISSING", "Core inventory or variant no longer exists")
	}
	if err != nil {
		return nil, err
	}
	ats, err := snapshotATSFromValues(onHand, reserved, buffer, coreVersion)
	if err != nil {
		return nil, o.pauseAllocationPlan(ctx, plan.id, "CORE_BALANCE_INVALID", "Core inventory values are invalid")
	}
	if coreVersion != plan.coreVersion || currentRevision != plan.baseRevision || ats != plan.ats || (plan.scenario && membershipRevision != plan.membershipRevision) {
		return nil, o.pauseAllocationPlan(ctx, plan.id, "PLAN_STALE", "Core inventory or allocation revision changed; calculate a new plan")
	}
	quota, err := posquota.NewRepository(o.pool).Get(ctx, plan.variantID)
	if err != nil {
		return nil, err
	}
	budget, err := quota.OnlineBudget(ats)
	if err != nil || quota.Revision != plan.posRevision || quota.PlanningRemaining() != plan.posRemaining || budget != plan.onlineBudget {
		return nil, o.pauseAllocationPlan(ctx, plan.id, "POS_ALLOCATION_STALE", "POS quota changed; calculate a new allocation plan")
	}
	if !variantActive || !productActive {
		return nil, o.blockAllocationPlan(ctx, plan.id, "CORE_VARIANT_INACTIVE", "Core variant or product is inactive")
	}
	rows, err := o.pool.Query(ctx, `SELECT i.listing_id::text,i.channel_id::text,i.channel_code,i.external_sku,
		l.channel_id::text,c.code,c.environment,l.external_sku,v.sku,
		i.planned_state,l.allocation_state,i.currently_participating,i.will_participate,l.listed,
		COALESCE(l.quantity_basis,''),COALESCE(sp.publication_state,wp.publication_state,ep.publication_state,
			CASE WHEN l.listed THEN 'published' ELSE 'not_exported' END),
		CASE c.code WHEN 'tiki' THEN EXISTS(SELECT 1 FROM tiki_listing_metadata tm JOIN tiki_connections tc ON tc.channel_id=tm.channel_id WHERE tm.listing_id=l.id AND tm.scope_generation=tc.generation AND tm.scope_verified_at IS NOT NULL AND tm.warehouse_id IS NOT NULL) WHEN 'shopify' THEN COALESCE(l.inventory_tracking_enabled AND l.external_inventory_item_id IS NOT NULL AND l.external_location_id IS NOT NULL,false)
			WHEN 'woocommerce' THEN COALESCE(l.woocommerce_stock_managed,false)
			WHEN 'ebay' THEN l.external_offer_id IS NOT NULL AND l.external_marketplace_id IS NOT NULL AND l.merchant_location_key IS NOT NULL
			WHEN 'lazada' THEN COALESCE(l.external_verified_at IS NOT NULL AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL AND listing_identity_verified(l.id) AND l.quantity_basis='ats',false)
			ELSE c.environment='simulated' AND l.quantity_basis='ats' AND EXISTS (
				SELECT 1 FROM simulated_channel_inventory si
				WHERE si.listing_id=l.id AND si.channel_id=c.id AND si.external_sku=l.external_sku) END,
		(l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id)
			AND (NULLIF(l.external_product_id,'') IS NOT NULL OR NULLIF(l.external_offer_id,'') IS NOT NULL OR NULLIF(l.external_listing_id,'') IS NOT NULL)
			AND NOT EXISTS(SELECT 1 FROM shopify_mapping_issues x WHERE x.channel_id=l.channel_id AND x.external_variant_id=l.external_variant_id
				UNION ALL SELECT 1 FROM woocommerce_mapping_issues x WHERE x.channel_id=l.channel_id AND x.external_variant_id=l.external_variant_id
				UNION ALL SELECT 1 FROM tiki_mapping_issues x WHERE x.channel_id=l.channel_id AND x.remote_product_id=l.external_product_id AND x.resolved_at IS NULL
 UNION ALL SELECT 1 FROM ebay_mapping_issues x WHERE x.channel_id=l.channel_id AND x.inventory_item_sku=l.external_sku AND x.marketplace_id=l.external_marketplace_id)),
		i.reported_quantity,i.reported_at,i.current_target_quantity,i.proposed_quantity,l.pushed_version
		FROM allocation_plan_items i JOIN channel_listings l ON l.id=i.listing_id
		JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id
		LEFT JOIN channel_product_publications sp ON sp.channel_id=l.channel_id AND sp.product_id=v.product_id AND c.code IN ('shopify','tiki')
		LEFT JOIN woocommerce_product_publications wp ON wp.channel_id=l.channel_id AND wp.product_id=v.product_id AND c.code='woocommerce'
		LEFT JOIN ebay_product_publications ep ON ep.channel_id=l.channel_id AND ep.product_id=v.product_id AND c.code='ebay'
		WHERE i.plan_id=$1::uuid AND l.variant_id=$2::uuid ORDER BY c.code,l.id`, plan.id, plan.variantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []allocationRunItem{}
	shared := plan.policyType == policyTypeShared
	var targetTotal int64
	for rows.Next() {
		var item allocationRunItem
		var plannedChannelID, plannedChannelCode, plannedExternalSKU string
		if err := rows.Scan(&item.listingID, &plannedChannelID, &plannedChannelCode, &plannedExternalSKU,
			&item.channelID, &item.channelCode, &item.environment, &item.externalSKU, &item.canonicalSKU,
			&item.plannedState, &item.allocationState, &item.currentlyParticipating, &item.willParticipate, &item.listed,
			&item.quantityBasis, &item.publicationState, &item.trackingReady, &item.mappingVerified,
			&item.reported, &item.reportedAt, &item.target, &item.proposed, &item.pushedVersion); err != nil {
			return nil, err
		}
		if plannedChannelID != item.channelID || plannedChannelCode != item.channelCode || plannedExternalSKU != item.externalSKU {
			return nil, o.pauseAllocationPlan(ctx, plan.id, "LISTING_MAPPING_CHANGED", "A listing's channel or external SKU mapping changed after preview")
		}
		if item.channelCode == "" || item.externalSKU == "" || item.canonicalSKU == "" ||
			!item.listed || item.quantityBasis != "ats" || !item.mappingVerified || !item.trackingReady || item.publicationState != "published" ||
			(item.plannedState == "joining" && item.allocationState != "joining") ||
			(item.plannedState == "continuing" && item.allocationState != "participating") ||
			(item.plannedState == "leaving" && item.allocationState != "leaving") {
			return nil, o.blockAllocationPlan(ctx, plan.id, "LISTING_NOT_READY", "A listing mapping, publication or inventory tracking state changed")
		}
		if o.capability == nil || !o.capability.InventoryWriteEnabled(ctx, item.channelID) {
			return nil, o.blockAllocationPlan(ctx, plan.id, "INVENTORY_WRITE_DISABLED", "Inventory writes are unavailable for a listing in the plan")
		}
		var pending bool
		if err := o.pool.QueryRow(ctx, `SELECT c.status <> 'connected' FROM channels c WHERE c.id=$1::uuid`, item.channelID).Scan(&pending); err != nil {
			return nil, err
		}
		if pending {
			return nil, o.blockAllocationPlan(ctx, plan.id, "CHANNEL_UNAVAILABLE", "A channel connection is unavailable")
		}
		pending, err = (&Reconciler{pool: o.pool}).hasPendingInboundForListing(ctx, item.listingID)
		if err != nil {
			return nil, err
		}
		if pending && !automaticStockout(plan.kind == "core_sync" || plan.kind == "core_reallocation", onHand, plan.onlineBudget, item.proposed) {
			return nil, o.pauseAllocationPlan(ctx, plan.id, "INBOUND_ORDERS_PENDING", "A planned listing has a matching unresolved order line; resolve it and preview again")
		}
		items = append(items, item)
		if !shared {
			targetTotal += item.proposed
		} else if item.proposed > targetTotal {
			targetTotal = item.proposed
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var plannedItemCount int64
	if err := o.pool.QueryRow(ctx, `SELECT count(*) FROM allocation_plan_items WHERE plan_id=$1::uuid`, plan.id).Scan(&plannedItemCount); err != nil {
		return nil, err
	}
	if int64(len(items)) != plannedItemCount {
		return nil, o.pauseAllocationPlan(ctx, plan.id, "PLAN_LISTING_SET_CHANGED", "A planned listing no longer resolves to its original mapped variant")
	}
	if len(items) == 0 {
		return nil, o.blockAllocationPlan(ctx, plan.id, "LISTINGS_MISSING", "The plan no longer has any mapped listings")
	}
	if targetTotal > plan.onlineBudget {
		message := "The sum of listing targets exceeds the POS-adjusted online budget"
		if shared {
			message = "A listing target exceeds the POS-adjusted online budget"
		}
		return nil, o.blockAllocationPlan(ctx, plan.id, "POS_BUDGET_EXCEEDED", message)
	}
	return items, nil
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func snapshotEvidence(snapshot ChannelStockSnapshot) []byte {
	observed := snapshot.ObservedAt
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	body, _ := json.Marshal(map[string]any{"listing_id": snapshot.ListingID, "quantity": snapshot.Quantity,
		"remote_version": snapshot.RemoteVersion, "remote_revision": snapshot.RemoteRevision,
		"observed_at": observed.UTC().Format(time.RFC3339Nano), "quantity_states": nonNilQuantityMap(snapshot.QuantityStates)})
	return body
}

func findAllocationItem(items []allocationRunItem, listingID string) (allocationRunItem, bool) {
	for _, item := range items {
		if item.listingID == listingID {
			return item, true
		}
	}
	return allocationRunItem{}, false
}

func (o *AllocationOrchestrator) pauseAllocationPlan(ctx context.Context, planID, code, message string) error {
	tag, err := o.pool.Exec(ctx, `UPDATE allocation_plans SET status='paused',execution_phase='paused_data_changed',
		last_error=$2,updated_at=clock_timestamp() WHERE id=$1::uuid AND status='applying'`, planID, code+": "+message)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if err := updateAllocationPublicationState(ctx, o.pool, planID, "verification_pending"); err != nil {
		return err
	}
	return errAllocationPlanStopped
}

func (o *AllocationOrchestrator) blockAllocationPlan(ctx context.Context, planID, code, message string) error {
	tag, err := o.pool.Exec(ctx, `UPDATE allocation_plans SET status='blocked',execution_phase='blocked',
		last_error=$2,updated_at=clock_timestamp() WHERE id=$1::uuid AND status='applying'`, planID, code+": "+message)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if err := updateAllocationPublicationState(ctx, o.pool, planID, "blocked"); err != nil {
		return err
	}
	return errAllocationPlanStopped
}

func (o *AllocationOrchestrator) setPlanPhase(ctx context.Context, planID, phase string) error {
	_, err := o.pool.Exec(ctx, `UPDATE allocation_plans SET execution_phase=$2,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND status='applying'`, planID, phase)
	return err
}

func (o *AllocationOrchestrator) nextAllocationStep(ctx context.Context, planID, direction string) (allocationRunStep, bool, error) {
	var step allocationRunStep
	err := o.pool.QueryRow(ctx, `SELECT s.id::text,s.listing_id::text,s.direction,s.status,s.before_quantity,
		s.target_quantity,s.attempt_count,(s.next_attempt_at<=clock_timestamp()
			AND (s.lease_until IS NULL OR s.lease_until<clock_timestamp()))
		FROM allocation_execution_steps s JOIN channel_listings l ON l.id=s.listing_id
		JOIN channels c ON c.id=l.channel_id
		WHERE s.plan_id=$1::uuid AND s.direction=$2 AND s.status IN ('pending','in_progress','awaiting_verification')
		ORDER BY CASE WHEN s.next_attempt_at<=clock_timestamp()
			AND (s.lease_until IS NULL OR s.lease_until<clock_timestamp()) THEN 0 ELSE 1 END,c.code,l.id LIMIT 1`, planID, direction).
		Scan(&step.id, &step.listingID, &step.direction, &step.status, &step.before, &step.target,
			&step.attempts, &step.ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return allocationRunStep{}, false, nil
	}
	if err != nil {
		return allocationRunStep{}, false, err
	}
	return step, true, nil
}

func (o *AllocationOrchestrator) processAllocationStep(ctx context.Context, verifyVariant func(context.Context) error, plan allocationPlanRun, item allocationRunItem, step allocationRunStep) error {
	var before ChannelStockSnapshot
	err := withListingLease(ctx, o.pool, item.listingID, func(verifyListing func(context.Context) error) error {
		if err := verifyVariant(ctx); err != nil {
			return err
		}
		if err := verifyListing(ctx); err != nil {
			return err
		}
		var readErr error
		before, readErr = o.reader.ReadStock(ctx, item.listingID)
		return readErr
	})
	if err != nil {
		if logErr := recordAllocationDelivery(ctx, o.pool, plan.id, item.channelID, step.id, err, allocationReadFailureGap); logErr != nil {
			return logErr
		}
		return o.deferAllocationStep(ctx, step, "REMOTE_READ_UNVERIFIED", err.Error(), 3*time.Second)
	}
	if before.ListingID != "" && before.ListingID != item.listingID {
		return o.blockAllocationPlan(ctx, plan.id, "REMOTE_IDENTITY_MISMATCH", "The adapter returned inventory for a different listing")
	}
	if before.Quantity < 0 {
		return o.blockAllocationPlan(ctx, plan.id, "REMOTE_QUANTITY_INVALID", "A channel returned a negative inventory quantity")
	}
	if before.Quantity == step.target {
		return o.persistAllocationVerification(ctx, plan, item, step, before, before, false, nil, false)
	}
	if before.Quantity != step.before {
		return o.pauseAllocationPlan(ctx, plan.id, "REMOTE_CHANGED_DURING_PLAN", "Remote inventory changed outside the persisted allocation step; do not refill it automatically")
	}
	if step.direction == "decrease" && step.target >= step.before || step.direction == "increase" && step.target <= step.before {
		return o.blockAllocationPlan(ctx, plan.id, "INVALID_STEP_DIRECTION", "Persisted allocation step has an invalid quantity direction")
	}
	items, err := o.validateAllocationPlan(ctx, plan)
	if err != nil {
		return err
	}
	if _, ok := findAllocationItem(items, item.listingID); !ok {
		return o.pauseAllocationPlan(ctx, plan.id, "LISTING_REMOVED", "A listing in the allocation plan no longer exists")
	}
	if step.direction == "increase" {
		if err := o.verifyDirection(ctx, plan, items, "decrease"); err != nil {
			return err
		}
	}
	if err := verifyVariant(ctx); err != nil {
		return err
	}
	leaseDuration := o.Lease
	if leaseDuration <= 0 {
		leaseDuration = 30 * time.Second
	}
	var attempt int32
	err = o.pool.QueryRow(ctx, `UPDATE allocation_execution_steps SET status='in_progress',attempt_count=attempt_count+1,
		lease_token=gen_random_uuid(),lease_until=clock_timestamp()+$3::interval,
		started_at=COALESCE(started_at,clock_timestamp()),last_error=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND plan_id=$2::uuid AND status IN ('pending','in_progress','awaiting_verification')
		RETURNING attempt_count`, step.id, plan.id, pgtype.Interval{Microseconds: leaseDuration.Microseconds(), Valid: true}).Scan(&attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := o.recordAllocationTarget(ctx, plan, item, step.target); err != nil {
		return o.pauseAllocationPlan(ctx, plan.id, "TARGET_WRITE_STALE", "Core version or allocation revision changed before the channel write")
	}
	request := PushRequest{ChannelID: item.channelID, ListingID: item.listingID, VariantID: plan.variantID,
		SKU: item.canonicalSKU, ExternalSKU: item.externalSKU, Quantity: step.target, OnHand: plan.onHand,
		Version: plan.coreVersion, AllocationRevision: plan.allocationRevision,
		EventID: step.id, AttemptCount: attempt, ChannelCode: item.channelCode}
	var pushResult PushResult
	var pushErr error
	err = withListingLease(ctx, o.pool, item.listingID, func(verifyListing func(context.Context) error) error {
		if err := verifyVariant(ctx); err != nil {
			return err
		}
		if err := verifyListing(ctx); err != nil {
			return err
		}
		code, err := o.deliverer.Channel(ctx, item.channelID)
		if err != nil {
			return err
		}
		if code != item.channelCode {
			return &RefusedError{Channel: item.channelCode, Reason: "adapter identity does not match the planned channel"}
		}
		pushResult, pushErr = pushWithPermission(ctx, o.pool, o.deliverer, request)
		return nil
	})
	if err != nil {
		pushErr = err
	}
	if !pushResult.Accepted && pushErr == nil {
		pushErr = &RefusedError{Channel: item.channelCode, Reason: pushResult.Message}
	}
	if pushErr != nil || !pushResult.Accepted {
		if evidenceErr := recordAttemptEvidence(ctx, o.pool, request, pushResult, pushErr); evidenceErr != nil {
			return evidenceErr
		}
	}
	if err := verifyVariant(ctx); err != nil {
		return err
	}
	after, readErr := o.reader.ReadStock(ctx, item.listingID)
	if readErr != nil {
		if pushErr != nil {
			_ = recordAttemptEvidence(ctx, o.pool, request, pushResult, pushErr)
		}
		if logErr := recordAllocationDelivery(ctx, o.pool, plan.id, item.channelID, step.id, readErr, 0); logErr != nil {
			return logErr
		}
		return o.deferAllocationStep(ctx, step, "REMOTE_READ_UNVERIFIED", readErr.Error(), retryDelay(attempt))
	}
	if after.ListingID != "" && after.ListingID != item.listingID {
		return o.blockAllocationPlan(ctx, plan.id, "REMOTE_IDENTITY_MISMATCH", "The adapter returned inventory for a different listing")
	}
	if after.Quantity == step.target {
		step.attempts = attempt
		return o.persistAllocationVerification(ctx, plan, item, step, before, after, pushResult.MutationAcknowledged,
			pushResultPtr(pushResult), true)
	}
	if after.Quantity != step.before {
		return o.pauseAllocationPlan(ctx, plan.id, "REMOTE_WRITE_UNCERTAIN", "The channel quantity changed but independent read-back did not match the target")
	}
	message := "channel accepted no verifiable change"
	if pushErr != nil {
		message = pushErr.Error()
	} else if pushResult.Message != "" {
		message = pushResult.Message
	}
	if err := recordAllocationDelivery(ctx, o.pool, plan.id, item.channelID, step.id, errors.New(message), 0); err != nil {
		return err
	}
	if pushErr != nil {
		var deferred *DeferredError
		if errors.As(pushErr, &deferred) {
			return o.deferAllocationStep(ctx, step, "CHANNEL_DEFERRED", pushErr.Error(), deferred.RetryAfter)
		}
		var refused *RefusedError
		if errors.As(pushErr, &refused) {
			return o.blockAllocationPlan(ctx, plan.id, "CHANNEL_REFUSED", refused.Error())
		}
		var superseded *SupersededError
		if errors.As(pushErr, &superseded) {
			return o.pauseAllocationPlan(ctx, plan.id, "CHANNEL_SUPERSEDED", superseded.Error())
		}
	}
	if attempt >= o.maxAttempts() {
		return o.blockAllocationPlan(ctx, plan.id, "RETRY_LIMIT_REACHED", "The listing could not be verified after repeated inventory writes")
	}
	return o.deferAllocationStep(ctx, step, "CHANNEL_WRITE_UNVERIFIED", message, retryDelay(attempt))
}

func (o *AllocationOrchestrator) recordAllocationTarget(ctx context.Context, plan allocationPlanRun, item allocationRunItem, target int64) error {
	tag, err := o.pool.Exec(ctx, `UPDATE channel_listings l SET target_quantity=$4,target_version=$5,
		target_allocation_revision=$6,target_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM inventory_balances b,allocation_plans p,variant_allocation_state s
		WHERE l.id=$1::uuid AND l.variant_id=$2::uuid AND l.channel_id=$3::uuid
		AND b.variant_id=l.variant_id AND b.version=$5 AND p.id=$7::uuid AND p.variant_id=l.variant_id
		AND p.status='applying' AND p.core_version=$5 AND p.allocation_revision=$6
		AND s.variant_id=l.variant_id AND s.current_revision=p.base_allocation_revision
		AND EXISTS(SELECT 1 FROM variant_pos_allocations pos WHERE pos.variant_id=l.variant_id AND pos.revision=$8)
		AND l.target_version<=$5 AND l.target_allocation_revision<=$6`,
		item.listingID, plan.variantID, item.channelID, target, plan.coreVersion, plan.allocationRevision, plan.id, plan.posRevision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errListingVersionSuperseded
	}
	return nil
}

func pushResultPtr(result PushResult) *PushResult { return &result }

func (o *AllocationOrchestrator) deferAllocationStep(ctx context.Context, step allocationRunStep, code, message string, delay time.Duration) error {
	if delay < time.Second {
		delay = time.Second
	}
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	_, err := o.pool.Exec(ctx, `UPDATE allocation_execution_steps SET status='awaiting_verification',lease_token=NULL,
		lease_until=NULL,next_attempt_at=clock_timestamp()+$3::interval,last_error=$2,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND status IN ('pending','in_progress','awaiting_verification')`, step.id,
		truncate(code+": "+message, 500), pgtype.Interval{Microseconds: delay.Microseconds(), Valid: true})
	return err
}

func (o *AllocationOrchestrator) maxAttempts() int32 {
	if o.MaxAttempts <= 0 {
		return 8
	}
	return o.MaxAttempts
}

func retryDelay(attempt int32) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 7 {
		attempt = 7
	}
	return time.Second * time.Duration(1<<uint(attempt-1))
}

// RetryDelay is the bounded worker backoff shared with connector intake.
func RetryDelay(attempt int32) time.Duration { return retryDelay(attempt) }

func (o *AllocationOrchestrator) verifyDirection(ctx context.Context, plan allocationPlanRun, items []allocationRunItem, direction string) error {
	rows, err := o.pool.Query(ctx, `SELECT id::text,listing_id::text,direction,status,before_quantity,target_quantity,
		attempt_count FROM allocation_execution_steps WHERE plan_id=$1::uuid AND direction=$2 ORDER BY listing_id`, plan.id, direction)
	if err != nil {
		return err
	}
	var steps []allocationRunStep
	for rows.Next() {
		var step allocationRunStep
		if err := rows.Scan(&step.id, &step.listingID, &step.direction, &step.status, &step.before, &step.target, &step.attempts); err != nil {
			rows.Close()
			return err
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, step := range steps {
		item, ok := findAllocationItem(items, step.listingID)
		if !ok {
			return o.pauseAllocationPlan(ctx, plan.id, "LISTING_REMOVED", "A listing in the plan no longer exists")
		}
		var snapshot ChannelStockSnapshot
		readErr := withListingLease(ctx, o.pool, item.listingID, func(verifyListing func(context.Context) error) error {
			if err := verifyListing(ctx); err != nil {
				return err
			}
			var err error
			snapshot, err = o.reader.ReadStock(ctx, item.listingID)
			return err
		})
		if readErr != nil {
			_, err := o.pool.Exec(ctx, `UPDATE allocation_execution_steps SET status='awaiting_verification',verified_at=NULL,
				next_attempt_at=clock_timestamp()+interval '3 seconds',last_error=$2,updated_at=clock_timestamp() WHERE id=$1::uuid`, step.id, truncate("REMOTE_READ_UNVERIFIED: "+readErr.Error(), 500))
			if err != nil {
				return err
			}
			return errAllocationVerificationPending
		}
		if snapshot.Quantity != step.target {
			return o.pauseAllocationPlan(ctx, plan.id, "RECLAIMED_STOCK_CHANGED", "A previously verified channel quantity changed before the increase phase")
		}
		if step.status != "verified" {
			if _, err := o.pool.Exec(ctx, `UPDATE allocation_execution_steps SET status='verified',observed_quantity=$2,
				verified_at=clock_timestamp(),last_error=NULL,evidence=$3::jsonb,updated_at=clock_timestamp() WHERE id=$1::uuid`,
				step.id, snapshot.Quantity, snapshotEvidence(snapshot)); err != nil {
				return err
			}
		}
	}
	if _, err := o.validateAllocationPlan(ctx, plan); err != nil {
		return err
	}
	return nil
}

func (o *AllocationOrchestrator) finalVerifyPlan(ctx context.Context, verifyVariant func(context.Context) error, plan allocationPlanRun, items []allocationRunItem) error {
	for _, item := range items {
		if err := verifyVariant(ctx); err != nil {
			return err
		}
		var snapshot ChannelStockSnapshot
		err := withListingLease(ctx, o.pool, item.listingID, func(verifyListing func(context.Context) error) error {
			if err := verifyListing(ctx); err != nil {
				return err
			}
			var readErr error
			snapshot, readErr = o.reader.ReadStock(ctx, item.listingID)
			return readErr
		})
		if err != nil {
			// A connector queue can defer a read without contacting the store.
			// Retry the read once after its cooldown, keeping all writes verified.
			var deferred *DeferredError
			if errors.As(err, &deferred) {
				delay := max(time.Second, deferred.RetryAfter)
				tag, updateErr := o.pool.Exec(ctx, `UPDATE allocation_execution_steps
					SET final_verified_at=NULL,final_verification_error='FINAL_READ_DEFERRED',
					    next_attempt_at=clock_timestamp()+$3::interval,updated_at=clock_timestamp()
					WHERE plan_id=$1::uuid AND listing_id=$2::uuid AND status='verified'
					  AND final_verification_error IS DISTINCT FROM 'FINAL_READ_DEFERRED'`,
					plan.id, item.listingID, pgtype.Interval{Microseconds: delay.Microseconds(), Valid: true})
				if updateErr != nil {
					return updateErr
				}
				if tag.RowsAffected() > 0 {
					return nil
				}
			}
			message := truncate("REMOTE_READ_UNVERIFIED: "+err.Error(), 500)
			if _, updateErr := o.pool.Exec(ctx, `UPDATE allocation_execution_steps SET final_verified_at=NULL,
				final_verification_error=$3,updated_at=clock_timestamp() WHERE plan_id=$1::uuid AND listing_id=$2::uuid`,
				plan.id, item.listingID, message); updateErr != nil {
				return errors.Join(err, updateErr)
			}
			return o.pauseAllocationPlan(ctx, plan.id, "FINAL_REMOTE_READ_UNVERIFIED", message)
		}
		if snapshot.ListingID != "" && snapshot.ListingID != item.listingID {
			return o.blockAllocationPlan(ctx, plan.id, "REMOTE_IDENTITY_MISMATCH", "The adapter returned inventory for a different listing")
		}
		if snapshot.Quantity < 0 {
			return o.blockAllocationPlan(ctx, plan.id, "REMOTE_QUANTITY_INVALID", "A channel returned a negative inventory quantity")
		}
		if snapshot.Quantity != item.proposed {
			message := "A listing no longer matches its target; do not refill it automatically"
			if _, updateErr := o.pool.Exec(ctx, `UPDATE allocation_execution_steps SET final_observed_quantity=$3,
				final_verified_at=NULL,final_verification_error=$4,evidence=evidence || jsonb_build_object('final_verification_observation',$5::jsonb),
				updated_at=clock_timestamp() WHERE plan_id=$1::uuid AND listing_id=$2::uuid`,
				plan.id, item.listingID, snapshot.Quantity, "FINAL_QUANTITY_MISMATCH: "+message, bodyJSON(snapshotEvidence(snapshot))); updateErr != nil {
				return updateErr
			}
			return o.pauseAllocationPlan(ctx, plan.id, "FINAL_QUANTITY_MISMATCH", message)
		}
		if err := o.persistAllocationVerification(ctx, plan, item, allocationRunStep{}, snapshot, snapshot, false, nil, false); err != nil {
			return err
		}
	}
	if _, err := o.validateAllocationPlan(ctx, plan); err != nil {
		return err
	}
	tx, err := o.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var unverified int64
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM allocation_execution_steps WHERE plan_id=$1::uuid AND final_verified_at IS NULL`, plan.id).Scan(&unverified); err != nil {
		return err
	}
	if unverified != 0 {
		return ErrInconsistent
	}
	var liveCoreVersion, liveRevision int64
	if err := tx.QueryRow(ctx, `SELECT b.version,COALESCE(s.current_revision,0) FROM inventory_balances b
		LEFT JOIN variant_allocation_state s ON s.variant_id=b.variant_id WHERE b.variant_id=$1::uuid FOR UPDATE OF b`, plan.variantID).
		Scan(&liveCoreVersion, &liveRevision); err != nil {
		return err
	}
	if liveCoreVersion != plan.coreVersion || liveRevision != plan.baseRevision {
		return ErrAllocationPlanConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_listings l SET allocation_state=CASE WHEN i.will_participate THEN 'participating' ELSE 'excluded' END,
		updated_at=clock_timestamp() FROM allocation_plan_items i WHERE i.plan_id=$1::uuid AND l.id=i.listing_id`, plan.id); err != nil {
		return err
	}
	updated, err := tx.Exec(ctx, `UPDATE variant_allocation_state SET current_revision=$2,
		core_version=$4,membership_applied_revision=GREATEST(membership_applied_revision,$5),
		held_online=(SELECT held_online FROM allocation_plans WHERE id=$6::uuid),
		stock_mode=(SELECT CASE WHEN policy_type='shared' THEN 'shared' ELSE 'split' END FROM allocation_plans WHERE id=$6::uuid),
		next_revision=GREATEST(next_revision,$2::bigint+1),updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid AND current_revision=$3`, plan.variantID, plan.allocationRevision, plan.baseRevision,
		plan.coreVersion, plan.membershipRevision, plan.id)
	if err != nil {
		return err
	}
	if updated.RowsAffected() != 1 {
		return ErrAllocationPlanConflict
	}
	if _, err := posquota.NewRepository(tx).ApplyVerifiedPlan(ctx, plan.variantID, plan.id, plan.posRevision, plan.coreVersion); err != nil {
		_ = tx.Rollback(ctx)
		switch {
		case errors.Is(err, posquota.ErrRevisionConflict):
			return o.pauseAllocationPlan(ctx, plan.id, "POS_ALLOCATION_CHANGED", "POS quota changed before the allocation was committed")
		case errors.Is(err, posquota.ErrCoreQuotaExceeded):
			return o.pauseAllocationPlan(ctx, plan.id, "POS_QUOTA_EXCEEDS_CORE_ATS", "Reduce the desired POS quota before activating it")
		case errors.Is(err, posquota.ErrOnlineBudgetConflict):
			return o.pauseAllocationPlan(ctx, plan.id, "POS_ONLINE_BUDGET_CONFLICT", "Verified online stock exceeds the POS-adjusted inventory budget")
		case errors.Is(err, posquota.ErrRemoteNotObserved):
			return o.pauseAllocationPlan(ctx, plan.id, "POS_REMOTE_ALLOCATION_UNVERIFIED", "Online targets or remote observations do not fit the POS-adjusted budget")
		default:
			return err
		}
	}
	completed, err := tx.Exec(ctx, `UPDATE allocation_plans SET status='completed',execution_phase='completed',
		finished_at=clock_timestamp(),last_error=NULL,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND status='applying' AND core_version=$2`, plan.id, plan.coreVersion)
	if err != nil {
		return err
	}
	if completed.RowsAffected() != 1 {
		return ErrAllocationPlanConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE allocation_plans SET status='superseded',execution_phase='blocked',
		last_error='A newer allocation plan completed',finished_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE variant_id=$1::uuid AND id<>$2::uuid AND status='projected'`, plan.variantID, plan.id); err != nil {
		return err
	}
	if err := updateAllocationPublicationState(ctx, tx, plan.id, "verified"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (o *AllocationOrchestrator) persistAllocationVerification(ctx context.Context, plan allocationPlanRun, item allocationRunItem,
	step allocationRunStep, before, after ChannelStockSnapshot, mutationAcknowledged bool, attempted *PushResult, attemptedWrite bool) error {
	target := item.proposed
	if step.id != "" {
		target = step.target
	}
	if after.Quantity != target {
		return ErrInconsistent
	}
	observedAt := after.ObservedAt
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	if before.ObservedAt.IsZero() {
		before.ObservedAt = observedAt
	}
	tx, err := o.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	tag, err := tx.Exec(ctx, `UPDATE channel_listings l SET target_quantity=$4,target_version=$5,target_allocation_revision=$6,
		target_at=clock_timestamp(),pushed_version=$5,pushed_quantity=$4,pushed_on_hand=b.on_hand,
		pushed_allocation_revision=$6,pushed_at=clock_timestamp(),reported_quantity=$7,reported_at=$8,
		quantity_basis='ats',updated_at=clock_timestamp()
		FROM inventory_balances b,allocation_plans p,variant_allocation_state s
		WHERE l.id=$1::uuid AND l.variant_id=$2::uuid AND l.channel_id=$3::uuid AND b.variant_id=l.variant_id AND b.version=$5
		AND p.id=$9::uuid AND p.variant_id=l.variant_id AND p.status='applying' AND p.allocation_revision=$6
		AND s.variant_id=l.variant_id AND s.current_revision=p.base_allocation_revision
		AND EXISTS(SELECT 1 FROM variant_pos_allocations pos WHERE pos.variant_id=l.variant_id AND pos.revision=$10)
		AND l.target_version<=$5 AND l.pushed_version<=$5`, item.listingID, plan.variantID, item.channelID,
		target, plan.coreVersion, plan.allocationRevision,
		after.Quantity, observedAt, plan.id, plan.posRevision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errListingVersionSuperseded
	}
	if attemptedWrite {
		result := PushResult{Accepted: true, Reported: after.Quantity, VerificationStatus: "VERIFIED", EvidenceAvailable: true,
			RemoteBefore: before.Quantity, RemoteBeforeKnown: true, RemoteAfterKnown: true, MutationAcknowledged: mutationAcknowledged,
			RemoteStatesBefore: before.QuantityStates, RemoteStatesAfter: after.QuantityStates, VerifiedAt: observedAt}
		if attempted != nil {
			result.IdempotencyReference = attempted.IdempotencyReference
			result.RemoteRequestID = attempted.RemoteRequestID
			result.RemoteHTTPStatus = attempted.RemoteHTTPStatus
			if result.IdempotencyReference == "" {
				result.IdempotencyReference = attempted.IdempotencyReference
			}
		}
		beforeJSON, err := json.Marshal(nonNilQuantityMap(result.RemoteStatesBefore))
		if err != nil {
			return err
		}
		afterJSON, err := json.Marshal(nonNilQuantityMap(result.RemoteStatesAfter))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO channel_sync_evidence
			(shop_id,channel_id,listing_id,variant_id,channel_code,canonical_sku,core_version,target_version,requested_available,
			 remote_before,mutation_acknowledged,remote_after,remote_states_before,remote_states_after,verification_status,verified_at,
			 attempt_count,event_id,idempotency_reference,remote_request_id,remote_http_status)
			SELECT c.shop_id,$1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$6,$7,$8,$9,$10,$11::jsonb,$12::jsonb,'VERIFIED',$13,
			 $14,$15,NULLIF($16,''),NULLIF($17,''),NULLIF($18,0) FROM channels c WHERE c.id=$1::uuid`,
			item.channelID, item.listingID, plan.variantID, item.channelCode, item.canonicalSKU, plan.coreVersion,
			result.Reported, before.Quantity, result.MutationAcknowledged, after.Quantity, beforeJSON, afterJSON, observedAt,
			maxInt32(1, step.attempts), step.id, result.IdempotencyReference, result.RemoteRequestID, result.RemoteHTTPStatus); err != nil {
			return err
		}
	}
	if step.id != "" {
		if err := recordAllocationDelivery(ctx, tx, plan.id, item.channelID, step.id, nil, 0); err != nil {
			return err
		}
		body := snapshotEvidence(after)
		_, err = tx.Exec(ctx, `UPDATE allocation_execution_steps SET status='verified',observed_quantity=$2,verified_at=clock_timestamp(),
			lease_token=NULL,lease_until=NULL,last_error=NULL,evidence=$3::jsonb,updated_at=clock_timestamp() WHERE id=$1::uuid`,
			step.id, after.Quantity, body)
	} else {
		_, err = tx.Exec(ctx, `UPDATE allocation_execution_steps SET status='verified',observed_quantity=$2,
			verified_at=COALESCE(verified_at,clock_timestamp()),final_observed_quantity=$2,final_verified_at=clock_timestamp(),
			last_error=NULL,final_verification_error=NULL,evidence=evidence || jsonb_build_object('final_verification',$3::jsonb),updated_at=clock_timestamp()
			WHERE plan_id=$1::uuid AND listing_id=$4::uuid`, plan.id, after.Quantity, bodyJSON(snapshotEvidence(after)), item.listingID)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func bodyJSON(body []byte) string { return string(body) }
