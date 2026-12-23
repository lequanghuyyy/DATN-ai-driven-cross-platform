//go:build integration

package shopifyscan

import (
	"context"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestShopifyScanScopeAndNativeDetail(t *testing.T) {
	f := newScanFixture(t, "ok")
	ctx := context.Background()
	s := onboarding.ReadScope{ShopID: f.shop, SessionID: f.session.ID, ScopeID: f.session.Scopes[0].ID, ChannelID: f.channel, Platform: "shopify", Environment: "sandbox", AccountKey: "gid://shopify/Shop/900", Generation: 1, SessionRevision: 1, IdentityHash: f.session.Scopes[0].IdentityHash, From: f.session.OrdersFrom, To: f.session.OrdersTo}
	v, e := f.reader.ReadVariant(ctx, s, "gid://shopify/Product/10", "gid://shopify/ProductVariant/101")
	if e != nil || v.Stock == nil || *v.Stock != 3 {
		t.Fatalf("native detail %v %#v", e, v)
	}
	if _, e = f.reader.ReadVariant(ctx, s, "gid://shopify/Product/99", "gid://shopify/ProductVariant/101"); e == nil {
		t.Fatal("foreign product accepted")
	}
	// Opaque page cursors bind both account window and generation.
	badCursor := encodeCursor(orderCursor{Phase: "updated", Scope: "foreign"})
	if _, e = f.reader.ReadOrders(ctx, s, onboarding.PageRequest{Cursor: badCursor}); e == nil {
		t.Fatal("foreign order cursor accepted")
	}
	for _, mode := range []string{"shop", "generation", "revision", "identity", "environment", "account"} {
		t.Run(mode, func(t *testing.T) {
			bad := s
			switch mode {
			case "shop":
				bad.ShopID = "11111111-1111-4111-8111-111111111111"
			case "generation":
				bad.Generation++
			case "revision":
				bad.SessionRevision++
			case "identity":
				bad.IdentityHash = "foreign"
			case "environment":
				bad.Environment = "production"
			case "account":
				bad.AccountKey = "gid://shopify/Shop/999"
			}
			before := len(f.native.operations)
			if _, e := f.reader.ReadCatalog(ctx, bad, onboarding.PageRequest{}); e == nil {
				t.Fatal("foreign scope accepted")
			}
			if len(f.native.operations) != before {
				t.Fatal("foreign scope reached native HTTP")
			}
		})
	}
	// Credential refresh for the same account does not change generation; the
	// fresh token's actual scopes are still checked by identity on each call.
	testfixtures.SQL(t, f.db.Pool, `UPDATE shopify_connections SET last_verified_at=clock_timestamp() WHERE channel_id=$1::uuid`, f.channel)
	if _, e = f.reader.Capabilities(ctx, s); e != nil {
		t.Fatalf("same account refresh rejected %v", e)
	}
	f.reader.now = func() time.Time { return time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC) }
	f.native.mode = "scope"
	if _, e = f.reader.Capabilities(ctx, s); e == nil {
		t.Fatal("revoked remote scope accepted from token cache")
	}
}

func TestShopifyScanAppEnvironmentAndRemoteSandbox(t *testing.T) {
	f := newScanFixture(t, "ok")
	ctx := context.Background()
	s := onboarding.ReadScope{ShopID: f.shop, SessionID: f.session.ID, ScopeID: f.session.Scopes[0].ID, ChannelID: f.channel, Platform: "shopify", Environment: "sandbox", AccountKey: "gid://shopify/Shop/900", Generation: 1, SessionRevision: 1, IdentityHash: f.session.Scopes[0].IdentityHash, From: f.session.OrdersFrom, To: f.session.OrdersTo}
	for _, env := range []string{"development", "test", "sandbox"} {
		f.reader.cfg.Environment = env
		if _, e := f.reader.Capabilities(ctx, s); e != nil {
			t.Fatalf("%s app rejected verified sandbox: %v", env, e)
		}
	}
	for _, env := range []string{"production", "", "unknown"} {
		f.reader.cfg.Environment = env
		before := len(f.native.operations)
		if _, e := f.reader.Capabilities(ctx, s); e == nil || len(f.native.operations) != before {
			t.Fatalf("unsupported environment %s reached native HTTP", env)
		}
	}
	f.reader.cfg.Environment = "development"
	s.Environment = "production"
	before := len(f.native.operations)
	if _, e := f.reader.Capabilities(ctx, s); e == nil || len(f.native.operations) != before {
		t.Fatal("development app accepted production remote shop")
	}
}
