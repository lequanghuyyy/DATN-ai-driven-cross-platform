package ebay

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseMinorUnitsKeepsExternalCurrencyExact(t *testing.T) {
	cases := []struct {
		raw, currency string
		want          int64
		valid         bool
	}{
		{"12.34", "USD", 1234, true}, {"12.3", "USD", 1230, true}, {"12.340", "USD", 1234, true},
		{"12.345", "USD", 0, false}, {"12.01", "VND", 0, false}, {"12.000", "VND", 12, true},
		{"92233720368547759.00", "USD", 0, false}, {"-1.00", "USD", 0, false},
	}
	for _, test := range cases {
		got, ok := parseMinorUnits(test.raw, test.currency)
		if ok != test.valid || (ok && got != test.want) {
			t.Errorf("parseMinorUnits(%q, %q) = (%d, %v), want (%d, %v)", test.raw, test.currency, got, ok, test.want, test.valid)
		}
	}
}

func TestEbayUSMarketplaceUsesUSDWithoutCoreCurrencyConversion(t *testing.T) {
	if currencyForMarketplace("EBAY_US") != "USD" {
		t.Fatal("EBAY_US must retain its native USD currency")
	}
	if currencyForMarketplace("EBAY_UNKNOWN") != "" {
		t.Fatal("unknown marketplace currency must fail closed")
	}
}

func TestEbayOrderAdapterRetainsNativeUSD(t *testing.T) {
	order := Order{OrderID: "ORDER-USD-1", CreationDate: time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC),
		LastModifiedDate: time.Date(2026, 10, 29, 12, 1, 0, 0, time.UTC), OrderPaymentStatus: "PAID", OrderFulfillmentStatus: "NOT_STARTED"}
	order.PricingSummary.Total.Currency, order.PricingSummary.Total.Value = "USD", "100.25"
	line := OrderLineItem{LineItemID: "LINE-1", SKU: "SKU-1", Quantity: 1}
	line.LineItemCost.Currency, line.LineItemCost.Value = "USD", "100.25"
	order.LineItems = []OrderLineItem{line}
	raw, err := json.Marshal(order)
	if err != nil {
		t.Fatal(err)
	}
	event, err := (EbayOrderAdapter{ShopID: "10000000-0000-4000-8000-000000000001", ChannelID: "30000000-0000-4000-8000-000000000001", MarketplaceID: "EBAY_US"}).Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if event.Currency != "USD" || event.EventType != "created" {
		t.Fatalf("external marketplace data was changed: %+v", event)
	}
}
