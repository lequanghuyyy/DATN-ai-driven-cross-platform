//go:build integration

package tikiscan

import (
	"context"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
	"strings"
	"testing"
)

func TestCatalogCapabilitiesDoNotProbeOrders(t *testing.T) {
	f := newFixture(t, "ok")
	s := fixtureScope()
	s.CatalogOnly = true
	s.ShopID = f.shop
	s.SessionID = f.session.ID
	s.ScopeID = f.session.Scopes[0].ID
	s.ChannelID = f.channel
	s.SessionRevision = 1
	s.IdentityHash = f.session.Scopes[0].IdentityHash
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
