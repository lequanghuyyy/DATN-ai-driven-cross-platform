package shopify

import (
	"testing"
	"time"
)

func TestShopifyProductAndInventoryWebhookTopicsAreAccepted(t *testing.T) {
	for _, topic := range []string{"products/create", "products/update", "products/delete", "inventory_levels/update", "inventory_items/update"} {
		if !supportedWebhookTopic(topic) {
			t.Errorf("supported webhook topic %q was rejected", topic)
		}
	}
	for _, topic := range []string{"products/updated", "inventory_levels/create", "orders/paid", "unknown"} {
		if supportedWebhookTopic(topic) {
			t.Errorf("unexpected webhook topic %q was accepted", topic)
		}
	}
}

func TestShopifyOrderWebhookMetadataKeepsPaymentAndFulfillmentSeparate(t *testing.T) {
	metadata, err := parseShopifyOrderWebhookMetadata([]byte(`{"id":12345,"created_at":"2026-10-20T10:00:00Z","updated_at":"2026-10-29T10:30:00Z","cancelled_at":null,"financial_status":"paid","fulfillment_status":"partial"}`))
	if err != nil {
		t.Fatal(err)
	}
	if metadata.ID != "gid://shopify/Order/12345" || metadata.PaymentStatus != "PAID" || metadata.FulfillmentStatus != "PARTIAL" {
		t.Fatalf("unexpected external order state: %+v", metadata)
	}
	if !metadata.CreatedAt.Equal(time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)) ||
		!metadata.UpdatedAt.Equal(time.Date(2026, 10, 29, 10, 30, 0, 0, time.UTC)) || metadata.CancelledAt != nil {
		t.Fatalf("unexpected event timestamps: %+v", metadata)
	}
}

func TestShopifyOrderWebhookMetadataRequiresValidOrderIdentityAndTimestamp(t *testing.T) {
	for _, payload := range []string{
		`{"id":"gid://shopify/Product/123","created_at":"2026-10-20T10:00:00Z"}`,
		`{"id":12345,"created_at":"not-a-time"}`,
		`{"id":0,"created_at":"2026-10-20T10:00:00Z"}`,
	} {
		if _, err := parseShopifyOrderWebhookMetadata([]byte(payload)); err == nil {
			t.Errorf("invalid order webhook metadata was accepted: %s", payload)
		}
	}
}

func TestShopifyWebhookReceiptErrorCodesAreSafe(t *testing.T) {
	if got := webhookReceiptErrorCode("quarantined", "Shopify and Core currency must both be VND"); got != "CURRENCY_MISMATCH" {
		t.Fatalf("currency quarantine code = %q", got)
	}
	if got := webhookReceiptErrorCode("failed", "database password leaked"); got != "WEBHOOK_PROCESSING_FAILED" {
		t.Fatalf("failed receipt code exposed raw message: %q", got)
	}
}
