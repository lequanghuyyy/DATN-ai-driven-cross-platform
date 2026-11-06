package shopify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func TestVerifyWebhookHMAC(t *testing.T) {
	secret := "fixture-secret"
	body := []byte(`{"id":123,"currency":"VND"}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !VerifyWebhookHMAC(secret, body, signature) {
		t.Fatal("valid Shopify webhook signature was rejected")
	}
	if VerifyWebhookHMAC(secret, append(body, ' '), signature) {
		t.Fatal("signature was accepted for a changed raw body")
	}
	if VerifyWebhookHMAC(secret, body, "not-base64") {
		t.Fatal("malformed signature was accepted")
	}
}

func TestShopifyOrderAdapterNormalizesOrderIDsAndLines(t *testing.T) {
	adapter := ShopifyOrderAdapter{ShopID: "00000000-0000-4000-8000-000000000001",
		ChannelID: "00000000-0000-4000-8000-000000000002", Topic: "orders/create", EventID: "event-123"}
	raw := []byte(`{"id":123456,"created_at":"2026-10-27T08:30:00Z","currency":"VND","financial_status":"paid","customer":{"first_name":"Lan","last_name":"Nguyen","phone":"0900000000"},"line_items":[{"variant_id":987,"sku":"AO-001","quantity":2}]}`)
	event, err := adapter.Normalize(raw)
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if event.ExternalOrderID != "gid://shopify/Order/123456" || event.EventType != orders.InboundCreated || event.Currency != "VND" {
		t.Fatalf("normalized event identity/type/currency = %#v", event)
	}
	if len(event.Lines) != 1 || event.Lines[0].ExternalVariantID != "gid://shopify/ProductVariant/987" ||
		event.Lines[0].ExternalListingID != "AO-001" || event.Lines[0].Quantity != 2 {
		t.Fatalf("normalized lines = %#v", event.Lines)
	}
}

func TestShopifyOrderAdapterPreservesCancellationEvent(t *testing.T) {
	adapter := ShopifyOrderAdapter{ShopID: "00000000-0000-4000-8000-000000000001",
		ChannelID: "00000000-0000-4000-8000-000000000002", Topic: "orders/cancelled", EventID: "cancel-event"}
	raw := []byte(`{"id":"123456","created_at":"2026-10-27T08:30:00Z","cancelled_at":"2026-10-27T08:31:00Z","currency":"VND"}`)
	event, err := adapter.Normalize(raw)
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if event.EventType != orders.InboundCancelled || event.ExternalOrderID != "gid://shopify/Order/123456" || event.Reason == "" {
		t.Fatalf("normalized cancellation = %#v", event)
	}
	if event.EventTimestamp.Before(time.Date(2026, 10, 27, 8, 31, 0, 0, time.UTC)) {
		t.Fatalf("cancellation timestamp = %s", event.EventTimestamp)
	}
}

func TestShopifyOrderUpdateIsMarkedWithoutInventingSupportedStatus(t *testing.T) {
	adapter := ShopifyOrderAdapter{ShopID: "00000000-0000-4000-8000-000000000001",
		ChannelID: "00000000-0000-4000-8000-000000000002", Topic: "orders/updated", EventID: "update-event"}
	raw := []byte(`{"id":123456,"created_at":"2026-10-27T08:30:00Z","currency":"VND","financial_status":"pending","fulfillment_status":"partial","line_items":[{"variant_id":987,"sku":"AO-001","quantity":1}]}`)
	event, err := adapter.Normalize(raw)
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if event.Source != "webhook" || event.EventType != orders.InboundCreated || event.ExternalStatus != "PENDING/PARTIAL" {
		t.Fatalf("order update normalization = %#v", event)
	}

	// Only an explicit cancellation carries a supported Core transition.
	cancel := []byte(`{"id":123456,"created_at":"2026-10-27T08:30:00Z","cancelled_at":"2026-10-27T08:31:00Z","currency":"VND"}`)
	adapter.EventID = "update-cancel-event"
	event, err = adapter.Normalize(cancel)
	if err != nil || event.EventType != orders.InboundCancelled {
		t.Fatalf("cancelled order update = %#v, %v", event, err)
	}
}

func TestShopifyReadbackKeepsMissingWebhookContactWithoutReplacingNewValues(t *testing.T) {
	readback := []byte(`{"id":"gid://shopify/Order/1050","customer":{"first_name":"Current","phone":""},"email":"","shipping_address":null}`)
	webhook := []byte(`{"id":1050,"customer":{"first_name":"Old","last_name":"Buyer","phone":"buyer-phone"},"contact_email":"buyer@example.test","shipping_address":{"name":"Recipient","phone":"recipient-phone"}}`)
	merged, err := mergeShopifyOrderContact(readback, webhook)
	if err != nil {
		t.Fatal(err)
	}
	var payload shopifyOrderPayload
	if err := json.Unmarshal(merged, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Customer == nil || payload.Customer.FirstName != "Current" || payload.Customer.LastName != "Buyer" ||
		payload.Customer.Phone != "buyer-phone" || payload.ContactEmail != "buyer@example.test" ||
		payload.ShippingAddress == nil || payload.ShippingAddress.Name != "Recipient" {
		t.Fatalf("contact merge lost available fields: %+v", payload)
	}
}

func TestShopifyCustomerOnlyUpdateDoesNotAdvanceFulfillment(t *testing.T) {
	adapter := ShopifyOrderAdapter{ShopID: "00000000-0000-4000-8000-000000000001",
		ChannelID: "00000000-0000-4000-8000-000000000002", Topic: "orders/updated",
		EventID: "contact-update", Source: "polling", CustomerOnly: true}
	event, err := adapter.Normalize([]byte(`{"id":1050,"created_at":"2026-11-01T08:00:00Z","updated_at":"2026-11-01T08:05:00Z","cancelled_at":"2026-11-01T08:05:00Z","currency":"VND","fulfillment_status":"fulfilled","customer":{"first_name":"Buyer"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if event.EventType != orders.InboundUpdated || event.LifecycleTarget != "" || event.CustomerName != "Buyer" {
		t.Fatalf("customer-only update changed lifecycle: %+v", event)
	}
}
