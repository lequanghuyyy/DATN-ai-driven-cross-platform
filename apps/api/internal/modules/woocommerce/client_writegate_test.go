package woocommerce

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type gateHTTP func(*http.Request) (*http.Response, error)

func (f gateHTTP) Do(r *http.Request) (*http.Response, error) { return f(r) }
func TestOnboardingGateBeforeEveryWooMutation(t *testing.T) {
	for _, mode := range []string{"read_only", "active", "revoked_after_read"} {
		t.Run(mode, func(t *testing.T) {
			db := &testfixtures.PermissionDatabase{}
			db.Allowed.Store(mode != "read_only")
			reads, writes := 0, 0
			origin, _ := url.Parse("https://fixture.invalid")
			client := &APIClient{origin: origin, networkOrigin: origin, doer: gateHTTP(func(r *http.Request) (*http.Response, error) {
				if r.Method == "GET" {
					reads++
					if mode == "revoked_after_read" {
						db.Allowed.Store(false)
					}
				} else {
					writes++
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
			})}
			ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", VariantID: "22222222-2222-4222-8222-222222222222"})
			var out map[string]any
			if _, e := client.requestJSON(ctx, "GET", []string{"products"}, nil, nil, &out); e != nil {
				t.Fatal(e)
			}
			_, e := client.requestJSON(ctx, "PUT", []string{"products", "10"}, nil, []byte(`{}`), &out)
			active := mode == "active"
			if reads != 1 || active && (e != nil || writes != 1) || !active && (!writegate.IsBlocked(e) || writes != 0) {
				t.Fatalf("%s read=%d write=%d err=%v", mode, reads, writes, e)
			}
		})
	}
}

func TestNewSKURequiresCompleteEmptyWooResult(t *testing.T) {
	for _, tc := range []struct {
		body, total string
		ok          bool
	}{
		{"[]", "0", true}, {`[{"id":1}]`, "1", false}, {"[]", "1", false}, {"[]", "", false}, {"null", "0", false},
	} {
		origin, _ := url.Parse("https://fixture.invalid")
		client := &APIClient{origin: origin, networkOrigin: origin, doer: gateHTTP(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.Query().Get("sku") != "HM-634426-WHITE" || r.URL.Query().Get("status") != "any" {
				t.Fatal("not a SKU read")
			}
			h := http.Header{"Content-Type": {"application/json"}}
			h.Set("X-WP-Total", tc.total)
			return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		if err := client.checkNewSKU(context.Background(), "HM-634426-WHITE"); (err == nil) != tc.ok {
			t.Errorf("%s total %s: %v", tc.body, tc.total, err)
		}
	}
}
