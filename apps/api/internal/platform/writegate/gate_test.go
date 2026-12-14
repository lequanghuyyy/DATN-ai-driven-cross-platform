package writegate

import (
	"context"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
	"testing"
)

func TestBindingCannotChangeJobScopeOrAuthority(t *testing.T) {
	for _, target := range []Target{{ChannelID: "different"}, {ProductID: "different"}, {VariantID: "different"}, {ListingID: "different"}} {
		db := &testfixtures.PermissionDatabase{}
		db.Allowed.Store(true)
		ctx := Bind(context.Background(), db, Target{ChannelID: "channel", ProductID: "product", VariantID: "variant", ListingID: "listing"})
		ctx = Bind(ctx, db, target)
		if e := CheckContext(ctx); !errors.Is(e, ErrBlocked) || db.Queries.Load() != 0 {
			t.Fatalf("scope replaced: %v", e)
		}
	}
	original, replacement := &testfixtures.PermissionDatabase{}, &testfixtures.PermissionDatabase{}
	replacement.Allowed.Store(true)
	target := Target{ChannelID: "channel", ProductID: "product"}
	ctx := Bind(Bind(context.Background(), original, target), replacement, target)
	if e := CheckContext(ctx); !errors.Is(e, ErrBlocked) || original.Queries.Load() != 1 || replacement.Queries.Load() != 0 {
		t.Fatalf("permission database replaced: %v", e)
	}
}
