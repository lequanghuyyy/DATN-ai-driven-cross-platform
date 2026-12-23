//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type catalogNative struct {
	NativeReader
	t      *testing.T
	r      *reviewFixture
	values map[string]VariantSnapshot
	reads  atomic.Int32
	hook   func()
}

func (n *catalogNative) Capabilities(ctx context.Context, s ReadScope) (ReaderCapabilities, error) {
	// All native IO must be outside catalog authorization/transaction locks.
	tx, e := n.r.f.db.Pool.Begin(ctx)
	if e != nil {
		return ReaderCapabilities{}, e
	}
	defer rollbackSession(tx)
	if _, e = tx.Exec(ctx, `LOCK TABLE shops IN ACCESS EXCLUSIVE MODE NOWAIT`); e != nil {
		return ReaderCapabilities{}, e
	}
	return ReaderCapabilities{Version: "1.0.0", Catalog: true, VariantDetail: true}, nil
}
func (n *catalogNative) ReadVariant(ctx context.Context, s ReadScope, parent, id string) (VariantSnapshot, error) {
	n.reads.Add(1)
	if n.hook != nil {
		n.hook()
	}
	v, ok := n.values[s.ChannelID+":"+parent+":"+id]
	if !ok {
		return v, errors.New("unknown fixture identity")
	}
	// Exercise the actual network boundary using an authored GET-only server.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			n.t.Error("mutation transport called")
			w.WriteHeader(405)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	defer server.Close()
	req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/variant", nil)
	res, e := server.Client().Do(req)
	if e != nil {
		return v, e
	}
	defer res.Body.Close()
	e = json.NewDecoder(res.Body).Decode(&v)
	return v, e
}

type catalogFixture struct {
	r        *reviewFixture
	s        *CatalogService
	n        *catalogNative
	decision ReviewDecision
	rev      string
}

func newCatalogFixture(t *testing.T, existing bool) *catalogFixture {
	return newCatalogFixtureMembers(t, existing, 4)
}
func newCatalogFixtureMembers(t *testing.T, existing bool, members int) *catalogFixture {
	return newCatalogSourceFixture(t, existing, members, false)
}

