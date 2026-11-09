//go:build integration

package syncing

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type baselineReadAdapter struct{}

func (baselineReadAdapter) Channel(context.Context, string) (string, error) { return "shopify", nil }
func (baselineReadAdapter) Push(context.Context, PushRequest) (PushResult, error) {
	return PushResult{}, errors.New("read-only baseline test must not push inventory")
}
func (baselineReadAdapter) ReadStock(_ context.Context, listingID string) (ChannelStockSnapshot, error) {
	return ChannelStockSnapshot{ListingID: listingID, Quantity: 2, RemoteRevision: 2}, nil
}

func TestShopifyVerificationEvidenceCommitsAtomicallyWithListingState(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	const channelID = "30000000-0000-4000-8000-0000000000f2"
	const listingID = "40000000-0000-4000-8000-0000000000f2"
	mustExec(t, h.db, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES($1,$2,'shopify','Shopify sandbox','website','sandbox','connected')`, channelID, shopID)
	mustExec(t, h.db, `INSERT INTO channel_listings(id,channel_id,variant_id,external_sku,external_product_id,
		external_variant_id,external_inventory_item_id,external_location_id,inventory_tracking_enabled,listed,
		quantity_basis,target_quantity,target_version,target_at,allocation_state)
		SELECT $1,$2,$3,'SHOE-001-BLK-41','gid://shopify/Product/71','gid://shopify/ProductVariant/72',
		'gid://shopify/InventoryItem/73','gid://shopify/Location/74',true,true,'ats',6,b.version,clock_timestamp(),'participating'
		FROM inventory_balances b WHERE b.variant_id=$3`, listingID, channelID, v41)
	var version int64
	if err := h.pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&version); err != nil {
		t.Fatal(err)
	}
	req := PushRequest{ChannelID: channelID, ListingID: listingID, VariantID: v41, SKU: "SHOE-001-BLK-41",
		ExternalSKU: "SHOE-001-BLK-41", Quantity: 6, OnHand: 12, Version: version,
		EventID: "evidence-event", AttemptCount: 1, ChannelCode: "shopify"}
	result := PushResult{Accepted: true, Reported: 6, VerificationStatus: "VERIFIED", EvidenceAvailable: true,
		RemoteBefore: 4, RemoteBeforeKnown: true, RemoteAfterKnown: true, MutationAcknowledged: true,
		RemoteStatesBefore: map[string]int64{"available": 4, "committed": 2},
		RemoteStatesAfter:  map[string]int64{"available": 6, "committed": 2}, VerifiedAt: time.Now().UTC()}

	bad := req
	bad.CorrelationID = strings.Repeat("x", 129)
	if err := recordListingPush(ctx, h.pool, listingID, version, bad, result); err == nil {
		t.Fatal("evidence insert with invalid correlation id unexpectedly committed")
	}
	var pushed int64
	var reported pgtype.Int8
	var evidenceCount int
	if err := h.pool.QueryRow(ctx, `SELECT pushed_version,reported_quantity FROM channel_listings WHERE id=$1::uuid`, listingID).Scan(&pushed, &reported); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM channel_sync_evidence WHERE listing_id=$1::uuid`, listingID).Scan(&evidenceCount); err != nil {
		t.Fatal(err)
	}
	if pushed != 0 || reported.Valid || evidenceCount != 0 {
		t.Fatalf("failed evidence write left partial listing state: pushed=%d reported=%v evidence=%d", pushed, reported, evidenceCount)
	}

	if err := recordListingPush(ctx, h.pool, listingID, version, req, result); err != nil {
		t.Fatal(err)
	}
	var status string
	var remoteBefore, remoteAfter int64
	var mutationAck bool
	var verifiedAt time.Time
	if err := h.pool.QueryRow(ctx, `SELECT verification_status,remote_before,remote_after,mutation_acknowledged,verified_at
		FROM channel_sync_evidence WHERE listing_id=$1::uuid`, listingID).Scan(&status, &remoteBefore, &remoteAfter, &mutationAck, &verifiedAt); err != nil {
		t.Fatal(err)
	}
	if status != "VERIFIED" || remoteBefore != 4 || remoteAfter != 6 || !mutationAck || verifiedAt.IsZero() {
		t.Fatalf("stored verification evidence = %s %d->%d ack=%v at=%v", status, remoteBefore, remoteAfter, mutationAck, verifiedAt)
	}
	if err := h.pool.QueryRow(ctx, `SELECT pushed_version,reported_quantity FROM channel_listings WHERE id=$1::uuid`, listingID).Scan(&pushed, &reported); err != nil {
		t.Fatal(err)
	}
	if pushed != version || !reported.Valid || reported.Int64 != 6 {
		t.Fatalf("listing state after verified commit = pushed %d reported %v", pushed, reported)
	}

	blocked := PushResult{EvidenceAvailable: true, VerificationStatus: "BLOCKED", EvidenceErrorCode: "WRITE_DISABLED"}
	if err := recordAttemptEvidence(ctx, h.pool, req, blocked, errors.New("write disabled")); err != nil {
		t.Fatal(err)
	}
	var blockedStatus, blockedCode string
	if err := h.pool.QueryRow(ctx, `SELECT verification_status,error_code FROM channel_sync_evidence
		WHERE listing_id=$1::uuid ORDER BY id DESC LIMIT 1`, listingID).Scan(&blockedStatus, &blockedCode); err != nil {
		t.Fatal(err)
	}
	if blockedStatus != "BLOCKED" || blockedCode != "WRITE_DISABLED" {
		t.Fatalf("blocked attempt evidence = %s/%s", blockedStatus, blockedCode)
	}
	if err := h.pool.QueryRow(ctx, `SELECT pushed_version FROM channel_listings WHERE id=$1::uuid`, listingID).Scan(&pushed); err != nil {
		t.Fatal(err)
	}
	if pushed != version {
		t.Fatalf("a blocked attempt changed the verified version: got %d, want %d", pushed, version)
	}
}

