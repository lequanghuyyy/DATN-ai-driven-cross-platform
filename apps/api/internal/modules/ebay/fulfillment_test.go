package ebay

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

var fulfillmentTestKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func TestNormalizeEbayFulfillmentInputRequiresExplicitCompleteLineItems(t *testing.T) {
	input := EbayFulfillmentInput{
		Confirm:        true,
		CarrierCode:    "  ups ",
		TrackingNumber: "  1Z-EXAMPLE  ",
		LineItems: []EbayFulfillmentLineInput{
			{LineItemID: "line-b", Quantity: 1},
			{LineItemID: "line-a", Quantity: 2},
		},
	}
	normalized, shippedAt, err := normalizeEbayFulfillmentInput(input)
	if err != nil {
		t.Fatalf("normalize input: %v", err)
	}
	if normalized.CarrierCode != "UPS" || normalized.TrackingNumber != "1Z-EXAMPLE" {
		t.Fatalf("unexpected normalized carrier/tracking: %#v", normalized)
	}
	if normalized.LineItems[0].LineItemID != "line-a" || normalized.LineItems[1].LineItemID != "line-b" {
		t.Fatalf("line items are not canonicalized: %#v", normalized.LineItems)
	}
	if shippedAt.IsZero() || shippedAt.Location() != time.UTC {
		t.Fatalf("shipped date must be a non-zero UTC timestamp: %v", shippedAt)
	}

	input.Confirm = false
	if _, _, err := normalizeEbayFulfillmentInput(input); err == nil {
		t.Fatal("expected missing explicit confirmation to fail")
	}
	input.Confirm = true
	input.LineItems[1].LineItemID = input.LineItems[0].LineItemID
	if _, _, err := normalizeEbayFulfillmentInput(input); err == nil {
		t.Fatal("expected duplicate line item IDs to fail")
	}
}

func TestEbayFulfillmentPayloadUsesOfficialLineItemFieldNames(t *testing.T) {
	shippedAt := time.Date(2026, 10, 31, 12, 30, 0, 0, time.UTC)
	payload, err := ebayFulfillmentPayload(EbayFulfillmentInput{
		CarrierCode:    "UPS",
		TrackingNumber: "1Z-EXAMPLE",
		LineItems:      []EbayFulfillmentLineInput{{LineItemID: "line-42", Quantity: 3}},
	}, shippedAt)
	if err != nil {
		t.Fatalf("marshal fulfillment payload: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("decode fulfillment payload: %v", err)
	}
	var lineItems []map[string]any
	if err := json.Unmarshal(decoded["lineItems"], &lineItems); err != nil {
		t.Fatalf("decode line items: %v", err)
	}
	if len(lineItems) != 1 || lineItems[0]["lineItemId"] != "line-42" || lineItems[0]["quantity"] != float64(3) {
		t.Fatalf("unexpected eBay line item payload: %s", decoded["lineItems"])
	}
	if _, exists := lineItems[0]["line_item_id"]; exists {
		t.Fatalf("payload must use eBay's camelCase lineItemId: %s", decoded["lineItems"])
	}
	if !strings.Contains(string(payload), `"shippingCarrierCode":"UPS"`) || !strings.Contains(string(payload), `"trackingNumber":"1Z-EXAMPLE"`) {
		t.Fatalf("payload is missing carrier or tracking fields: %s", payload)
	}
}

func TestEbayFulfillmentFingerprintDoesNotChangeForImplicitShippedDate(t *testing.T) {
	input := EbayFulfillmentInput{
		Confirm:        true,
		CarrierCode:    "UPS",
		TrackingNumber: "1Z-EXAMPLE",
		LineItems:      []EbayFulfillmentLineInput{{LineItemID: "line-42", Quantity: 3}},
	}
	first, _, err := normalizeEbayFulfillmentInput(input)
	if err != nil {
		t.Fatalf("normalize first request: %v", err)
	}
	second, _, err := normalizeEbayFulfillmentInput(input)
	if err != nil {
		t.Fatalf("normalize replay: %v", err)
	}
	firstFingerprint, err := ebayFulfillmentFingerprint("order-42", first)
	if err != nil {
		t.Fatalf("fingerprint first request: %v", err)
	}
	secondFingerprint, err := ebayFulfillmentFingerprint("order-42", second)
	if err != nil {
		t.Fatalf("fingerprint replay: %v", err)
	}
	if firstFingerprint != secondFingerprint {
		t.Fatal("an omitted shipped date must not make an otherwise identical idempotent replay conflict")
	}
}

func TestEbayFulfillmentBulkShipKeyFitsCoreIdempotencyContract(t *testing.T) {
	key := ebayFulfillmentBulkShipKey("channel-id", strings.Repeat("order", 40))
	if len(key) > 128 || !fulfillmentTestKeyPattern.MatchString(key) {
		t.Fatalf("invalid Core shipment idempotency key %q", key)
	}
	if key != ebayFulfillmentBulkShipKey("channel-id", strings.Repeat("order", 40)) {
		t.Fatal("Core shipment idempotency key must be deterministic")
	}
}