func newCatalogSourceFixture(t *testing.T, existing bool, members int, choosePrice bool) *catalogFixture {
	t.Helper()
	f := newSessionFixture(t)
	f.s = NewScanSessionService(f.db.Pool)
	shopify, _ := sessionShopifyFixture(t, f)
	tiki := newSessionID()
	mustSessionSQL(t, f.db.Pool, `INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES($1::uuid,$2::uuid,'tiki','Tiki fixture','marketplace','production','connected')`, tiki, f.shop)
	mustSessionSQL(t, f.db.Pool, `INSERT INTO tiki_connections(channel_id,shop_id,seller_id,sid,seller_name,status,credential_fingerprint) VALUES($1::uuid,$2::uuid,'5678','authored-sid','Authored','connected','authored-fingerprint')`, tiki, f.shop)
	session := f.create(t, f.woo, f.lazadaA, shopify, tiki)
	r := &reviewFixture{f: f, session: session, service: NewReviewService(f.db.Pool, nil)}
	n := &catalogNative{t: t, r: r, values: map[string]VariantSnapshot{}}
	for i, scope := range session.Scopes {
		run, id := newSessionID(), newSessionID()
		g, _ := strconv.ParseInt(scope.Generation, 10, 64)
		mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_source_runs(id,session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities,catalog_complete,status) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4,$5,'{}',true,'PARTIAL')`, run, session.ID, scope.ID, g, scope.IdentityHash)
		mustSessionSQL(t, f.db.Pool, `UPDATE onboarding_scopes SET current_source_run_id=$2::uuid WHERE id=$1::uuid`, scope.ID, run)
		price := "120000"
		if choosePrice && i == 1 {
			price = "111111.0"
		}
		stock := int64(17)
		v := VariantSnapshot{ProductID: fmt.Sprint(100 + i), VariantID: fmt.Sprint(200 + i), SKU: fmt.Sprintf("NATIVE-%d", i), Title: "Authored shirt", Status: "active", Currency: "VND", Attributes: map[string]string{"Color": "BLACK", "Size": "M", "Pack": "1"}, ImageURLs: []string{}, Images: []ImageObservation{}, ReasonCodes: []string{}, RawAllowed: map[string]json.RawMessage{}, Price: &price, Stock: &stock, SourceAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
		metadata := map[string]string{}
		switch scope.Platform {
		case "shopify":
			v.ProductID = "gid://shopify/Product/100"
			v.VariantID = "gid://shopify/ProductVariant/200"
			metadata = map[string]string{"inventory_item_gid": "gid://shopify/InventoryItem/300", "selected_location_gid": "gid://shopify/Location/400", "inventory_tracked": "true", "shop_gid": "gid://shopify/Shop/888"}
		case "woocommerce":
			v.VariantID = "wc:p:" + v.ProductID
			metadata = map[string]string{"source_platform": "woocommerce", "stock_mode": "managed"}
		case "tiki":
			v.VariantID = v.ProductID
			metadata = map[string]string{"source_platform": "tiki", "tiki_sku": "4058426187175", "identity_kind": "product", "inventory_type": "seller_inventory"}
		}
		if choosePrice && i == 0 {
			v.ImageURLs = []string{"https://cdn.example.test/image.png"}
		}
		v.Attributes["Model"] = "Galaxy S24+"
		mb, _ := json.Marshal(metadata)
		v.RawAllowed["source_metadata"] = mb
		rawVariant := v
		v, err := validateVariant(v)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(v)
		mustSessionSQL(t, f.db.Pool, `INSERT INTO onboarding_variant_snapshots(id,run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'{}',$7,'[]',$8,$9)`, id, run, v.ProductID, v.VariantID, v.SKU, v.Status, b, v.SourceAt, sessionHash(v))
		r.ids = append(r.ids, id)
		n.values[scope.ChannelID+":"+v.ProductID+":"+v.VariantID] = rawVariant
	}
	c := r.choice(r.ids[:members]...)
	if choosePrice {
		c.PriceSourceID = r.ids[1]
	}
	name, sku := "Reviewed shirt", "CORE-NEW"
	c.MetadataOverride = &ReviewMetadataOverride{Name: &name, SKU: &sku}
	if existing {
		r.core = reviewCore(t, r, "EXISTING", "M")
		c.Kind = "match"
		c.Target = &ReviewTarget{"core", r.core}
		c.MetadataOverride = nil
	}
	d, e := r.service.Decide(context.Background(), f.admin, session.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: c.Kind, Choices: []ReviewChoice{c}, SupersedesIDs: []string{}})
	if e != nil {
		t.Fatal(e)
	}
	receipt := reviewApprove(t, r, d.ReviewRevision, d.ID)
	s := NewCatalogService(f.db.Pool, map[string]NativeReader{"woocommerce": n, "lazada": n, "shopify": n, "tiki": n})
	r.before = sessionBusinessFingerprint(t, f.db.Pool)
	return &catalogFixture{r, s, n, d, receipt.ReviewRevision}
}
func (f *catalogFixture) preview(t *testing.T) CatalogPreview {
	t.Helper()
	out, e := f.s.CatalogPreview(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), CatalogPreviewInput{ReviewScopeInput: f.r.scope(f.rev), DecisionIDs: []string{f.decision.ID}})
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func (f *catalogFixture) input(p CatalogPreview) CatalogCommitInput {
	return CatalogCommitInput{CatalogPreviewInput: CatalogPreviewInput{ReviewScopeInput: f.r.scope(f.rev), DecisionIDs: []string{f.decision.ID}}, PreviewID: p.ID, Digest: p.Digest, ConfirmCatalogOnly: true}
}
func catalogNoOperationalChanges(t *testing.T, before string, f *catalogFixture) {
	t.Helper()
	var a, b map[string]string
	_ = json.Unmarshal([]byte(before), &a)
	_ = json.Unmarshal([]byte(sessionBusinessFingerprint(t, f.r.f.db.Pool)), &b)
	// Tasks20/21 append identity metadata when catalog creates listings. Verify
	// the exact four inactive source identities before excluding their expected
	// deltas here. The shared fingerprint continues to include both tables.
	var mappings, distinctListings, badMappings, aliases, badAliases int
	e := f.r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*),count(DISTINCT m.listing_id),count(*) FILTER(WHERE l.id IS NULL OR m.shop_id<>c.shop_id OR m.channel_id<>l.channel_id OR m.variant_id<>l.variant_id OR m.external_product_id<>COALESCE(l.external_product_id,'') OR m.external_variant_id<>COALESCE(l.external_variant_id,'') OR m.external_sku<>l.external_sku OR m.environment<>c.environment OR m.generation<>onboarding_current_generation(c.id) OR m.account_key<>CASE c.code WHEN 'shopify' THEN (SELECT shop_gid FROM shopify_connections WHERE channel_id=c.id) WHEN 'woocommerce' THEN (SELECT store_origin FROM woocommerce_connections WHERE channel_id=c.id) WHEN 'lazada' THEN (SELECT seller_id||'|'||country FROM lazada_connections WHERE channel_id=c.id) WHEN 'tiki' THEN (SELECT seller_id FROM tiki_connections WHERE channel_id=c.id) END OR m.eligible OR p.committed_at IS NULL OR m.recorded_at<p.expires_at-interval '10 minutes' OR m.recorded_at>p.committed_at OR m.recorded_at>clock_timestamp()) FROM sales_mapping_versions m LEFT JOIN channel_listings l ON l.id=m.listing_id LEFT JOIN channels c ON c.id=l.channel_id LEFT JOIN onboarding_catalog_identities i ON i.listing_id=l.id LEFT JOIN onboarding_catalog_previews p ON p.id=i.preview_id`).Scan(&mappings, &distinctListings, &badMappings)
	if e != nil || mappings != 4 || distinctListings != 4 || badMappings != 0 {
		t.Fatal("catalog sales identity delta", mappings, distinctListings, badMappings, e)
	}
	e = f.r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*),count(*) FILTER(WHERE v.id IS NULL OR a.sku<>v.sku) FROM unified_sku_aliases a LEFT JOIN product_variants v ON v.id=a.variant_id`).Scan(&aliases, &badAliases)
	if e != nil || aliases != 1 || badAliases != 0 {
		t.Fatal("catalog Core SKU alias delta", aliases, badAliases, e)
	}
	t.Logf("catalog metadata delta verified:4 unique inactive mapping versions match source account/IDs/SKU/generation;1 Core SKU alias")
	for _, table := range []string{"products", "product_variants", "inventory_balances", "variant_pos_allocations", "product_create_audit", "channel_listings", "tiki_listing_metadata", "sales_mapping_versions", "unified_sku_aliases"} {
		delete(a, table)
		delete(b, table)
	}
	if sessionHash(a) != sessionHash(b) {
		for k, v := range a {
			if v != b[k] {
				t.Error("unexpected business change", k)
			}
		}
	}
}
func TestCatalogIndependentPriceAndStagedImage(t *testing.T) {
	f := newCatalogSourceFixture(t, false, 2, true)
	plan := f.preview(t)
	change := plan.Changes[0]
	if change.Blocked || change.PriceSourceID != f.r.ids[1] || change.MetadataSourceID != f.r.ids[0] ||
		change.Create == nil || change.Create.Variants[0].PriceMinor == nil || *change.Create.Variants[0].PriceMinor != 111111 {
		t.Fatal("price and metadata must be independently scoped")
	}
	ctx := context.Background()
	result, err := f.s.CatalogCommit(ctx, f.r.f.admin, f.r.session.ID, newSessionID(), f.input(plan))
	if err != nil {
		t.Fatal(err)
	}
	product := result.Changes[0].ProductID
	setup, err := f.s.ProductSetup(ctx, f.r.f.admin, product)
	if err != nil || len(setup.Links) != 2 || setup.MediaPreview != plan.ID || setup.HasImage {
		t.Fatalf("setup %v %+v", err, setup)
	}
	for _, link := range setup.Links {
		if !contains(link.Issues, "CONTROL_DISABLED") {
			t.Fatal("unguarded setup")
		}
	}
	if _, err = f.s.ProductSetup(ctx, f.r.f.staff, product); err != ErrSessionForbidden {
		t.Fatal("staff allowed")
	}
	if len(productImageURLs(result, product)) != 1 || len(productImageURLs(result, newSessionID())) != 0 {
		t.Fatal("unexpected image scope")
	}
	for _, tc := range []struct {
		actor, product string
		want           error
	}{
		{f.r.f.staff, product, ErrSessionForbidden}, {f.r.f.admin, newSessionID(), ErrSessionNotFound},
		{f.r.f.admin, product, ErrSessionUnavailable},
	} {
		_, _, err = f.s.CatalogImage(ctx, tc.actor, f.r.session.ID, f.r.f.shop, plan.ID, tc.product, 0)
		if err != tc.want {
			t.Fatalf("image scope got %v want %v", err, tc.want)
		}
	}
	var price, stock, media int
	if err = f.r.f.db.Pool.QueryRow(ctx, `SELECT v.price_minor,b.on_hand,(SELECT count(*) FROM product_media)
		FROM product_variants v JOIN inventory_balances b ON b.variant_id=v.id WHERE v.product_id=$1::uuid`, product).Scan(&price, &stock, &media); err != nil || price != 111111 || stock != 0 || media != 0 {
		t.Fatal("wrong imported price, stock or unreviewed media", err)
	}
}

func TestCatalogAT01FourLinksAndReplay(t *testing.T) {
	f := newCatalogFixture(t, false)
	p := f.preview(t)
	if len(p.Changes) != 1 || p.Changes[0].Blocked || p.Changes[0].Create.Name != "Reviewed shirt" || p.Changes[0].Create.Variants[0].SKU != "CORE-NEW" {
		t.Fatalf("preview %+v", p.Changes)
	}
	f.r.unchanged(t)
	key := newSessionID()
	out, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, key, f.input(p))
	if e != nil {
		t.Fatal(e)
	}
	if !out.CatalogOnly || len(out.Changes) != 1 || len(out.Changes[0].Links) != 4 {
		t.Fatal(out)
	}
	pool := f.r.f.db.Pool
	var variants, links, bad int
	if e = pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM product_variants),(SELECT count(*) FROM channel_listings),(SELECT count(*) FROM channel_listings WHERE listed OR allocation_state<>'excluded' OR quantity_basis<>'ats' OR pushed_quantity IS NOT NULL OR target_quantity IS NOT NULL)`).Scan(&variants, &links, &bad); e != nil {
		t.Fatal(e)
	}
	if variants != 1 || links != 4 || bad != 0 {
		t.Fatal(variants, links, bad)
	}
	var model string
	if e = pool.QueryRow(context.Background(), `SELECT p.catalog_metadata->'attributes'->>'Model' FROM products p WHERE id=$1::uuid`, out.Changes[0].ProductID).Scan(&model); e != nil || model != "Galaxy S24+" {
		t.Fatal("verified model lost", model, e)
	}
	tx, epoch, e := f.r.service.tx(context.Background(), f.r.f.admin, f.r.session.ID, f.r.f.shop, false)
	if e != nil {
		t.Fatal(e)
	}
	core, e := loadReviewNode(context.Background(), tx, f.r.session.ID, f.r.f.shop, epoch.session, ReviewTarget{"core", out.Changes[0].VariantID})
	rollbackSession(tx)
	if e != nil {
		t.Fatal(e)
	}
	normalized := NormalizeSnapshot(core.Rule).Fields["model"]
	if normalized.State != "known" || !normalized.Trusted || !strings.Contains(normalized.Value, "+") {
		t.Fatal("Core model evidence lost", normalized)
	}
	for _, l := range out.Changes[0].Links {
		var sku string
		var allowed bool
		if e = pool.QueryRow(context.Background(), `SELECT external_sku,onboarding_variant_write_allowed(channel_id,variant_id) FROM channel_listings WHERE id=$1::uuid`, l.ListingID).Scan(&sku, &allowed); e != nil {
			t.Fatal(e)
		}
		if sku != l.SKU || allowed || l.Active {
			t.Fatal("mapping changed identity/activated")
		}
		switch l.Platform {
		case "shopify":
			var item, location string
			var tracked bool
			if e = pool.QueryRow(context.Background(), `SELECT external_inventory_item_id,external_location_id,inventory_tracking_enabled FROM channel_listings WHERE id=$1::uuid`, l.ListingID).Scan(&item, &location, &tracked); e != nil || item != l.Metadata["inventory_item_gid"] || location != l.Metadata["selected_location_gid"] || !tracked {
				t.Fatal("Shopify inventory identity lost", e)
			}
		case "woocommerce":
			var managed bool
			if e = pool.QueryRow(context.Background(), `SELECT woocommerce_stock_managed FROM channel_listings WHERE id=$1::uuid`, l.ListingID).Scan(&managed); e != nil || !managed {
				t.Fatal("Woo stock mode lost", e)
			}
		case "tiki":
			var tikiSKU, sellerSKU string
			if e = pool.QueryRow(context.Background(), `SELECT tiki_sku,seller_sku FROM tiki_listing_metadata WHERE listing_id=$1::uuid`, l.ListingID).Scan(&tikiSKU, &sellerSKU); e != nil || tikiSKU != l.Metadata["tiki_sku"] || sellerSKU != l.SKU {
				t.Fatal("Tiki codes conflated", e)
			}
		}
	}
	var zero bool
	if e = pool.QueryRow(context.Background(), `SELECT on_hand=0 AND reserved=0 AND safety_buffer=0 FROM inventory_balances WHERE variant_id=$1::uuid`, out.Changes[0].VariantID).Scan(&zero); e != nil || !zero {
		t.Fatal(e, zero)
	}
	catalogNoOperationalChanges(t, f.r.before, f)
	before := sessionBusinessFingerprint(t, pool)
	reads := f.n.reads.Load()
	for _, k := range []string{key, newSessionID()} {
		again, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, k, f.input(p))
		if e != nil || !again.Repeated || again.Changes[0].VariantID != out.Changes[0].VariantID {
			t.Fatal(again, e)
		}
		changed := f.input(p)
		changed.Digest = strings.Repeat("b", 64)
		if _, e = f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, k, changed); !errors.Is(e, ErrSessionConflict) {
			t.Fatal("replay alias did not claim idempotency key", e)
		}
	}
	if reads != f.n.reads.Load() || before != sessionBusinessFingerprint(t, pool) {
		t.Fatal("replay repeated IO/writes")
	}
	batches, e := f.s.CatalogBatches(context.Background(), f.r.f.staff, f.r.f.shop, f.r.session.ID, "", 20)
	if e != nil || len(batches.Items) != 1 || batches.Items[0].Receipt.PreviewID != p.ID {
		t.Fatal("checkpoint unavailable", batches, e)
	}
	if _, e = f.s.CatalogBatches(context.Background(), f.r.f.outsider, f.r.f.shop, f.r.session.ID, "", 20); !errors.Is(e, ErrSessionForbidden) {
		t.Fatal("checkpoint leaked scope", e)
	}
	// Re-scan unchanged identities into new snapshot UUIDs. The durable mapping
	// must collapse before ranking, including newly imported inactive parents.
	for _, id := range f.r.ids {
		newID := newSessionID()
		mustSessionSQL(t, pool, `INSERT INTO onboarding_variant_snapshots(id,run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) SELECT $2::uuid,run_id,external_product_id,external_variant_id||'-temporary',original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint FROM onboarding_variant_snapshots WHERE id=$1::uuid`, id, newID)
		// A fresh scan normally has another source run. Rebind a new run instead
		// of changing or deleting historical identity evidence.
		var scope, oldRun, hash string
		var gen int64
		if e = pool.QueryRow(context.Background(), `SELECT r.scope_id::text,r.id::text,r.identity_hash,r.connection_generation FROM onboarding_source_runs r JOIN onboarding_variant_snapshots v ON v.run_id=r.id WHERE v.id=$1::uuid`, id).Scan(&scope, &oldRun, &hash, &gen); e != nil {
			t.Fatal(e)
		}
		run := newSessionID()
		mustSessionSQL(t, pool, `INSERT INTO onboarding_source_runs(id,session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities,catalog_complete,status) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4,$5,'{}',true,'PARTIAL')`, run, f.r.session.ID, scope, gen, hash)
		mustSessionSQL(t, pool, `UPDATE onboarding_variant_snapshots SET run_id=$2::uuid,external_variant_id=(SELECT external_variant_id FROM onboarding_variant_snapshots WHERE id=$3::uuid) WHERE id=$1::uuid`, newID, run, id)
		mustSessionSQL(t, pool, `UPDATE onboarding_scopes SET current_source_run_id=$2::uuid WHERE id=$1::uuid`, scope, run)
		f.r.ids = replaceCatalogID(f.r.ids, id, newID)
	}
	build, e := f.r.service.Build(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), ReviewBuildInput{ReviewScopeInput: f.r.scope(out.ReviewRevision), SourceIDs: f.r.ids})
	if e != nil {
		t.Fatal(e)
	}
	page, e := f.r.service.Candidates(context.Background(), f.r.f.admin, f.r.f.shop, f.r.session.ID, "", "", "", 100)
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range f.r.ids {
		found := false
		for _, c := range page.Items {
			if c.SourceID == id && c.Outcome == "VERIFIED_EXISTING" && c.Method == "COMMITTED_CATALOG_IDENTITY_RECHECK" {
				found = true
			}
		}
		if !found {
			t.Fatal("rescan did not reuse mapping", id, page.Items)
		}
	}
	var afterCount int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&afterCount)
	if afterCount != 1 {
		t.Fatal("rescan cloned Core")
	}
	// A later Core metadata change must invalidate collapse even when the
	// identity tuple still matches and required size/color have not changed.
	mustSessionSQL(t, pool, `UPDATE products SET description='Later Core edit' WHERE id=$1::uuid`, out.Changes[0].ProductID)
	build, e = f.r.service.Build(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), ReviewBuildInput{ReviewScopeInput: f.r.scope(build.ReviewRevision), SourceIDs: f.r.ids})
	if e != nil {
		t.Fatal(e)
	}
	page, e = f.r.service.Candidates(context.Background(), f.r.f.admin, f.r.f.shop, f.r.session.ID, "", "", "", 100)
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range page.Items {
		if c.Method == "COMMITTED_CATALOG_IDENTITY_RECHECK" && !c.RequiresReview {
			t.Fatal("changed Core still collapsed")
		}
	}
	// A different browser key cannot execute the same choice from another preview.
	_, e = f.s.CatalogPreview(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), CatalogPreviewInput{ReviewScopeInput: f.r.scope(build.ReviewRevision), DecisionIDs: []string{f.decision.ID}})
	var problem *CatalogProblem
	if !errors.As(e, &problem) || problem.Code != "CATALOG_ALREADY_COMMITTED" {
		t.Fatal(e)
	}
}
func replaceCatalogID(ids []string, old, next string) []string {
	out := append([]string{}, ids...)
	for i, id := range out {
		if id == old {
			out[i] = next
		}
	}
	return out
}
func TestCatalogPreservesExistingCoreAndQuotas(t *testing.T) {
	f := newCatalogFixture(t, true)
	pool := f.r.f.db.Pool
	mustSessionSQL(t, pool, `UPDATE inventory_balances SET on_hand=47,reserved=2,safety_buffer=1 WHERE variant_id=$1::uuid`, f.r.core)
	mustSessionSQL(t, pool, `UPDATE variant_pos_allocations SET mode='dedicated',desired_mode='dedicated',desired_quota=7,active_quota=7,remaining_quota=7 WHERE variant_id=$1::uuid`, f.r.core)
	f.r.before = sessionBusinessFingerprint(t, pool)
	var before []byte
	var posBefore []byte
	if e := pool.QueryRow(context.Background(), `SELECT to_jsonb(q) FROM variant_pos_allocations q WHERE variant_id=$1::uuid`, f.r.core).Scan(&posBefore); e != nil {
		t.Fatal(e)
	}
	if e := pool.QueryRow(context.Background(), `SELECT to_jsonb(b) FROM inventory_balances b WHERE variant_id=$1::uuid`, f.r.core).Scan(&before); e != nil {
		t.Fatal(e)
	}
	p := f.preview(t)
	if p.Changes[0].Blocked {
		t.Fatal(p.Changes)
	}
	if p.Changes[0].ExistingCore == nil || p.Changes[0].ExistingCore.SKU != "EXISTING" || p.Changes[0].ExistingCore.Name != "Core existing" {
		t.Fatal("existing Core preview incomplete", p.Changes)
	}
	out, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), f.input(p))
	if e != nil {
		t.Fatal(e)
	}
	var after []byte
	_ = pool.QueryRow(context.Background(), `SELECT to_jsonb(b) FROM inventory_balances b WHERE variant_id=$1::uuid`, f.r.core).Scan(&after)
	if out.Changes[0].VariantID != f.r.core || string(before) != string(after) {
		t.Fatal("existing variant/balance changed")
	}
	var posAfter []byte
	_ = pool.QueryRow(context.Background(), `SELECT to_jsonb(q) FROM variant_pos_allocations q WHERE variant_id=$1::uuid`, f.r.core).Scan(&posAfter)
	if string(posBefore) != string(posAfter) {
		t.Fatal("old POS quota changed")
	}
	var count int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
	catalogNoOperationalChanges(t, f.r.before, f)
	replayBefore := sessionBusinessFingerprint(t, pool)
	again, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), f.input(p))
	if e != nil || !again.Repeated || replayBefore != sessionBusinessFingerprint(t, pool) {
		t.Fatal("existing Core mapping replay appended versions", again, e)
	}
}
func TestCatalogStaleAndPermissionFences(t *testing.T) {
	for _, kind := range []string{"token", "source", "remote", "revoke", "revision", "digest", "actor", "stored_override"} {
		t.Run(kind, func(t *testing.T) {
			f := newCatalogFixture(t, false)
			p := f.preview(t)
			in := f.input(p)
			actor := f.r.f.admin
			switch kind {
			case "token":
				mustSessionSQL(t, f.r.f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.r.f.woo)
			case "source":
				changeReviewSnapshot(t, f.r, f.r.ids[0], func(v *VariantSnapshot) { v.Title = "Changed" })
			case "remote":
				for k, v := range f.n.values {
					v.Title = "Changed upstream"
					f.n.values[k] = v
					break
				}
			case "revoke":
				mustSessionSQL(t, f.r.f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, actor)
			case "revision":
				mustSessionSQL(t, f.r.f.db.Pool, `UPDATE onboarding_reviews SET revision=revision+1 WHERE session_id=$1::uuid`, f.r.session.ID)
			case "digest":
				in.Digest = strings.Repeat("a", 64)
			case "actor":
				actor = f.r.f.outsider
			case "stored_override":
				mustSessionSQL(t, f.r.f.db.Pool, `UPDATE onboarding_review_decisions SET payload=jsonb_set(payload,'{choices,0,metadata_override,sku}','"TAMPERED"') WHERE id=$1::uuid`, f.decision.ID)
			}
			before := sessionBusinessFingerprint(t, f.r.f.db.Pool)
			if _, e := f.s.CatalogCommit(context.Background(), actor, f.r.session.ID, newSessionID(), in); e == nil {
				t.Fatal("stale/forbidden accepted")
			}
			if before != sessionBusinessFingerprint(t, f.r.f.db.Pool) {
				t.Fatal("failed commit wrote business")
			}
		})
	}
}
func TestCatalogLateChangeDuringRefetch(t *testing.T) {
	for _, kind := range []string{"generation", "revision", "revoke", "snapshot"} {
		t.Run(kind, func(t *testing.T) {
			f := newCatalogFixture(t, false)
			p := f.preview(t)
			var once sync.Once
			f.n.hook = func() {
				once.Do(func() {
					switch kind {
					case "generation":
						mustSessionSQL(t, f.r.f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, f.r.f.woo)
					case "revision":
						mustSessionSQL(t, f.r.f.db.Pool, `UPDATE onboarding_reviews SET revision=revision+1 WHERE session_id=$1::uuid`, f.r.session.ID)
					case "revoke":
						mustSessionSQL(t, f.r.f.db.Pool, `UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp() WHERE user_id=$1::uuid`, f.r.f.admin)
					case "snapshot":
						changeReviewSnapshot(t, f.r, f.r.ids[0], func(v *VariantSnapshot) { v.Title = "Late" })
					}
				})
			}
			if _, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), f.input(p)); e == nil {
				t.Fatal("late change accepted")
			}
			var count int
			_ = f.r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&count)
			if count != 0 {
				t.Fatal(count)
			}
		})
	}
}
func TestCatalogAtomicRollbackAndRetry(t *testing.T) {
	f := newCatalogFixture(t, false)
	p := f.preview(t)
	pool := f.r.f.db.Pool
	mustSessionSQL(t, pool, `CREATE FUNCTION catalog_test_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'authored crash after Core writes'; END $$; CREATE TRIGGER catalog_test_fail BEFORE INSERT ON onboarding_catalog_identity_history FOR EACH ROW EXECUTE FUNCTION catalog_test_fail()`)
	before := sessionBusinessFingerprint(t, pool)
	key := newSessionID()
	if _, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, key, f.input(p)); e == nil {
		t.Fatal("fault accepted")
	}
	if before != sessionBusinessFingerprint(t, pool) {
		t.Fatal("partial Core transaction")
	}
	mustSessionSQL(t, pool, `DROP TRIGGER catalog_test_fail ON onboarding_catalog_identity_history; DROP FUNCTION catalog_test_fail()`)
	if _, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, key, f.input(p)); e != nil {
		t.Fatal(e)
	}
}
func TestCatalogConcurrentTabs(t *testing.T) {
	f := newCatalogFixture(t, false)
	a, b := f.preview(t), f.preview(t)
	var wg sync.WaitGroup
	var successes atomic.Int32
	errs := make(chan error, 2)
	for _, p := range []CatalogPreview{a, b} {
		wg.Add(1)
		go func(p CatalogPreview) {
			defer wg.Done()
			_, e := f.s.CatalogCommit(context.Background(), f.r.f.admin, f.r.session.ID, newSessionID(), f.input(p))
			if e == nil {
				successes.Add(1)
			}
			errs <- e
		}(p)
	}
	wg.Wait()
	close(errs)
	if successes.Load() != 1 {
		for e := range errs {
			t.Log(e)
		}
		t.Fatal(successes.Load())
	}
	var count int
	_ = f.r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
}
func TestCatalogMigrationUpgrade(t *testing.T) {
	f := newSessionFixture(t)
	d := f.db
	if e := d.Migrate(d.MigrationDir, "down-to 131"); e != nil {
		t.Fatal(e)
	}
	before := sessionBusinessFingerprint(t, d.Pool)
	if e := d.Migrate(d.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	var a, b map[string]string
	_ = json.Unmarshal([]byte(before), &a)
	_ = json.Unmarshal([]byte(sessionBusinessFingerprint(t, d.Pool)), &b)
	delete(a, "goose_db_version")
	delete(b, "goose_db_version")
	for table, hash := range a {
		if b[table] != hash {
			t.Errorf("migration changed existing table %s", table)
		}
	}
	// Later tasks add empty read-model/evidence tables. Do not compare table
	// existence to a row mutation; require every newly introduced table empty.
	for table := range b {
		if _, existed := a[table]; !existed {
			var n int
			if e := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&n); e != nil || n != 0 {
				t.Errorf("migration invented rows in %s: %d %v", table, n, e)
			}
		}
	}
	var count int
	_ = d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM onboarding_catalog_identities`).Scan(&count)
	if count != 0 {
		t.Fatal(count)
	}
}
