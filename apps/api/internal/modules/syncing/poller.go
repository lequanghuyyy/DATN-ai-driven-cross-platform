package syncing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Poller is the periodic baseline. It reads committed PostgreSQL snapshots and talks only to
// the injected adapter; the server injects Simulator, which refuses non-simulated channels.
type Poller struct {
	pool      *pgxpool.Pool
	queries   *dbgen.Queries
	deliverer Deliverer
	policy    *QuotaPolicy
	logger    *slog.Logger

	Interval time.Duration
}

func NewPoller(pool *pgxpool.Pool, deliverer Deliverer, policy *QuotaPolicy, logger *slog.Logger) *Poller {
	if logger == nil {
		logger = slog.Default()
	}
	return &Poller{
		pool: pool, queries: dbgen.New(pool), deliverer: deliverer, policy: policy,
		logger: logger, Interval: 5 * time.Second,
	}
}

// Run performs one immediate step, then one per interval. A failed step is bounded to that
// tick and logged; it never turns a transient database or adapter failure into a busy loop.
func (p *Poller) Run(ctx context.Context) error {
	if p == nil || p.pool == nil || p.deliverer == nil || p.policy == nil || p.Interval <= 0 {
		return ErrUnavailable
	}
	return runPolling(ctx, p.Interval, p.logger, p.Step)
}

