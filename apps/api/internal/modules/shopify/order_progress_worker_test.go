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
		{"shipped", "FULFILLED", "verified", "", "in_sync"},
		{"delivered", "FULFILLED", "verified", "succeeded", "not_applicable"},
		{"cancelled", "UNFULFILLED", "", "", "not_applicable"},
	} {
		view := ShopifyFulfillmentView{CoreStatus: tc.core, ShopifyFulfillment: tc.remote,
			ProgressState: tc.progress, RecordState: tc.record, ProgressSynchronized: tc.remote == "IN_PROGRESS"}
		if got := evaluateShopifyOrderSync(view); got != tc.want {
			t.Errorf("%s/%s: got %s, want %s", tc.core, tc.remote, got, tc.want)
		}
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
