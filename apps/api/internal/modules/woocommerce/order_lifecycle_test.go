package woocommerce

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestWooOrderLifecycleMappingKeepsPaymentSeparate(t *testing.T) {
	paidAt := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name, coreStatus, wooStatus, wantState, wantError, wantStatus string
		paid                                                          time.Time
	}{
		{"confirmed unpaid hold", "confirmed", "on-hold", "not_eligible", "PAYMENT_NOT_CONFIRMED", "", time.Time{}},
		{"confirmed paid hold", "confirmed", "on-hold", "verified", "", "processing", paidAt},
		{"packed while payment is pending", "packed", "pending", "not_eligible", "REMOTE_NOT_READY_FOR_FULFILLMENT", "", time.Time{}},
		{"shipped while order is held", "shipped", "on-hold", "not_eligible", "REMOTE_NOT_READY_FOR_FULFILLMENT", "", paidAt},
		{"packed preserves processing", "packed", "processing", "verified", "", "", time.Time{}},
		{"shipped preserves completed", "shipped", "completed", "not_eligible", "REMOTE_COMPLETED_AHEAD", "", time.Time{}},
		{"delivered completes processing", "delivered", "processing", "verified", "", "completed", time.Time{}},
		{"delivered cannot change unpaid hold", "delivered", "on-hold", "not_eligible", "PAYMENT_NOT_CONFIRMED", "", time.Time{}},
		{"terminal remote conflicts", "delivered", "refunded", "conflict", "REMOTE_ORDER_TERMINAL", "", time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := planWooOrderLifecycle(tc.coreStatus, WooOrder{Status: tc.wooStatus, DatePaidGMT: tc.paid})
			if plan.state != tc.wantState || plan.errorCode != tc.wantError || plan.status != tc.wantStatus {
				t.Fatalf("plan=%+v, want state=%q error=%q status=%q", plan, tc.wantState, tc.wantError, tc.wantStatus)
			}
		})
	}
}

func TestWooOrderMetaValueUsesNewestDuplicate(t *testing.T) {
	order := WooOrder{MetaData: []WooOrderMetaData{
		{ID: 5, Key: "octoflow_fulfillment_status", Value: json.RawMessage(`"packed"`)},
		{ID: 9, Key: "octoflow_fulfillment_status", Value: json.RawMessage(`"shipped"`)},
	}}
	if got := wooOrderMetaValue(order, "octoflow_fulfillment_status"); got != "shipped" {
		t.Fatalf("latest duplicate metadata value=%q, want shipped", got)
	}
}

func TestWooObservedLifecycleRequiresOctoFlowDeliveryEvidence(t *testing.T) {
	if got := wooObservedLifecycleTarget(WooOrder{Status: "completed"}); got != "" {
		t.Fatalf("completed status alone inferred Core lifecycle %q", got)
	}
	order := WooOrder{Status: "completed", MetaData: []WooOrderMetaData{
		{Key: "octoflow_fulfillment_status", Value: json.RawMessage(`"delivered"`)},
		{Key: "octoflow_operation_id", Value: json.RawMessage(`"77848612-4b35-4165-8d20-93cec9036baf"`)},
	}}
	if got := wooObservedLifecycleTarget(order); got != "delivered" {
		t.Fatalf("verified OctoFlow fulfillment metadata mapped to %q", got)
	}
	order.MetaData[1].Value = json.RawMessage(`"invalid"`)
	if got := wooObservedLifecycleTarget(order); got != "" {
		t.Fatalf("invalid operation metadata inferred Core lifecycle %q", got)
	}
	if got := wooObservedLifecycleTarget(WooOrder{Status: "processing"}); got != "confirmed" {
		t.Fatalf("processing maps to %q, want confirmed", got)
	}
}

func TestWooLifecycleMetadataAndNotesAreIdempotentAndInternal(t *testing.T) {
	const op = "77848612-4b35-4165-8d20-93cec9036baf"
	remote := WooOrder{MetaData: []WooOrderMetaData{{ID: 17, Key: "octoflow_fulfillment_status", Value: json.RawMessage(`"confirmed"`)}}}
	metadata := wooLifecycleMetadata(remote, "packed", op, 3)
	if len(metadata) != 3 || metadata[0].ID != 17 || metadata[0].Value != "packed" || metadata[1].Value != op || metadata[2].Value != strconv.FormatInt(3, 10) {
		t.Fatalf("metadata update did not preserve and replace owned values: %+v", metadata)
	}
	note := "OctoFlow: Đơn hàng đã được đóng gói. [OctoFlow operation " + op + "]"
	if !hasWooLifecycleNote([]WooOrderNote{{ID: 1, Note: note}}, op) || hasWooLifecycleNote([]WooOrderNote{{ID: 2, Note: note, Customer: true}}, op) {
		t.Fatal("operation marker did not distinguish an internal note from a customer note")
	}

	requests := 0
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		requests++
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		switch request.Method + " " + request.URL.Path {
		case "PUT /wp-json/wc/v3/orders/91":
			if payload["status"] != "completed" {
				t.Fatalf("update status=%v", payload["status"])
			}
			for _, key := range []string{"set_paid", "date_paid", "payment_method", "line_items", "stock_quantity"} {
				if _, exists := payload[key]; exists {
					t.Fatalf("lifecycle update unexpectedly changed %q", key)
				}
			}
			return jsonResponse(http.StatusOK, `{"id":91,"status":"completed"}`, nil), nil
		case "POST /wp-json/wc/v3/orders/91/notes":
			if payload["customer_note"] != false || payload["note"] == "" {
				t.Fatalf("note must be internal: %+v", payload)
			}
			return jsonResponse(http.StatusCreated, `{"id":7,"note":"internal","customer_note":false,"date_created_gmt":"2026-11-09T09:00:00"}`, nil), nil
		default:
			t.Fatalf("unexpected request %s %s", request.Method, request.URL.Path)
			return nil, nil
		}
	})
	if updated, err := client.UpdateOrderLifecycle(context.Background(), 91, "completed", metadata); err != nil || updated.Status != "completed" {
		t.Fatalf("UpdateOrderLifecycle status=%q err=%v", updated.Status, err)
	}
	if created, err := client.CreateInternalOrderNote(context.Background(), 91, note); err != nil || created.Customer {
		t.Fatalf("CreateInternalOrderNote result=%+v err=%v", created, err)
	}
	if requests != 2 {
		t.Fatalf("requests=%d, want exactly a status/metadata update and internal note", requests)
	}
}