func runPolling(ctx context.Context, interval time.Duration, logger *slog.Logger, step func(context.Context) (int, error)) error {
	if interval <= 0 || step == nil {
		return ErrUnavailable
	}
	if logger == nil {
		logger = slog.Default()
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := step(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("inventory polling step failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Step handles one deterministic cycle so tests and experiment runners do not sleep.
func (p *Poller) Step(ctx context.Context) (int, error) {
	if p == nil || p.pool == nil || p.deliverer == nil || p.policy == nil {
		return 0, ErrUnavailable
	}
	rows, err := p.queries.ListPollingCandidates(ctx, pgtype.Text{})
	if err != nil {
		return 0, err
	}
	processed := 0
	seenVariants := map[string]bool{}
	for _, candidate := range rows {
		if seenVariants[candidate.VariantID] {
			continue
		}
		seenVariants[candidate.VariantID] = true
		variantID := candidate.VariantID
		err := withAllocationVariantLease(ctx, p.pool, variantID, func(verifyVariant func(context.Context) error) error {
			if err := verifyVariant(ctx); err != nil {
				return err
			}
			open, err := allocationVariantOpen(ctx, p.pool, variantID)
			if err != nil || open {
				return err
			}
			group, err := p.queries.ListPollingCandidates(ctx, pgtype.Text{String: variantID, Valid: true})
			if err != nil || len(group) == 0 {
				return err
			}
			listings := make([]AllocationListing, 0, len(group))
			for _, row := range group {
				listings = append(listings, AllocationListing{ID: row.ListingID, ChannelCode: row.ChannelCode})
			}
			globalATS, err := snapshotATS(group[0])
			if err != nil {
				return err
			}
			policy, err := allocationPolicyForVariant(ctx, p.pool, variantID, p.policy)
			if err != nil {
				return err
			}
			targets, err := policy.Allocate(globalATS, listings)
			if err != nil {
				return err
			}
			for _, row := range group {
				didProcess, err := p.pushCandidateWithVariant(ctx, row, targets[row.ListingID], verifyVariant)
				if didProcess {
					processed++
				}
				if err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return err
					}
					p.logger.Warn("inventory polling delivery failed",
						"listing_id", row.ListingID, "channel", row.ChannelCode,
						"snapshot_version", row.Version, "target_quantity", targets[row.ListingID],
						"error", err)
				}
			}
			return nil
		})
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return processed, err
		}
		if err != nil {
			return processed, err
		}
	}
	return processed, nil
}

func snapshotATS(row dbgen.ListPollingCandidatesRow) (int64, error) {
	if row.OnHand < 0 || row.Reserved < 0 || row.SafetyBuffer < 0 || row.Version < 1 ||
		row.Reserved > row.OnHand || row.SafetyBuffer > row.OnHand-row.Reserved {
		return 0, ErrInconsistent
	}
	return row.OnHand - row.Reserved - row.SafetyBuffer, nil
}

func (p *Poller) pushCandidate(ctx context.Context, row dbgen.ListPollingCandidatesRow, target int64) (bool, error) {
	return p.pushCandidateWithVariant(ctx, row, target, nil)
}

func (p *Poller) pushCandidateWithVariant(ctx context.Context, row dbgen.ListPollingCandidatesRow, target int64, verifyVariant func(context.Context) error) (bool, error) {
	processed := false
	err := withListingLease(ctx, p.pool, row.ListingID, func(verifyLease func(context.Context) error) error {
		var err error
		processed, err = p.pushCandidateUnderLeaseWithVariant(ctx, row, target, verifyLease, verifyVariant)
		return err
	})
	return processed, err
}

func (p *Poller) pushCandidateUnderLease(ctx context.Context, row dbgen.ListPollingCandidatesRow, target int64, verifyLease func(context.Context) error) (bool, error) {
	return p.pushCandidateUnderLeaseWithVariant(ctx, row, target, verifyLease, nil)
}

func (p *Poller) pushCandidateUnderLeaseWithVariant(ctx context.Context, row dbgen.ListPollingCandidatesRow, target int64,
	verifyLease, verifyVariant func(context.Context) error) (bool, error) {
	attempt, err := p.queries.StartPollAttempt(ctx, dbgen.StartPollAttemptParams{
		ListingID: row.ListingID, ChannelID: row.ChannelID, VariantID: row.VariantID,
		SnapshotVersion: row.Version, TargetQuantity: target,
	})
	if err != nil {
		return false, err
	}
	finishFailure := func(cause error) error {
		_, finishErr := p.queries.FinishPollAttempt(ctx, dbgen.FinishPollAttemptParams{
			ID: attempt.ID, Status: "failed", Error: pgtype.Text{String: truncate(cause.Error(), 500), Valid: true},
		})
		if finishErr != nil {
			return fmt.Errorf("%v; recording polling failure: %w", cause, finishErr)
		}
		return cause
	}
	if row.Environment != "simulated" && !(row.ChannelCode == "shopify" && row.Environment == "sandbox") {
		reason := "polling simulator refuses environment " + row.Environment
		_, err = p.queries.FinishPollAttempt(ctx, dbgen.FinishPollAttemptParams{
			ID: attempt.ID, Status: "skipped", Error: pgtype.Text{String: reason, Valid: true},
		})
		return true, err
	}
	if verifyVariant != nil {
		if err := verifyVariant(ctx); err != nil {
			return true, finishFailure(err)
		}
	}
	_, err = p.queries.RecordListingTarget(ctx, dbgen.RecordListingTargetParams{
		ListingID: row.ListingID, TargetQuantity: target, TargetVersion: row.Version,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		_, finishErr := p.queries.FinishPollAttempt(ctx, dbgen.FinishPollAttemptParams{
			ID: attempt.ID, Status: "skipped", Error: pgtype.Text{String: "snapshot was superseded before publish", Valid: true},
		})
		return false, finishErr
	}
	if err != nil {
		return true, finishFailure(err)
	}
	if _, err = p.deliverer.Channel(ctx, row.ChannelID); err != nil {
		return true, finishFailure(err)
	}
	if err := verifyLease(ctx); err != nil {
		return true, finishFailure(fmt.Errorf("listing lease lost before channel push: %w", err))
	}
	if verifyVariant != nil {
		if err := verifyVariant(ctx); err != nil {
			return true, finishFailure(fmt.Errorf("variant allocation lease lost before channel push: %w", err))
		}
	}
	req := PushRequest{
		ChannelID: row.ChannelID, ListingID: row.ListingID, VariantID: row.VariantID,
		SKU: row.SKU, ExternalSKU: row.ExternalSKU, Quantity: target, OnHand: row.OnHand,
		Version: row.Version, EventID: fmt.Sprintf("poll-%d", attempt.ID),
		AttemptCount: 1, ChannelCode: row.ChannelCode,
	}
	result, err := p.deliverer.Push(ctx, req)
	if err != nil {
		if evidenceErr := recordAttemptEvidence(ctx, p.pool, req, result, err); evidenceErr != nil {
			return true, evidenceErr
		}
		var deferred *DeferredError
		if errors.As(err, &deferred) {
			_, finishErr := p.queries.FinishPollAttempt(ctx, dbgen.FinishPollAttemptParams{
				ID: attempt.ID, Status: "deferred", Error: pgtype.Text{String: truncate(deferred.Error(), 500), Valid: true},
			})
			return true, finishErr
		}
		var superseded *SupersededError
		if errors.As(err, &superseded) {
			_, finishErr := p.queries.FinishPollAttempt(ctx, dbgen.FinishPollAttemptParams{
				ID: attempt.ID, Status: "skipped", Error: pgtype.Text{String: truncate(superseded.Reason, 500), Valid: true},
			})
			return false, finishErr
		}
		return true, finishFailure(err)
	}
	if !result.Accepted {
		if evidenceErr := recordAttemptEvidence(ctx, p.pool, req, result, errors.New(result.Message)); evidenceErr != nil {
			return true, evidenceErr
		}
		return true, finishFailure(errors.New(result.Message))
	}
	if err := verifyLease(ctx); err != nil {
		return true, finishFailure(fmt.Errorf("listing lease lost before recording acknowledgement: %w", err))
	}
	if verifyVariant != nil {
		if err := verifyVariant(ctx); err != nil {
			return true, finishFailure(fmt.Errorf("variant allocation lease lost before recording acknowledgement: %w", err))
		}
	}
	if err = recordListingPush(ctx, p.pool, row.ListingID, row.Version, req, result); errors.Is(err, errListingVersionSuperseded) {
		_, finishErr := p.queries.FinishPollAttempt(ctx, dbgen.FinishPollAttemptParams{
			ID: attempt.ID, Status: "skipped", Error: pgtype.Text{String: err.Error(), Valid: true},
		})
		return false, finishErr
	} else if err != nil {
		return true, finishFailure(err)
	}
	latency := latencyFrom(row.UpdatedAt)
	_, err = p.queries.FinishPollAttempt(ctx, dbgen.FinishPollAttemptParams{
		ID: attempt.ID, Status: "succeeded",
		PushedQuantity:   pgtype.Int8{Int64: target, Valid: true},
		ReportedQuantity: pgtype.Int8{Int64: result.Reported, Valid: true},
		LatencyMs:        pgtype.Int8{Int64: latency, Valid: true},
	})
	if err != nil {
		return true, err
	}
	p.logger.Info("inventory polling push succeeded",
		"listing_id", row.ListingID, "channel", row.ChannelCode,
		"snapshot_version", row.Version, "target_quantity", target,
		"pushed_quantity", target, "reported_quantity", result.Reported,
		"latency_ms", latency)
	return true, nil
}

func latencyFrom(committedAt pgtype.Timestamptz) int64 {
	if !committedAt.Valid {
		return 0
	}
	latency := time.Since(committedAt.Time).Milliseconds()
	if latency < 0 {
		return 0
	}
	return latency
}
