//go:build integration

package lazada

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/pricing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestLazadaPriceOnlyAndReadback(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "lazada", "")
	cfg := config.LazadaConfig{Enabled: true, WriteEnabled: true, ProductWriteEnabled: true, AppKey: "test", AppSecret: "test", TokenEncryptionKey: make([]byte, 32)}
	token, err := seal(cfg.TokenEncryptionKey, "access:900100", "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	testfixtures.SQL(t, d.Pool, `UPDATE lazada_connections SET access_token_ciphertext=$2 WHERE channel_id=$1::uuid`, f.Channel, token)
	f.Activate(t)
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: f.Actor, Role: auth.RoleAdmin}})
	prices := pricing.NewService(d.Pool).WithLazadaPriceWrite(true)
	client := NewClient(cfg)
	price, writes := 100000, 0
	client.http = &http.Client{Transport: aliasLazadaHTTP(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.HasSuffix(r.URL.Path, "/product/item/get"):
			body = fmt.Sprintf(`{"code":"0","data":{"item_id":100,"skus":[{"SkuId":200,"SellerSku":%q,"price":%d}]}}`, f.ExternalSKU, price)
		case strings.HasSuffix(r.URL.Path, "/product/price_quantity/update"):
			payload := r.FormValue("payload")
			if strings.Contains(strings.ToLower(payload), "quantity") || !strings.Contains(payload, `"SkuId":"200"`) || !strings.Contains(payload, `"Price":"180000"`) {
				t.Fatal(payload)
			}
			writes++
			body = `{"code":"0","data":{}}`
		default:
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	worker := &ProductPublisher{Pool: d.Pool, Repo: NewRepository(d.Pool, cfg.TokenEncryptionKey), Client: client, Config: cfg}
	in := pricing.SetPriceRequest{Currency: "VND", Amount: "180000", Reason: "test"}
	for i := 0; i < 2; i++ {
		v, err := prices.Set(ctx, f.Product, f.Channel, f.Variant, "price-test", in)
		if err != nil || v.SyncState != "pending" {
			t.Fatal(err, v)
		}
	}
	step := func(want string) {
		t.Helper()
		if ok, err := worker.stepPrice(ctx); !ok || err != nil {
			t.Fatal(ok, err)
		}
		list, err := prices.List(ctx, f.Product)
		if err != nil || len(list.Prices) != 1 || list.Prices[0].SyncState != want || writes != 1 {
			t.Fatal(list, err, writes)
		}
	}
	step("blocked")
	price = 180000
	if err = prices.Reconcile(ctx, f.Product, f.Channel, f.Variant); err != nil {
		t.Fatal(err)
	}
	step("verified")
}
