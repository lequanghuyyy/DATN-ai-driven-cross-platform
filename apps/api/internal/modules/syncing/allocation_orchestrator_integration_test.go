//go:build integration

package syncing

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type allocationTestAdapter struct {
	base        *Simulator
	failChannel string
	mu          sync.Mutex
	pushed      []string
}

type allocationSnapshotReader struct {
	listingID string
	quantity  int64
}

func (r allocationSnapshotReader) ReadStock(context.Context, string) (ChannelStockSnapshot, error) {
	return ChannelStockSnapshot{ListingID: r.listingID, Quantity: r.quantity}, nil
}

func (a *allocationTestAdapter) Channel(ctx context.Context, channelID string) (string, error) {
	return a.base.Channel(ctx, channelID)
}

func (a *allocationTestAdapter) Push(ctx context.Context, request PushRequest) (PushResult, error) {
	a.mu.Lock()
	a.pushed = append(a.pushed, request.ChannelID)
	a.mu.Unlock()
	if request.ChannelID == a.failChannel {
		return PushResult{}, errors.New("allocation test write failed")
	}
	res, err := a.base.Push(ctx, request)
	if err == nil {
		res.VerificationStatus = "VERIFIED"
		res.EvidenceAvailable = true
		res.RemoteAfterKnown = true
		res.RemoteBeforeKnown = true
		res.RemoteBefore = res.Reported
		res.MutationAcknowledged = true
		res.VerifiedAt = time.Now().UTC()
	}
	return res, err
}

func (a *allocationTestAdapter) ReadStock(ctx context.Context, listingID string) (ChannelStockSnapshot, error) {
	return a.base.ReadStock(ctx, listingID)
}

func (a *allocationTestAdapter) InventoryWriteEnabled(context.Context, string) bool { return true }

func (a *allocationTestAdapter) pushes() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.pushed...)
}

