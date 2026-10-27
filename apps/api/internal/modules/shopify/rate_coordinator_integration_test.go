//go:build integration

package shopify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

func TestPostgresRateCoordinatorSharesLocksAndUsesObservedCosts(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	one := NewPostgresRateCoordinator(db.Pool)
	two := NewPostgresRateCoordinator(db.Pool)
	shop, appID := integrationDomain, "coordinator-test-app"
	operationHash := graphqlOperationHash("query { shop { id } }")

	first, err := one.Acquire(ctx, shop, appID, "OctoFlowInventoryRead", operationHash)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := two.Acquire(ctx, shop, appID, "OctoFlowInventoryRead", operationHash); err == nil {
		t.Fatal("second process entered while the first held the per-app/store request lock")
	} else {
		var deferred *syncing.DeferredError
		if !errors.As(err, &deferred) || deferred.RetryAfter <= 0 {
			t.Fatalf("contended admission = %v, want durable defer", err)
		}
	}
	observation := RateLimitObservation{Source: "runtime", RequestedQueryCost: floatPtr(100), ActualQueryCost: floatPtr(80),
		MaximumAvailable: floatPtr(500), CurrentlyAvailable: floatPtr(200), RestoreRate: floatPtr(50)}
	if err := first.Complete(ctx, observation, 200, "", 25*time.Millisecond, "succeeded", 0); err != nil {
		t.Fatal(err)
	}

	var learnedRequested, learnedActual float64
	if err := db.Pool.QueryRow(ctx, `SELECT requested_cost,actual_cost FROM shopify_graphql_query_costs
		WHERE shop_domain=$1 AND app_id=$2 AND operation_hash=$3`, shop, appID, operationHash).Scan(&learnedRequested, &learnedActual); err != nil {
		t.Fatal(err)
	}
	if learnedRequested != 100 || learnedActual != 80 {
		t.Fatalf("learned requested/actual cost = %v/%v", learnedRequested, learnedActual)
	}

	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_graphql_rate_state SET currently_available=20,observed_at=clock_timestamp()
		WHERE shop_domain=$1 AND app_id=$2`, shop, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := two.Acquire(ctx, shop, appID, "OctoFlowInventoryRead", operationHash); err == nil {
		t.Fatal("request was admitted below its learned query cost plus safety margin")
	} else {
		var deferred *syncing.DeferredError
		if !errors.As(err, &deferred) || deferred.RetryAfter < time.Second {
			t.Fatalf("budget defer = %v, want restore-rate based wait", err)
		}
	}

	if _, err := db.Pool.Exec(ctx, `UPDATE shopify_graphql_rate_state SET currently_available=300,observed_at=clock_timestamp()
		WHERE shop_domain=$1 AND app_id=$2`, shop, appID); err != nil {
		t.Fatal(err)
	}
	final, err := two.Acquire(ctx, shop, appID, "OctoFlowInventoryRead", operationHash)
	if err != nil {
		t.Fatalf("request with sufficient observed budget was deferred: %v", err)
	}
	if err := final.Complete(ctx, observation, 200, "", 12*time.Millisecond, "succeeded", 0); err != nil {
		t.Fatal(err)
	}

	var deferredCount, successCount int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE outcome='deferred'),count(*) FILTER (WHERE outcome='succeeded')
		FROM shopify_graphql_call_metrics WHERE shop_domain=$1 AND operation_hash=$2 AND operation_name=$3`, shop, operationHash, "OctoFlowInventoryRead").Scan(&deferredCount, &successCount); err != nil {
		t.Fatal(err)
	}
	if deferredCount < 2 || successCount != 2 {
		t.Fatalf("persisted coordinator metrics deferred/succeeded = %d/%d", deferredCount, successCount)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := two.Acquire(cancelled, shop, appID, "OctoFlowInventoryRead", operationHash); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled admission = %v, want context cancellation", err)
	}
}

func floatPtr(value float64) *float64 { return &value }
