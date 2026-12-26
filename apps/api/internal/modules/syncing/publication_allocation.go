package syncing

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

// Do not let a pending order leave sellable stock on an empty warehouse.
// Never authorize a transfer, a manual plan or a delisting with this exception.
func automaticStockout(automatic bool, onHand, onlineBudget, target int64) bool {
	return automatic && onHand == 0 && onlineBudget == 0 && target == 0
}

type allocationPublicationExec interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func updateAllocationPublicationState(ctx context.Context, exec allocationPublicationExec, planID, state string) error {
	switch state {
	case "syncing", "verification_pending", "blocked", "verified":
	default:
		return ErrValidation
	}
	tables := []string{"channel_product_publications", "ebay_product_publications", "woocommerce_product_publications"}
	for _, table := range tables {
		query := `WITH touched AS (
			SELECT DISTINCT l.channel_id,v.product_id FROM allocation_plan_items i
			JOIN channel_listings l ON l.id=i.listing_id JOIN product_variants v ON v.id=l.variant_id
			WHERE i.plan_id=$1::uuid
		)
		UPDATE ` + table + ` pub SET inventory_sync_state=CASE WHEN $2='verified' AND EXISTS (
			SELECT 1 FROM product_variants v WHERE v.product_id=touched.product_id AND publication_selected(touched.channel_id,v.product_id,v.id) AND v.is_active AND NOT EXISTS (
				SELECT 1 FROM channel_listings l WHERE l.channel_id=touched.channel_id AND l.variant_id=v.id AND l.listed)
			) OR $2='verified' AND EXISTS (
			SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
			LEFT JOIN inventory_balances b ON b.variant_id=l.variant_id
			LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
			WHERE l.channel_id=touched.channel_id AND v.product_id=touched.product_id AND l.listed AND (
				l.allocation_state NOT IN ('participating','excluded') OR b.variant_id IS NULL OR s.variant_id IS NULL OR
				l.target_quantity IS NULL OR l.target_version IS DISTINCT FROM b.version OR
				l.target_allocation_revision IS DISTINCT FROM s.current_revision OR s.core_version IS DISTINCT FROM b.version OR
				l.pushed_quantity IS DISTINCT FROM l.target_quantity OR l.reported_quantity IS DISTINCT FROM l.target_quantity OR
				l.reported_at IS NULL OR l.pushed_version IS DISTINCT FROM b.version OR l.pushed_allocation_revision IS DISTINCT FROM s.current_revision OR
				(l.allocation_state='excluded' AND l.target_quantity<>0))) THEN 'sync_pending' ELSE $2 END,
			updated_at=clock_timestamp() FROM touched
		WHERE pub.channel_id=touched.channel_id AND pub.product_id=touched.product_id`
		if _, err := exec.Exec(ctx, query, planID, state); err != nil {
			return err
		}
	}
	return nil
}

func refreshProductInventorySyncState(ctx context.Context, exec allocationPublicationExec, channelCode, channelID, variantID string) error {
	table := map[string]string{
		"shopify": "channel_product_publications", "tiki": "channel_product_publications", "ebay": "ebay_product_publications", "woocommerce": "woocommerce_product_publications",
	}[channelCode]
	if table == "" {
		return ErrValidation
	}
	query := `WITH product AS (SELECT product_id FROM product_variants WHERE id=$2::uuid)
		UPDATE ` + table + ` pub SET inventory_sync_state=CASE WHEN EXISTS (
			SELECT 1 FROM product_variants v WHERE v.product_id=(SELECT product_id FROM product) AND publication_selected($1,v.product_id,v.id) AND v.is_active
			AND NOT EXISTS (SELECT 1 FROM channel_listings l WHERE l.channel_id=$1::uuid AND l.variant_id=v.id AND l.listed)
		) OR EXISTS (
			SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
			LEFT JOIN inventory_balances b ON b.variant_id=l.variant_id
			LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
			WHERE l.channel_id=$1::uuid AND v.product_id=(SELECT product_id FROM product) AND l.listed AND (
				l.allocation_state NOT IN ('participating','excluded') OR b.variant_id IS NULL OR s.variant_id IS NULL OR
				l.target_quantity IS NULL OR l.target_version IS DISTINCT FROM b.version OR
				l.target_allocation_revision IS DISTINCT FROM s.current_revision OR s.core_version IS DISTINCT FROM b.version OR
				l.pushed_quantity IS DISTINCT FROM l.target_quantity OR l.reported_quantity IS DISTINCT FROM l.target_quantity OR
				l.reported_at IS NULL OR l.pushed_version IS DISTINCT FROM b.version OR l.pushed_allocation_revision IS DISTINCT FROM s.current_revision OR
				(l.allocation_state='excluded' AND l.target_quantity<>0))) THEN 'sync_pending' ELSE 'verified' END,
			updated_at=clock_timestamp() WHERE pub.channel_id=$1::uuid AND pub.product_id=(SELECT product_id FROM product)`
	_, err := exec.Exec(ctx, query, channelID, variantID)
	return err
}