func prepareAllocationOrchestratorHarness(t *testing.T, includeWooCommerce bool) (*harness, *allocationTestAdapter, map[string]string) {
	t.Helper()
	h := newHarness(t)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=7,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `UPDATE channels SET code=CASE id WHEN $1::uuid THEN 'shopify' ELSE 'ebay' END WHERE id IN ($1::uuid,$2::uuid)`, channelA, channelB)
	mustExec(t, h.db, `UPDATE channel_listings SET external_sku=$2,external_product_id='allocation-product',
		external_variant_id='allocation-variant',external_verified_at=clock_timestamp(),quantity_basis='ats',listed=true,
		allocation_state='participating'
		WHERE channel_id=$1::uuid AND variant_id=$3::uuid`, channelA, sku41, v41)
	mustExec(t, h.db, `UPDATE channel_listings SET external_sku=$2,external_product_id='allocation-product',
		external_variant_id='allocation-variant',external_offer_id='allocation-offer',external_marketplace_id='EBAY_US',
		merchant_location_key='allocation-location',external_verified_at=clock_timestamp(),quantity_basis='ats',listed=true,
		allocation_state='excluded' WHERE channel_id=$1::uuid AND variant_id=$3::uuid`, channelB, sku41, v41)
	mustExec(t, h.db, `UPDATE channel_listings SET external_inventory_item_id='gid://shopify/InventoryItem/101',
		external_location_id='gid://shopify/Location/201',inventory_tracking_enabled=true WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelA, v41)
	listings := map[string]string{}
	for _, channelID := range []string{channelA, channelB} {
		var listingID string
		if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelID, v41).Scan(&listingID); err != nil {
			t.Fatal(err)
		}
		listings[channelID] = listingID
	}
	if includeWooCommerce {
		mustExec(t, h.db, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
			VALUES($1::uuid,$2::uuid,'woocommerce','WooCommerce','marketplace','simulated','connected')`, channelC, shopID)
		mustExec(t, h.db, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,
			external_variant_id,external_verified_at,listed,quantity_basis,woocommerce_stock_managed,allocation_state)
			VALUES($1::uuid,$2::uuid,$3,'allocation-product','wc:v:402:502',clock_timestamp(),true,'ats',true,'excluded')`, channelC, v41, sku41)
		var listingID string
		if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelC, v41).Scan(&listingID); err != nil {
			t.Fatal(err)
		}
		listings[channelC] = listingID
	}
	if err := h.simulator.Report(ctx, channelA, sku41, 7); err != nil {
		t.Fatal(err)
	}
	if err := h.simulator.Report(ctx, channelB, sku41, 0); err != nil {
		t.Fatal(err)
	}
	if includeWooCommerce {
		if err := h.simulator.Report(ctx, channelC, sku41, 0); err != nil {
			t.Fatal(err)
		}
	}
	adapter := &allocationTestAdapter{base: h.simulator}
	return h, adapter, listings
}

func TestAllocationPreflightPersistsVerifiedZeroForNewShopifyListing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	mustExec(t, h.db, `UPDATE channel_listings SET listed=false,allocation_state='excluded' WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES($1::uuid,$2::uuid,'shopify','Shopify sandbox','website','sandbox','connected')`, channelC, shopID)
	mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=7,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, v41)
	mustExec(t, h.db, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
		external_inventory_item_id,external_location_id,inventory_tracking_enabled,external_verified_at,quantity_basis,listed,allocation_state)
		VALUES($1::uuid,$2::uuid,$3,'gid://shopify/Product/71','gid://shopify/ProductVariant/72',
		'gid://shopify/InventoryItem/73','gid://shopify/Location/74',true,clock_timestamp(),'ats',true,'joining')`, channelC, v41, sku41)
	var listingID string
	if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelC, v41).Scan(&listingID); err != nil {
		t.Fatal(err)
	}
	adapter := &allocationTestAdapter{base: h.simulator}
	preview := previewAllocationOrFail(t, h, adapter, []string{listingID})
	orchestrator := NewAllocationOrchestrator(h.pool, adapter, allocationSnapshotReader{listingID: listingID}, nil, nil)
	if _, err := orchestrator.StartAllocation(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var reported int64
	var reportedAt bool
	var status, phase string
	if err := h.pool.QueryRow(ctx, `SELECT l.reported_quantity,l.reported_at IS NOT NULL,p.status,p.execution_phase
		FROM channel_listings l JOIN allocation_plans p ON p.variant_id=l.variant_id
		WHERE l.id=$1::uuid AND p.id=$2::uuid`, listingID, preview.ID).Scan(&reported, &reportedAt, &status, &phase); err != nil {
		t.Fatal(err)
	}
	if reported != 0 || !reportedAt || status != "applying" || phase != "decreasing" {
		t.Fatalf("preflight did not persist its verified Shopify zero baseline before allocation: reported=%d reportedAt=%v status=%s phase=%s", reported, reportedAt, status, phase)
	}
}

