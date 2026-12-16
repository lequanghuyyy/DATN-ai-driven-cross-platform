package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

type cutoverSource struct {
	Coverage                                                                              CutoverCoverage
	ChannelID, ScopeID, RunID, AccountID, AccountKey, Environment, IdentityHash, Platform string
	Generation                                                                            int64
	High                                                                                  int64
	InWriteScope                                                                          bool
	Issue                                                                                 string
}

func cutoverSourceState(ctx context.Context, tx pgx.Tx, session, shop, channel string, now time.Time) (cutoverSource, error) {
	s := cutoverSource{ChannelID: channel}
	c, e := captureConnection(ctx, tx, shop, channel)
	if e != nil {
		if !errors.Is(e, ErrConnectionChanged) && !errors.Is(e, ErrSessionForbidden) && !errors.Is(e, ErrSessionNotFound) {
			return s, e
		}
		s.Issue = "CONNECTION_OR_SCOPE_UNVERIFIED"
		return s, nil
	}
	s.Platform = c.Platform
	s.Generation = c.Generation
	s.IdentityHash = c.Hash
	s.Environment = c.Environment
	s.AccountKey, e = stableOrderKey(ctx, tx, c)
	if e != nil {
		return s, e
	}
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_scopes WHERE session_id=$1::uuid AND channel_id=$2::uuid AND released_at IS NULL)`, session, channel).Scan(&s.InWriteScope); e != nil {
		return s, e
	}
	var runGen int64
	var hash string
	var finished *time.Time
	var good bool
	e = tx.QueryRow(ctx, `SELECT sc.id::text,r.id::text,r.connection_generation,r.identity_hash,r.finished_at,r.catalog_complete AND r.orders_complete AND r.orders_ready AND r.status='COMPLETE'
 FROM onboarding_scopes sc JOIN onboarding_sessions se ON se.id=sc.session_id JOIN onboarding_source_runs r ON r.id=sc.current_source_run_id
 WHERE sc.channel_id=$1::uuid AND sc.shop_id=$2::uuid AND sc.released_at IS NULL AND se.status<>'CANCELLED' AND se.expires_at>clock_timestamp()
 AND ($3=false OR sc.session_id=$4::uuid) ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, channel, shop, s.InWriteScope, session).Scan(&s.ScopeID, &s.RunID, &runGen, &hash, &finished, &good)
	if errors.Is(e, pgx.ErrNoRows) {
		s.Issue = "SOURCE_COVERAGE_MISSING"
		return s, nil
	}
	if e != nil {
		return s, e
	}
	if !good || finished == nil || finished.Before(now.Add(-10*time.Minute)) || runGen != s.Generation || hash != s.IdentityHash {
		s.Issue = "SOURCE_COVERAGE_STALE_OR_INCOMPLETE"
	}
	e = tx.QueryRow(ctx, `SELECT id::text FROM external_order_accounts WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND account_key=$3 AND environment=$4`, channel, shop, s.AccountKey, s.Environment).Scan(&s.AccountID)
	if errors.Is(e, pgx.ErrNoRows) {
		s.Issue = "ORDER_ACCOUNT_UNVERIFIED"
		return s, nil
	}
	if e != nil {
		return s, e
	}
	if e = tx.QueryRow(ctx, `SELECT COALESCE(max(sequence),0) FROM external_order_deliveries WHERE account_id=$1::uuid`, s.AccountID).Scan(&s.High); e != nil {
		return s, e
	}
	var sealed *int64
	var read int64
	var pages, refetched bool
	var captureID string
	var cycle, low int64
	e = tx.QueryRow(ctx, `SELECT id::text,high_sequence,read_sequence,pages_complete,latest_refetched,cycle,cycle_low_sequence FROM onboarding_order_captures WHERE scope_id=$1::uuid AND account_id=$2::uuid AND connection_generation=$3 AND identity_hash=$4`, s.ScopeID, s.AccountID, s.Generation, s.IdentityHash).Scan(&captureID, &sealed, &read, &pages, &refetched, &cycle, &low)
	if errors.Is(e, pgx.ErrNoRows) {
		s.Issue = "ORDER_READBACK_MISSING"
		return s, nil
	}
	if e != nil {
		return s, e
	}
	if sealed == nil || *sealed != s.High || read != s.High || !pages || !refetched {
		s.Issue = "ORDER_READBACK_STALE"
	}
	missing, e := missingCaptureReads(ctx, tx, OrderCapture{ID: captureID, AccountID: s.AccountID, Cycle: cycle, CycleLowSequence: low, ReadSequence: read})
	if e != nil {
		return s, e
	}
	if missing {
		s.Issue = "ORDER_READBACK_STALE"
	}
	unresolved, e := unresolvedOrderRegistries(ctx, tx, s.AccountID)
	if e != nil {
		return s, e
	}
	if unresolved {
		s.Issue = "ORDER_RECONCILIATION_REQUIRED"
	}
	pending, e := pendingOrderReceipts(ctx, tx, channel)
	if e != nil {
		return s, e
	}
	if pending {
		s.Issue = "PENDING_NATIVE_RECEIPTS"
	}
	var terminal bool
	var from, to, observed *time.Time
	e = tx.QueryRow(ctx, `SELECT min(covered_from),max(covered_to),COALESCE(bool_or(terminal),false) FROM onboarding_order_reader_pages WHERE capture_id=$1::uuid AND cycle=$2`, captureID, cycle).Scan(&from, &to, &terminal)
	if e != nil {
		return s, e
	}
	e = tx.QueryRow(ctx, `SELECT caught_up_to FROM onboarding_order_captures WHERE id=$1::uuid`, captureID).Scan(&observed)
	if e != nil {
		return s, e
	}
	if !terminal || from == nil || to == nil {
		s.Issue = "SOURCE_WINDOW_UNVERIFIED"
	}
	s.Coverage = CutoverCoverage{ChannelID: channel, ScopeID: s.ScopeID, RunID: s.RunID, AccountKey: s.AccountKey, Environment: s.Environment, Generation: strconv.FormatInt(s.Generation, 10), CoveredFrom: from, CoveredTo: to, ObservedAt: observed, LastSequence: strconv.FormatInt(s.High, 10), Reason: s.Issue}
	return s, nil
}

