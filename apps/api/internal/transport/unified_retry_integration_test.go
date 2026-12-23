//go:build integration

package transport

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/shopify"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

const retryActor = "11111111-1111-4111-8111-111111111111"

func retrySQL(t *testing.T, p *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	if _, e := p.Exec(context.Background(), q, args...); e != nil {
		t.Fatal(e)
	}
}
func retryRequest(router http.Handler, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, nil)
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
	r.Header.Set("Origin", "http://localhost:5173")
	r.Header.Set("X-CSRF-Token", "fixture-csrf")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}
func retryShop(t *testing.T, p *pgxpool.Pool, n int) (string, string, string) {
	t.Helper()
	shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Retry fixture') RETURNING id::text`)
	channel := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'shopify','Fixture','website','development','connected') RETURNING id::text`, shop)
	domain := fmt.Sprintf("ai0320-retry-%d.myshopify.com", n)
	retrySQL(t, p, `INSERT INTO shopify_connections(shop_id,channel_id,shop_domain,shop_gid,shop_name,currency,api_version) VALUES($1::uuid,$2::uuid,$3,$4,'Fixture','VND','2026-01')`, shop, channel, domain, fmt.Sprintf("gid://shopify/Shop/%d", n))
	return shop, channel, domain
}
func retryReceipt(t *testing.T, p *pgxpool.Pool, source, shop, channel, domain string) string {
	t.Helper()
	if source == "poll" {
		return testfixtures.ID(t, p, `INSERT INTO shopify_order_poll_receipts(channel_id,external_order_id,last_modified_at,ingestion_status,next_retry_at,safe_error_code) VALUES($1::uuid,'gid://shopify/Order/90020',clock_timestamp(),'failed',clock_timestamp()+interval '1 day','MAPPING_MISSING') RETURNING id::text`, channel)
	}
	return testfixtures.ID(t, p, `INSERT INTO shopify_webhook_receipts(webhook_delivery_id,event_id,shop_domain,channel_id,shop_id,topic,payload,payload_sha256,state,next_attempt_at,last_error) VALUES(gen_random_uuid()::text,gen_random_uuid()::text,$1,$2::uuid,$3::uuid,'orders/create','{}'::bytea,repeat('a',64),'failed',clock_timestamp()+interval '1 day','fixture failure') RETURNING id::text`, domain, channel, shop)
}
func retrySnapshot(t *testing.T, p *pgxpool.Pool, source, id string) string {
	t.Helper()
	table := "shopify_webhook_receipts"
	if source == "poll" {
		table = "shopify_order_poll_receipts"
	}
	var raw string
	if e := p.QueryRow(context.Background(), `SELECT to_jsonb(r)::text FROM `+table+` r WHERE id=$1::uuid`, id).Scan(&raw); e != nil {
		t.Fatal(e)
	}
	return raw
}

func TestUnifiedRetryShopifyBothAliasesCurrentReceiptScope(t *testing.T) {
	d := testdb.New(t)
	p := d.Pool
	shop, channel, domain := retryShop(t, p, 90020)
	retrySQL(t, p, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,'admin@retry.invalid',repeat('x',60),'ADMIN')`, retryActor)
	router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{Auth: tikiAuthFixture{role: auth.RoleAdmin}, UnifiedOrders: onboarding.NewUnifiedOrderService(p), Shopify: &shopify.IntegrationHandler{Worker: &shopify.WebhookWorker{Pool: p}}})
	for _, source := range []string{"webhook", "poll"} {
		id := retryReceipt(t, p, source, shop, channel, domain)
		for _, alias := range []string{"orders/receipts", "webhook-receipts"} {
			for _, member := range []string{"missing", "revoked", "valid"} {
				t.Run(source+"/"+alias+"/"+member, func(t *testing.T) {
					retrySQL(t, p, `DELETE FROM onboarding_shop_memberships WHERE user_id=$1::uuid`, retryActor)
					if member != "missing" {
						retrySQL(t, p, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage,revoked_at) VALUES($1::uuid,$2::uuid,true,CASE WHEN $3 THEN clock_timestamp() END)`, shop, retryActor, member == "revoked")
					}
					before := retrySnapshot(t, p, source, id)
					business := testfixtures.HistoryBusinessSnapshot(t, p)
					w := retryRequest(router, "/api/v1/integrations/shopify/"+alias+"/"+id+"/reprocess")
					want := 403
					if member == "valid" {
						want = 202
					}
					if w.Code != want {
						t.Fatal(w.Code, w.Body.String(), want)
					}
					if want == 403 && retrySnapshot(t, p, source, id) != before {
						t.Fatal("denied retry changed receipt")
					}
					if testfixtures.HistoryBusinessSnapshot(t, p) != business {
						t.Fatal("retry posted sale/stock/outbox")
					}
					if member == "valid" {
						if retrySnapshot(t, p, source, id) == before {
							t.Fatal("valid retry made no progress")
						}
						if source == "webhook" {
							retrySQL(t, p, `UPDATE shopify_webhook_receipts SET state='failed' WHERE id=$1::uuid`, id)
						}
					}
				})
			}
		}
	}
	// The worker checks webhook first, then poll. Never authorize one source
	// while an equal UUID in the other source could select a different row.
	t.Run("ambiguous_receipt_id", func(t *testing.T) {
		id := retryReceipt(t, p, "webhook", shop, channel, domain)
		retrySQL(t, p, `INSERT INTO shopify_order_poll_receipts(id,channel_id,external_order_id,last_modified_at,ingestion_status) VALUES($1::uuid,$2::uuid,'gid://shopify/Order/90022',clock_timestamp(),'failed')`, id, channel)
		for _, alias := range []string{"orders/receipts", "webhook-receipts"} {
			webhook, poll := retrySnapshot(t, p, "webhook", id), retrySnapshot(t, p, "poll", id)
			w := retryRequest(router, "/api/v1/integrations/shopify/"+alias+"/"+id+"/reprocess")
			if w.Code != 404 || retrySnapshot(t, p, "webhook", id) != webhook || retrySnapshot(t, p, "poll", id) != poll {
				t.Fatal("ambiguous retry admitted", w.Code, w.Body.String())
			}
		}
	})
	t.Run("wrong_native_channel", func(t *testing.T) {
		id := retryReceipt(t, p, "webhook", shop, channel, domain)
		wrongChannel := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'woocommerce','Wrong source','website','development','connected') RETURNING id::text`, shop)
		retrySQL(t, p, `UPDATE shopify_webhook_receipts SET channel_id=$2::uuid WHERE id=$1::uuid`, id, wrongChannel)
		for _, alias := range []string{"orders/receipts", "webhook-receipts"} {
			before := retrySnapshot(t, p, "webhook", id)
			w := retryRequest(router, "/api/v1/integrations/shopify/"+alias+"/"+id+"/reprocess")
			if w.Code != 404 || retrySnapshot(t, p, "webhook", id) != before {
				t.Fatal("wrong receipt channel admitted", w.Code, w.Body.String())
			}
		}
	})
	// Even a current member of shop A must not infer that a receipt belongs to A.
	foreignShop, foreignChannel, foreignDomain := retryShop(t, p, 90021)
	for _, source := range []string{"webhook", "poll"} {
		id := retryReceipt(t, p, source, foreignShop, foreignChannel, foreignDomain)
		for _, alias := range []string{"orders/receipts", "webhook-receipts"} {
			t.Run(source+"/"+alias+"/foreign_shop", func(t *testing.T) {
				before := retrySnapshot(t, p, source, id)
				w := retryRequest(router, "/api/v1/integrations/shopify/"+alias+"/"+id+"/reprocess")
				if w.Code != 409 || retrySnapshot(t, p, source, id) != before {
					t.Fatal("MVP multi-shop did not fail closed", w.Code, w.Body.String())
				}
			})
		}
	}
}

type retryInboundFake struct {
	orders.InboundCommands
	calls int
}

func (f *retryInboundFake) Reprocess(context.Context, string) (orders.InboundResult, error) {
	f.calls++
	return orders.InboundResult{Status: orders.InboundQuarantined}, nil
}

type retrySyncFake struct{ syncing.Reader }

func TestUnifiedRetrySimulatorEventScope(t *testing.T) {
	d := testdb.New(t)
	p := d.Pool
	shop, realChannel, _ := retryShop(t, p, 90030)
	retrySQL(t, p, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,'admin@retry.invalid',repeat('x',60),'ADMIN')`, retryActor)
	channel := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'demo','Fixture','marketplace','simulated','connected') RETURNING id::text`, shop)
	insert := func(ch string) string {
		return testfixtures.ID(t, p, `INSERT INTO inbound_order_events(shop_id,channel_id,external_order_id,external_event_id,event_type,external_status,event_timestamp,currency,payload,payload_fingerprint,status,rejection_reason) VALUES($1::uuid,$2::uuid,'20',gen_random_uuid()::text,'created','open',clock_timestamp(),'VND','{}',repeat('a',64),'quarantined','fixture') RETURNING id::text`, shop, ch)
	}
	id, realID := insert(channel), insert(realChannel)
	fake := &retryInboundFake{}
	router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), &Dependencies{Auth: tikiAuthFixture{role: auth.RoleAdmin}, UnifiedOrders: onboarding.NewUnifiedOrderService(p), Sync: retrySyncFake{}, Simulator: syncing.NewSimulator(p), Inbound: fake})
	for _, member := range []string{"missing", "revoked", "valid"} {
		t.Run(member, func(t *testing.T) {
			retrySQL(t, p, `DELETE FROM onboarding_shop_memberships WHERE user_id=$1::uuid`, retryActor)
			if member != "missing" {
				retrySQL(t, p, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage,revoked_at) VALUES($1::uuid,$2::uuid,true,CASE WHEN $3 THEN clock_timestamp() END)`, shop, retryActor, member == "revoked")
			}
			before := fake.calls
			w := retryRequest(router, "/api/v1/channels/simulator/orders/"+id+"/reprocess")
			want := 403
			if member == "valid" {
				want = 202
			}
			if w.Code != want {
				t.Fatal(w.Code, w.Body.String())
			}
			if member == "valid" && fake.calls != before+1 || member != "valid" && fake.calls != before {
				t.Fatal("wrong simulator writer admission")
			}
			if member != "valid" {
				w = retryRequest(router, "/api/v1/channels/simulator/orders")
				if w.Code != 403 {
					t.Fatal("simulator receive bypassed membership", w.Code, w.Body.String())
				}
			}
		})
	}
	before := fake.calls
	w := retryRequest(router, "/api/v1/channels/simulator/orders/"+realID+"/reprocess")
	if w.Code != 404 || fake.calls != before {
		t.Fatal("simulator alias admitted real channel", w.Code, w.Body.String())
	}
}