// RequestProductAllocationWithdrawal records a leaving intent only when no plan currently
// owns the variant. The published listing stays addressable until its zero target is verified.
func RequestProductAllocationWithdrawal(ctx context.Context, pool *pgxpool.Pool, channelID, productID string, correlationIDs ...string) (bool, error) {
	if pool == nil || !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(productID) {
		return false, ErrValidation
	}
	correlationID := ""
	if len(correlationIDs) > 0 {
		correlationID = correlationIDs[0]
	}
	rows, err := pool.Query(ctx, `SELECT l.variant_id::text,v.sku FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND l.listed
		AND l.allocation_state IN ('participating','joining','leaving') ORDER BY l.variant_id`, channelID, productID)
	if err != nil {
		return false, err
	}
	type withdrawalVariant struct{ id, sku string }
	variants := make([]withdrawalVariant, 0)
	for rows.Next() {
		var variant withdrawalVariant
		if err := rows.Scan(&variant.id, &variant.sku); err != nil {
			rows.Close()
			return false, err
		}
		variants = append(variants, variant)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	sort.Slice(variants, func(i, j int) bool { return variants[i].id < variants[j].id })
	ready := true
	for _, variant := range variants {
		err := withAllocationVariantLease(ctx, pool, variant.id, func(verify func(context.Context) error) error {
			if err := verify(ctx); err != nil {
				return err
			}
			open, err := allocationVariantOpen(ctx, pool, variant.id)
			if err != nil {
				return err
			}
			if open {
				ready = false
				return nil
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			if _, err := tx.Exec(ctx, `UPDATE allocation_plans SET status='superseded',execution_phase='blocked',
				last_error='A product withdrawal superseded an unstarted allocation preview',finished_at=clock_timestamp(),updated_at=clock_timestamp()
				WHERE variant_id=$1::uuid AND status='projected'`, variant.id); err != nil {
				return err
			}
			updated, err := tx.Exec(ctx, `UPDATE channel_listings SET allocation_state='leaving',updated_at=clock_timestamp()
				WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND listed
				AND allocation_state IN ('participating','joining')`, channelID, variant.id)
			if err != nil {
				return err
			}
			if updated.RowsAffected() == 1 {
				if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{
					ChannelID: channelID, VariantID: variant.id, SKU: variant.sku,
					Operation: outbox.OpDelisted, Source: outbox.SourceChannel, CorrelationID: correlationID,
				}); err != nil {
					return err
				}
			}
			return tx.Commit(ctx)
		})
		if err != nil {
			return false, err
		}
	}
	return ready, nil
}

// ProductAllocationWithdrawalReady requires all channel allocations and remote evidence to
// prove zero, current Core/revision snapshots, no active plan, and no unresolved inbound order.
func ProductAllocationWithdrawalReady(ctx context.Context, pool *pgxpool.Pool, channelID, productID string) (bool, error) {
	if pool == nil || !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(productID) {
		return false, ErrValidation
	}
	var safe bool
	err := pool.QueryRow(ctx, `SELECT NOT EXISTS (
			SELECT 1 FROM product_variants v JOIN allocation_plans p ON p.variant_id=v.id
			WHERE v.product_id=$2::uuid AND publication_selected($1,v.product_id,v.id) AND p.status IN ('applying','paused','blocked'))
		AND NOT EXISTS (
			SELECT 1 FROM product_variants v WHERE v.product_id=$2::uuid AND publication_selected($1,v.product_id,v.id) AND v.is_active
			AND NOT EXISTS (SELECT 1 FROM channel_listings l WHERE l.channel_id=$1::uuid AND l.variant_id=v.id AND l.listed))
		AND NOT EXISTS (
			SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
			LEFT JOIN inventory_balances b ON b.variant_id=v.id LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
			WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND l.listed
			AND (l.allocation_state<>'excluded' OR b.variant_id IS NULL OR s.variant_id IS NULL
				OR l.target_quantity IS DISTINCT FROM 0 OR l.pushed_quantity IS DISTINCT FROM 0 OR l.reported_quantity IS DISTINCT FROM 0 OR l.reported_at IS NULL
				OR l.target_version IS DISTINCT FROM b.version OR l.target_allocation_revision IS DISTINCT FROM s.current_revision
				OR l.pushed_version IS DISTINCT FROM b.version OR l.pushed_allocation_revision IS DISTINCT FROM s.current_revision OR s.core_version<>b.version
				OR NOT EXISTS (SELECT 1 FROM allocation_execution_steps step JOIN allocation_plans p ON p.id=step.plan_id
					WHERE step.listing_id=l.id AND p.status='completed' AND p.core_version=b.version
					AND p.allocation_revision=s.current_revision AND step.final_verified_at IS NOT NULL
					AND step.final_observed_quantity=0)))`, channelID, productID).Scan(&safe)
	if err != nil {
		return false, err
	}
	if !safe {
		return false, nil
	}
	pending, err := WithdrawalHasPendingOrders(ctx, pool, channelID, productID)
	if err != nil {
		return false, err
	}
	return !pending, nil
}

// CompleteProductWithdrawal runs after verified zero stock and remote removal.
// Keep SKU identities and audit evidence. Even a quantity of zero is invalid
// for an unlisted SKU, so clear the entire live snapshot in the same statement.
func CompleteProductWithdrawal(ctx context.Context, tx pgx.Tx, channelID, productID string) error {
	_, err := tx.Exec(ctx, `UPDATE channel_listings l SET
        listed=false, allocation_state='excluded',
        pushed_on_hand=NULL, reported_on_hand=NULL, pushed_quantity=NULL, reported_quantity=NULL,
        pushed_at=NULL, reported_at=NULL, target_quantity=NULL, target_at=NULL, updated_at=clock_timestamp()
        FROM product_variants v WHERE l.channel_id=$1::uuid AND v.id=l.variant_id AND v.product_id=$2::uuid`,
		channelID, productID)
	return err
}