func cutoverTargetState(ctx context.Context, tx pgx.Tx, src cutoverSource, t CutoverTarget, now time.Time) (CutoverTarget, error) {
	t.Generation = strconv.FormatInt(src.Generation, 10)
	t.AccountKey = src.AccountKey
	t.InWriteScope = src.InWriteScope
	if src.Issue != "" {
		t.Issues = append(t.Issues, src.Issue)
	}
	if src.RunID == "" {
		return t, nil
	}
	var raw []byte
	var seen time.Time
	e := tx.QueryRow(ctx, `SELECT id::text,fingerprint,observed_stock,normalized,last_seen_at FROM onboarding_variant_snapshots WHERE run_id=$1::uuid AND external_product_id=$2 AND external_variant_id=$3`, src.RunID, t.ProductID, t.VariantID).Scan(&t.SnapshotID, &t.Fingerprint, &t.Observed, &raw, &seen)
	if errors.Is(e, pgx.ErrNoRows) {
		t.Issues = append(t.Issues, "LISTING_SNAPSHOT_MISSING")
		return t, nil
	}
	if e != nil {
		return t, e
	}
	var v VariantSnapshot
	if e = json.Unmarshal(raw, &v); e != nil {
		return t, e
	}
	if seen.Before(now.Add(-10 * time.Minute)) {
		t.Issues = append(t.Issues, "STOCK_READBACK_MISSING_OR_STALE")
	}
	if v.SKU != t.SKU || !contains([]string{"active", "ACTIVE", "publish", "enabled"}, v.Status) {
		t.Issues = append(t.Issues, "SOURCE_IDENTITY_OR_STATUS_CONFLICT")
	}
	metadata := map[string]string{}
	metadataErr := json.Unmarshal(v.RawAllowed["source_metadata"], &metadata)
	link := CatalogLink{ListingID: t.ListingID, Platform: t.Platform, ProductID: t.ProductID, VariantID: t.VariantID, SKU: t.SKU, Metadata: metadata}
	agrees, e := catalogNativeAgrees(ctx, tx, link)
	if e != nil {
		return t, e
	}
	if !agrees || !catalogNativeRepresentable(link) {
		t.Issues = append(t.Issues, "INVENTORY_SCOPE_UNVERIFIED")
	}
	safe := false
	switch t.Platform {
	case "shopify":
		safe = metadata["inventory_tracked"] == "true" && metadata["inventory_item_gid"] != "" && metadata["selected_location_gid"] != ""
	case "woocommerce":
		safe = metadata["stock_mode"] == "managed" && metadata["backorders"] == "no"
	case "lazada":
		safe = metadata["fbl"] == "false" && metadata["warehouse_mode"] == "dropshipping"
	case "tiki":
		// The catalog aggregate is not evidence for the selected Core warehouse.
		// Keep it unknown until the entire warehouse proof is validated.
		t.Observed = nil
		var warehouse string
		var verified bool
		e = tx.QueryRow(ctx, `SELECT COALESCE(warehouse_id,''),COALESCE(scope_generation=$2 AND scope_verified_at IS NOT NULL AND inventory_type=$3,false) FROM tiki_listing_metadata WHERE listing_id=$1::uuid`, t.ListingID, src.Generation, metadata["inventory_type"]).Scan(&warehouse, &verified)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return t, e
		}
		var stocks []SourceInventory
		decoded := validSourceInventory(v.RawAllowed["source_inventory"]) && json.Unmarshal(v.RawAllowed["source_inventory"], &stocks) == nil
		matches := 0
		var quantity *int64
		for _, stock := range stocks {
			if stock.Warehouse == warehouse && warehouse != "" {
				matches++
				if stock.Kind == "seller" && stock.Sellable != nil && stock.Available != nil && *stock.Sellable == *stock.Available && stock.Reserved != nil && *stock.Reserved == 0 && *stock.Sellable >= 0 {
					q := *stock.Sellable
					quantity = &q
				}
			}
		}
		safe = metadataErr == nil && decoded && verified && matches == 1 && quantity != nil && tiki.SupportedSellerModel(metadata["inventory_type"]) && metadata["identity_kind"] == "product" && metadata["tiki_sku"] != ""
		if safe {
			t.Observed = quantity
		}
	}
	if t.Observed == nil {
		t.Issues = append(t.Issues, "STOCK_READBACK_MISSING_OR_STALE")
	}
	if !safe {
		t.Issues = append(t.Issues, "INVENTORY_POLICY_UNVERIFIED")
	}
	return t, nil
}
