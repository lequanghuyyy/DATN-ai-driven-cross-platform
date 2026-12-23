//go:build integration

package lazadascan

import (
	"context"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"strings"
	"testing"
)

func TestCatalogCapabilitiesDoNotProbeOrders(t *testing.T) {
	f := newFixture(t, "ok", false)
	s := onboarding.ReadScope{CatalogOnly: true, ShopID: f.shop, SessionID: f.session.ID, ScopeID: f.session.Scopes[0].ID, ChannelID: f.channels[0], Platform: "lazada", Environment: "production", AccountKey: "900100|vn", Generation: 1, SessionRevision: 1, IdentityHash: f.session.Scopes[0].IdentityHash}
	before := len(f.native.paths)
	caps, e := f.reader.Capabilities(context.Background(), s)
	if e != nil || !caps.Catalog || caps.Orders || caps.OrderDetail {
		t.Fatal("catalog depended on order permission", caps, e)
	}
	for _, op := range f.native.paths[before:] {
		if strings.Contains(strings.ToLower(op), "orders") {
			t.Fatal("catalog probed orders", op)
		}
	}
	before = len(f.native.paths)
	if _, e = f.reader.ReadOrders(context.Background(), s, onboarding.PageRequest{}); e == nil {
		t.Fatal("catalog authority read orders")
	}
	if len(f.native.paths) != before {
		t.Fatal("rejected order authority reached HTTP")
	}
}