func TestShopifyReadOnlyBaselineRequiresOrderRecoveryAndCurrentMapping(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	const channelID = "30000000-0000-4000-8000-0000000000f3"
	const listingID = "40000000-0000-4000-8000-0000000000f3"
	mustExec(t, h.db, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES($1,$2,'shopify','Shopify sandbox','website','sandbox','connected')`, channelID, shopID)
	mustExec(t, h.db, `INSERT INTO shopify_connections(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version)
		VALUES('baseline-test.myshopify.com','gid://shopify/Shop/71',$1,$2,'Baseline Test','VND','2026-10')`, shopID, channelID)
	mustExec(t, h.db, `INSERT INTO channel_listings(id,channel_id,variant_id,external_sku,external_product_id,
		external_variant_id,external_inventory_item_id,external_location_id,inventory_tracking_enabled,listed,
		quantity_basis,external_verified_at,allocation_state)
		VALUES($1,$2,$3,'SHOE-001-BLK-41','gid://shopify/Product/71','gid://shopify/ProductVariant/72',
		'gid://shopify/InventoryItem/73','gid://shopify/Location/74',true,true,'ats',clock_timestamp(),'participating')`, listingID, channelID, v41)
	var version int64
	if err := h.pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&version); err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
		VALUES($1::uuid,0,1,$2) ON CONFLICT(variant_id) DO UPDATE SET core_version=EXCLUDED.core_version`, v41, version)
	mustExec(t, h.db, `UPDATE channel_listings SET target_quantity=2,target_version=$2,target_allocation_revision=0,target_at=clock_timestamp()
		WHERE id=$1::uuid`, listingID, version)
	r := NewReconciler(h.pool, h.simulator, h.simulator, nil, nil)
	candidate := reconciliationCandidate{listingID: listingID, channelID: channelID, channelCode: "shopify", coreVersion: version}
	observed := ChannelStockSnapshot{ListingID: listingID, Quantity: 2}
	if code, err := r.recordShopifyBaseline(ctx, candidate, observed); err != nil || code != "ORDER_WEBHOOKS_REQUIRED" {
		t.Fatalf("without webhooks: code=%q err=%v", code, err)
	}
	mustExec(t, h.db, `UPDATE shopify_connections SET webhook_status='pcd_required' WHERE channel_id=$1::uuid`, channelID)
	if code, err := r.recordShopifyBaseline(ctx, candidate, observed); err != nil || code != "ORDER_WEBHOOKS_PCD_REQUIRED" {
		t.Fatalf("without protected customer data approval: code=%q err=%v", code, err)
	}
	mustExec(t, h.db, `UPDATE shopify_connections SET webhook_status='configured' WHERE channel_id=$1::uuid`, channelID)
	if code, err := r.recordShopifyBaseline(ctx, candidate, observed); err != nil || code != "ORDER_POLL_REQUIRED" {
		t.Fatalf("without order poll: code=%q err=%v", code, err)
	}
	mustExec(t, h.db, `INSERT INTO shopify_order_poll_cursors(channel_id,last_successful_poll_at)
		VALUES($1::uuid,clock_timestamp())`, channelID)
	stale := candidate
	stale.coreVersion++
	if code, err := r.recordShopifyBaseline(ctx, stale, observed); err != nil || code != "BASELINE_STALE" {
		t.Fatalf("stale core version: code=%q err=%v", code, err)
	}
	if code, err := r.recordShopifyBaseline(ctx, candidate, observed); err != nil || code != "" {
		t.Fatalf("verified read: code=%q err=%v", code, err)
	}
	var reported int64
	var pushed int64
	if err := h.pool.QueryRow(ctx, `SELECT reported_quantity,pushed_version FROM channel_listings WHERE id=$1::uuid`, listingID).Scan(&reported, &pushed); err != nil {
		t.Fatal(err)
	}
	if reported != 2 || pushed != 0 {
		t.Fatalf("read-only baseline changed listing incorrectly: reported=%d pushed_version=%d", reported, pushed)
	}
	var productID string
	if err := h.pool.QueryRow(ctx, `SELECT product_id::text FROM product_variants WHERE id=$1::uuid`, v41).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	rows, err := NewInventoryResyncService(h.pool, nil).ProductInventory(ctx, channelID, productID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 || rows[0].SKU != sku41 || !rows[0].HasBaseline || rows[0].ReportedQuantity == nil || *rows[0].ReportedQuantity != 2 {
		t.Fatalf("product inventory did not expose the Shopify baseline: %+v", rows)
	}
	mustExec(t, h.db, `UPDATE channel_listings SET reported_quantity=NULL,reported_at=NULL WHERE id=$1::uuid`, listingID)
	adapter := baselineReadAdapter{}
	router := NewAdapterRouter(h.pool, h.simulator, h.simulator, map[string]AdapterPair{
		"shopify": {Environment: "sandbox", Deliverer: adapter, Reader: adapter},
	})
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, h.db, `UPDATE shopify_connections SET webhook_status='unconfigured' WHERE channel_id=$1::uuid`, channelID)
	result, err := NewReconciler(h.pool, router, router, policy, nil).ReconcileListing(ctx, channelID, listingID)
	if err != nil || result.ErrorCode != "ORDER_WEBHOOKS_REQUIRED" {
		t.Fatalf("manual audit did not explain missing webhooks: result=%+v err=%v", result, err)
	}
	mustExec(t, h.db, `UPDATE shopify_connections SET webhook_status='configured' WHERE channel_id=$1::uuid`, channelID)
	result, err = NewReconciler(h.pool, router, router, policy, nil).ReconcileListing(ctx, channelID, listingID)
	if err != nil || result.ErrorCode != "" || result.RemoteQuantity == nil || *result.RemoteQuantity != 2 {
		t.Fatalf("manual read did not record a valid baseline: result=%+v err=%v", result, err)
	}
	if err := h.pool.QueryRow(ctx, `SELECT reported_quantity FROM channel_listings WHERE id=$1::uuid`, listingID).Scan(&reported); err != nil || reported != 2 {
		t.Fatalf("manual read baseline: reported=%d err=%v", reported, err)
	}
}
