package onboarding

import (
	"context"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

func (w *HandoffWorker) activate(ctx context.Context, r handoffRecord) error {
	if e := w.verifyFinal(ctx, r); e != nil {
		return e
	}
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
		if _, e = tx.Exec(ctx, `SELECT v.id FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.id=$1::uuid FOR SHARE OF v,p NOWAIT`, row.VariantID); e != nil {
			return e
		}
	}
	if e = w.authorized(ctx, tx, r); e != nil {
		return e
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
	for _, row := range r.Data.Rows {
		if _, e = tx.Exec(ctx, `INSERT INTO variant_allocation_state(variant_id) VALUES($1::uuid) ON CONFLICT DO NOTHING`, row.VariantID); e != nil {
			return e
		}
		for _, t := range row.Targets {
			if !t.InWriteScope {
				continue
			}
			if t.Proposed == nil {
				return ErrSessionStale
			}
			var listed bool
			if e = tx.QueryRow(ctx, `SELECT listed FROM channel_listings WHERE id=$1::uuid FOR UPDATE`, t.ListingID).Scan(&listed); e != nil {
				return e
			}
			var source ReadScope
			for _, s := range r.Data.Sources {
				if s.ChannelID == t.ChannelID {
					source = s
				}
			}
			_, e = tx.Exec(ctx, `UPDATE onboarding_channel_controls SET scope_id=$2::uuid,connection_generation=$3,identity_hash=$4 WHERE channel_id=$1::uuid AND shop_id=$5::uuid AND account_key=$6`, t.ChannelID, source.ScopeID, source.Generation, source.IdentityHash, r.View.ShopID, t.AccountKey)
			if e != nil {
				return e
			}
			approval := newSessionID()
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_write_approvals(id,channel_id,variant_id,connection_generation,scope_id,actor_id,preview_sha256) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5::uuid,$6::uuid,$7)`, approval, t.ChannelID, row.VariantID, source.Generation, source.ScopeID, r.Actor, r.Expected)
			if e != nil {
				return e
			}
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state,identity_approved_at,activation_approval_id) VALUES($1::uuid,$2::uuid,$3,'ACTIVE',clock_timestamp(),$4::uuid) ON CONFLICT(channel_id,variant_id) DO UPDATE SET connection_generation=excluded.connection_generation,state='ACTIVE',identity_approved_at=COALESCE(onboarding_write_permissions.identity_approved_at,excluded.identity_approved_at),activation_approval_id=excluded.activation_approval_id,updated_at=clock_timestamp()`, t.ChannelID, row.VariantID, source.Generation, approval)
			if e != nil {
				return e
			}
			// Temporarily remove this exact outbound fence inside the final transaction
			// so the standard membership command can validate the explicit approval.
			if _, e = tx.Exec(ctx, `DELETE FROM onboarding_cutover_write_fences WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND execution_id=$3::uuid`, t.ChannelID, row.VariantID, r.View.ID); e != nil {
				return e
			}
			_, e = tx.Exec(ctx, `UPDATE channel_listings l SET listed=true,allocation_state='participating',target_quantity=$2,target_at=clock_timestamp(),target_version=b.version,target_allocation_revision=COALESCE(a.current_revision,0),reported_quantity=$2,reported_at=clock_timestamp(),external_verified_at=COALESCE(l.external_verified_at,clock_timestamp()),updated_at=clock_timestamp() FROM inventory_balances b LEFT JOIN variant_allocation_state a ON a.variant_id=b.variant_id WHERE l.id=$1::uuid AND b.variant_id=l.variant_id`, t.ListingID, *t.Proposed)
			if e != nil {
				return e
			}
			if t.Platform == "tiki" {
				_, e = tx.Exec(ctx, `UPDATE tiki_listing_metadata SET stock_baseline=0,stock_baseline_at=(SELECT (receipt->>'observed_at')::timestamptz FROM onboarding_cutover_steps WHERE execution_id=$2::uuid AND listing_id=$1::uuid AND phase='DECREASE' AND status='VERIFIED' AND observed_quantity=0) WHERE listing_id=$1::uuid`, t.ListingID, r.View.ID)
				if e != nil {
					return e
				}
			}
			if !listed {
				if e = outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{ListingID: t.ListingID, ChannelID: t.ChannelID, VariantID: row.VariantID, SKU: row.SKU, Operation: outbox.OpListed, Source: outbox.SourceChannel, CorrelationID: r.View.ID}); e != nil {
					return e
				}
				if _, e = tx.Exec(ctx, `UPDATE sync_events SET cutover_execution_id=$1::uuid WHERE channel_id=$2::uuid AND variant_id=$3::uuid AND correlation_id=$1::uuid AND operation='listed'`, r.View.ID, t.ChannelID, row.VariantID); e != nil {
					return e
				}
			}
			if _, e = tx.Exec(ctx, `INSERT INTO onboarding_cutover_write_fences(channel_id,variant_id,execution_id) VALUES($1::uuid,$2::uuid,$3::uuid)`, t.ChannelID, row.VariantID, r.View.ID); e != nil {
				return e
			}
		}
	}
	loaded, e = loadCutover(ctx, tx, r.View.SessionID, r.Data.Input, now)
	if e != nil {
		return e
	}
	for _, row := range loaded.Rows {
		if !row.Reviewable {
			return ErrSessionStale
		}
	}
	r.Data.Rows = loaded.Rows
	_, e = tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET phase='RELEASE',status='QUEUED',data=$3,expected_rows_hash=$4,lease_token=NULL,lease_until=NULL,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1::uuid AND lease_token=$2::uuid`, r.View.ID, r.Token, handoffJSON(r.Data), sessionHash(loaded.Rows))
	if e != nil {
		return e
	}
	if e = handoffAudit(ctx, tx, r.View.ID, r.Actor, "ACTIVATED", loaded.Rows); e != nil {
		return e
	}
	if e = w.boundary("BEFORE_ACTIVATION_COMMIT"); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
