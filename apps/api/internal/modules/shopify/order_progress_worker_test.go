package shopify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

func TestProgressRetryOnlyForTemporaryFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		state string
		retry bool
	}{
		{"timeout", context.DeadlineExceeded, "failed", true},
		{"network", &ClientError{Code: "TEMPORARY", Retryable: true}, "failed", true},
		{"rate limit", &syncing.DeferredError{RetryAfter: time.Second}, "failed", true},
		{"scope", &ClientError{Code: "MISSING_SCOPE"}, "blocked", false},
		{"store disconnected", &syncing.RefusedError{Channel: "shopify"}, "blocked", false},
		{"hold", &ClientError{Code: "SHOPIFY_ORDER_ON_HOLD"}, "blocked", false},
		{"mapping", &ClientError{Code: "FULFILLMENT_QUANTITY_MISMATCH"}, "conflict", false},
		{"unknown transport", errors.New("connection reset"), "failed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, retry := progressFailureDisposition(tc.err)
			if state != tc.state || retry != tc.retry {
				t.Fatalf("got %s/%t, want %s/%t", state, retry, tc.state, tc.retry)
			}
		})
	}
}

func TestProgressReadbackRecoversLostAcknowledgement(t *testing.T) {
	service, core, remote := fulfillmentEligibilityInput(t)
	core.Status = "confirmed"
	ids := []string{"gid://shopify/FulfillmentOrder/456"}
	if progressReadbackMatches(ids, remote) {
		t.Fatal("an OPEN fulfillment order was accepted as verified")
	}
	remote.FulfillmentOrders.Nodes[0].Status = "IN_PROGRESS"
	if _, synced, reason := service.checkProgressEligible(core, remote); synced || reason != "FULFILLMENT_PROGRESS_READBACK_MISMATCH" {
		t.Fatalf("FO was in progress but order display was not: synchronized=%t reason=%s", synced, reason)
	}
	remote.DisplayStatus = "IN_PROGRESS"
	if !progressReadbackMatches(ids, remote) {
		t.Fatal("independent Shopify read-back did not recover a lost acknowledgement")
	}
	remote.DisplayStatus = "PARTIALLY_FULFILLED"
	if progressReadbackMatches(ids, remote) {
		t.Fatal("a partial Shopify order was accepted as fully in progress")
	}
}

func TestShopifyLifecycleCompatibilityDoesNotEquateFulfilledWithDelivered(t *testing.T) {
	for _, tc := range []struct {
		core, remote, progress, record, want string
	}{
		{"confirmed", "UNFULFILLED", "pending", "", "pending"},
		{"confirmed", "IN_PROGRESS", "verified", "", "in_sync"},
		{"packed", "IN_PROGRESS", "verified", "", "in_sync"},
		{"shipped", "IN_PROGRESS", "verified", "", "pending"},
		{"shipped", "PARTIALLY_FULFILLED", "verified", "", "conflict"},
		{"shipped", "FULFILLED", "verified", "", "pending"},
		{"delivered", "FULFILLED", "verified", "succeeded", "pending"},
		{"cancelled", "UNFULFILLED", "", "", "not_applicable"},
	} {
		view := ShopifyFulfillmentView{CoreStatus: tc.core, ShopifyFulfillment: tc.remote,
			ProgressState: tc.progress, RecordState: tc.record, ProgressSynchronized: tc.remote == "IN_PROGRESS"}
		if got := evaluateShopifyOrderSync(view); got != tc.want {
			t.Errorf("%s/%s: got %s, want %s", tc.core, tc.remote, got, tc.want)
		}
	}
	if got := evaluateShopifyOrderSync(ShopifyFulfillmentView{CoreStatus: "delivered", ShopifyFulfillment: "FULFILLED", ShopifyDeliveryStatus: "DELIVERED"}); got != "in_sync" {
		t.Fatalf("verified delivery event was %s, want in_sync", got)
	}
	if got := evaluateShopifyOrderSync(ShopifyFulfillmentView{CoreStatus: "shipped", ShopifyFulfillment: "FULFILLED", ShopifyShipmentStatus: "IN_TRANSIT"}); got != "in_sync" {
		t.Fatalf("verified shipment event was %s, want in_sync", got)
	}
	if got := evaluateShopifyOrderSync(ShopifyFulfillmentView{CoreStatus: "confirmed", ProgressState: "failed",
		ProgressAttemptCount: 2, RemoteReadError: "REMOTE_TIMEOUT"}); got != "pending" {
		t.Fatalf("temporary outage with retry scheduled was %s, want pending", got)
	}
	if got := evaluateShopifyOrderSync(ShopifyFulfillmentView{CoreStatus: "confirmed", ProgressState: "blocked",
		RemoteReadError: "MISSING_SCOPE"}); got != "blocked" {
		t.Fatalf("missing scope was %s, want blocked", got)
	}
}

func TestShipmentMilestonesRequireRemoteEvidence(t *testing.T) {
	remote := &shopifyFulfillmentSnapshot{DisplayStatus: "FULFILLED", Fulfillments: []shopifyFulfillment{{ID: "gid://shopify/Fulfillment/1", Status: "SUCCESS"}}}
	if allFulfillmentsInTransit(remote) || allFulfillmentsDelivered(remote) {
		t.Fatal("a created fulfillment was mistaken for a shipment milestone")
	}
	remote.Fulfillments[0].InTransitAt = "2026-11-06T10:00:00Z"
	if !allFulfillmentsInTransit(remote) || allFulfillmentsDelivered(remote) {
		t.Fatal("in-transit evidence was not distinguished from delivery")
	}
	remote.Fulfillments[0].DeliveredAt = "2026-11-06T11:00:00Z"
	if !allFulfillmentsDelivered(remote) {
		t.Fatal("delivered evidence was not recognized")
	}
	remote.Fulfillments[0].DeliveredAt = ""
	remote.Fulfillments[0].Events.Nodes = append(remote.Fulfillments[0].Events.Nodes, struct {
		Status string `json:"status"`
	}{Status: "DELIVERED"})
	if !allFulfillmentsDelivered(remote) {
		t.Fatal("delivery event did not recover a lost mutation acknowledgement")
	}
}
