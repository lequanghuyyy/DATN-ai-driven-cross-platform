package ebay

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestInventoryWriteCallsUseSandboxReplacementRoutesAndReadbackIDs(t *testing.T) {
	var calls int
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.sandbox.ebay.com" || r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("unexpected host or auth on %s %s", r.Method, r.URL)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.EscapedPath() == "/sell/inventory/v1/inventory_item/CORE-SKU-1":
			if r.Header.Get("Content-Type") != "application/json" {
				t.Fatal("inventory replacement must be JSON")
			}
			return jsonResponse(http.StatusNoContent, ""), nil
		case r.Method == http.MethodPost && r.URL.Path == "/sell/inventory/v1/offer":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["sku"] != "CORE-SKU-1" {
				t.Fatalf("bad offer payload: %v %v", payload, err)
			}
			return jsonResponse(http.StatusCreated, `{"offerId":"offer-123","sku":"CORE-SKU-1","marketplaceId":"EBAY_US"}`), nil
		case r.Method == http.MethodPost && r.URL.Path == "/sell/inventory/v1/offer/offer-123/publish":
			return jsonResponse(http.StatusOK, `{"listingId":"listing-456"}`), nil
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/sell/fulfillment/v1/order/order%21one/shipping_fulfillment":
			response := jsonResponse(http.StatusCreated, "")
			response.Header.Set("Location", "https://api.sandbox.ebay.com/sell/fulfillment/v1/order/order%21one/shipping_fulfillment/fulfillment-1")
			return response, nil
		default:
			t.Fatalf("unexpected eBay write %s %s", r.Method, r.URL)
			return nil, nil
		}
	}), time.Now, waitContext)

	if _, err := client.CreateOrReplaceInventoryItem(context.Background(), "token", "CORE-SKU-1", json.RawMessage(`{"condition":"NEW","product":{"title":"Item"}}`)); err != nil {
		t.Fatalf("replacement with 204 response: %v", err)
	}
	offer, _, err := client.CreateOffer(context.Background(), "token", json.RawMessage(`{"sku":"CORE-SKU-1","marketplaceId":"EBAY_US"}`))
	if err != nil || offer.OfferID != "offer-123" {
		t.Fatalf("offer=%+v err=%v", offer, err)
	}
	listing, _, err := client.PublishOffer(context.Background(), "token", offer.OfferID)
	if err != nil || listing.ListingID != "listing-456" {
		t.Fatalf("listing=%+v err=%v", listing, err)
	}
	obs, err := client.CreateShippingFulfillment(context.Background(), "token", "order!one", json.RawMessage(`{"lineItems":[{"lineItemId":"line-1","quantity":1}]}`))
	if err != nil || !strings.HasSuffix(obs.Location, "/fulfillment-1") {
		t.Fatalf("fulfillment observation=%+v err=%v", obs, err)
	}
	if calls != 4 {
		t.Fatalf("expected 4 write calls, got %d", calls)
	}
}

func TestTaxonomyReadCallsValidateAndEncodeMarketplaceAndSearch(t *testing.T) {
	client := newClient(config.EbayConfig{MarketplaceID: "EBAY_US"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.sandbox.ebay.com" || r.Method != http.MethodGet {
			t.Fatalf("request=%s %s", r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/commerce/taxonomy/v1/get_default_category_tree_id":
			if r.URL.Query().Get("marketplace_id") != "EBAY_GB" {
				t.Fatalf("marketplace was not passed as a query parameter: %s", r.URL)
			}
			return jsonResponse(http.StatusOK, `{"categoryTreeId":"3"}`), nil
		case "/commerce/taxonomy/v1/category_tree/3/get_category_suggestions":
			if r.URL.Query().Get("q") != "Blue shirt & shoes" {
				t.Fatalf("query was not encoded: %s", r.URL)
			}
			return jsonResponse(http.StatusOK, `{"categorySuggestions":[]}`), nil
		case "/commerce/taxonomy/v1/category_tree/3/get_item_aspects_for_category":
			if r.URL.Query().Get("category_id") != "123" {
				t.Fatalf("category was not passed as a query parameter: %s", r.URL)
			}
			return jsonResponse(http.StatusOK, `{"aspects":[]}`), nil
		default:
			t.Fatalf("unexpected taxonomy route: %s", r.URL)
			return nil, nil
		}
	}), time.Now, waitContext)
	if _, _, err := client.GetDefaultCategoryTree(context.Background(), "token", "EBAY_GB"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.GetCategorySuggestions(context.Background(), "token", "3", "Blue shirt & shoes"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.GetCategoryAspects(context.Background(), "token", "3", "123"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.GetDefaultCategoryTree(context.Background(), "token", "https://evil.test"); err == nil {
		t.Fatal("invalid marketplace must be rejected")
	}
}

func TestAmbiguousProductWriteIsNotRetried(t *testing.T) {
	calls := 0
	client := newClient(config.EbayConfig{}, roundTripFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, context.DeadlineExceeded }), time.Now, waitContext)
	_, err := client.CreateOrReplaceInventoryItem(context.Background(), "token", "SKU-1", json.RawMessage(`{"condition":"NEW"}`))
	if err == nil || calls != 1 {
		t.Fatalf("ambiguous write must not be retried, calls=%d err=%v", calls, err)
	}
}
