//go:build integration

package publicationworkflows

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestInitialWorkflowSharedStock(t *testing.T) {
	t.Run("both", func(t *testing.T) { testInitialWorkflow(t, false, 20) })
	t.Run("second channel retried", func(t *testing.T) { testInitialWorkflow(t, true, 20) })
	t.Run("no online stock", func(t *testing.T) { testInitialWorkflow(t, false, 0) })
	t.Run("last unit", func(t *testing.T) { testInitialWorkflow(t, false, 1) })
}

func testInitialWorkflow(t *testing.T, retry bool, online int64) {
	d := testdb.New(t)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := d.Pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := func(query string, args ...any) string {
		t.Helper()
		var value string
		if err := d.Pool.QueryRow(ctx, query, args...).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	actor := id(`INSERT INTO users(email,password_hash,role) VALUES('workflow@example.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
	shop := id(`INSERT INTO shops(name,currency) VALUES('Test','VND') RETURNING id::text`)
	product := id(`INSERT INTO products(name,description,status,currency) VALUES('Test','T','active','VND') RETURNING id::text`)
	codes := map[string]string{}
	ready := map[string]bool{}
	selections := []ChannelSelection{}
	for _, code := range []string{"shopify", "ebay"} {
		channel := id(`INSERT INTO channels(shop_id,code,name,type,environment,status)
            VALUES($1,$2::text,$2::text,'marketplace','simulated','connected') RETURNING id::text`, shop, code)
		codes[channel] = code
		ready[channel] = true
		selections = append(selections, ChannelSelection{ChannelID: channel})
	}
	sim := syncing.NewSimulator(d.Pool)
	router := syncing.NewAdapterRouter(d.Pool, sim, sim, nil)
	resync := syncing.NewInventoryResyncService(d.Pool, router).WithAllocationReader(router)
	runner := syncing.NewAllocationOrchestrator(d.Pool, router, router, nil, nil)
	svc := NewService(d.Pool, nil, nil, nil, nil, resync, runner).WithInventoryWriteCapability(router)
	newVariant := func(sku string) previewVariant {
		v := previewVariant{sku: sku, active: true, productActive: true, hasBalance: true, onHand: 28, reserved: 2, safetyBuffer: 1, coreVersion: 1}
		v.id = id(`INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1,$2::text,$2::text,'M',100) RETURNING id::text`, product, sku)
		exec(`INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1,28,2,1,1)`, v.id)
		exec(`UPDATE variant_pos_allocations SET mode='dedicated',desired_mode='dedicated',desired_quota=3,remaining_quota=3,active_quota=3 WHERE variant_id=$1`, v.id)
		return v
	}
	fresh, old := newVariant("NEW-1"), newVariant("OLD-1")
	fresh.onHand = online + 8
	exec(`UPDATE inventory_balances SET on_hand=$2 WHERE variant_id=$1`, fresh.id, fresh.onHand)
	// Old membership at revision zero is not an invitation to change modes.
	exec(`INSERT INTO variant_allocation_state(variant_id,membership_revision,held_online) VALUES($1,0,2),($2,1,2)`, fresh.id, old.id)
	preview := func(v previewVariant) VariantAllocation {
		t.Helper()
		projection, err := svc.previewVariantAllocation(ctx, v, selections, codes, ready)
		if err != nil || !projection.CanExecute || projection.AvailableOnline != v.onHand-8 || len(projection.Items) != 2 {
			t.Fatalf("preview %+v %v", projection, err)
		}
		for _, item := range projection.Items {
			if item.Issues == nil {
				t.Fatalf("preview listing %s would send null instead of an empty issues array", item.ListingID)
			}
		}
		return projection
	}
	detail, err := products.NewRepository(d.Pool).Get(ctx, product)
	if err != nil || len(detail.Variants) != 2 || !detail.Variants[0].DefaultShared || detail.Variants[0].AvailableOnline != online || detail.Variants[1].PublicationShared {
		t.Fatalf("product variant budgets %+v err=%v", detail.Variants, err)
	}
	previous := preview(old)
	if previous.DefaultShared || previous.PolicyType != "equal" || previous.Items[0].ProposedTarget != 10 {
		t.Fatalf("old policy %+v", previous)
	}
	a := preview(fresh)
	if !a.DefaultShared || a.PolicyType != "shared" || a.Items[0].ProposedTarget != online || a.Items[1].ProposedTarget != online {
		t.Fatalf("new policy %+v", a)
	}
	version, err := svc.productVersion(ctx, product)
	if err != nil {
		t.Fatal(err)
	}
	w := workflowRow{productID: product, productVersion: version, actorID: actor, state: "allocating"}
	w.id = id(`INSERT INTO channel_publication_workflows(product_id,product_version,state,request_key,fingerprint,actor_user_id,selected_variant_ids)
        VALUES($1,$2,'allocating','wf',repeat('a',64),$3,'[]') RETURNING id::text`, product, version, actor)
	items, _ := json.Marshal(a.Items)
	exec(`INSERT INTO channel_publication_workflow_variants(workflow_id,variant_id,sku,on_hand,reserved,safety_buffer,available_to_sell,core_version,allocation_revision,
        policy_weights,preview_items,confirmed_policy_type,confirmed_online,confirmed_pos_revision) VALUES($1,$2,$3,$8,2,1,$9,1,0,'{}',$4,$5,$6,$7)`,
		w.id, fresh.id, fresh.sku, items, a.PolicyType, a.AvailableOnline, a.POSRevision, fresh.onHand, fresh.onHand-3)
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleAdmin}})
	for i, c := range selections {
		state := "published"
		if retry && i == 1 {
			state = "failed"
		}
		exec(`INSERT INTO channel_publication_workflow_channels(workflow_id,channel_id,channel_code,position,state)
           VALUES($1,$2,$3,$4,$5)`, w.id, c.ChannelID, codes[c.ChannelID], i+1, state)
	}
	listings := []string{}
	published := map[string]bool{}
	publish := func(channel string) {
		t.Helper()
		code := codes[channel]
		published[channel] = true
		listing := id(`INSERT INTO channel_listings (channel_id,variant_id,external_sku,external_product_id,external_variant_id,
            external_verified_at,quantity_basis,listed,allocation_state,external_inventory_item_id,external_location_id,inventory_tracking_enabled,
            external_offer_id,external_marketplace_id,merchant_location_key,reported_quantity,reported_at)
            VALUES ($1,$2,$3,'product','variant',clock_timestamp(),'ats',true,'joining',
            'gid://shopify/InventoryItem/501','gid://shopify/Location/601',true,'offer','EBAY_US','location',0,clock_timestamp()) RETURNING id::text`, channel, fresh.id, fresh.sku)
		listings = append(listings, listing)
		if err := sim.Report(ctx, channel, fresh.sku, 0); err != nil {
			t.Fatal(code, err)
		}
		tx, err := d.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err := outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{Published: true, ChannelID: channel, VariantID: fresh.id,
			SKU: fresh.sku, Operation: outbox.OpListed, Source: outbox.SourceChannel, CorrelationID: w.id}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	verify := func() {
		t.Helper()
		var state string
		for i := 0; i < 30 && state != "verified"; i++ {
			variants, err := svc.loadWorkerVariants(ctx, w.id)
			if err != nil {
				t.Fatal(err)
			}
			state, err = svc.advanceVariantAllocation(ctx, w, variants[0], published)
			if err != nil || state == "blocked" || state == "failed" {
				t.Fatalf("state=%s err=%v", state, err)
			}
			if _, err = runner.Step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if state != "verified" {
			t.Fatalf("state=%s", state)
		}
		for _, listing := range listings {
			stock, err := sim.ReadStock(ctx, listing)
			if err != nil || stock.Quantity != online {
				t.Fatalf("stock=%+v err=%v", stock, err)
			}
		}

	}
	publish(selections[0].ChannelID)
	second := selections[1].ChannelID
	if retry {
		verify()
		exec(`UPDATE channel_publication_workflows SET state='partial_failure' WHERE id=$1`, w.id)
		for i := 0; i < 2; i++ {
			if _, err := svc.Retry(ctx, product, w.id, second, "retry-one", RetryInput{Confirm: true}); err != nil {
				t.Fatal(err)
			}
		}
		if got := id(`SELECT allocation_generation::text FROM channel_publication_workflow_variants WHERE workflow_id=$1`, w.id); got != "2" {
			t.Fatalf("generation %s", got)
		}
		exec(`UPDATE channel_publication_workflows SET state='allocating' WHERE id=$1`, w.id)
		exec(`UPDATE channel_publication_workflow_channels SET state='published' WHERE workflow_id=$1 AND channel_id=$2`, w.id, second)
	}
	publish(second)
	verify()
}

func TestPublicationSettingsScopeAndPOS(t *testing.T) {
	d := testdb.New(t)
	ctx := t.Context()
	id := func(q string, args ...any) string {
		t.Helper()
		var id string
		if err := d.Pool.QueryRow(ctx, q, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	actor := id(`INSERT INTO users(email,password_hash,role) VALUES('settings@example.invalid',repeat('x',60),'ADMIN') RETURNING id::text`)
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleAdmin}})
	shop := id(`INSERT INTO shops(name,currency) VALUES('Test','VND') RETURNING id::text`)
	ch := id(`INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1,'shopify','Test','marketplace','simulated','connected') RETURNING id::text`, shop)
	product := id(`INSERT INTO products(name,description,status,currency) VALUES('Test','T','active','VND') RETURNING id::text`)
	for _, sku := range []string{"HM-SET-A", "HM-SET-B"} {
		v := id(`INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1,$2::text,$2::text,'M',100) RETURNING id::text`, product, sku)
		id(`INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1,12,1,1,1) RETURNING variant_id::text`, v)
	}
	repo := products.NewRepository(d.Pool)
	detail, err := repo.Get(ctx, product)
	if err != nil {
		t.Fatal(err)
	}
	a, b := detail.Variants[0], detail.Variants[1]
	if !a.CanReserveBeforePublish || !b.CanReserveBeforePublish {
		t.Fatal("expected first-publication reservations")
	}
	s := &Service{pool: d.Pool}
	var input PublicationSettings
	if err = json.Unmarshal([]byte(`{"reservations":[{"quantity":3}]}`), &input); err != nil {
		t.Fatal(err)
	}
	input.ExpectedProductVersion = detail.ProductVersion
	input.ChannelIDs = []string{ch}
	input.VariantIDs = []string{b.ID}
	input.Reservations[0].VariantID = b.ID
	input.Reservations[0].Revision = b.POSRevision
	if err = s.SaveSettings(ctx, product, input); err != nil {
		t.Fatal(err)
	}
	detail, err = repo.Get(ctx, product)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Variants[0].ExcludedChannels) != 1 || detail.Variants[0].ExcludedChannels[0] != ch || detail.Variants[0].AvailableOnline != 10 || detail.Variants[1].AvailableOnline != 7 || detail.Variants[1].POSRemaining != 3 {
		t.Fatal(detail.Variants)
	}
	input.VariantIDs = []string{a.ID, b.ID}
	if err = s.SaveSettings(ctx, product, input); err != ErrConflict {
		t.Fatal("stale POS revision", err)
	}
	if got := id(`SELECT sku FROM product_variants WHERE product_id=$1 AND publication_selected($2,product_id,id)`, product, ch); got != b.SKU {
		t.Fatal("selection rollback", got)
	}
	input.Reservations[0].Revision = detail.Variants[1].POSRevision
	*input.Reservations[0].Quantity = 11
	if err = s.SaveSettings(ctx, product, input); err != ErrConflict {
		t.Fatal("reserve exceeds ATS", err)
	}

	// A legacy simulated H&M mapping is ignored only while the variant has
	// never been sold on an external channel. A real listing must block this path.
	demo := id(`INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1,'hm-demo-a','Old demo','marketplace','simulated','connected') RETURNING id::text`, shop)
	addListing := func(channel string) {
		t.Helper()
		id(`INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,
			external_verified_at,quantity_basis,listed,allocation_state)
			VALUES ($1,$2,$3,'p1','v1',clock_timestamp(),'ats',true,'participating') RETURNING id::text`, channel, a.ID, a.SKU)
	}
	addListing(demo)
	input.ChannelIDs = nil
	input.VariantIDs = []string{a.ID}
	input.Reservations[0].VariantID = a.ID
	input.Reservations[0].Revision = a.POSRevision
	*input.Reservations[0].Quantity = 2
	if err = s.SaveSettings(ctx, product, input); err != nil {
		t.Fatal("legacy simulator", err)
	}
	if _, err = posquota.NewRepository(d.Pool).CheckSale(ctx, a.ID, 1); err != nil {
		t.Fatal("reserved sale", err)
	}
	addListing(ch)
	detail, err = repo.Get(ctx, product)
	if err != nil || detail.Variants[0].CanReserveBeforePublish {
		t.Fatal("external listing still reservable", err)
	}
	input.Reservations[0].Revision = detail.Variants[0].POSRevision
	if err = s.SaveSettings(ctx, product, input); err != ErrConflict {
		t.Fatal("must use verified plan", err)
	}
}
