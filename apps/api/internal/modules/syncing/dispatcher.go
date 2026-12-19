package syncing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

// PushRequest is one delivery: "this channel should show this many units of this SKU".
//
// The version travels with it on purpose. A push computed from a read that a later sale has
// since overtaken must be refused by the channel, and the channel can only know if it is told
// which version the number came from.
type PushRequest struct {
	ChannelID string
	ListingID string
	VariantID string
	SKU       string
	// ExternalSKU is the channel's own identifier, read from the stored mapping. It is never
	// derived from the canonical SKU at send time: the mapping is a recorded fact, and
	// re-deriving it here would make a renamed SKU look like a brand-new listing.
	ExternalSKU string
	// Quantity is the AVAILABLE-TO-SELL figure the channel is being told to hold: on_hand
	// minus holds minus safety buffer. It is the number a buyer can actually buy, and it is
	// the one a channel needs. Pushing on_hand instead told every channel the shop had more
	// sellable stock than it did whenever a hold or a buffer existed — a number that is only
	// correct while both are zero, which is why it survived a demo and would oversell a shop.
	Quantity int64
	// OnHand is the same push's gross on_hand, carried only so channel_listings can be
	// dual-written with the number its legacy column always held. Nothing derives Quantity
	// from it, and nothing compares the channel's answer against it.
	OnHand             int64
	Version            int64
	AllocationRevision int64
	EventID            string
	JobID              string
	AttemptCount       int32
	CorrelationID      string
	ChannelCode        string
	// Repair permits a conditional same-version correction after an independent read-back
	// has confirmed drift. Normal outbox/poll pushes never set it.
	Repair bool
	// ExpectedRemoteRevision lets an adapter reject a repair when the remote state changed
	// after it was observed.
	ExpectedRemoteRevision int64
}

// PushResult is what the channel said.
//
// Accepted and Reported are separate on purpose. A channel can accept a write and still hold
// a different number than it acknowledged, and recording the acknowledgement as the truth
// would make the drift detector mark its own homework.
type PushResult struct {
	Accepted bool
	// Reported is what the channel says it holds after the write. It is the third number in
	// the reconciliation and the only one the core does not control.
	Reported int64
	Message  string
	// VerificationStatus is populated by adapters that perform independent read-back.
	// Only VERIFIED outcomes are allowed to advance Shopify's persisted sync state.
	VerificationStatus     string
	EvidenceAvailable      bool
	EvidenceErrorCode      string
	BlockingOrderReference string
	RemoteBefore           int64
	RemoteBeforeKnown      bool
	RemoteAfterKnown       bool
	MutationAcknowledged   bool
	RemoteStatesBefore     map[string]int64
	RemoteStatesAfter      map[string]int64
	IdempotencyReference   string
	RemoteRequestID        string
	RemoteHTTPStatus       int
	VerifiedAt             time.Time
}

// DeferredError asks a durable worker to release its listing lease and retry after the
// indicated delay. It is used for rate coordination so no worker sleeps for a long time while
// holding a listing lock or queue claim.
type DeferredError struct {
	Reason     string
	RetryAfter time.Duration
}

func (e *DeferredError) Error() string {
	if e == nil || e.Reason == "" {
		return "delivery deferred"
	}
	return e.Reason
}

var errPermanentDelivery = errors.New("permanent channel delivery failure")
var errListingVersionSuperseded = errors.New("listing version superseded before acknowledgement was recorded")

// Deliverer is one channel adapter.
//
// It is an interface because the marketplace sandbox credentials this project is waiting on
// have not arrived. Everything around the network call — the queue, the claim, the retry
// schedule, the drift scan, the latency measurement — is real and testable now, and adding
// the adapter later is a new type rather than a rewrite of the machinery.
type Deliverer interface {
	// Channel reports which channel this adapter serves, so a refusal can name the channel
	// that refused without a registry lookup that might return the wrong one.
	Channel(ctx context.Context, id string) (string, error)
	Push(ctx context.Context, req PushRequest) (PushResult, error)
}

// ChannelStockSnapshot is an independent read-back from a channel adapter.
type ChannelStockSnapshot struct {
	ListingID      string
	Quantity       int64
	RemoteVersion  int64
	RemoteRevision int64
	ObservedAt     time.Time
	QuantityStates map[string]int64
}

// StockReader is separate from Deliverer so adapters can expose reads independently.
type StockReader interface {
	ReadStock(ctx context.Context, listingID string) (ChannelStockSnapshot, error)
}

// RefusedError is a channel that answered and said no.
//
// It is a distinct type because the two failure kinds need opposite handling. A refusal is a
// decision — "this listing is archived", "this SKU is not permitted on this marketplace" — and
// retrying it only produces rate-limit bans. A transport error says nothing about whether the
// write would be accepted next time.
type RefusedError struct {
	Channel string
	Reason  string
}

// SupersededError is a benign stale-write refusal. It is terminal for the old snapshot, but
// it is not a channel fault and must not be retried against newer remote inventory.
type SupersededError struct {
	Channel string
	Reason  string
}

func (e *SupersededError) Error() string {
	if e.Channel == "" {
		return e.Reason
	}
	return e.Channel + ": " + e.Reason
}

// Error names the channel and repeats the channel's own words. It deliberately does not say
// "refused": this type also carries transport failures, and an operator reading "shop-a
// refused" on a timeout would look for a permission problem that is not there.
func (e *RefusedError) Error() string {
	if e.Channel == "" {
		return e.Reason
	}
	return e.Channel + ": " + e.Reason
}