func TestAllocationPreflightEstablishesFirstZeroBaseline(t *testing.T) {
	for _, tc := range []struct{ code, environment, state string }{
		{"shopify", "sandbox", "participating"},
		{"lazada", "production", "joining"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			mustExec(t, h.db, `UPDATE channel_listings SET listed=false,allocation_state='excluded' WHERE variant_id=$1::uuid`, v41)
			mustExec(t, h.db, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
				VALUES($1::uuid,$2::uuid,$3,'Baseline Test','marketplace',$4,'connected')`, channelC, shopID, tc.code, tc.environment)
			mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=7,reserved=0,safety_buffer=0 WHERE variant_id=$1::uuid`, v41)
			mustExec(t, h.db, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
				external_inventory_item_id,external_location_id,inventory_tracking_enabled,external_verified_at,quantity_basis,listed,allocation_state)
				VALUES($1::uuid,$2::uuid,$3,'gid://shopify/Product/71','gid://shopify/ProductVariant/72',
				'gid://shopify/InventoryItem/73','gid://shopify/Location/74',true,clock_timestamp(),'ats',true,$4)`,
				channelC, v41, sku41, tc.state)
			if tc.code == "lazada" {
				mustExec(t, h.db, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status)
					VALUES($1::uuid,$2::uuid,'baseline-seller','vn','connected')`, channelC, shopID)
				mustExec(t, h.db, `UPDATE channel_listings SET external_product_id='71',external_variant_id='72',
					external_inventory_item_id=NULL,external_location_id=NULL,inventory_tracking_enabled=NULL
					WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelC, v41)
			} else {
				mustExec(t, h.db, `INSERT INTO shopify_connections(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,webhook_status)
					VALUES('allocation-baseline.myshopify.com','gid://shopify/Shop/71',$1::uuid,$2::uuid,'Baseline Test','VND','2026-10','configured')`, shopID, channelC)
				mustExec(t, h.db, `INSERT INTO shopify_order_poll_cursors(channel_id,last_successful_poll_at)
					VALUES($1::uuid,clock_timestamp())`, channelC)
			}
			var listingID string
			if err := h.pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid AND variant_id=$2::uuid`, channelC, v41).Scan(&listingID); err != nil {
				t.Fatal(err)
			}
			adapter := &allocationTestAdapter{base: h.simulator}
			if tc.code == "lazada" {
				policy, err := NewQuotaPolicy(nil)
				if err != nil {
					t.Fatal(err)
				}
				blocked, err := NewInventoryResyncService(h.pool, adapter).WithAllocation(policy).
					PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: v41, ListingIDs: []string{listingID}})
				if err != nil || blocked.CanExecute || !slices.Contains(blocked.Issues, "LAZADA_ORDER_POLL_NOT_READY") {
					t.Fatalf("automatic Lazada allocation was not blocked without an order poll: issues=%+v err=%v", blocked.Issues, err)
				}
				manual, err := NewInventoryResyncService(h.pool, adapter).WithAllocation(policy).
					PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: v41, ListingIDs: []string{listingID}, Interactive: true})
				if err != nil {
					t.Fatal(err)
				}
				if !manual.CanExecute {
					t.Fatalf("ADMIN-confirmed Lazada allocation was blocked without an order poll: %+v", manual.Issues)
				}
				mustExec(t, h.db, `INSERT INTO lazada_order_poll_checkpoints(channel_id,cursor_at,last_success_at)
					VALUES($1::uuid,clock_timestamp(),NULL)`, channelC)
				mustExec(t, h.db, `UPDATE lazada_order_poll_checkpoints SET last_error_code='SellerNotVerified' WHERE channel_id=$1::uuid`, channelC)
				blocked, err = NewInventoryResyncService(h.pool, adapter).WithAllocation(policy).
					PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: v41, ListingIDs: []string{listingID}})
				if err != nil || blocked.CanExecute || !slices.Contains(blocked.Issues, "LAZADA_SELLER_NOT_VERIFIED") {
					t.Fatalf("automatic Lazada allocation hid seller verification error: issues=%+v err=%v", blocked.Issues, err)
				}
				manual, err = NewInventoryResyncService(h.pool, adapter).WithAllocation(policy).
					PreviewAllocation(ctx, AllocationPreviewRequest{VariantID: v41, ListingIDs: []string{listingID}, Interactive: true})
				if err != nil {
					t.Fatal(err)
				}
				if !manual.CanExecute {
					t.Fatalf("ADMIN-confirmed Lazada allocation was blocked by seller order verification: %+v", manual.Issues)
				}
				mustExec(t, h.db, `UPDATE lazada_order_poll_checkpoints SET last_success_at=clock_timestamp(),last_error_code=NULL
					WHERE channel_id=$1::uuid`, channelC)
			}
			preview := previewAllocationOrFail(t, h, adapter, []string{listingID})
			orchestrator := NewAllocationOrchestrator(h.pool, adapter, allocationSnapshotReader{listingID: listingID}, nil, nil)
			if _, err := orchestrator.StartAllocation(ctx, preview.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := orchestrator.Step(ctx); err != nil {
				t.Fatal(err)
			}
			var reported int64
			var status string
			if err := h.pool.QueryRow(ctx, `SELECT l.reported_quantity,p.status FROM channel_listings l JOIN allocation_plans p ON p.variant_id=l.variant_id
				WHERE l.id=$1::uuid AND p.id=$2::uuid`, listingID, preview.ID).Scan(&reported, &status); err != nil {
				t.Fatal(err)
			}
			if reported != 0 || status != "applying" {
				t.Fatalf("first zero baseline was not established: reported=%d status=%s", reported, status)
			}
		})
	}
}

