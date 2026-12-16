//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newHandoffFour(t *testing.T) *handoffFixture {
	t.Helper()
	f := newSessionFixture(t)
	ctx := context.Background()
	core := unifiedVariant(t, f)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,0,0,0,1)`, core)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO variant_pos_allocations(variant_id,mode,remaining_quota) VALUES($1::uuid,'shared',0) ON CONFLICT(variant_id) DO UPDATE SET remaining_quota=0`, core)
	shopify, _ := sessionShopifyFixture(t, f)
	tiki := newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'tiki','Tiki fixture','marketplace','production','connected')`, tiki, f.shop)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO tiki_connections(channel_id,shop_id,seller_id,sid,seller_name,status,credential_fingerprint) VALUES($1::uuid,$2::uuid,'5678','authored-sid','Authored','connected','authored-fingerprint')`, tiki, f.shop)
	se := f.create(t, f.woo, f.lazadaA, shopify, tiki)
	readers := map[string]NativeReader{}
	var woo *cutoverNative
	for _, scope := range se.Scopes {
		platform := scope.Platform
		price := "100"
		observed := map[string]int64{"woocommerce": 18, "lazada": 15, "shopify": 20, "tiki": 12}[platform]
		v := VariantSnapshot{ProductID: "200", VariantID: "201", SKU: "SELLER-" + platform, Title: "Shirt", Status: "active", Currency: "VND", Price: &price, Stock: cutoverN(observed), Attributes: map[string]string{"Color": "BLACK", "Size": "M"}, RawAllowed: map[string]json.RawMessage{}, ImageURLs: []string{}, Images: []ImageObservation{}, ReasonCodes: []string{}, SourceAt: orderDBTime(t, f).Add(-time.Hour).Truncate(time.Microsecond)}
		meta := map[string]string{"source_platform": platform}
		key := ""
		g := int64(1)
		switch platform {
		case "woocommerce":
			v.VariantID = "wc:p:200"
			v.Status = "publish"
			meta["stock_mode"] = "managed"
			meta["backorders"] = "no"
			meta["product_type"] = "simple"
			key = "http://fixture.invalid"
		case "lazada":
			meta["fbl"] = "false"
			meta["warehouse_mode"] = "dropshipping"
			key = "seller-0|vn"
		case "shopify":
			delete(meta, "source_platform")
			v.ProductID = "gid://shopify/Product/100"
			v.VariantID = "gid://shopify/ProductVariant/200"
			meta["inventory_item_gid"] = "gid://shopify/InventoryItem/300"
			meta["selected_location_gid"] = "gid://shopify/Location/400"
			meta["inventory_tracked"] = "true"
			meta["shop_gid"] = "gid://shopify/Shop/888"
			key = meta["shop_gid"]
		case "tiki":
			v.ProductID = "800"
			v.VariantID = "800"
			meta["tiki_sku"] = "TIKI800"
			meta["identity_kind"] = "product"
			meta["inventory_type"] = "backorder"
			v.Stock = nil
			v.RawAllowed["source_inventory"] = handoffJSON([]SourceInventory{{Warehouse: "90", Kind: "seller", Sellable: cutoverN(12), Available: cutoverN(12), Reserved: cutoverN(0)}, {Warehouse: "outside", Kind: "seller", Sellable: cutoverN(999), Available: cutoverN(999), Reserved: cutoverN(0)}})
			key = "5678"
		}
		v.RawAllowed["source_metadata"] = handoffJSON(meta)
		if _, e := validateVariant(v); e != nil {
			t.Fatal("invalid authored snapshot", platform, e)
		}
		no := false
		total := "300"
		at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
		d := OrderDelivery{ShopID: f.shop, ChannelID: scope.ChannelID, AccountKey: key, Environment: scope.Environment, Generation: g, Source: "backfill", DeliveryKey: "four-list", Order: OrderEvidence{ExternalOrderID: "OPEN22", Revision: "1", SourceAt: v.SourceAt, CreatedAt: &at, State: "open", Status: "pending", Currency: "VND", Total: &total, Test: &no, Redaction: "PII_NOT_REQUESTED", LinesComplete: true, ExpectedLineCount: 1, Lines: []OrderLineEvidence{{ID: "native-old-line", ProductID: v.ProductID, VariantID: v.VariantID, SKU: v.SKU, Status: "pending", Quantity: 3, UnitPrice: &price, LineTotal: &total, Fulfilled: cutoverN(0), Cancelled: cutoverN(0)}}}}
		n := &cutoverNative{variant: v, delivery: d}
		n.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("native write during source read")
				w.WriteHeader(405)
				return
			}
			switch r.URL.Path {
			case "/catalog":
				json.NewEncoder(w).Encode(n.variant)
			case "/orders":
				ds := []OrderDelivery{}
				if platform == "woocommerce" {
					ds = append(ds, n.delivery, cutoverClosed(n.delivery))
				}
				json.NewEncoder(w).Encode(ds)
			case "/detail":
				d := n.delivery
				if r.URL.Query().Get("id") != d.Order.ExternalOrderID {
					d = cutoverClosed(d)
				}
				json.NewEncoder(w).Encode(d)
			default:
				w.WriteHeader(404)
			}
		}))
		t.Cleanup(n.server.Close)
		readers[platform] = handoffNative{n}
		if platform == "woocommerce" {
			woo = n
		}
	}
	coordinator := NewScanCoordinator(f.s, NewOrderIntake(f.db.Pool), readers)
	pages := map[string]PageReader{}
	for key := range readers {
		pages[key] = coordinator
	}
	scanTicks(t, NewSessionWorker(f.s, pages), 48)
	var ids []string
	rows, e := f.db.Pool.Query(ctx, `SELECT id::text FROM onboarding_variant_snapshots ORDER BY id`)
	if e != nil {
		t.Fatal(e)
	}
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 4 {
		t.Fatal("incomplete staging", len(ids))
	}
	r := &reviewFixture{f: f, service: NewReviewService(f.db.Pool, nil), session: se, core: core, ids: ids}
	choice := r.choice(ids...)
	choice.Kind = "match"
	choice.Target = &ReviewTarget{"core", core}
	choice.MetadataSourceID = core
	decision, e := r.service.Decide(ctx, f.admin, se.ID, "four-review", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "match", Choices: []ReviewChoice{choice}, SupersedesIDs: []string{}})
	if e != nil {
		t.Fatal(e)
	}
	rr := reviewApprove(t, r, decision.ReviewRevision, decision.ID)
	cs := NewCatalogService(f.db.Pool, readers)
	ci := CatalogPreviewInput{ReviewScopeInput: r.scope(rr.ReviewRevision), DecisionIDs: []string{decision.ID}}
	cp, e := cs.CatalogPreview(ctx, f.admin, se.ID, "four-catalog-preview", ci)
	if e != nil {
		t.Fatal(e)
	}
	receipt, e := cs.CatalogCommit(ctx, f.admin, se.ID, "four-catalog", CatalogCommitInput{CatalogPreviewInput: ci, PreviewID: cp.ID, Digest: cp.Digest, ConfirmCatalogOnly: true})
	if e != nil {
		t.Fatal(e)
	}
	if len(receipt.Changes) != 1 || receipt.Changes[0].Blocked || len(receipt.Changes[0].Links) != 4 {
		t.Fatalf("catalog: %+v", receipt)
	}
	mustSessionSQL(t, f.db.Pool, `UPDATE tiki_listing_metadata SET warehouse_id='90',scope_generation=1,scope_verified_at=clock_timestamp() WHERE channel_id=$1::uuid`, tiki)
	c := &cutoverFixture{f: f, s: NewCutoverService(f.db.Pool), se: se, variant: core, n: woo}
	c.in = CutoverInput{ShopID: f.shop, ExpectedRevision: se.Revision, Counts: []CutoverCount{{VariantID: core, PhysicalCount: cutoverN(50), CountBasis: "core_physical_including_unshipped"}}}
	initial := map[string]int64{}
	var tikiListing string
	for _, l := range receipt.Changes[0].Links {
		var platform string
		if e := f.db.Pool.QueryRow(ctx, `SELECT code FROM channels WHERE id=$1::uuid`, l.ChannelID).Scan(&platform); e != nil {
			t.Fatal(e)
		}
		quantity := map[string]int64{"woocommerce": 12, "lazada": 15, "shopify": 12, "tiki": 8}[platform]
		c.in.Targets = append(c.in.Targets, CutoverTargetInput{ListingID: l.ListingID, Quantity: quantity})
		initial[l.ListingID] = map[string]int64{"woocommerce": 18, "lazada": 15, "shopify": 20, "tiki": 12}[platform]
		if platform == "woocommerce" {
			c.listing = l.ListingID
		}
		if platform == "tiki" {
			tikiListing = l.ListingID
		}
	}
	p := c.preview(t, "four-count")
	if !p.Reviewable || p.Rows[0].ProjectedATS != 47 {
		t.Fatalf("four-preview %+v", p.Rows)
	}
	now := orderDBTime(t, f)
	in := HandoffConfirmInput{ShopID: f.shop, ExpectedRevision: se.Revision, PreviewID: p.ID, Digest: p.Digest, VariantIDs: []string{core}, WindowFrom: now, WindowTo: now.Add(5 * time.Minute), ControlAllBudgetListings: true, ConfirmCoreEffects: true, ConfirmOpenOrders: true, TikiZeroListingIDs: []string{tikiListing}}
	service := NewHandoffService(f.db.Pool)
	service.AllowTikiImport = true // explicit isolated test flag; never change runtime config
	provider := newHandoffHTTP(t, c)
	provider.qty = initial
	return &handoffFixture{c: c, s: service, p: provider, w: NewHandoffWorker(service, provider, readers), in: in}
}
func TestHandoffFourChannelsAndTikiZero(t *testing.T) {
	h := newHandoffFour(t)
	h.s.AllowTikiImport = false
	if _, e := h.s.ConfirmHandoff(context.Background(), h.c.f.admin, h.c.se.ID, "tiki-import-off", h.in); e == nil {
		t.Fatal("Tiki activated without live order import")
	} else {
		var blocked *handoffBlocked
		if !errors.As(e, &blocked) || blocked.Code != "TIKI_ORDER_IMPORT_DISABLED" {
			t.Fatal(e)
		}
	}
	h.s.AllowTikiImport = true
	in := h.in
	in.TikiZeroListingIDs = nil
	if _, e := h.s.ConfirmHandoff(context.Background(), h.c.f.admin, h.c.se.ID, "no-tiki-consent", in); e == nil {
		t.Fatal("Tiki zero without approval")
	}
	h.confirm(t)
	h.run(t)
	h.assertCore(t)
	var active int
	h.c.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM channel_listings WHERE listed AND allocation_state='participating' AND external_sku<> (SELECT sku FROM product_variants WHERE id=$1::uuid)`, h.c.variant).Scan(&active)
	if active != 4 {
		t.Fatal(active)
	}
	// All reductions (Woo18→12, Shopify20→12, Tiki12→0) precede Tiki0→8.
	if fmt.Sprint(h.p.writes) != "[12 12 0 8]" && fmt.Sprint(h.p.writes) != "[12 0 12 8]" && fmt.Sprint(h.p.writes) != "[0 12 12 8]" {
		t.Fatal(h.p.writes)
	}
	var total int64
	h.c.f.db.Pool.QueryRow(context.Background(), `SELECT sum(target_quantity) FROM channel_listings WHERE variant_id=$1::uuid`, h.c.variant).Scan(&total)
	if total != 47 {
		t.Fatal("over-allocation", total)
	}
	// Refresh the source through a new worker scan, keeping the original approved
	// snapshots immutable. Only Woo joins the second write plan; old quotas total35.
	ctx := context.Background()
	for platform, reader := range h.w.Readers {
		n := reader.(handoffNative).cutoverNative
		q := map[string]int64{"woocommerce": 12, "lazada": 15, "shopify": 12, "tiki": 8}[platform]
		if platform == "tiki" {
			n.variant.RawAllowed["source_inventory"] = handoffJSON([]SourceInventory{{Warehouse: "90", Kind: "seller", Sellable: cutoverN(q), Available: cutoverN(q), Reserved: cutoverN(0)}})
		} else {
			n.variant.Stock = cutoverN(q)
		}
	}
	if _, e := h.c.f.s.Command(ctx, h.c.f.admin, h.c.se.ID, "completed-scan-close", "cancel", SessionCommand{ShopID: h.c.f.shop, ExpectedRevision: h.c.se.Revision}); e != nil {
		t.Fatal(e)
	}
	ids := []string{}
	for _, sc := range h.c.se.Scopes {
		ids = append(ids, sc.ChannelID)
	}
	rescanStockBefore := handoffStockSnapshot(t, h.c.f)
	var variantsBefore, ordersBefore int
	if e := h.c.f.db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM product_variants),(SELECT count(*) FROM orders)`).Scan(&variantsBefore, &ordersBefore); e != nil {
		t.Fatal(e)
	}
	se := h.c.f.create(t, ids...)
	coordinator := NewScanCoordinator(h.c.f.s, NewOrderIntake(h.c.f.db.Pool), h.w.Readers)
	pages := map[string]PageReader{}
	for key := range h.w.Readers {
		pages[key] = coordinator
	}
	scanTicks(t, NewSessionWorker(h.c.f.s, pages), 48)
	var variantsAfter, ordersAfter int
	if e := h.c.f.db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM product_variants),(SELECT count(*) FROM orders)`).Scan(&variantsAfter, &ordersAfter); e != nil {
		t.Fatal(e)
	}
	if variantsBefore != variantsAfter || ordersBefore != ordersAfter || rescanStockBefore != handoffStockSnapshot(t, h.c.f) {
		t.Fatal("real worker rescan duplicated variant/order/movement", variantsBefore, variantsAfter, ordersBefore, ordersAfter)
	}
	t.Logf("Real4-channel worker rescan: variants %d→%d, orders %d→%d, stock/version/adjustments/commands/reservations/outbox/items unchanged. Separate fixture before a new live order.", variantsBefore, variantsAfter, ordersBefore, ordersAfter)
	h.c.se = se
	h.c.in.ExpectedRevision = se.Revision
	h.c.in.Targets = []CutoverTargetInput{{ListingID: h.c.listing, Quantity: 12}}
	p := h.c.preview(t, "only-woo-count")
	if !p.Reviewable || p.Rows[0].ProjectedATS != 47 {
		t.Fatalf("add channel preview %+v", p.Rows)
	}
	outside := map[string]string{}
	for _, target := range p.Rows[0].Targets {
		if !target.InWriteScope {
			var proof string
			h.c.f.db.Pool.QueryRow(ctx, `SELECT jsonb_build_array(target_quantity,target_allocation_revision,listed,allocation_state)::text FROM channel_listings WHERE id=$1::uuid`, target.ListingID).Scan(&proof)
			outside[target.ListingID] = proof
		}
	}
	if len(outside) != 3 {
		t.Fatal("outside budget lost", outside)
	}
	now := orderDBTime(t, h.c.f)
	h.in.PreviewID = p.ID
	h.in.Digest = p.Digest
	h.in.ExpectedRevision = se.Revision
	h.in.WindowFrom = now
	h.in.WindowTo = now.Add(5 * time.Minute)
	h.in.TikiZeroListingIDs = nil
	h.p.writes = nil
	h.confirm(t)
	h.run(t)
	h.assertCore(t)
	if len(h.p.writes) != 0 {
		t.Fatal("old quota reset", h.p.writes)
	}
	for id, proof := range outside {
		var actual string
		h.c.f.db.Pool.QueryRow(ctx, `SELECT jsonb_build_array(target_quantity,target_allocation_revision,listed,allocation_state)::text FROM channel_listings WHERE id=$1::uuid`, id).Scan(&actual)
		if actual != proof {
			t.Fatal("outside membership/quota changed", id)
		}
	}
}
