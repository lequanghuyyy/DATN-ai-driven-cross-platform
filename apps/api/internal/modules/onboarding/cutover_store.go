package onboarding

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type cutoverLoaded struct {
	Rows    []CutoverRow
	Sources []cutoverSource
	Proof   string
}
type cutoverSourceOrders struct {
	Source cutoverSource
	Orders []CutoverObligation
	Issues []string
}

func loadCutover(ctx context.Context, tx pgx.Tx, session string, in CutoverInput, now time.Time) (cutoverLoaded, error) {
	out := cutoverLoaded{Rows: []CutoverRow{}, Sources: []cutoverSource{}}
	counts := map[string]CutoverCount{}
	variants := []string{}
	for _, c := range in.Counts {
		counts[c.VariantID] = c
		variants = append(variants, c.VariantID)
	}
	targets := map[string]CutoverTargetInput{}
	for _, t := range in.Targets {
		targets[t.ListingID] = t
	}
	usedTargets := map[string]bool{}
	sources := map[string]cutoverSourceOrders{}
	channels := []string{}
	for _, id := range variants {
		r := CutoverRow{VariantID: id, Issues: []string{}, Obligations: []CutoverObligation{}, Targets: []CutoverTarget{}}
		var version, posrev int64
		var hasBalance, hasPOS bool
		var transition string
		e := tx.QueryRow(ctx, `SELECT v.sku,COALESCE(b.on_hand,0),COALESCE(b.reserved,0),COALESCE(b.safety_buffer,0),COALESCE(b.version,0),b.variant_id IS NOT NULL,COALESCE(p.remaining_quota,0),COALESCE(p.revision,0),p.variant_id IS NOT NULL,COALESCE(p.transition_state,''),
 COALESCE(b.on_hand,0)<>0 OR COALESCE(b.reserved,0)<>0 OR COALESCE(b.version,0)>1 OR EXISTS(SELECT 1 FROM sync_events WHERE variant_id=v.id AND operation IN ('sold','adjusted','received','restored','reserved')) OR EXISTS(SELECT 1 FROM order_items WHERE variant_id=v.id) OR EXISTS(SELECT 1 FROM reservations WHERE variant_id=v.id)
 FROM product_variants v LEFT JOIN inventory_balances b ON b.variant_id=v.id LEFT JOIN variant_pos_allocations p ON p.variant_id=v.id WHERE v.id=$1::uuid AND v.is_active AND EXISTS(SELECT 1 FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE l.variant_id=v.id AND c.shop_id=$2::uuid)`, id, in.ShopID).Scan(&r.SKU, &r.CurrentOnHand, &r.Reserved, &r.SafetyBuffer, &version, &hasBalance, &r.POSRemaining, &posrev, &hasPOS, &transition, &r.Managed)
		if e == pgx.ErrNoRows {
			return out, ErrSessionNotFound
		}
		if e != nil {
			return out, e
		}
		var otherShop bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE l.variant_id=$1::uuid AND c.shop_id<>$2::uuid)`, id, in.ShopID).Scan(&otherShop); e != nil {
			return out, e
		}
		if otherShop {
			cutoverIssue(&r, "SHARED_CORE_SCOPE_UNVERIFIED")
		}
		r.InventoryVersion = strconv.FormatInt(version, 10)
		r.POSRevision = strconv.FormatInt(posrev, 10)
		if !hasBalance {
			cutoverIssue(&r, "CORE_BALANCE_MISSING")
		}
		if !hasPOS || transition != "stable" {
			cutoverIssue(&r, "POS_STATE_UNVERIFIED")
		}
		var activeReserved int64
		if e = tx.QueryRow(ctx, `SELECT COALESCE(sum(quantity),0)::bigint FROM reservations WHERE variant_id=$1::uuid AND status='ACTIVE'`, id).Scan(&activeReserved); e != nil {
			return out, e
		}
		if activeReserved != r.Reserved {
			cutoverIssue(&r, "RESERVATION_BALANCE_MISMATCH")
		}
		rs, e := tx.Query(ctx, `SELECT l.id::text,l.channel_id::text,c.code,COALESCE(l.external_product_id,''),l.external_variant_id,l.external_sku,l.target_quantity,l.reported_quantity,l.pushed_quantity,l.listed,l.allocation_state,l.updated_at,l.target_version,l.target_allocation_revision,COALESCE(a.current_revision,0),listing_identity_verified(l.id)
 FROM channel_listings l JOIN channels c ON c.id=l.channel_id LEFT JOIN variant_allocation_state a ON a.variant_id=l.variant_id WHERE l.variant_id=$1::uuid AND c.shop_id=$2::uuid AND c.code<>'pos' ORDER BY l.id LIMIT 101`, id, in.ShopID)
		if e != nil {
			return out, e
		}
		type row struct {
			t                                  CutoverTarget
			Reported, Pushed                   *int64
			Listed                             bool
			State                              string
			Updated                            time.Time
			TargetVersion                      *int64
			TargetRevision, AllocationRevision int64
			Verified                           bool
		}
		listingRows := []row{}
		for rs.Next() {
			x := row{t: CutoverTarget{Issues: []string{}}}
			if e = rs.Scan(&x.t.ListingID, &x.t.ChannelID, &x.t.Platform, &x.t.ProductID, &x.t.VariantID, &x.t.SKU, &x.t.Current, &x.Reported, &x.Pushed, &x.Listed, &x.State, &x.Updated, &x.TargetVersion, &x.TargetRevision, &x.AllocationRevision, &x.Verified); e != nil {
				rs.Close()
				return out, e
			}
			listingRows = append(listingRows, x)
		}
		e = rs.Err()
		rs.Close()
		if e != nil {
			return out, e
		}
		if len(listingRows) > 100 {
			return out, ErrSessionInvalid
		}
		if len(listingRows) == 0 {
			cutoverIssue(&r, "NO_VERIFIED_LISTINGS")
		}
		identity := map[string]bool{}
		for _, x := range listingRows {
			t := x.t
			if !x.Verified {
				t.Issues = append(t.Issues, "LISTING_IDENTITY_UNVERIFIED")
			}
			nativeKey := t.ChannelID + "|" + t.ProductID + "|" + t.VariantID
			if identity[nativeKey] {
				t.Issues = append(t.Issues, "DUPLICATE_LISTING_IDENTITY")
			}
			identity[nativeKey] = true
			cached, ok := sources[t.ChannelID]
			if !ok {
				src, err := cutoverSourceState(ctx, tx, session, in.ShopID, t.ChannelID, now)
				if err != nil {
					return out, err
				}
				orders, issues, err := cutoverOrders(ctx, tx, src)
				if err != nil {
					return out, err
				}
				cached = cutoverSourceOrders{src, orders, issues}
				sources[t.ChannelID] = cached
				out.Sources = append(out.Sources, src)
				channels = append(channels, t.ChannelID)
			}
			for _, code := range cached.Issues {
				cutoverIssue(&r, code)
			}
			for _, o := range cached.Orders {
				if o.VariantID == id {
					r.Obligations = append(r.Obligations, o)
				}
			}
			t, e = cutoverTargetState(ctx, tx, cached.Source, t, now)
			if e != nil {
				return out, e
			}
			// An inactive mapping has no Core publishing grant. Its native observed
			// quantity still contributes exposure; it is never an opening balance.
			if !x.Listed && x.State == "excluded" && t.Current == nil {
				zero := int64(0)
				t.Current = &zero
			}
			if x.Listed && (t.Current == nil || x.TargetVersion == nil || *x.TargetVersion != version || x.TargetRevision != x.AllocationRevision) {
				t.Issues = append(t.Issues, "QUOTA_REVISION_UNVERIFIED")
			}
			if x.Reported != nil {
				t.InFlight = *x.Reported
			}
			if x.Pushed != nil && *x.Pushed > t.InFlight {
				t.InFlight = *x.Pushed
			}
			var pending int64
			var unbounded bool
			e = tx.QueryRow(ctx, `SELECT GREATEST(COALESCE((SELECT max(target) FROM tiki_inventory_write_intents WHERE listing_id=$1::uuid AND state IN ('prepared','sending','unknown')),0),COALESCE((SELECT max(target_quantity) FROM allocation_execution_steps WHERE listing_id=$1::uuid AND status NOT IN ('verified','superseded')),0),COALESCE((SELECT max((e.after->>'available_to_sell')::bigint) FROM sync_jobs j JOIN sync_events e ON e.event_id=j.event_id WHERE j.channel_id=$2::uuid AND e.variant_id=$3::uuid AND j.status IN ('queued','running','failed','dead')),0)),EXISTS(SELECT 1 FROM sync_jobs WHERE channel_id=$2::uuid AND event_id IS NULL AND status IN ('queued','running','failed','dead'))`, t.ListingID, t.ChannelID, id).Scan(&pending, &unbounded)
			if e != nil {
				return out, e
			}
			if pending > t.InFlight {
				t.InFlight = pending
			}
			if unbounded {
				t.Issues = append(t.Issues, "IN_FLIGHT_QUOTA_UNBOUNDED")
			}
			t.MappingRevision = sessionHash([]any{t.ListingID, t.ChannelID, id, t.ProductID, t.VariantID, t.SKU, x.Updated, x.TargetRevision, x.AllocationRevision, t.Generation, t.Fingerprint})
			_, explicitTarget := targets[t.ListingID]
			t.InWriteScope = t.InWriteScope && (explicitTarget || !x.Listed || x.State == "excluded")
			if requested, ok := targets[t.ListingID]; ok {
				if !t.InWriteScope {
					return out, ErrSessionForbidden
				}
				q := requested.Quantity
				t.Proposed = &q
				t.TikiZeroConsented = requested.TikiZeroConsent
				usedTargets[t.ListingID] = true
			}
			r.Targets = append(r.Targets, t)
		}
		// Each source's obligations must be counted once per SKU, even when that
		// source has more than one mapped listing in a malformed catalog.
		unique := map[string]bool{}
		obs := []CutoverObligation{}
		for _, o := range r.Obligations {
			k := o.RegistryID + "|" + o.LineID
			if !unique[k] {
				unique[k] = true
				obs = append(obs, o)
			}
		}
		r.Obligations = obs
		out.Rows = append(out.Rows, calculateCutover(r, counts[id]))
	}
	if len(usedTargets) != len(targets) {
		return out, ErrSessionForbidden
	}
	world, e := cutoverWorldProof(ctx, tx, in.ShopID, variants, channels)
	if e != nil {
		return out, e
	}
	out.Proof = sessionHash([]any{world, out.Sources, out.Rows})
	return out, nil
}

func cutoverWorldProof(ctx context.Context, tx pgx.Tx, shop string, variants, channels []string) (string, error) {
	// Only redacted/stock metadata is fingerprinted. Native credentials and raw
	// webhook bodies are deliberately excluded, and no proof body is persisted.
	parts := []any{}
	queries := []string{
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.id),'[]') FROM tiki_inventory_write_intents x JOIN channel_listings l ON l.id=x.listing_id WHERE l.variant_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(v) ORDER BY v.id),'[]') FROM product_variants v WHERE id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.listing_id),'[]') FROM tiki_listing_metadata t JOIN channel_listings l ON l.id=t.listing_id WHERE l.variant_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.variant_id),'[]') FROM inventory_balances x WHERE variant_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.id),'[]') FROM reservations x WHERE variant_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.variant_id),'[]') FROM variant_pos_allocations x WHERE variant_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.id),'[]') FROM channel_listings x WHERE variant_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.id),'[]') FROM allocation_execution_steps x WHERE listing_id IN(SELECT id FROM channel_listings WHERE variant_id=ANY($1::uuid[]))`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.id),'[]') FROM allocation_plans x WHERE variant_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'event',event_id,'operation',operation,'before',before,'after',after,'version',version,'correlation',correlation_id,'state',state) ORDER BY id),'[]') FROM sync_events WHERE variant_id=ANY($1::uuid[])`,
	}
	for _, q := range queries {
		var b []byte
		if e := tx.QueryRow(ctx, q, variants).Scan(&b); e != nil {
			return "", e
		}
		if len(b) > 16*1024*1024 {
			return "", ErrSessionInvalid
		}
		parts = append(parts, b)
	}
	sourceQueries := []string{
		`SELECT COALESCE(jsonb_agg(to_jsonb(c) ORDER BY c.id),'[]') FROM onboarding_order_captures c JOIN onboarding_scopes s ON s.id=c.scope_id WHERE s.channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.capture_id,x.cycle,x.registry_id),'[]') FROM onboarding_order_capture_reads x JOIN onboarding_order_captures c ON c.id=x.capture_id JOIN onboarding_scopes s ON s.id=c.scope_id WHERE s.channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(v) ORDER BY v.id),'[]') FROM onboarding_variant_snapshots v JOIN onboarding_source_runs r ON r.id=v.run_id JOIN onboarding_scopes sc ON sc.id=r.scope_id WHERE sc.channel_id=ANY($1::uuid[]) AND r.id=sc.current_source_run_id`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.capture_id,x.cycle,x.input_cursor_hash),'[]') FROM onboarding_order_reader_pages x JOIN onboarding_order_captures c ON c.id=x.capture_id JOIN onboarding_scopes s ON s.id=c.scope_id WHERE s.channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.id),'[]') FROM external_order_registry r JOIN external_order_accounts a ON a.id=r.account_id WHERE a.channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(jsonb_build_object('id',d.id,'sequence',sequence,'observation',observation_id,'fingerprint',fingerprint) ORDER BY sequence),'[]') FROM external_order_deliveries d JOIN external_order_accounts a ON a.id=d.account_id WHERE a.channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(h) ORDER BY h.id),'[]') FROM historical_order_line_links h JOIN external_order_registry r ON r.id=h.registry_id JOIN external_order_accounts a ON a.id=r.account_id WHERE a.channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(jsonb_build_object('id',j.id,'channel',channel_id,'event',event_id,'status',status,'attempts',attempts,'next',next_attempt_at,'lease',lease_until) ORDER BY j.id),'[]') FROM sync_jobs j WHERE channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.id),'[]') FROM onboarding_source_runs r JOIN onboarding_scopes sc ON sc.id=r.scope_id WHERE sc.channel_id=ANY($1::uuid[])`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(p) ORDER BY p.channel_id,p.variant_id),'[]') FROM onboarding_write_permissions p WHERE channel_id=ANY($1::uuid[])`,
	}
	for _, q := range sourceQueries {
		var b []byte
		if e := tx.QueryRow(ctx, q, channels).Scan(&b); e != nil {
			return "", e
		}
		if len(b) > 16*1024*1024 {
			return "", ErrSessionInvalid
		}
		parts = append(parts, b)
	}
	// Fingerprint receipt identities and state, never raw customer payloads.
	for _, spec := range []struct{ table, state string }{{"shopify_webhook_receipts", "state"}, {"woocommerce_webhook_receipts", "state"}, {"shopify_order_poll_receipts", "ingestion_status"}, {"woocommerce_order_poll_receipts", "ingestion_status"}, {"lazada_order_receipts", "ingestion_status"}, {"tiki_order_receipts", "state"}} {
		var b []byte
		q := fmt.Sprintf(`SELECT COALESCE(jsonb_agg(jsonb_build_object('identity',COALESCE(to_jsonb(r)->>'id',(to_jsonb(r)->>'channel_id')||':'||(to_jsonb(r)->>'external_order_id')),'state',to_jsonb(r)->>$2,'modified',COALESCE(to_jsonb(r)->>'updated_at',to_jsonb(r)->>'last_modified_at',to_jsonb(r)->>'last_seen_at'),'attempt',COALESCE(to_jsonb(r)->>'attempt_count','')) ORDER BY to_jsonb(r)->>'channel_id',COALESCE(to_jsonb(r)->>'id',to_jsonb(r)->>'external_order_id')),'[]') FROM %s r WHERE channel_id=ANY($1::uuid[])`, spec.table)
		if e := tx.QueryRow(ctx, q, channels, spec.state).Scan(&b); e != nil {
			return "", e
		}
		parts = append(parts, b)
	}
	var pushes []byte
	if e := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('seller',p.seller_id,'order',p.external_order_id) ORDER BY p.seller_id,p.external_order_id),'[]') FROM lazada_push_orders p JOIN lazada_connections l ON l.seller_id=p.seller_id WHERE l.country='vn' AND l.channel_id=ANY($1::uuid[])`, channels).Scan(&pushes); e != nil {
		return "", e
	}
	parts = append(parts, pushes)
	var distinct int
	if e := tx.QueryRow(ctx, `SELECT count(*) FROM channels WHERE id=ANY($1::uuid[]) AND shop_id=$2::uuid`, channels, shop).Scan(&distinct); e != nil {
		return "", e
	}
	if distinct != len(channels) {
		return "", fmt.Errorf("cutover channel scope inconsistent")
	}
	return sessionHash(parts), nil
}
