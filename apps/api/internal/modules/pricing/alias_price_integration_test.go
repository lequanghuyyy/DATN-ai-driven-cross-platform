//go:build integration

package pricing

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasCoreRebuildPriceDoesNotExpandPermissions(t *testing.T) {
	for _, platform := range []string{"shopify", "woocommerce"} {
		t.Run(platform, func(t *testing.T) {
			d := testdb.New(t)
			f := testfixtures.NewAlias(t, d.Pool, platform, "")
			f.Activate(t)
			ctx := auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: f.Actor, Role: auth.RoleAdmin}})
			s := NewService(d.Pool).WithWriteAvailability(true, true, false)
			if _, e := s.Set(ctx, f.Product, f.Channel, f.Variant, "alias-price-rebuild", SetPriceRequest{Currency: "VND", Amount: "250", ExpectedRevision: 0, Reason: "authored alias request"}); !errors.Is(e, ErrDisabled) {
				t.Fatal("alias granted catalog rebuild/price write", e)
			}
			var count int
			if e := d.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM channel_variant_price_audit)+(SELECT count(*) FROM channel_variant_prices)+(SELECT count(*) FROM woocommerce_product_sync_jobs)+(SELECT count(*) FROM shopify_product_sync_jobs)`).Scan(&count); e != nil || count != 0 {
				t.Fatal("refused price wrote audit/projection/job", count, e)
			}
		})
	}
}
