package shopify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type busyPublicationCoordinator struct {
	authorityCoordinator
	busy int
}

func (c *busyPublicationCoordinator) Acquire(ctx context.Context, shop, app, op, hash string) (GraphQLRatePermit, error) {
	if c.busy > 0 {
		c.busy--
		return nil, &syncing.DeferredError{Reason: shopifyGraphQLRequestDeferredReason, RetryAfter: 150 * time.Millisecond}
	}
	return c.authorityCoordinator.Acquire(ctx, shop, app, op, hash)
}

func TestUnpublishWaitsForStoreWithoutResendingAndReadsBack(t *testing.T) {
	var reads, writes, waits int
	client := authorityClient(gateHTTP(func(req *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		body := string(raw)
		if !strings.Contains(body, "gid://shopify/Product/100") || !strings.Contains(body, "gid://shopify/Publication/200") {
			t.Fatal("wrong target")
		}
		if strings.Contains(body, "OctoFlowPublishableState") {
			reads++
			if writes == 0 {
				return authorityResponse(200, `{"data":{"node":{"id":"gid://shopify/Product/100","status":"ACTIVE","publishedOnPublication":true}}}`), nil
			}
			return authorityResponse(200, `{"data":{"node":{"id":"gid://shopify/Product/100","status":"ACTIVE","publishedOnPublication":false}}}`), nil
		}
		if !strings.Contains(body, "publishableUnpublish(") || !strings.Contains(body, "userErrors { field message }") || reads != 1 {
			t.Fatalf("unexpected mutation %s", body)
		}
		writes++
		return authorityResponse(200, `{"data":{"publishableUnpublish":{"publishable":{"id":"gid://shopify/Product/100"},"userErrors":[]}}}`), nil
	}))
	client.cached.scopes["write_publications"] = struct{}{}
	client.coordinator = &busyPublicationCoordinator{busy: 2}
	client.wait = func(context.Context, time.Duration) error { waits++; return nil }
	db := &testfixtures.PermissionDatabase{}
	db.Allowed.Store(true)
	ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", ProductID: "22222222-2222-4222-8222-222222222222"})
	if err := client.UnpublishProduct(ctx, "gid://shopify/Product/100", "gid://shopify/Publication/200"); err != nil {
		t.Fatal(err)
	}
	if reads != 2 || writes != 1 || waits != 2 {
		t.Fatalf("reads=%d writes=%d waits=%d", reads, writes, waits)
	}
}

func TestPublicationAdmissionWaitIsBounded(t *testing.T) {
	c := authorityClient(nil)
	c.coordinator = &busyPublicationCoordinator{busy: 20}
	waits := 0
	c.wait = func(context.Context, time.Duration) error { waits++; return nil }
	_, err := c.acquireGraphQLPermit(context.Background(), "publications", "hash")
	var deferred *syncing.DeferredError
	if !errors.As(err, &deferred) || waits != 5 {
		t.Fatalf("waits=%d err=%v", waits, err)
	}
	c.wait = func(context.Context, time.Duration) error { return context.Canceled }
	if _, err := c.acquireGraphQLPermit(context.Background(), "publications", "hash"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
