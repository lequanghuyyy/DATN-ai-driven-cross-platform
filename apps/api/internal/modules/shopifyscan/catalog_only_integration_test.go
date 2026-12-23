//go:build integration

package shopifyscan

import (
	"context"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"strings"
	"testing"
)

func TestCatalogCapabilitiesDoNotProbeOrders(t *testing.T) {
	f := newScanFixture(t, "scope")
	s := onboarding.ReadScope{CatalogOnly: true, ShopID: f.shop, SessionID: f.session.ID, ScopeID: f.session.Scopes[0].ID, ChannelID: f.channel, Platform: "shopify", Environment: "sandbox", AccountKey: "gid://shopify/Shop/900", Generation: 1, SessionRevision: 1, IdentityHash: f.session.Scopes[0].IdentityHash}
	before := len(f.native.operations)
	caps, e := f.reader.Capabilities(context.Background(), s)
	if e != nil || !caps.Catalog || caps.Orders || caps.OrderDetail {
		t.Fatal("catalog depended on order permission", caps, e)
	}
	for _, op := range f.native.operations[before:] {
		if strings.Contains(strings.ToLower(op), "orders") {
			t.Fatal("catalog probed orders", op)
		}
	}
	before = len(f.native.operations)
	if _, e = f.reader.ReadOrders(context.Background(), s, onboarding.PageRequest{}); e == nil {
		t.Fatal("catalog authority read orders")
	}
	if len(f.native.operations) != before {
		t.Fatal("rejected order authority reached HTTP")
	}
}
