package syncing

import (
	"context"
	"errors"
	"testing"
)

func TestWooCommerceDevelopmentChannelNeverUsesOtherAdapters(t *testing.T) {
	lookup := routerLookupStub{
		channels: map[string][2]string{"woo": {"woocommerce", "development"}},
		listings: map[string][3]string{"woo-listing": {"woo", "woocommerce", "development"}},
	}
	simulator := &routerAdapterStub{name: "simulator"}
	shopify := &routerAdapterStub{name: "shopify"}
	ebay := &routerAdapterStub{name: "ebay"}
	router := NewAdapterRouterWithLookup(lookup, simulator, simulator, map[string]AdapterPair{
		"shopify": {Environment: "sandbox", Deliverer: shopify, Reader: shopify},
		"ebay":    {Environment: "sandbox", Deliverer: ebay, Reader: ebay},
	})
	var refused *RefusedError
	if _, err := router.Push(context.Background(), PushRequest{ChannelID: "woo", Quantity: 5}); !errors.As(err, &refused) {
		t.Fatalf("WooCommerce push error=%v, want fail-closed refusal", err)
	}
	if simulator.pushes != 0 || shopify.pushes != 0 || ebay.pushes != 0 {
		t.Fatalf("WooCommerce push touched another adapter: simulator=%d Shopify=%d eBay=%d", simulator.pushes, shopify.pushes, ebay.pushes)
	}
	if _, err := router.ReadStock(context.Background(), "woo-listing"); !errors.As(err, &refused) {
		t.Fatalf("WooCommerce read error=%v, want fail-closed refusal", err)
	}
	if simulator.reads != 0 || shopify.reads != 0 || ebay.reads != 0 {
		t.Fatalf("WooCommerce read touched another adapter: simulator=%d Shopify=%d eBay=%d", simulator.reads, shopify.reads, ebay.reads)
	}
}