// Dispatcher drains the outbox.
//
// The two properties that make it safe are both in SQL rather than here: ClaimSyncEvents uses
// FOR UPDATE SKIP LOCKED so concurrent dispatchers never block on each other, and
// LeaseSyncEvents writes a deadline so a dispatcher killed mid-push loses its claim on expiry
// instead of holding it forever.
type Dispatcher struct {
	pool      *pgxpool.Pool
	queries   *dbgen.Queries
	deliverer Deliverer
	logger    *slog.Logger
	policy    *QuotaPolicy
	// hub, when set, is told about every event whose delivery finished. It is fed from HERE
	// rather than from the writer of the event, because a Sync Center showing "delivered"
	// for a push that never happened is worse than one that shows nothing.
	hub *Hub

	// Batch bounds one pass: large enough that a busy shop is not one query per event, small
	// enough that the lease on a batch cannot outlive the process by much.
	Batch int32
	// Lease is how long one batch's claims are held. It must exceed the slowest push, or two
	// dispatchers will deliver the same event twice.
	Lease time.Duration
	// MaxAttempts is where an event stops being retried and becomes dead. Past that point the
	// failure is not transient, and hammering a platform that has already said no is how a
	// credential problem becomes a rate-limit ban.
	MaxAttempts int32
	// BaseBackoff is the first retry delay. Each attempt doubles it, with jitter.
	BaseBackoff time.Duration
	// Interval is how often a running dispatcher looks for work.
	Interval time.Duration
}

// NewDispatcher returns a dispatcher with the defaults this API's traffic implies.
func NewDispatcher(pool *pgxpool.Pool, deliverer Deliverer, logger *slog.Logger) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	policy, _ := NewQuotaPolicy(nil)
	return &Dispatcher{
		pool: pool, queries: dbgen.New(pool), deliverer: deliverer, logger: logger,
		policy: policy,
		Batch:  100, Lease: 30 * time.Second, MaxAttempts: 8,
		BaseBackoff: 2 * time.Second, Interval: time.Second,
	}
}

// WithAllocation makes EDA and polling use the exact same target calculation.
func (d *Dispatcher) WithAllocation(policy *QuotaPolicy) *Dispatcher {
	if d == nil {
		return nil
	}
	copied := *d
	copied.policy = policy
	return &copied
}

