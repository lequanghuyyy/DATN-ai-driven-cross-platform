package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// seedHMSimulator creates a repeatable starting state, never an execution result.
// The real simulator owns a separate remote row per listing. Subsequent changes
// must go through normal allocation, verification and inventory adjustment.
func seedHMSimulator(ctx context.Context, tx pgx.Tx, limit int) (AIDemoReport, error) {
	var report AIDemoReport
	demo := hmChannels()
	for _, ch := range demo {
		if _, err := tx.Exec(ctx, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
			VALUES ($1::uuid,$2::uuid,$3,$4,'marketplace','simulated','connected') ON CONFLICT DO NOTHING`,
			ch.id, aiDemoShopID, ch.code, ch.name); err != nil {
			return report, err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT true FROM channels WHERE id=$1::uuid AND shop_id=$2::uuid
			AND code=$3 AND environment='simulated' AND status='connected' FOR SHARE`,
			ch.id, aiDemoShopID, ch.code).Scan(&ok); err != nil {
			return report, fmt.Errorf("expected a dedicated, connected simulator for %s: %w", ch.code, err)
		}
	}
	rows, err := tx.Query(ctx, `SELECT oi.variant_id::text
		FROM order_items oi JOIN orders o ON o.id=oi.order_id JOIN product_variants v ON v.id=oi.variant_id
		WHERE v.sku LIKE 'HM-%' AND o.reference LIKE 'hmhist:%' AND o.status<>'cancelled'
			AND o.placed_at >= `+demoPeriodStart+` - interval '28 days' AND o.placed_at < `+demoPeriodStart+`
		GROUP BY oi.variant_id ORDER BY sum(oi.quantity) DESC, oi.variant_id LIMIT $1`, limit)
	if err != nil {
		return report, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return report, err
	}
	if len(ids) == 0 {
		return report, errors.New("no recent H&M history; run seed-hm-history first")
	}
	report.Variants = len(ids)
	for i, id := range ids {
		var stock, version int64
		if err := tx.QueryRow(ctx, `SELECT b.on_hand,b.version FROM inventory_balances b
			JOIN variant_pos_allocations p ON p.variant_id=b.variant_id
			WHERE b.variant_id=$1::uuid AND b.reserved=0 AND b.safety_buffer=0
				AND p.mode='shared' AND p.transition_state='stable' FOR UPDATE OF b,p`, id).Scan(&stock, &version); err != nil {
			return report, fmt.Errorf("expected an unreserved H&M opening balance: %w", err)
		}
		var existing, own int
		if err := tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE channel_id IN ($2::uuid,$3::uuid))
			FROM channel_listings WHERE variant_id=$1::uuid`, id, demo[0].id, demo[1].id).Scan(&existing, &own); err != nil {
			return report, err
		}
		if existing != 0 {
			if existing == len(demo) && existing == own {
				continue // No reset of a running plan, channel stock or a seller's previous decision.
			}
			return report, fmt.Errorf("refusing to mix existing listings and demo channels for %s", id)
		}
		// Start the fastest sellers on shared stock so a later stock adjustment
		// can demonstrate the opposite direction without rewriting a decision.
		mode := "split"
		if i < (len(ids)+1)/2 {
			mode = "shared"
		}
		if err := openHMListings(ctx, tx, demo, id, mode, stock, version); err != nil {
			return report, err
		}
		report.Listings += len(demo)
	}
	report.Relabel, err = relabelOrders(ctx, tx, demo, ids, false)
	if err != nil {
		return report, err
	}
	report.Jobs, err = seedDemoDeliveries(ctx, tx, demo, "")
	return report, err
}

func hmChannels() []demoChannel {
	demo := []demoChannel{
		{"30000000-0000-4000-8000-00000000a101", "hm-demo-a", "H&M Demo A", 60, 1200},
		{"30000000-0000-4000-8000-00000000a102", "hm-demo-b", "H&M Demo B", 40, 6000},
	}
	return demo
}

func OpenHMListings(ctx context.Context, tx pgx.Tx, id string, count int) error {
	if count < 1 || count > 2 {
		return errors.New("invalid simulator count")
	}
	var stock, version int64
	if err := tx.QueryRow(ctx, `SELECT b.on_hand,b.version FROM inventory_balances b
        JOIN hm_catalog_items h USING(variant_id) JOIN variant_pos_allocations p USING(variant_id)
        WHERE b.variant_id=$1::uuid AND b.reserved=0 AND b.safety_buffer=0 AND p.mode='shared' AND p.transition_state='stable'
        AND EXISTS(SELECT FROM hm_demo_scope WHERE ready AND current_database()='hm_demo')
        AND NOT EXISTS(SELECT FROM channel_listings WHERE variant_id=b.variant_id)
        FOR UPDATE OF b,p`, id).Scan(&stock, &version); err != nil {
		return err
	}
	return openHMListings(ctx, tx, hmChannels()[:count], id, "shared", stock, version)
}

func openHMListings(ctx context.Context, tx pgx.Tx, demo []demoChannel, id, mode string, stock, version int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO variant_allocation_state(variant_id,core_version,stock_mode)
			VALUES ($1::uuid,$2,$3)`, id, version, mode); err != nil {
		return fmt.Errorf("expected a new H&M allocation: %w", err)
	}
	for j, ch := range demo {
		quantity := stock
		if mode == "split" {
			quantity = (stock + 1 - int64(j)) / 2
		}
		_, err := tx.Exec(ctx, `WITH added AS (
				INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
					external_verified_at,quantity_basis,listed,allocation_state,target_quantity,target_version,target_at,
					pushed_quantity,pushed_version,pushed_at,reported_quantity,reported_at)
				SELECT $1::uuid,v.id,v.sku,v.product_id::text,v.id::text,now(),'ats',true,'participating',
					$3,$4,now(),$3,$4,now(),$3,now() FROM product_variants v WHERE v.id=$2::uuid
				RETURNING id, channel_id, external_sku, target_quantity, target_version
			) INSERT INTO simulated_channel_inventory(listing_id,channel_id,external_sku,actual_quantity,remote_version)
				SELECT id,channel_id,external_sku,target_quantity,target_version FROM added`, ch.id, id, quantity, version)
		if err != nil {
			return fmt.Errorf("opening inventory on %s: %w", ch.code, err)
		}

	}
	return nil
}
