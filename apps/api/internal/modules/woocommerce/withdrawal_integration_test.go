//go:build integration

package woocommerce

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestWooWithdrawalChangesOnlyStatusAndKeepsIdentity(t *testing.T) {
	db := testdb.New(t)
	f := testfixtures.NewAlias(t, db.Pool, "woocommerce", "")
	f.Activate(t)
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: f.Actor, Role: auth.RoleAdmin}})
	cfg := config.WooCommerceConfig{Enabled: true, ProductWriteEnabled: true, InventoryWriteEnabled: true, AppEnvironment: "test", BaseURL: f.Account, DevelopmentHostAllowlist: []string{"alias18.test"}, ConsumerKey: "test", ConsumerSecret: "fixture"}
	service := NewWooProductLifecycle(cfg, db.Pool)
	testfixtures.SQL(t, db.Pool, `INSERT INTO woocommerce_product_publications(channel_id,product_id,remote_product_id,product_version,publication_state,mapping_state,catalog_sync_state)
        VALUES ($1::uuid,$2::uuid,100,1,'published','mapped','verified')`, f.Channel, f.Product)
	state, err := service.State(ctx, f.Product)
	if err != nil {
		t.Fatal(err)
	}
	action := WooProductActionInput{Operation: WooProductDraft, ExpectedProductVersion: state.ProductVersion, Confirm: true}
	if _, err = service.Queue(ctx, f.Product, "draft", action); err != ErrProductActionNotReady {
		t.Fatalf("draft should not hide: %v", err)
	}
	action.Operation = WooProductUnpublish
	queued, err := service.Queue(ctx, f.Product, "hide", action)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewAPIClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	calls := ""
	client.doer = aliasWooHTTP(func(r *http.Request) (*http.Response, error) {
		calls += r.Method
		if r.Method == "PUT" {
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"status":"draft"}` {
				t.Fatalf("unexpected update %s", b)
			}
		}
		body := fmt.Sprintf(`{"id":100,"status":"draft","type":"simple","meta_data":[{"key":"octoflow_core_product_id","value":%q}]}`, f.Product)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	w := WooProductSyncWorker{Pool: db.Pool, Config: cfg, Client: client}
	job, err := w.claim(ctx)
	if err != nil || job.ID != queued.ID {
		t.Fatalf("claim %v %+v", err, job)
	}
	testfixtures.SQL(t, db.Pool, `UPDATE channel_listings SET allocation_state='excluded',target_quantity=0,pushed_quantity=0,reported_quantity=0 WHERE id=$1`, f.Listing)
	bound := writegate.Bind(ctx, db.Pool, writegate.Target{ChannelID: f.Channel, ProductID: f.Product})
	if err = w.hideVerifiedProduct(bound, job, WooProduct{ID: 100, Status: "publish"}); err != nil {
		t.Fatal(err)
	}
	if calls != "PUTGET" {
		t.Fatal(calls)
	}
	state, err = service.State(ctx, f.Product)
	if err != nil || state.PublicationState != "unpublished" || state.RemoteProductID != 100 {
		t.Fatalf("hidden state %+v %v", state, err)
	}
	replay, err := service.Queue(ctx, f.Product, "hide", action)
	if err != nil || replay.ID != job.ID {
		t.Fatalf("replay %v", err)
	}
	action.Operation = WooProductPublish
	if _, err = service.Queue(ctx, f.Product, "publish-again", action); err != nil {
		t.Fatal(err)
	}
}