func previewAllocationOrFail(t *testing.T, h *harness, adapter *allocationTestAdapter, listingIDs []string) AllocationPlanPreview {
	t.Helper()
	policy, err := NewQuotaPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	service := NewInventoryResyncService(h.pool, adapter).WithAllocation(policy)
	preview, err := service.PreviewAllocation(context.Background(), AllocationPreviewRequest{VariantID: v41, ListingIDs: listingIDs})
	if err != nil {
		t.Fatal(err)
	}
	if !preview.CanExecute {
		t.Fatalf("preview is not executable: %+v", preview.Issues)
	}
	return preview
}

func TestAllocationOrchestratorPersistsReduceBeforeIncreaseAndResumesAfterRestart(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, true)
	ctx := context.Background()
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA], listings[channelB], listings[channelC]})
	want := map[string]int64{listings[channelA]: 2, listings[channelB]: 3, listings[channelC]: 2}
	for _, item := range preview.Items {
		if item.WillParticipate && item.ProposedQuantity != want[item.ListingID] {
			t.Fatalf("preview target for %s = %d, want %d", item.ChannelCode, item.ProposedQuantity, want[item.ListingID])
		}
	}
	orchestrator := NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
	if _, err := orchestrator.StartAllocation(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.Step(ctx); err != nil {
		t.Fatalf("prepare execution steps: %v", err)
	}
	var pendingUnobserved int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM allocation_execution_steps
		WHERE plan_id=$1::uuid AND status='pending' AND observed_quantity IS NULL`, preview.ID).Scan(&pendingUnobserved); err != nil {
		t.Fatal(err)
	}
	if pendingUnobserved == 0 {
		t.Fatal("the first execution step must exercise a pending NULL observation")
	}
	for i := 0; i < 3; i++ {
		if _, err := orchestrator.Step(ctx); err != nil {
			t.Fatalf("step before restart %d: %v", i, err)
		}
	}
	remoteShopify, err := h.simulator.ReadStock(ctx, listings[channelA])
	if err != nil || remoteShopify.Quantity != 2 {
		t.Fatalf("Shopify decrease before restart = %+v, %v", remoteShopify, err)
	}
	remoteEbay, err := h.simulator.ReadStock(ctx, listings[channelB])
	if err != nil || remoteEbay.Quantity != 0 {
		t.Fatalf("eBay increased before decrease verification: %+v, %v", remoteEbay, err)
	}

	// A fresh service instance represents a restarted worker. It reads the persisted phase and
	// step evidence instead of rebuilding the allocation from the original request.
	restarted := NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
	for i := 0; i < 30; i++ {
		if _, err := restarted.Step(ctx); err != nil {
			t.Fatalf("step after restart %d: %v", i, err)
		}
		execution, err := restarted.GetAllocationExecution(ctx, preview.ID)
		if err != nil {
			t.Fatal(err)
		}
		if execution.Status == "completed" {
			break
		}
		if i == 29 {
			t.Fatalf("allocation did not complete after restart: %+v", execution)
		}
	}
	if got, wantOrder := adapter.pushes(), []string{channelA, channelB, channelC}; len(got) != len(wantOrder) || got[0] != wantOrder[0] || got[1] != wantOrder[1] || got[2] != wantOrder[2] {
		t.Fatalf("push order = %v, want decrease Shopify before eBay and WooCommerce increases %v", got, wantOrder)
	}
	for channelID, listingID := range listings {
		remote, err := h.simulator.ReadStock(ctx, listingID)
		if err != nil || remote.Quantity != want[listingID] {
			t.Fatalf("remote stock for %s = %+v, %v; want %d", channelID, remote, err, want[listingID])
		}
	}
	execution, err := restarted.GetAllocationExecution(ctx, preview.ID)
	if err != nil {
		t.Fatal(err)
	}
	if execution.Status != "completed" || execution.Phase != "completed" || len(execution.Steps) != 3 {
		t.Fatalf("completed execution lacks persisted step state: %+v", execution)
	}
	for _, step := range execution.Steps {
		if step.Status != "verified" || step.FinalVerifiedAt == "" || step.FinalObservedQuantity == nil || *step.FinalObservedQuantity != want[step.ListingID] {
			t.Fatalf("step lacks final read-back evidence: %+v", step)
		}
	}
	var coreVersion int64
	if err := h.pool.QueryRow(ctx, `SELECT version FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&coreVersion); err != nil {
		t.Fatal(err)
	}
	if coreVersion != preview.CoreVersion {
		t.Fatalf("allocation changed physical Core version: %d -> %d", preview.CoreVersion, coreVersion)
	}
}

