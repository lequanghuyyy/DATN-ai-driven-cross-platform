package lazada

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type gateTransport func(*http.Request) (*http.Response, error)

func (f gateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestOnboardingGateBeforeEveryLazadaMutation(t *testing.T) {
	for _, mode := range []string{"read_only", "active", "revoked_after_read"} {
		t.Run(mode, func(t *testing.T) {
			db := &testfixtures.PermissionDatabase{}
			db.Allowed.Store(mode != "read_only")
			reads, writes := 0, 0
			client := NewClient(config.LazadaConfig{AppKey: "authored-id", AppSecret: "authored-secret"})
			client.http.Transport = gateTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method == "GET" {
					reads++
					if mode == "revoked_after_read" {
						db.Allowed.Store(false)
					}
				} else {
					writes++
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"code":"0"}`))}, nil
			})
			ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", VariantID: "22222222-2222-4222-8222-222222222222"})
			var out map[string]any
			if e := client.call(ctx, client.apiBase, "GET", "/product/item/get", "authored-token", nil, &out); e != nil {
				t.Fatal(e)
			}
			e := client.call(ctx, client.apiBase, "POST", "/product/update", "authored-token", nil, &out)
			active := mode == "active"
			if reads != 1 || active && (e != nil || writes != 1) || !active && (!writegate.IsBlocked(e) || writes != 0) {
				t.Fatalf("%s read=%d write=%d err=%v", mode, reads, writes, e)
			}
		})
	}
}

func TestNewSKURequiresCompleteLazadaResult(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"products":[],"total_products":0}`, true},
		{`{"products":[],"total_products":1}`, false},
		{`{"products":[]}`, false},
		{`{"total_products":0}`, false},
	} {
		c := NewClient(config.LazadaConfig{AppKey: "fixture", AppSecret: "fixture"})
		c.http.Transport = gateTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || !strings.Contains(r.URL.Query().Get("sku_seller_list"), "WHITE") {
				t.Fatal("unexpected request")
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"code":"0","data":` + tc.body + `}`))}, nil
		})
		_, err := c.ProductBySellerSKUs(context.Background(), "fixture", []string{"WHITE", "GREEN"})
		if (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.body, err)
		}
	}
}
