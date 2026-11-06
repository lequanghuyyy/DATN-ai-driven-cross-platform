package shopify

import (
	"encoding/json"
	"testing"
)

const fulfillmentEligibilityFixture = `{
  "id":"gid://shopify/Order/123",
  "displayFulfillmentStatus":"UNFULFILLED",
  "fulfillmentOrders":{"nodes":[{
    "id":"gid://shopify/FulfillmentOrder/456",
    "status":"OPEN",
    "assignedLocation":{"location":{"id":"gid://shopify/Location/789"}},
    "lineItems":{"nodes":[{
      "id":"gid://shopify/FulfillmentOrderLineItem/901",
      "totalQuantity":2,
      "remainingQuantity":2,
      "lineItem":{"sku":"SKU-1","variant":{"id":"gid://shopify/ProductVariant/234"}}
    }]}
  }]},
  "fulfillments":[]
}`

func fulfillmentEligibilityInput(t *testing.T) (shopifyFulfillmentService, coreFulfillmentOrder, *shopifyFulfillmentSnapshot) {
	t.Helper()
	remote := new(shopifyFulfillmentSnapshot)
	if err := json.Unmarshal([]byte(fulfillmentEligibilityFixture), remote); err != nil {
		t.Fatal(err)
	}
	core := coreFulfillmentOrder{
		Status: "shipped", FulfillmentStatus: "shipped",
		Lines: []coreFulfillmentLine{{VariantID: "core-variant", ShopifyVariantID: "gid://shopify/ProductVariant/234", Quantity: 2}},
	}
	return shopifyFulfillmentService{Location: "gid://shopify/Location/789"}, core, remote
}

