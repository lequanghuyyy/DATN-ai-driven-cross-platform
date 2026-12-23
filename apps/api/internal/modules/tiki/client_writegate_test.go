package tiki

import (
	"context"
	"net/http"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestOnboardingGateBeforeEveryTikiMutation(t *testing.T) {
	for _, mode := range []string{"read_only", "active", "revoked_after_read"} {
		t.Run(mode, func(t *testing.T) {
			db := &testfixtures.PermissionDatabase{}
			db.Allowed.Store(mode != "read_only")
			reads, writes := 0, 0
			client := fixtureClient(func(r *http.Request) (*http.Response, error) {
				if r.Method == "GET" {
					reads++
					if mode == "revoked_after_read" {
						db.Allowed.Store(false)
					}
				} else {
					writes++
				}
				return response(200, `{}`), nil
			})
			ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", VariantID: "22222222-2222-4222-8222-222222222222"})
			var out map[string]any
			if e := client.request(ctx, "GET", "/integration/v2.1/products", "authored-token", nil, &out); e != nil {
				t.Fatal(e)
			}
			e := client.request(ctx, "PUT", "/integration/v2.1/products/updateSku", "authored-token", []byte(`{}`), &out)
			active := mode == "active"
			if reads != 1 || active && (e != nil || writes != 1) || !active && (!writegate.IsBlocked(e) || writes != 0) {
				t.Fatalf("%s read=%d write=%d err=%v", mode, reads, writes, e)
			}
		})
	}
}