// Run drains until the context is cancelled. It owns no state: everything needed to resume
// after a restart is in the queue.
func (d *Dispatcher) Run(ctx context.Context) error {
	if d == nil || d.pool == nil || d.deliverer == nil || d.policy == nil {
		return ErrUnavailable
	}
	// Reclaim expired lease metadata without changing retry authorization. A
	// restart must preserve next_attempt_at; claim selects only work already due.
	if _, err := d.pool.Exec(ctx, `UPDATE sync_events
		SET lease_until = NULL
		WHERE state IN ('pending','failed') AND lease_until IS NOT NULL AND lease_until < clock_timestamp()`); err != nil {
		return err
	}
	ticker := time.NewTicker(d.Interval)
	defer ticker.Stop()
	for {
		// A failed pass is logged, not fatal. Returning here would stop all delivery because
		// one batch hit one bad row.
		if _, err := d.Step(ctx); err != nil && !errors.Is(err, context.Canceled) {
			d.logger.Error("sync dispatch step failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Step claims one batch and delivers it.
//
// It is exported so a test can drive the queue deterministically instead of sleeping on a
// timer, which is the difference between a test that proves the retry schedule and one that
// merely waits long enough to hope it passed.
func (d *Dispatcher) Step(ctx context.Context) (int, error) {
	if d == nil || d.pool == nil || d.deliverer == nil || d.policy == nil {
		return 0, ErrUnavailable
	}
	events, err := d.claim(ctx)
	if err != nil {
		return 0, err
	}
	for _, event := range events {
		if err := d.deliver(ctx, event); err != nil {
			// The event has already been recorded as failed or dead inside deliver, so the
			// error is for the log, not for the queue.
			result := "retry"
			level := d.logger.Warn
			if errors.Is(err, errPermanentDelivery) {
				result = "dead"
			}
			level("sync delivery did not complete",
				"event_id", uuidText(event.EventID.Bytes[:]),
				"correlation_id", event.CorrelationID,
				"sku", event.SKU,
				"incoming_version", event.Version,
				"attempt", event.Attempts+1,
				"result", result,
				"error", err)
		}
	}
	return len(events), nil
}

// claim takes a batch and writes the lease, committing BOTH before any channel is contacted.
//
// Holding a transaction across a network call to a marketplace is how a worker pool becomes a
// pool of idle database connections — and, worse, a dispatcher killed mid-call would roll the
// claim back and let a second dispatcher deliver the same event at the same time.
func (d *Dispatcher) claim(ctx context.Context) ([]dbgen.ClaimSyncEventsRow, error) {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	events, err := q.ClaimSyncEvents(ctx, d.Batch)
	if err != nil || len(events) == 0 {
		if err == nil {
			err = tx.Commit(ctx)
		}
		return events, err
	}
	ids := make([]int64, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	if err := q.LeaseSyncEvents(ctx, dbgen.LeaseSyncEventsParams{
		Lease: pgtype.Interval{Microseconds: d.Lease.Microseconds(), Valid: true},
		Ids:   ids,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return events, nil
}

func (d *Dispatcher) deliver(ctx context.Context, event dbgen.ClaimSyncEventsRow) error {
	variantID := event.VariantID
	return withAllocationVariantLease(ctx, d.pool, variantID, func(verifyVariant func(context.Context) error) error {
		if err := verifyVariant(ctx); err != nil {
			return err
		}
		open, err := allocationVariantOpen(ctx, d.pool, variantID)
		if err != nil {
			return err
		}
		if open {
			return d.deferAllocationWait(ctx, event, "waiting for the current allocation plan", allocationWaitDelay(5*time.Second, event.Attempts))
		}
		return d.deliverUnderVariantLease(ctx, event, verifyVariant)
	})
}

func (d *Dispatcher) deliverUnderVariantLease(ctx context.Context, event dbgen.ClaimSyncEventsRow, verifyVariant func(context.Context) error) error {
	after, err := outbox.DecodeSnapshot(event.After)
	if err != nil {
		return d.dead(ctx, event, "", "event snapshot is unreadable")
	}
	if event.Operation != outbox.OpResync {
		var approvedCoreVersion int64
		var hasParticipants bool
		if err := d.pool.QueryRow(ctx, `SELECT COALESCE(s.core_version,0),EXISTS(SELECT 1 FROM channel_listings l
			WHERE l.variant_id=b.variant_id AND l.listed AND l.allocation_state IN ('participating','leaving'))
			FROM inventory_balances b
			LEFT JOIN variant_allocation_state s ON s.variant_id=b.variant_id WHERE b.variant_id=$1::uuid`, event.VariantID).Scan(&approvedCoreVersion, &hasParticipants); err != nil {
			return err
		}
		if !hasParticipants {
			return d.delivered(ctx, event)
		}
		if approvedCoreVersion < event.Version {
			d.warnLongAllocationWait(event)
			return d.deferAllocationWait(ctx, event, "waiting for the current allocation plan", allocationWaitDelay(2*time.Second, event.Attempts))
		}
		// Core outbox rows are delivered only after the approved Core version caught up with
		// this event. They are never independent quota decisions or direct connector writes:
		// automatic plan creation comes from the planner's periodic Core-state scan, and plan
		// execution owns the read-back.
		return d.delivered(ctx, event)
	}
	listings, err := d.queries.ListListingsForVariant(ctx, event.VariantID)
	if err != nil {
		return err
	}
	resyncListingID := ""
	if event.Operation == outbox.OpResync {
		if !event.EventID.Valid || !event.ChannelID.Valid {
			return d.rejectResync(ctx, event, "resync identity is incomplete")
		}
		channelID := uuidText(event.ChannelID.Bytes[:])
		err := d.pool.QueryRow(ctx, `SELECT target_listing_id::text FROM sync_events
			WHERE event_id=$1::uuid AND channel_id=$2::uuid AND operation='resync'`,
			uuidText(event.EventID.Bytes[:]), channelID).Scan(&resyncListingID)
		if err != nil {
			return d.rejectResync(ctx, event, "resync target is unavailable")
		}
		found := false
		for _, listing := range listings {
			if listing.ID == resyncListingID && listing.ChannelID == channelID {
				found = true
				break
			}
		}
		if !found {
			return d.rejectResync(ctx, event, "resync target is no longer an active listing")
		}
	}
	if len(listings) == 0 {
		return d.delivered(ctx, event)
	}
	eventID := uuidText(event.EventID.Bytes[:])
	var retryCause error
	var retryDelay time.Duration
	retryable, blocked := false, false
	for _, listing := range listings {
		if resyncListingID != "" && listing.ID != resyncListingID {
			continue
		}
		listingErr := withListingLease(ctx, d.pool, listing.ID, func(verifyLease func(context.Context) error) error {
			if err := verifyVariant(ctx); err != nil {
				return err
			}
			job, err := d.startJob(ctx, listing.ChannelID, eventID)
			if errors.Is(err, pgx.ErrNoRows) {
				status, statusErr := d.jobStatus(ctx, listing.ChannelID, eventID)
				if statusErr != nil {
					return statusErr
				}
				if status == "dead" {
					return &RefusedError{Channel: listing.ChannelCode, Reason: "a previous delivery attempt for this channel is blocked"}
				}
				return nil
			}
			if err != nil {
				return err
			}
			fail := func(cause error) error { return d.failChannelJob(ctx, job.ID, event, cause) }
			block := func(cause error) error { return d.blockChannelJob(ctx, job.ID, event, cause) }
			if e := writegate.Check(ctx, d.pool, writegate.Target{ChannelID: listing.ChannelID, ListingID: listing.ID, VariantID: event.VariantID}); e != nil {
				return block(&RefusedError{Channel: listing.ChannelCode, Reason: e.Error()})
			}
			if resyncListingID != "" {
				capability, ok := d.deliverer.(InventoryWriteCapability)
				if !ok || !capability.InventoryWriteEnabled(ctx, listing.ChannelID) {
					return block(&RefusedError{Channel: listing.ChannelCode, Reason: "inventory writes are disabled for this connector"})
				}
			}
			if !listing.TargetQuantity.Valid || listing.TargetVersion != event.Version ||
				listing.TargetAllocationRevision != listing.CurrentAllocationRevision || listing.CurrentCoreVersion != event.Version {
				return d.finishJob(ctx, job.ID, "superseded", "listing has no approved target for this Core and allocation revision", event)
			}
			target := listing.TargetQuantity.Int64
			if resyncListingID != "" {
				if after.PreviewTarget != nil && target != *after.PreviewTarget {
					return d.finishJob(ctx, job.ID, "superseded", "preview target changed before delivery", event)
				}
				err = recordResyncListingTarget(ctx, d.pool, listing.ChannelID, listing.ID, target, event.Version, listing.CurrentAllocationRevision)
			} else {
				_, err = d.queries.RecordListingTarget(ctx, dbgen.RecordListingTargetParams{
					ListingID: listing.ID, TargetQuantity: target, TargetVersion: event.Version,
					AllocationRevision: listing.CurrentAllocationRevision,
				})
			}
			if errors.Is(err, pgx.ErrNoRows) {
				reason := ""
				if resyncListingID != "" {
					reason = "Core version or verified listing mapping changed before resync"
				}
				if err := d.finishJob(ctx, job.ID, "superseded", reason, event); err != nil {
					return err
				}
				d.logger.Info("inventory publication superseded before delivery", "event_id", eventID,
					"listing_id", listing.ID, "sku", event.SKU, "channel", listing.ChannelCode,
					"incoming_version", event.Version, "result", "superseded")
				return nil
			}
			if err != nil {
				return fail(err)
			}
			req := PushRequest{ChannelID: listing.ChannelID, ListingID: listing.ID, VariantID: event.VariantID,
				SKU: event.SKU, ExternalSKU: listing.ExternalSKU, Quantity: target, OnHand: after.OnHand,
				Version: event.Version, AllocationRevision: listing.CurrentAllocationRevision,
				EventID: eventID, JobID: job.ID, AttemptCount: job.Attempts, ChannelCode: listing.ChannelCode}
			if event.CorrelationID.Valid {
				req.CorrelationID = uuidText(event.CorrelationID.Bytes[:])
			}
			code, err := d.deliverer.Channel(ctx, listing.ChannelID)
			if err != nil {
				result := PushResult{EvidenceAvailable: true, VerificationStatus: "UNVERIFIED", EvidenceErrorCode: "CHANNEL_UNAVAILABLE"}
				var deferred *DeferredError
				if errors.As(err, &deferred) {
					result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "CHANNEL_DEFERRED"
					if evidenceErr := recordAttemptEvidence(ctx, d.pool, req, result, err); evidenceErr != nil {
						return fail(evidenceErr)
					}
					return fail(deferred)
				}
				var refused *RefusedError
				if errors.As(err, &refused) {
					result.VerificationStatus, result.EvidenceErrorCode = "BLOCKED", "CHANNEL_UNAVAILABLE"
					if evidenceErr := recordAttemptEvidence(ctx, d.pool, req, result, err); evidenceErr != nil {
						return fail(evidenceErr)
					}
					return block(&RefusedError{Channel: listing.ChannelCode, Reason: refused.Reason})
				}
				if evidenceErr := recordAttemptEvidence(ctx, d.pool, req, result, err); evidenceErr != nil {
					return fail(evidenceErr)
				}
				return fail(fmt.Errorf("cannot identify channel: %w", err))
			}
			req.ChannelCode = code
			if err := verifyLease(ctx); err != nil {
				return fail(fmt.Errorf("listing lease lost before channel push: %w", err))
			}
			if err := verifyVariant(ctx); err != nil {
				return fail(fmt.Errorf("variant allocation lease lost before channel push: %w", err))
			}
			result, pushErr := pushWithPermission(ctx, d.pool, d.deliverer, req)
			if pushErr != nil {
				if evidenceErr := recordAttemptEvidence(ctx, d.pool, req, result, pushErr); evidenceErr != nil {
					return fail(evidenceErr)
				}
				var deferred *DeferredError
				if errors.As(pushErr, &deferred) {
					return fail(deferred)
				}
				var superseded *SupersededError
				if errors.As(pushErr, &superseded) {
					if err := d.finishJob(ctx, job.ID, "superseded", superseded.Reason, event); err != nil {
						return err
					}
					return nil
				}
				var refused *RefusedError
				if errors.As(pushErr, &refused) {
					return block(&RefusedError{Channel: code, Reason: refused.Reason})
				}
				return fail(fmt.Errorf("%s: %w", code, pushErr))
			}
			if !result.Accepted {
				if evidenceErr := recordAttemptEvidence(ctx, d.pool, req, result, errors.New(result.Message)); evidenceErr != nil {
					return fail(evidenceErr)
				}
				reason := result.Message
				if reason == "" {
					reason = "channel did not accept the target"
				}
				return block(&RefusedError{Channel: code, Reason: reason})
			}
			if err := verifyLease(ctx); err != nil {
				return fail(fmt.Errorf("listing lease lost before recording acknowledgement: %w", err))
			}
			if err := verifyVariant(ctx); err != nil {
				return fail(fmt.Errorf("variant allocation lease lost before recording acknowledgement: %w", err))
			}
			if err := d.recordPush(ctx, listing.ID, event, req, result); errors.Is(err, errListingVersionSuperseded) {
				if err := d.finishJob(ctx, job.ID, "superseded", "newer listing version already pushed", event); err != nil {
					return err
				}
				return nil
			} else if err != nil {
				return fail(err)
			}
			if err := d.finishJob(ctx, job.ID, "succeeded", result.Message, event); err != nil {
				return err
			}
			d.logger.Info("inventory publication applied", "event_id", eventID, "listing_id", listing.ID,
				"variant_id", event.VariantID, "sku", event.SKU, "channel", code,
				"incoming_version", event.Version, "pushed_version", event.Version,
				"result", "applied", "attempt", job.Attempts, "latency_ms", sinceMS(event.OccurredAt))
			return nil
		})
		if listingErr == nil {
			continue
		}
		if errors.Is(listingErr, context.Canceled) || errors.Is(listingErr, context.DeadlineExceeded) {
			return listingErr
		}
		var deferred *DeferredError
		var refused *RefusedError
		switch {
		case errors.As(listingErr, &deferred):
			retryable = true
			if deferred.RetryAfter > retryDelay {
				retryDelay = deferred.RetryAfter
			}
		case errors.As(listingErr, &refused):
			blocked = true
		default:
			retryable = true
		}
		retryCause = errors.Join(retryCause, listingErr)
	}
	if retryable {
		if retryCause == nil {
			retryCause = errors.New("one or more channel deliveries need retry")
		}
		if retryDelay > 0 {
			return d.deferEvent(ctx, event, retryCause, retryDelay)
		}
		return d.retryEvent(ctx, event, retryCause)
	}
	if blocked {
		return d.dead(ctx, event, "", retryCause.Error())
	}
	return d.delivered(ctx, event)
}

// recordResyncListingTarget permits an explicit same-version repair for a drifted listing,
// while atomically checking that the Core snapshot and verified mapping are still current.
func recordResyncListingTarget(ctx context.Context, pool *pgxpool.Pool, channelID, listingID string, target, version, allocationRevision int64) error {
	return pool.QueryRow(ctx, `SELECT l.id::text FROM channel_listings l
		JOIN inventory_balances b ON b.variant_id=l.variant_id
		JOIN product_variants v ON v.id=l.variant_id JOIN channels c ON c.id=l.channel_id
		JOIN variant_allocation_state s ON s.variant_id=l.variant_id
		WHERE l.id=$1::uuid AND l.channel_id=$4::uuid AND c.id=l.channel_id AND c.status='connected'
		AND l.listed AND l.allocation_state IN ('participating','leaving') AND v.is_active
		AND l.external_verified_at IS NOT NULL AND l.quantity_basis='ats'
		AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.variant_id=l.variant_id AND p.status IN ('applying','paused','blocked'))
		AND b.version=$3 AND s.core_version=$3 AND s.current_revision=$5
		AND l.target_quantity=$2 AND l.target_version=$3 AND l.target_allocation_revision=$5
		AND l.pushed_version <= $3`, listingID, target, version, channelID, allocationRevision).Scan(new(string))
}

// rejectResync closes the already-created queued job and event when the exact target can no
// longer be validated. This path makes no channel attempt and never reports the write as done.
func (d *Dispatcher) rejectResync(ctx context.Context, event dbgen.ClaimSyncEventsRow, reason string) error {
	if _, err := d.pool.Exec(ctx, `UPDATE sync_jobs SET status='dead',last_error=$2,finished_at=clock_timestamp()
		WHERE event_id=$1::uuid AND status='queued'`, uuidText(event.EventID.Bytes[:]), truncate(reason, 500)); err != nil {
		return err
	}
	if _, err := d.pool.Exec(ctx, `UPDATE sync_events SET state='dead',last_error=$2,lease_until=NULL
		WHERE id=$1 AND state IN ('pending','failed')`, event.ID, truncate(reason, 500)); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s", errPermanentDelivery, reason)
}

func (d *Dispatcher) jobStatus(ctx context.Context, channelID, eventID string) (string, error) {
	var status string
	err := d.pool.QueryRow(ctx, `SELECT status FROM sync_jobs WHERE channel_id=$1::uuid AND event_id=$2::uuid`, channelID, eventID).Scan(&status)
	return status, err
}

func (d *Dispatcher) failChannelJob(ctx context.Context, jobID string, event dbgen.ClaimSyncEventsRow, cause error) error {
	message := "channel delivery failed"
	if cause != nil {
		message = cause.Error()
	}
	if err := d.finishJob(ctx, jobID, "failed", message, event); err != nil {
		return err
	}
	return cause
}

func (d *Dispatcher) blockChannelJob(ctx context.Context, jobID string, event dbgen.ClaimSyncEventsRow, cause error) error {
	message := "channel delivery is blocked"
	if cause != nil {
		message = cause.Error()
	}
	if err := d.finishJob(ctx, jobID, "dead", message, event); err != nil {
		return err
	}
	return cause
}

func (d *Dispatcher) retryEvent(ctx context.Context, event dbgen.ClaimSyncEventsRow, cause error) error {
	row, err := d.failEvent(ctx, event, cause)
	if err != nil {
		return err
	}
	requestState := "queued"
	if row.State == StateDead {
		requestState = "dead"
		_, err = d.pool.Exec(ctx, `UPDATE sync_jobs SET status='dead',finished_at=clock_timestamp(),lease_until=NULL
			WHERE event_id=$1::uuid AND status IN ('queued','running','failed')`, uuidText(event.EventID.Bytes[:]))
		if err != nil {
			return err
		}
	}
	if err := d.finishManualRetry(ctx, event, requestState, cause.Error()); err != nil {
		return err
	}
	if row.State == StateDead {
		return fmt.Errorf("%w: %v", errPermanentDelivery, cause)
	}
	return cause
}

func (d *Dispatcher) deferEvent(ctx context.Context, event dbgen.ClaimSyncEventsRow, cause error, delay time.Duration) error {
	if delay < 250*time.Millisecond {
		delay = 250 * time.Millisecond
	}
	if delay > 24*time.Hour {
		delay = 24 * time.Hour
	}
	return d.deferDelivery(ctx, event, "", &DeferredError{Reason: cause.Error(), RetryAfter: delay})
}

// deferAllocationWait reschedules an event that is blocked on allocation, without charging
// the transport retry budget. The event stays failed-but-claimable until final verification
// advances the Core watermark; it is never marked delivered or dead here, and no sync_jobs
// row is created because this path runs before per-channel job creation.
// Waiting for an allocation plan is not a failure, so it never spends the retry budget and
// never makes the event dead. But a variant whose approved Core version cannot catch up (for
// example a plan that stays paused) used to be claimed again every two seconds forever, and
// every claim opens a dedicated database session for the advisory locks. The delay therefore
// doubles every few claims up to a ceiling: a healthy wait still resolves in seconds, a stuck
// one costs a claim a minute instead of thirty.
const (
	allocationWaitMax        = time.Minute
	allocationWaitDoubleEach = 3
	allocationWaitWarnAfter  = 15 * time.Minute
)

func allocationWaitDelay(base time.Duration, attempts int32) time.Duration {
	if attempts < 0 {
		attempts = 0
	}
	doublings := int(attempts) / allocationWaitDoubleEach
	if doublings > 6 {
		doublings = 6
	}
	delay := base << uint(doublings)
	if delay > allocationWaitMax {
		return allocationWaitMax
	}
	return delay
}

// warnLongAllocationWait makes a stuck wait visible in the log instead of silent.
func (d *Dispatcher) warnLongAllocationWait(event dbgen.ClaimSyncEventsRow) {
	if !event.OccurredAt.Valid {
		return
	}
	if age := time.Since(event.OccurredAt.Time); age > allocationWaitWarnAfter {
		d.logger.Warn("sync event is still waiting for the allocation plan to catch up",
			"event_id", uuidText(event.EventID.Bytes[:]), "sku", event.SKU,
			"incoming_version", event.Version, "waiting_minutes", int(age.Minutes()), "claims", event.Attempts)
	}
}

func (d *Dispatcher) deferAllocationWait(ctx context.Context, event dbgen.ClaimSyncEventsRow, reason string, delay time.Duration) error {
	if delay < 250*time.Millisecond {
		delay = 250 * time.Millisecond
	}
	if delay > 24*time.Hour {
		delay = 24 * time.Hour
	}
	message := truncate(reason, 500)
	if err := d.queries.DeferSyncEventForAllocation(ctx, dbgen.DeferSyncEventForAllocationParams{
		ID: event.ID, LastError: message, Delay: delay.String(),
	}); err != nil {
		return err
	}
	// A manual resync waiting on allocation has not failed; keep its request queued so the
	// operator still sees an in-flight retry rather than a dead one.
	if err := d.finishManualRetry(ctx, event, "queued", reason); err != nil {
		return err
	}
	return &DeferredError{Reason: reason, RetryAfter: delay}
}

func (d *Dispatcher) startJob(ctx context.Context, channelID, eventID string) (dbgen.StartSyncJobRow, error) {
	return d.queries.StartSyncJob(ctx, dbgen.StartSyncJobParams{
		ChannelID: channelID,
		EventID:   pgtype.Text{String: eventID, Valid: eventID != ""},
		Kind:      "push_event",
	})
}

func (d *Dispatcher) finishJob(ctx context.Context, jobID, status, note string, event dbgen.ClaimSyncEventsRow) error {
	var latency pgtype.Int8
	if status == "succeeded" {
		latency = pgtype.Int8{Int64: sinceMS(event.OccurredAt), Valid: true}
	}
	_, err := d.queries.FinishSyncJob(ctx, dbgen.FinishSyncJobParams{
		ID: jobID, Status: status,
		LastError: pgtype.Text{String: truncate(note, 500), Valid: note != "" && status != "succeeded"}, LatencyMs: latency,
	})
	if err != nil {
		return err
	}
	var attemptError pgtype.Text
	if status != "succeeded" && note != "" {
		attemptError = pgtype.Text{String: truncate(note, 500), Valid: true}
	}
	if err := d.queries.FinishSyncJobAttempt(ctx, dbgen.FinishSyncJobAttemptParams{
		JobID: jobID, Status: status, Error: attemptError,
	}); err != nil {
		return err
	}
	return nil
}

func (d *Dispatcher) finishManualRetry(ctx context.Context, event dbgen.ClaimSyncEventsRow, status, result string) error {
	if !event.EventID.Valid {
		return nil
	}
	_, err := d.pool.Exec(ctx, `WITH finished AS (
		UPDATE sync_manual_retry_requests r SET status = $2::text, result = $3::text,
			finished_at = CASE WHEN $2::text IN ('recovered','dead') THEN clock_timestamp() ELSE NULL END
		FROM sync_events e WHERE e.event_id = $1::uuid AND e.manual_retry_request_id = r.id
		AND r.status IN ('queued','running')
		RETURNING r.event_id, r.id, r.status
	)
	UPDATE sync_events e SET manual_retry_request_id = NULL
	FROM finished f WHERE e.event_id = f.event_id AND e.manual_retry_request_id = f.id
	AND f.status IN ('recovered','dead')`, uuidText(event.EventID.Bytes[:]), status, pgtype.Text{String: truncate(result, 500), Valid: result != ""})
	return err
}

// retry records a transport failure and schedules the next attempt. The backoff and the
// give-up decision both live in the FailSyncEvent statement, so a restart resumes the same
// schedule instead of resetting every failing event to "now".
func (d *Dispatcher) retry(ctx context.Context, event dbgen.ClaimSyncEventsRow, jobID string, cause error) error {
	row, err := d.failEvent(ctx, event, cause)
	if err != nil {
		return err
	}
	if err := d.finishJob(ctx, jobID, jobStateOf(row.State), cause.Error(), event); err != nil {
		return err
	}
	requestState := "queued"
	if row.State == StateDead {
		requestState = "dead"
	}
	if err := d.finishManualRetry(ctx, event, requestState, cause.Error()); err != nil {
		return err
	}
	return cause
}

// dead is for a failure that retrying cannot fix: an unreadable snapshot, or a channel that
// answered and declined.
func (d *Dispatcher) dead(ctx context.Context, event dbgen.ClaimSyncEventsRow, jobID, reason string) error {
	tag, err := d.pool.Exec(ctx, `UPDATE sync_events
		SET state = 'dead', last_error = $2, lease_until = NULL
		WHERE id = $1::bigint AND state IN ('pending','failed')`,
		event.ID, truncate(reason, 500))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("event %d is no longer eligible for permanent failure", event.ID)
	}
	if err := d.finishManualRetry(ctx, event, "dead", reason); err != nil {
		return err
	}
	if jobID != "" {
		if err := d.finishJob(ctx, jobID, "dead", reason, event); err != nil {
			return err
		}
	}
	// Returning a typed outcome stops fan-out and prevents deliver() from marking a
	// permanently refused event delivered after this callback completed normally.
	return fmt.Errorf("%w: %s", errPermanentDelivery, reason)
}

func (d *Dispatcher) failEvent(ctx context.Context, event dbgen.ClaimSyncEventsRow, cause error) (dbgen.FailSyncEventRow, error) {
	message := "delivery failed"
	if cause != nil {
		message = cause.Error()
	}
	return d.queries.FailSyncEvent(ctx, dbgen.FailSyncEventParams{
		ID: event.ID, MaxAttempts: d.MaxAttempts,
		BackoffSeconds: d.BaseBackoff.Seconds(), LastError: truncate(message, 500),
	})
}

func (d *Dispatcher) delivered(ctx context.Context, event dbgen.ClaimSyncEventsRow) error {
	tag, err := d.pool.Exec(ctx,
		`UPDATE sync_events
		 SET state = 'delivered', delivered_at = clock_timestamp(), lease_until = NULL, last_error = NULL
		 WHERE id = $1::bigint AND state IN ('pending','failed')`, event.ID)
	if err != nil {
		return err
	}
	// Only the transition that actually moved the row is announced. A second pass over an
	// already-delivered event must not re-broadcast it, or a Sync Center would replay a sale
	// the operator had already seen.
	if tag.RowsAffected() == 1 && d.hub != nil {
		d.publish(ctx, event)
	}
	if tag.RowsAffected() == 1 {
		if err := d.finishManualRetry(ctx, event, "recovered", "delivery completed"); err != nil {
			return err
		}
	}
	return nil
}

// publish re-reads the stored row and hands it to the hub.
//
// It re-reads rather than assembling the frame from what this code happens to have: the event
// as stored is the event as every other reader will see it, and a hand-built frame is one more
// place for the Sync Center and the database to disagree.
func (d *Dispatcher) publish(ctx context.Context, event dbgen.ClaimSyncEventsRow) {
	row, err := d.queries.GetSyncEvent(ctx, uuidText(event.EventID.Bytes[:]))
	if err != nil {
		d.logger.Warn("could not publish sync event to the stream", "error", err)
		return
	}
	published, err := toEvent(dbgen.ListSyncEventsRow{
		ID: row.ID, EventID: row.EventID, ChannelID: row.ChannelID, VariantID: row.VariantID,
		SKU: row.SKU, Operation: row.Operation, Source: row.Source, Before: row.Before,
		After: row.After, Version: row.Version, CorrelationID: row.CorrelationID,
		OccurredAt: row.OccurredAt, State: row.State, Attempts: row.Attempts,
		LastError: row.LastError, DeliveredAt: row.DeliveredAt, ChannelCode: row.ChannelCode,
		DeliveredChannels: row.DeliveredChannels,
	})
	if err != nil {
		d.logger.Warn("could not publish sync event to the stream", "error", err)
		return
	}
	d.hub.Publish(published)
}

// WithHub returns a dispatcher that also announces finished deliveries to the stream.
func (d *Dispatcher) WithHub(hub *Hub) *Dispatcher {
	if d == nil {
		return nil
	}
	copied := *d
	copied.hub = hub
	return &copied
}

// recordPush advances pushed_version and stores what the channel reported.
//
// Three numbers, three sources, three columns, and they must not be collapsed:
//
//   - pushed_quantity is the AVAILABLE-TO-SELL figure THIS code sent (req.Quantity). It is
//     the core's own value.
//   - pushed_on_hand is the same push's gross on_hand, dual-written so a reader that only
//     knows the old column still sees the number it always did.
//   - reported_quantity is the channel's own answer (result.Reported), recorded on the channel
//     answered in.
//
// The bug this replaces wrote result.Reported into BOTH pushed_on_hand and reported_on_hand, so
// the "what we sent" and "what it holds" columns could never disagree and the drift detector
// was comparing a number against itself.
//
// The version guard is in SQL, and its refusal is a success here. A delivery that was queued
// before a newer one and landed after it must not move the channel backwards, and "this push
// was already superseded" is the correct outcome rather than a failure to retry. The report is
// skipped with it: the channel's answer is about the older version, and writing it would
// clobber the newer answer that is already stored.
func (d *Dispatcher) recordPush(ctx context.Context, listingID string, event dbgen.ClaimSyncEventsRow, req PushRequest, result PushResult) error {
	return recordListingPush(ctx, d.pool, listingID, event.Version, req, result)
}

func recordListingPush(ctx context.Context, pool *pgxpool.Pool, listingID string, version int64, req PushRequest, result PushResult) error {
	if req.ChannelCode == "tiki" && (!result.Accepted || result.VerificationStatus != "VERIFIED" || result.Reported != req.Quantity || !result.RemoteBeforeKnown || !result.RemoteAfterKnown || result.VerifiedAt.IsZero()) {
		return errors.New("Tiki listing push requires matching independent warehouse readback")
	}
	if req.ChannelCode == "shopify" && (!result.Accepted || result.VerificationStatus != "VERIFIED" || result.Reported != req.Quantity) {
		return errors.New("Shopify listing push cannot be recorded without matching independent read-back")
	}
	if req.ChannelCode == "ebay" && (!result.Accepted || result.VerificationStatus != "VERIFIED" || result.Reported != req.Quantity) {
		return errors.New("eBay listing push cannot be recorded without matching independent read-back")
	}
	if req.ChannelCode == "woocommerce" && (!result.Accepted || result.VerificationStatus != "VERIFIED" || result.Reported != req.Quantity || !result.RemoteBeforeKnown || !result.RemoteAfterKnown || result.VerifiedAt.IsZero()) {
		return errors.New("WooCommerce listing push cannot be recorded without matching independent read-back")
	}
	if req.ChannelCode == "lazada" && (!result.Accepted || result.VerificationStatus != "VERIFIED" || result.Reported != req.Quantity || !result.RemoteBeforeKnown || !result.RemoteAfterKnown || result.VerifiedAt.IsZero()) {
		return errors.New("Lazada listing push cannot be recorded without matching independent read-back")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	queries := dbgen.New(tx)
	_, err = queries.RecordListingPush(ctx, dbgen.RecordListingPushParams{
		ListingID: listingID, PushedVersion: version, PushedQuantity: req.Quantity,
		PushedOnHand: req.OnHand, AllocationRevision: req.AllocationRevision,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errListingVersionSuperseded
	}
	if err != nil {
		return err
	}
	_, err = queries.RecordListingReport(ctx, dbgen.RecordListingReportParams{
		ListingID: listingID, ReportedQuantity: result.Reported,
		ReportVersion: version, AllocationRevision: req.AllocationRevision,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errListingVersionSuperseded
	}
	if err != nil {
		return err
	}
	if req.ChannelCode == "shopify" || req.ChannelCode == "ebay" || req.ChannelCode == "woocommerce" || req.ChannelCode == "lazada" || req.ChannelCode == "tiki" {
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
			 remote_before,mutation_acknowledged,remote_after,remote_states_before,remote_states_after,
			 verification_status,verified_at,attempt_count,event_id,job_id,correlation_id,idempotency_reference,remote_request_id,remote_http_status)
		SELECT c.shop_id,$1::uuid,$2::uuid,$3::uuid,$18,$4,$5,$5,$6,$7,$8,$9,$10::jsonb,$11::jsonb,
			 'VERIFIED',$12,$13,NULLIF($14,'')::text,NULLIF($15,'')::uuid,NULLIF($16,''),NULLIF($17,'')
			 ,NULLIF($19,''),NULLIF($20,0)
			FROM channels c WHERE c.id=$1::uuid`,
			req.ChannelID, listingID, req.VariantID, req.SKU, version, req.Quantity,
			nullableEvidenceQuantity(result.RemoteBeforeKnown, result.RemoteBefore), result.MutationAcknowledged, result.Reported,
			beforeJSON, afterJSON, result.VerifiedAt, maxInt32(1, req.AttemptCount), req.EventID, req.JobID,
			req.CorrelationID, result.IdempotencyReference, req.ChannelCode, result.RemoteRequestID, result.RemoteHTTPStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE channels SET status='connected',last_sync_at=clock_timestamp(),last_error=NULL,updated_at=clock_timestamp()
			WHERE id=$1::uuid AND code=$2 AND ((code IN ('shopify','ebay') AND environment='sandbox') OR (code='woocommerce' AND environment='development') OR (code='lazada' AND environment='production'))`, req.ChannelID, req.ChannelCode); err != nil {
			return err
		}
	}
	if req.ChannelCode == "shopify" || req.ChannelCode == "ebay" || req.ChannelCode == "woocommerce" || req.ChannelCode == "tiki" {
		if err := refreshProductInventorySyncState(ctx, tx, req.ChannelCode, req.ChannelID, req.VariantID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func recordAttemptEvidence(ctx context.Context, pool *pgxpool.Pool, req PushRequest, result PushResult, cause error) error {
	if (req.ChannelCode != "shopify" && req.ChannelCode != "ebay" && req.ChannelCode != "woocommerce" && req.ChannelCode != "lazada" && req.ChannelCode != "tiki") || !result.EvidenceAvailable {
		return nil
	}
	status := result.VerificationStatus
	if status != "MISMATCH" && status != "DEFERRED" && status != "SUPERSEDED" && status != "BLOCKED" {
		status = "UNVERIFIED"
	}
	beforeJSON, err := json.Marshal(nonNilQuantityMap(result.RemoteStatesBefore))
	if err != nil {
		return err
	}
	afterJSON, err := json.Marshal(nonNilQuantityMap(result.RemoteStatesAfter))
	if err != nil {
		return err
	}
	var before any
	if result.RemoteBeforeKnown {
		before = result.RemoteBefore
	}
	errorCode := safeEvidenceErrorCode(result.EvidenceErrorCode)
	if errorCode == "" {
		errorCode = status
	}
	_, err = pool.Exec(ctx, `INSERT INTO channel_sync_evidence
		(shop_id,channel_id,listing_id,variant_id,channel_code,canonical_sku,core_version,target_version,requested_available,
		 remote_before,mutation_acknowledged,remote_after,remote_states_before,remote_states_after,
		 verification_status,attempt_count,error_code,event_id,job_id,correlation_id,idempotency_reference,remote_request_id,remote_http_status,blocking_order_reference)
	SELECT c.shop_id,$1::uuid,$2::uuid,$3::uuid,$19,$4,$5,$5,$6,$7,$8,NULLIF($9,-1),$10::jsonb,$11::jsonb,
		 $12,$13,$14,NULLIF($15,'')::text,NULLIF($16,'')::uuid,NULLIF($17,''),NULLIF($18,'')
		 ,NULLIF($20,''),NULLIF($21,0),NULLIF($22,'')
		FROM channels c WHERE c.id=$1::uuid`,
		req.ChannelID, req.ListingID, req.VariantID, req.SKU, req.Version, req.Quantity, before,
		result.MutationAcknowledged, optionalEvidenceQuantity(result.RemoteAfterKnown, result.Reported), beforeJSON, afterJSON,
		status, maxInt32(1, req.AttemptCount), errorCode, req.EventID, req.JobID, req.CorrelationID, result.IdempotencyReference,
		req.ChannelCode, result.RemoteRequestID, result.RemoteHTTPStatus, result.BlockingOrderReference)
	return err
}

func safeEvidenceErrorCode(value string) string {
	if value == "" || len(value) > 64 {
		return ""
	}
	for _, char := range value {
		if !((char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '_') {
			return ""
		}
	}
	return value
}

func nullableEvidenceQuantity(known bool, value int64) any {
	if known {
		return value
	}
	return nil
}
func optionalEvidenceQuantity(known bool, value int64) any {
	if known {
		return value
	}
	return nil
}
func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}
func nonNilQuantityMap(value map[string]int64) map[string]int64 {
	if value == nil {
		return map[string]int64{}
	}
	return value
}

func (d *Dispatcher) deferDelivery(ctx context.Context, event dbgen.ClaimSyncEventsRow, jobID string, deferred *DeferredError) error {
	delay := deferred.RetryAfter
	if delay < 250*time.Millisecond {
		delay = 250 * time.Millisecond
	}
	if delay > 24*time.Hour {
		delay = 24 * time.Hour
	}
	var state string
	err := d.pool.QueryRow(ctx, `UPDATE sync_events SET
		state=CASE WHEN retry_attempts + 1 >= $2 THEN 'dead' ELSE 'failed' END,
		retry_attempts=retry_attempts + 1,
		last_error=$3,next_attempt_at=clock_timestamp()+$4::interval,lease_until=NULL
		WHERE id=$1 AND state IN ('pending','failed') RETURNING state`, event.ID, d.MaxAttempts,
		truncate(deferred.Error(), 500), delay.String()).Scan(&state)
	if err != nil {
		return err
	}
	jobStatus := "failed"
	requestState := "queued"
	if state == "dead" {
		jobStatus = "dead"
		requestState = "dead"
	}
	if jobID != "" {
		if err := d.finishJob(ctx, jobID, jobStatus, deferred.Error(), event); err != nil {
			return err
		}
	} else if state == "dead" {
		if _, err := d.pool.Exec(ctx, `UPDATE sync_jobs SET status='dead',finished_at=clock_timestamp(),lease_until=NULL
			WHERE event_id=$1::uuid AND status IN ('queued','running','failed')`, uuidText(event.EventID.Bytes[:])); err != nil {
			return err
		}
	}
	if err := d.finishManualRetry(ctx, event, requestState, deferred.Error()); err != nil {
		return err
	}
	if state == "dead" {
		return fmt.Errorf("%w: %v", errPermanentDelivery, deferred)
	}
	return deferred
}

func jobStateOf(state string) string {
	if state == StateDead {
		return "dead"
	}
	return "failed"
}

func sinceMS(from pgtype.Timestamptz) int64 {
	if !from.Valid {
		return 0
	}
	ms := time.Since(from.Time).Milliseconds()
	if ms < 0 {
		return 0
	}
	return ms
}

func mustUUID(v string) [16]byte {
	var out [16]byte
	parsed, ok := parseUUID(v)
	if !ok {
		return out
	}
	return parsed
}

// truncate bounds a stored error to the column width, counted in RUNES: the operator reading
// this row writes Vietnamese, and a cut mid-character is rejected by the database.
func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
