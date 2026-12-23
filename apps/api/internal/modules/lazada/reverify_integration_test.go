//go:build integration

package lazada

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestReverifyNativeAfterReconnect(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t).Pool
	f := testfixtures.NewAlias(t, db, "lazada", "")
	exec := func(sql string, args ...any) { t.Helper(); testfixtures.SQL(t, db, sql, args...) }
	id := func(sql string, args ...any) string { t.Helper(); return testfixtures.ID(t, db, sql, args...) }
	prod := id(`INSERT INTO products(name,status,is_active,currency) VALUES('Native','active',true,'VND') RETURNING id::text`)
	job := id(`INSERT INTO onboarding_native_draft_jobs(job_id,channel_id,product_id,product_version,generation,account_key,verified_at)
 VALUES(gen_random_uuid(),$1,$2,1,1,'900100|vn',now()) RETURNING job_id::text`, f.Channel, prod)
	skus := []string{"ONE", "TWO"}
	for i, sku := range skus {
		v := id(`INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1,$2,$2,'M',100) RETURNING id::text`, prod, sku)
		exec(`INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1,12,0,0)`, v)
		exec(`INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version) VALUES($1,1,2,1) ON CONFLICT(variant_id) DO UPDATE SET current_revision=1,next_revision=2,core_version=1`, v)
		exec(`INSERT INTO verified_stock_publications(variant_id,first_channel_id,core_version) VALUES($1,$2,1)`, v, f.Channel)
		listing := id(`INSERT INTO channel_listings(channel_id,variant_id,external_product_id,external_variant_id,external_sku,listed,
 allocation_state,quantity_basis,external_verified_at) VALUES($1,$2,'700',$3,$4,false,'excluded','ats',now()) RETURNING id::text`, f.Channel, v, fmt.Sprint(101+i), sku)
		exec(`INSERT INTO onboarding_native_listings SELECT id,$2::uuid,variant_id,external_sku,external_product_id,external_variant_id FROM channel_listings WHERE id=$1`, listing, job)
		exec(`UPDATE channel_listings SET listed=true,allocation_state='participating',reported_at=now(),reported_quantity=12,pushed_quantity=12,pushed_version=1,pushed_at=now(),pushed_allocation_revision=1,target_quantity=12,target_version=1,target_at=now(),target_allocation_revision=1 WHERE id=$1`, listing)
	}
	exec(`INSERT INTO lazada_order_poll_checkpoints(channel_id,cursor_at,last_success_at) VALUES($1,now(),now())`, f.Channel)
	cfg := config.LazadaConfig{Country: "vn", Enabled: true, AppKey: "test", AppSecret: "fixture", TokenEncryptionKey: make([]byte, 32)}
	repo := NewRepository(db, cfg.TokenEncryptionKey)
	rotate := func() {
		t.Helper()
		if _, err := repo.SaveAccessToken(ctx, "900100", "fixture"); err != nil {
			t.Fatal(err)
		}
	}
	rotate()
	seller, quantity, calls := "900100", 12, 0
	race := false
	pollFailure := false
	client := NewOnboardingTransportClient(cfg, aliasLazadaHTTP(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		var body string
		switch r.URL.Path {
		case "/rest/orders/get":
			body = `{"code":"0","data":{"countTotal":0,"orders":[]}}`
			if pollFailure {
				body = `{"code":"InsufficientPermission"}`
			}
		case "/rest/seller/get":
			body = fmt.Sprintf(`{"code":"0","data":{"seller_id":%q,"status":"ACTIVE"}}`, seller)
		case "/rest/product/item/get":
			if race {
				rotate()
			}
			body = fmt.Sprintf(`{"code":"0","data":{"item_id":"700","status":"active","skus":[{"SkuId":101,"SellerSku":"ONE","Status":"active","sellableQuantity":12},{"SkuId":102,"SellerSku":"TWO","Status":"active","sellableQuantity":%d}]}}`, quantity)
		default:
			t.Fatal("unexpected path", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}))
	assertState := func(allowed bool, versions int) {
		t.Helper()
		var good bool
		err := db.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(onboarding_variant_write_allowed(l.channel_id,l.variant_id)=$2 AND
     l.reported_quantity=12 AND l.pushed_quantity=12 AND l.target_quantity=12 AND b.on_hand=12 AND
     (SELECT count(*) FROM sales_mapping_versions m WHERE m.listing_id=l.id)=$3)
   FROM onboarding_native_listings n JOIN channel_listings l ON n.listing_id=l.id JOIN inventory_balances b ON b.variant_id=l.variant_id WHERE n.job_id=$1`, job, allowed, versions).Scan(&good)
		if err != nil || !good {
			t.Fatalf("expected allowed=%t versions=%d err=%v", allowed, versions, err)
		}
	}
	check := func(want int, fail bool) {
		t.Helper()
		n, err := repo.ReverifyNativeListings(ctx, client, f.Channel, skus)
		if n != want || (err != nil) != fail {
			t.Fatalf("reverified %d, err=%v", n, err)
		}
	}
	assertState(false, 2)
	seller = "other"
	check(0, true)
	seller = "900100"
	quantity = 11
	check(0, true)
	quantity = 12
	skus = skus[:1]
	check(0, true)
	skus = skus[:2]
	race = true
	check(0, true)
	race = false
	assertState(false, 2)
	poller := &OrderPoller{Pool: db, Repo: repo, Client: client, Inbound: unmappedOrderInbound{}}
	pollFailure = true
	poller.AfterPoll = func(context.Context, string) { t.Fatal("reverification after failed poll") }
	if _, err := poller.PollChannel(ctx, f.Channel); err == nil {
		t.Fatal("expected failed poll")
	}
	check(0, true)
	pollFailure = false
	for version := 3; version <= 5; version++ {
		if version > 3 {
			if err := repo.markAccessRejected(ctx, f.Channel, "fixture"); err != nil {
				t.Fatal(err)
			}
			if version == 4 {
				rotate()
			} else {
				var oauth Tokens
				if err := json.Unmarshal([]byte(`{"access_token":"oauth","refresh_token":"refresh","expires_in":7200,"refresh_expires_in":86400,"country_user_info":[{"country":"vn","seller_id":"900100"}]}`), &oauth); err != nil {
					t.Fatal(err)
				}
				if _, err := repo.SaveConnection(ctx, oauth, "vn"); err != nil {
					t.Fatal(err)
				}
			}
			assertState(false, version-1)
		}
		poller.AfterPoll = func(_ context.Context, channel string) {
			if channel != f.Channel {
				t.Fatal("wrong channel")
			}
			check(2, false)
		}
		if _, err := poller.Step(ctx); err != nil {
			t.Fatal(err)
		}
		assertState(true, version)
		previous := calls
		check(0, false)
		if calls != previous {
			t.Fatal("already current receipt made a remote call")
		}
		assertState(true, version)
	}
}