func TestShopifyFulfillmentEligibilityRequiresExactLocationAndQuantities(t *testing.T) {
	service, core, remote := fulfillmentEligibilityInput(t)
	lines, reason := service.checkEligible(core, remote)
	if reason != "" {
		t.Fatalf("valid fulfillment was blocked: %s", reason)
	}
	orders, ok := lines["lineItemsByFulfillmentOrder"].([]map[string]any)
	if !ok || len(orders) != 1 {
		t.Fatalf("expected one fulfillment order line group, got %#v", lines)
	}

	t.Run("location mismatch", func(t *testing.T) {
		service, core, remote := fulfillmentEligibilityInput(t)
		service.Location = "gid://shopify/Location/999"
		if _, reason := service.checkEligible(core, remote); reason != "FULFILLMENT_LOCATION_MISMATCH" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("on hold", func(t *testing.T) {
		service, core, remote := fulfillmentEligibilityInput(t)
		remote.FulfillmentOrders.Nodes[0].Status = "ON_HOLD"
		if _, reason := service.checkEligible(core, remote); reason != "SHOPIFY_ORDER_ON_HOLD" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("invalid fulfillment order id", func(t *testing.T) {
		service, core, remote := fulfillmentEligibilityInput(t)
		remote.FulfillmentOrders.Nodes[0].ID = "not-a-gid"
		if _, reason := service.checkEligible(core, remote); reason != "FULFILLMENT_ORDER_ID_INVALID" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("quantity mismatch", func(t *testing.T) {
		service, core, remote := fulfillmentEligibilityInput(t)
		remote.FulfillmentOrders.Nodes[0].LineItems.Nodes[0].RemainingQuantity = 1
		if _, reason := service.checkEligible(core, remote); reason != "FULFILLMENT_QUANTITY_MISMATCH" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("order cancelled", func(t *testing.T) {
		service, core, remote := fulfillmentEligibilityInput(t)
		remote.CancelledAt = "2026-10-29T00:00:00Z"
		if _, reason := service.checkEligible(core, remote); reason != "ORDER_CANCELLED" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("remote variant is unmapped", func(t *testing.T) {
		service, core, remote := fulfillmentEligibilityInput(t)
		remote.FulfillmentOrders.Nodes[0].LineItems.Nodes[0].LineItem.Variant.ID = "gid://shopify/ProductVariant/999"
		if _, reason := service.checkEligible(core, remote); reason != "FULFILLMENT_LINE_MAPPING_CONFLICT" {
			t.Fatalf("reason = %q", reason)
		}
	})
}

func TestShopifyFulfillmentRecoveryRequiresFullOrderReadback(t *testing.T) {
	_, core, remote := fulfillmentEligibilityInput(t)
	remote.DisplayStatus = "FULFILLED"
	remote.FulfillmentOrders.Nodes[0].Status = "CLOSED"
	remote.FulfillmentOrders.Nodes[0].LineItems.Nodes[0].RemainingQuantity = 0
	if !remoteFulfillmentConfirmsCompleteOrder(core, remote, "gid://shopify/Location/789") {
		t.Fatal("exact complete fulfillment read-back was not accepted")
	}

	remote.FulfillmentOrders.Nodes[0].LineItems.Nodes[0].TotalQuantity = 1
	if remoteFulfillmentConfirmsCompleteOrder(core, remote, "gid://shopify/Location/789") {
		t.Fatal("partial fulfillment read-back was accepted as a complete order")
	}
}

func TestRemoteFulfillmentCanBeRecoveredOnlyWithVerifiedCompleteFulfillment(t *testing.T) {
	prepare := func() (coreFulfillmentOrder, *shopifyFulfillmentSnapshot) {
		_, core, remote := fulfillmentEligibilityInput(t)
		remote.DisplayStatus = "FULFILLED"
		remote.FulfillmentOrders.Nodes[0].Status = "CLOSED"
		remote.FulfillmentOrders.Nodes[0].LineItems.Nodes[0].RemainingQuantity = 0
		remote.Fulfillments = []shopifyFulfillment{{ID: "gid://shopify/Fulfillment/1001", Status: "SUCCESS"}}
		return core, remote
	}
	core, remote := prepare()
	location := "gid://shopify/Location/789"
	if !remoteFulfillmentCanBeRecovered(core, remote, location) {
		t.Fatal("complete successful remote fulfillment was not marked recoverable")
	}

	t.Run("no successful fulfillment record", func(t *testing.T) {
		core, remote := prepare()
		remote.Fulfillments = nil
		if remoteFulfillmentCanBeRecovered(core, remote, location) {
			t.Fatal("fulfilled status alone was enough to recover without a successful fulfillment")
		}
	})
	t.Run("quantity mismatch", func(t *testing.T) {
		core, remote := prepare()
		remote.FulfillmentOrders.Nodes[0].LineItems.Nodes[0].TotalQuantity = 1
		if remoteFulfillmentCanBeRecovered(core, remote, location) {
			t.Fatal("incomplete line quantities were accepted for recovery")
		}
	})
	t.Run("location mismatch", func(t *testing.T) {
		core, remote := prepare()
		if remoteFulfillmentCanBeRecovered(core, remote, "gid://shopify/Location/999") {
			t.Fatal("fulfillment at a different Shopify location was accepted")
		}
	})
}

func TestShopifyFulfillmentMutationOmitsOptionalTracking(t *testing.T) {
	lines := []map[string]any{{"fulfillmentOrderId": "gid://shopify/FulfillmentOrder/456"}}
	input := shopifyFulfillmentMutationInput(lines, ShopifyFulfillmentRequest{})
	if _, ok := input["trackingInfo"]; ok {
		t.Fatal("trackingInfo was sent when no shipping details were provided")
	}
	if input["notifyCustomer"] != false || input["lineItemsByFulfillmentOrder"] == nil {
		t.Fatalf("required fulfillment fields are missing: %#v", input)
	}

	input = shopifyFulfillmentMutationInput(lines, ShopifyFulfillmentRequest{
		TrackingCompany: "DHL", TrackingNumber: "TRACK-123",
	})
	if _, ok := input["trackingInfo"]; !ok {
		t.Fatal("trackingInfo was omitted when shipping details were provided")
	}
}
