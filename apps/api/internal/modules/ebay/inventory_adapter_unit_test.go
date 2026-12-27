package ebay

import "testing"

func TestSuccessfulBulkResultRequiresOneExactSKUAndOfferSuccess(t *testing.T) {
	tests := []struct {
		name string
		body BulkPriceQuantityResponse
		want bool
	}{
		{name: "exact success", body: BulkPriceQuantityResponse{Responses: []BulkPriceQuantityResult{{SKU: "SKU-1", StatusCode: 200, Offers: []BulkPriceQuantityOfferResult{{OfferID: "OFFER-1", StatusCode: 200}}}}}, want: true},
		{name: "sku failure", body: BulkPriceQuantityResponse{Responses: []BulkPriceQuantityResult{{SKU: "SKU-1", StatusCode: 400, Offers: []BulkPriceQuantityOfferResult{{OfferID: "OFFER-1", StatusCode: 200}}}}}},
		{name: "offer failure", body: BulkPriceQuantityResponse{Responses: []BulkPriceQuantityResult{{SKU: "SKU-1", StatusCode: 200, Offers: []BulkPriceQuantityOfferResult{{OfferID: "OFFER-1", StatusCode: 409}}}}}},
		{name: "missing target offer", body: BulkPriceQuantityResponse{Responses: []BulkPriceQuantityResult{{SKU: "SKU-1", StatusCode: 200, Offers: []BulkPriceQuantityOfferResult{{OfferID: "OTHER", StatusCode: 200}}}}}},
		{name: "partial response", body: BulkPriceQuantityResponse{Responses: []BulkPriceQuantityResult{{SKU: "SKU-1", StatusCode: 200, Offers: []BulkPriceQuantityOfferResult{{OfferID: "OFFER-1", StatusCode: 200}}}, {SKU: "SKU-2", StatusCode: 500}}}},
		{name: "duplicate sku response", body: BulkPriceQuantityResponse{Responses: []BulkPriceQuantityResult{{SKU: "SKU-1", StatusCode: 200, Offers: []BulkPriceQuantityOfferResult{{OfferID: "OFFER-1", StatusCode: 200}}}, {SKU: "SKU-1", StatusCode: 500}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := successfulBulkResult(test.body, "SKU-1", "OFFER-1"); got != test.want {
				t.Fatalf("successfulBulkResult()=%v want %v", got, test.want)
			}
		})
	}
}

func TestMappedPublishedOfferRequiresOneExactPublishedIdentity(t *testing.T) {
	state := ebayPushState{ExternalSKU: "SKU-1", OfferID: "OFFER-1", MarketplaceID: "EBAY_US",
		LocationKey: "LOCATION-1", ExternalListingID: "LISTING-1"}
	good := Offer{OfferID: "OFFER-1", SKU: "SKU-1", MarketplaceID: "EBAY_US", Status: "PUBLISHED",
		MerchantLocationKey: "LOCATION-1", AvailableQuantity: 4}
	good.Listing.ListingID = "LISTING-1"
	wrong := good
	wrong.OfferID = "OFFER-2"
	duplicate := good
	duplicate.OfferID = "OFFER-2"
	draft := good
	draft.OfferID = "DRAFT-1"
	draft.Status = "UNPUBLISHED"
	negative := good
	negative.AvailableQuantity = -1
	tests := []struct {
		name   string
		offers []Offer
		want   bool
	}{
		{name: "exact published offer", offers: []Offer{good}, want: true},
		{name: "second published offer", offers: []Offer{good, duplicate}},
		{name: "different offer identity", offers: []Offer{wrong}},
		{name: "non-published second offer", offers: []Offer{good, draft}, want: true},
		{name: "invalid quantity", offers: []Offer{negative}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, ok := mappedPublishedOffer(test.offers, state); ok != test.want {
				t.Fatalf("mappedPublishedOffer() ok=%v want %v", ok, test.want)
			}
		})
	}
}