func TestAllocationOnlyChecksAndUpdatesSelectedChannels(t *testing.T) {
	t.Run("unselected broken channel is ignored", func(t *testing.T) {
		h, adapter, listings := prepareAllocationOrchestratorHarness(t, true)
		ctx := context.Background()
		mustExec(t, h.db, `UPDATE inventory_balances SET on_hand=8 WHERE variant_id=$1::uuid`, v41)
		mustExec(t, h.db, `UPDATE channels SET status='disconnected' WHERE id=$1::uuid`, channelC)
		mustExec(t, h.db, `UPDATE channel_listings SET allocation_state='participating' WHERE id=$1::uuid`, listings[channelC])
		preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA]})
		if len(preview.Items) != 1 || preview.Items[0].ListingID != listings[channelA] {
			t.Fatalf("preview included unselected listing: %+v", preview.Items)
		}
		orchestrator := NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
		if _, err := orchestrator.StartAllocation(ctx, preview.ID); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 30; i++ {
			if _, err := orchestrator.Step(ctx); err != nil {
				t.Fatal(err)
			}
			execution, err := orchestrator.GetAllocationExecution(ctx, preview.ID)
			if err != nil {
				t.Fatal(err)
			}
			if execution.Status == "completed" {
				if !slices.Equal(adapter.pushes(), []string{channelA}) {
					t.Fatalf("updated channels = %v", adapter.pushes())
				}
				var state, target string
				if err := h.pool.QueryRow(ctx, `SELECT allocation_state,COALESCE(target_quantity::text,'') FROM channel_listings WHERE id=$1::uuid`, listings[channelC]).Scan(&state, &target); err != nil {
					t.Fatal(err)
				}
				if state != "participating" || target != "" {
					t.Fatalf("unselected listing changed: state=%s target=%s", state, target)
				}
				return
			}
			if execution.Status == "paused" || execution.Status == "blocked" {
				t.Fatalf("unexpected failure: %+v", execution)
			}
		}
		t.Fatal("allocation did not complete")
	})
	t.Run("selected broken channel remains blocked", func(t *testing.T) {
		h, adapter, listings := prepareAllocationOrchestratorHarness(t, true)
		mustExec(t, h.db, `UPDATE channels SET status='disconnected' WHERE id=$1::uuid`, channelC)
		policy, err := NewQuotaPolicy(nil)
		if err != nil {
			t.Fatal(err)
		}
		service := NewInventoryResyncService(h.pool, adapter).WithAllocation(policy)
		preview, err := service.PreviewAllocation(context.Background(), AllocationPreviewRequest{VariantID: v41, ListingIDs: []string{listings[channelA], listings[channelC]}})
		if err != nil {
			t.Fatal(err)
		}
		if preview.CanExecute || len(preview.Items) != 2 {
			t.Fatalf("selected broken channel did not block preview: %+v", preview)
		}
		for _, item := range preview.Items {
			if item.ListingID == listings[channelC] && !slices.Contains(item.Issues, "CHANNEL_UNAVAILABLE") {
				t.Fatalf("selected channel has no blocker: %+v", item)
			}
		}
	})
}

