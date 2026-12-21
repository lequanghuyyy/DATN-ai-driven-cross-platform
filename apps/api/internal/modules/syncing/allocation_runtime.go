package syncing

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// allocationVariantOpen is checked after taking the variant advisory lock. A paused or
// blocked plan owns the SKU until an administrator supersedes it with a fresh plan.
func allocationVariantOpen(ctx context.Context, pool *pgxpool.Pool, variantID string) (bool, error) {
	var open bool
	err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM allocation_plans
		WHERE variant_id=$1::uuid AND status IN ('applying','paused','blocked'))`, variantID).Scan(&open)
	return open, err
}

func allocationPolicyForVariant(ctx context.Context, pool *pgxpool.Pool, variantID string, fallback *QuotaPolicy) (*QuotaPolicy, error) {
	return allocationPolicyForVariantQuery(ctx, pool, variantID, fallback)
}

// PolicyForVariant resolves the same quota policy the allocation runtime uses: the latest
// completed plan's stock mode and weights for the variant when a revision exists, otherwise the
// configured fallback. A publication preview must show the target that execution would actually use.
func PolicyForVariant(ctx context.Context, pool *pgxpool.Pool, variantID string, fallback *QuotaPolicy) (*QuotaPolicy, error) {
	return allocationPolicyForVariant(ctx, pool, variantID, fallback)
}

type allocationPolicyQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func allocationPolicyForVariantQuery(ctx context.Context, query allocationPolicyQuery, variantID string, fallback *QuotaPolicy) (*QuotaPolicy, error) {
	if fallback == nil {
		fallback, _ = NewQuotaPolicy(nil)
	}
	var revision int64
	var mode string
	err := query.QueryRow(ctx, `SELECT current_revision,stock_mode FROM variant_allocation_state WHERE variant_id=$1::uuid`, variantID).Scan(&revision, &mode)
	if err == nil && revision == 0 {
		return fallback.WithShared(mode == StockModeShared), nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return nil, err
	}
	var raw []byte
	var policyType string
	err = query.QueryRow(ctx, `SELECT policy_type,policy_weights FROM allocation_plans
		WHERE variant_id=$1::uuid AND allocation_revision=$2 AND status='completed'
		ORDER BY core_version DESC,created_at DESC LIMIT 1`, variantID, revision).Scan(&policyType, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInconsistent
	}
	if err != nil {
		return nil, err
	}
	weights := map[string]int64{}
	if err := json.Unmarshal(raw, &weights); err != nil {
		return nil, ErrInconsistent
	}
	policy, err := policyFromSnapshot(AllocationPolicySnapshot{Type: policyType, Weights: weights})
	if err != nil {
		return nil, ErrInconsistent
	}
	return policy, nil
}
