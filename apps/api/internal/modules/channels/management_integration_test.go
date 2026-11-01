//go:build integration

package channels

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

type fixedOrderPoller struct {
	calls     int
	processed int
}

func (p *fixedOrderPoller) PollChannel(context.Context, string) (int, error) {
	p.calls++
	return p.processed, nil
}

func TestChannelManagementQueriesAndManualPollLifecycle(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	if err := seed.Apply(ctx, db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	var shopID, channelID, actorID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name,currency) VALUES('Channels Management Test','VND') RETURNING id::text`).Scan(&shopID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status)
		VALUES($1::uuid,'shopify','Channels Test Store','marketplace','sandbox','connected') RETURNING id::text`, shopID).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role)
		VALUES('channels-management@example.test',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	repository := NewRepository(db.Pool).WithRuntimeFeatures(RuntimeFeatures{ShopifyOrderPolling: true})

	products, err := repository.Products(ctx, channelID, ProductParams{State: "not_published", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if products.TotalCount == 0 || len(products.Products) == 0 || products.Products[0].ListingCount != 0 || products.Products[0].State != "not_published" {
		t.Fatalf("unpublished Core product was omitted or misclassified: %+v", products)
	}

	orders, err := repository.OrderIngestion(ctx, channelID, OrderIngestionParams{State: "all", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if orders.Summary.Total != 0 || len(orders.Receipts) != 0 {
		t.Fatalf("empty order ingestion view is inconsistent: %+v", orders)
	}
	settings, err := repository.Settings(ctx, channelID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.ConnectionState != "disconnected" || settings.ConnectorIdentity["shop_domain"] != nil {
		t.Fatalf("missing Shopify connection was presented as configured: %+v", settings)
	}

	queued, err := repository.RequestOrderPoll(ctx, channelID, "poll-001", actorID)
	if err != nil || queued.Status != "queued" || queued.ID == "" {
		t.Fatalf("manual poll request = %+v, %v", queued, err)
	}
	repeated, err := repository.RequestOrderPoll(ctx, channelID, "poll-001", actorID)
	if err != nil || !repeated.Repeated || repeated.ID != queued.ID {
		t.Fatalf("manual poll idempotency replay = %+v, %v", repeated, err)
	}
	if _, err := repository.RequestOrderPoll(ctx, channelID, "poll-002", actorID); !errors.Is(err, ErrPollConflict) {
		t.Fatalf("overlapping manual poll = %v, want conflict", err)
	}
	poller := &fixedOrderPoller{processed: 3}
	worker := NewOrderPollWorker(db.Pool, map[string]OrderPoller{"shopify": poller})
	if worked, err := worker.Step(ctx); err != nil || worked != 1 {
		t.Fatalf("manual poll worker step = %d, %v", worked, err)
	}
	if poller.calls != 1 {
		t.Fatalf("connector poller calls = %d, want 1", poller.calls)
	}
	completed, err := repository.RequestOrderPoll(ctx, channelID, "poll-001", actorID)
	if err != nil || completed.Status != "completed" || completed.ProcessedCount != 3 || !completed.Repeated {
		t.Fatalf("completed poll replay = %+v, %v", completed, err)
	}

	activity, err := repository.Activity(ctx, channelID, ActivityParams{Domain: "order", Limit: 10})
	if err != nil || len(activity.Activities) != 1 || activity.Activities[0].ID != "order_poll:"+queued.ID {
		t.Fatalf("manual poll activity = %+v, %v", activity, err)
	}
	detail, err := repository.ActivityDetail(ctx, channelID, "order_poll:"+queued.ID)
	if err != nil || detail.State != "completed" || len(detail.Evidence) != 1 {
		t.Fatalf("manual poll activity detail = %+v, %v", detail, err)
	}
}
