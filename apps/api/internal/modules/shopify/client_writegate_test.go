package shopify

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type gateHTTP func(*http.Request) (*http.Response, error)

func (f gateHTTP) Do(r *http.Request) (*http.Response, error) { return f(r) }
func TestOnboardingGateBeforeEveryGraphQLMutation(t *testing.T) {
	for _, mode := range []string{"read_only", "active", "revoked_after_read"} {
		t.Run(mode, func(t *testing.T) {
			db := &testfixtures.PermissionDatabase{}
			db.Allowed.Store(mode != "read_only")
			reads, writes := 0, 0
			doer := gateHTTP(func(r *http.Request) (*http.Response, error) {
				body, _ := io.ReadAll(r.Body)
				if strings.Contains(string(body), "mutation Test") {
					writes++
				} else {
					reads++
					if mode == "revoked_after_read" {
						db.Allowed.Store(false)
					}
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"data":{"ok":true}}`))}, nil
			})
			client := newAPIClient(config.ShopifyConfig{ShopDomain: "fixture.myshopify.com", ClientID: "authored-id", ClientSecret: "authored-secret"}, "https://fixture.myshopify.com", doer, time.Now, func(context.Context, time.Duration) error { return nil })
			client.cached = accessToken{value: "authored-token", expiresAt: time.Now().Add(time.Hour)}
			ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", VariantID: "22222222-2222-4222-8222-222222222222"})
			if _, e := client.graphql(ctx, "query Test { ok }", nil, true); e != nil {
				t.Fatal(e)
			}
			_, e := client.graphql(ctx, "mutation Test { ok }", nil, true)
			active := mode == "active"
			if reads != 1 || active && (e != nil || writes != 1) || !active && (!writegate.IsBlocked(e) || writes != 0) {
				t.Fatalf("%s read=%d write=%d err=%v", mode, reads, writes, e)
			}
		})
	}
}

func TestNewSKURequiresCompleteEmptyShopifyResult(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"nodes":[],"pageInfo":{"hasNextPage":false}}`, true},
		{`{"nodes":[{"id":"gid://shopify/ProductVariant/1"}],"pageInfo":{"hasNextPage":false}}`, false},
		{`{"nodes":[],"pageInfo":{"hasNextPage":true}}`, false},
		{`{"nodes":[]}`, false},
		{`null`, false},
	} {
		client := authorityClient(gateHTTP(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), "OctoFlowFirstDraftSKU") || !strings.Contains(string(raw), "HM-634426-WHITE") || strings.Contains(string(raw), "mutation ") {
				t.Fatal("not a SKU read")
			}
			return authorityResponse(200, `{"data":{"productVariants":`+tc.body+`}}`), nil
		}))
		if err := client.checkNewSKU(context.Background(), "HM-634426-WHITE"); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.body, err)
		}
	}
}
