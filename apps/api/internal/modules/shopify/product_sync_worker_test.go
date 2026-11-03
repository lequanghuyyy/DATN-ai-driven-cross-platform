package shopify

import (
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

func TestProductSyncDeferralUsesCoordinatorDelay(t *testing.T) {
	wantDelay := 150 * time.Millisecond
	state, code, delay := productSyncOutcome(&syncing.DeferredError{
		Reason:     shopifyGraphQLRequestDeferredReason,
		RetryAfter: wantDelay,
	}, 1)
	if state != "retrying" || code != "SHOPIFY_REQUEST_DEFERRED" || delay != time.Second {
		t.Fatalf("productSyncOutcome() = (%q, %q, %s), want retrying, SHOPIFY_REQUEST_DEFERRED, 1s", state, code, delay)
	}
	if got := shopifyProductSyncErrorCode(&syncing.DeferredError{Reason: shopifyGraphQLRequestDeferredReason}); got != "SHOPIFY_REQUEST_DEFERRED" {
		t.Fatalf("shopifyProductSyncErrorCode() = %q, want SHOPIFY_REQUEST_DEFERRED", got)
	}
}
