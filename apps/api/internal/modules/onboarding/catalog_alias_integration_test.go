//go:build integration

package onboarding

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

func TestCatalog17ReceiptBindsOperationalAliasResolver(t *testing.T) {
	f := newCatalogFixture(t, false)
	preview := f.preview(t)
	ctx := context.Background()
	receipt, e := f.s.CatalogCommit(ctx, f.r.f.admin, f.r.session.ID, newSessionID(), f.input(preview))
	if e != nil {
		t.Fatal(e)
	}
	for _, link := range receipt.Changes[0].Links {
		if link.Platform != "shopify" {
			continue
		}
		in := listingidentity.Request{ShopID: f.r.f.shop, ChannelID: link.ChannelID, ListingID: link.ListingID, VariantID: receipt.Changes[0].VariantID, ExternalProductID: link.ProductID, ExternalVariantID: link.VariantID, ObservedSKU: link.SKU, InventoryItemID: link.Metadata["inventory_item_gid"], LocationID: link.Metadata["selected_location_gid"], Generation: 1}
		rel, e := listingidentity.Resolve(ctx, f.r.f.db.Pool, in)
		if e != nil || !rel.Alias || rel.CoreSKU != "CORE-NEW" {
			t.Fatal("real task17 receipt rejected", rel, e)
		}
		if e = writegate.Check(ctx, f.r.f.db.Pool, writegate.Target{ChannelID: link.ChannelID, ListingID: link.ListingID, VariantID: rel.VariantID}); !writegate.IsBlocked(e) {
			t.Fatal("catalog-only approval granted write", e)
		}
		mustSessionSQL(t, f.r.f.db.Pool, `UPDATE shopify_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, link.ChannelID)
		if _, e = listingidentity.Resolve(ctx, f.r.f.db.Pool, in); !errors.Is(e, listingidentity.ErrUnverified) {
			t.Fatal("old generation retained approval", e)
		}
		return
	}
	t.Fatal("Shopify link absent")
}