func TestAllocationOrchestratorBlocksIncreaseWhenDecreaseFails(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	adapter.failChannel = channelA
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA], listings[channelB]})
	orchestrator := NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
	if _, err := orchestrator.StartAllocation(context.Background(), preview.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := orchestrator.Step(context.Background()); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	execution, err := orchestrator.GetAllocationExecution(context.Background(), preview.ID)
	if err != nil {
		t.Fatal(err)
	}
	if execution.Status != "applying" || len(execution.Steps) != 2 || execution.Steps[0].Direction != "decrease" || execution.Steps[0].Status != "awaiting_verification" {
		t.Fatalf("failed decrease was not left awaiting verification: %+v", execution)
	}
	if pushes := adapter.pushes(); len(pushes) != 1 || pushes[0] != channelA {
		t.Fatalf("an increase ran after the decrease failed: push order %v", pushes)
	}
	remoteEbay, readErr := h.simulator.ReadStock(context.Background(), listings[channelB])
	if readErr != nil || remoteEbay.Quantity != 0 {
		t.Fatalf("eBay quantity changed after decrease failure: %+v, %v", remoteEbay, readErr)
	}
}

func TestAllocationOrchestratorPausesForUnimportedWooCommerceOrder(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, true)
	preview := previewAllocationOrFail(t, h, adapter, []string{listings[channelA], listings[channelB], listings[channelC]})
	mustExec(t, h.db, `INSERT INTO inbound_order_events
		(shop_id,channel_id,external_order_id,external_event_id,event_type,external_status,event_timestamp,currency,payload,payload_fingerprint,status)
		VALUES ($1::uuid,$2::uuid,'pending-woo-order','pending-woo-event','created','processing',clock_timestamp(),'VND',jsonb_build_object('lines',jsonb_build_array(jsonb_build_object('sku',$3::text))),repeat('0',64),'received')`, shopID, channelC, sku41)
	orchestrator := NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
	if _, err := orchestrator.StartAllocation(context.Background(), preview.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	execution, err := orchestrator.GetAllocationExecution(context.Background(), preview.ID)
	if err != nil {
		t.Fatal(err)
	}
	if execution.Status != "paused" || execution.LastError == "" || len(adapter.pushes()) != 0 {
		t.Fatalf("pending WooCommerce order did not stop the plan before writes: status=%s error=%q pushes=%v",
			execution.Status, execution.LastError, adapter.pushes())
	}
}

func TestStartingANewerAllocationSupersedesTheOlderPlanForThatVariant(t *testing.T) {
	h, adapter, listings := prepareAllocationOrchestratorHarness(t, false)
	ids := []string{listings[channelA], listings[channelB]}
	older := previewAllocationOrFail(t, h, adapter, ids)
	newer := previewAllocationOrFail(t, h, adapter, ids)
	orchestrator := NewAllocationOrchestrator(h.pool, adapter, adapter, nil, nil)
	if _, err := orchestrator.StartAllocation(context.Background(), older.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.StartAllocation(context.Background(), newer.ID); err != nil {
		t.Fatal(err)
	}
	oldExecution, err := orchestrator.GetAllocationExecution(context.Background(), older.ID)
	if err != nil {
		t.Fatal(err)
	}
	newExecution, err := orchestrator.GetAllocationExecution(context.Background(), newer.ID)
	if err != nil {
		t.Fatal(err)
	}
	var openPlans int64
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM allocation_plans
		WHERE variant_id=$1::uuid AND status IN ('applying','paused','blocked')`, v41).Scan(&openPlans); err != nil {
		t.Fatal(err)
	}
	if oldExecution.Status != "superseded" || newExecution.Status != "applying" || openPlans != 1 || len(adapter.pushes()) != 0 {
		t.Fatalf("same-variant plans overlap or overwrite: older=%s newer=%s open=%d pushes=%v",
			oldExecution.Status, newExecution.Status, openPlans, adapter.pushes())
	}
}
