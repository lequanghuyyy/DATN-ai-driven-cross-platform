package woocommerce

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestOnboardingReadRouteAndHostBoundary(t *testing.T) {
	cfg := config.WooCommerceConfig{Enabled: true, AppEnvironment: "test", BaseURL: "http://fixture.invalid", DevelopmentHostAllowlist: []string{"fixture.invalid"}, ConsumerKey: "authored", ConsumerSecret: "authored"}
	c, e := NewAPIClient(cfg)
	if e != nil {
		t.Fatal(e)
	}
	// Invalid routes are rejected before DNS/transport; no network is needed.
	for _, tc := range []struct{ op, parent, id string }{{"delete", "", ""}, {"product", "", "../1"}, {"variation", "1", "0"}, {"refunds", "https://other.invalid", ""}, {"product", "", "1?x=2"}} {
		t.Run(tc.op+tc.id, func(t *testing.T) {
			if _, e := c.OnboardingRead(context.Background(), tc.op, tc.parent, tc.id, url.Values{}, &struct{}{}); e == nil {
				t.Fatal("arbitrary endpoint accepted")
			}
		})
	}
	if _, e := NewReadTransportClient(cfg, nil); e == nil {
		t.Fatal("nil fake transport could use real network")
	}
	cfg.DevelopmentHostAllowlist = nil
	if _, e := NewAPIClient(cfg); e == nil {
		t.Fatal("HTTP host check loosened")
	}
	cfg.AppEnvironment = "production"
	if _, e := NewAPIClient(cfg); e == nil {
		t.Fatal("production HTTP allowed")
	}
	for _, id := range []string{"1", "900719925474099312345"} {
		v, e := OnboardingIdentity(id, "")
		if e != nil || v != "wc:p:"+id {
			t.Fatal("identity precision")
		}
		v, e = OnboardingIdentity("1", id)
		if e != nil || !strings.HasSuffix(v, id) {
			t.Fatal("variation precision")
		}
	}
}
