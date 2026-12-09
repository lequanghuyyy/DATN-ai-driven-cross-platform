//go:build integration

package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestQueueDurabilityQuarantineRecoveryAndSharedOutbox(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shop, actor, product, variant string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name) VALUES('Tiki intake fixture') RETURNING id::text`).Scan(&shop); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('intake@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,status,currency) VALUES('Core owned','active','VND') RETURNING id::text`).Scan(&product); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,price_minor)
		VALUES($1::uuid,'CORE-A','BLACK','M',100) RETURNING id::text`, product).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,20,0,0)`, variant); err != nil {
		t.Fatal(err)
	}
	cfg := config.TikiConfig{Enabled: true, OrderImportEnabled: true, QueueConsumeEnabled: true, ClientID: "fixture", ClientSecret: "fixture-only",
		ExpectedSellerID: "5678", TokenEncryptionKey: make([]byte, 32)}
	repo := NewRepository(db.Pool, cfg)
	queue := "33333333-3333-4333-8333-333333333333"
	notification := orderNotification{ID: "44444444-4444-4444-8444-444444444444", SID: "fixture-sid", Type: "ORDER_CREATED_SUCCESSFULLY", Version: "v1"}
	notification.Payload.Order = "950030154"
	valid, _ := json.Marshal(notification)
	unknown := notification
	unknown.ID, unknown.Type = "55555555-5555-4555-8555-555555555555", "FUTURE_EVENT"
	other, _ := json.Marshal(unknown)
	body := fmt.Sprintf(`{"events":[%s,%s,%s],"ack_id":"opaque-batch-token"}`, valid, other, valid)
	ackFails := true
	channel := ""
	var postCalls, ackCalls int
	backfillStatus := 200
	orderDetail := []byte(strings.ReplaceAll(string(acceptedDetail(t, "queueing")), "seller_confirmed", "waiting"))
	backfillResponse := `{"data":[{"code":"950030154"}],"paging":{"total":1,"current_page":1,"last_page":1,"per_page":20}}`
	client := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			postCalls++
		}
		switch req.URL.Path {
		case "/sc/oauth2/token":
			return response(200, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`), nil
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"sid":"fixture-sid","name":"Synthetic seller","active":1}`), nil
		case "/integration/v1/queues":
			return response(200, fmt.Sprintf(`[{"code":%q,"status":"ACTIVE"}]`, queue)), nil
		case "/integration/v1/queues/" + queue + "/subscriptions":
			return response(200, `[{"code":"66666666-6666-4666-8666-666666666666","sid":"fixture-sid","active":true,"event_type":"ORDER_CREATED_SUCCESSFULLY"},
				{"code":"77777777-7777-4777-8777-777777777777","sid":"fixture-sid","active":true,"event_type":"ORDER_STATUS_UPDATED"}]`), nil
		case "/integration/v1/queues/" + queue + "/events/pull":
			var sent struct {
				Ack *string `json:"ack_id"`
			}
			if json.NewDecoder(req.Body).Decode(&sent) != nil || sent.Ack != nil {
				t.Fatal("replayed an ambiguous old ack")
			}
			return response(200, body), nil
		case "/integration/v1/queues/" + queue + "/events/ack":
			ackCalls++
			var receipts, positions, core int
			if err := db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM tiki_order_receipts),
				(SELECT count(*) FROM tiki_order_batch_events),(SELECT count(*) FROM orders)`).Scan(&receipts, &positions, &core); err != nil {
				t.Fatal(err)
			}
			if receipts != 2 || positions != 3 {
				t.Fatal("ack before the entire batch was durable")
			}
			if ackCalls == 1 && core != 0 {
				t.Fatal("ack depended on business success instead of batch durability")
			}
			if ackFails {
				return response(503, `{}`), nil
			}
			return response(200, `{"status":"ok"}`), nil
		case "/integration/v2/orders/950030154":
			return response(200, string(orderDetail)), nil
		case "/integration/v2/orders":
			if req.URL.Query().Get("updated_from_date") != "" || req.URL.Query().Get("created_from_date") == "" {
				t.Fatal("used deprecated updated-date polling")
			}
			return response(backfillStatus, backfillResponse), nil
		default:
			t.Fatalf("unapproved remote endpoint: %s", req.URL.Path)
			return nil, ErrInvalid
		}
	})
	client.cfg = cfg
	c, err := repo.Connect(ctx, client, actor)
	if err != nil {
		t.Fatal(err)
	}
	channel = c.ChannelID
	if err = repo.ConfigureOrders(ctx, channel, actor, client, QueueConfiguration{QueueCode: queue, Enabled: true, ConsumeEvents: true}); err != nil {
		t.Fatal(err)
	}
	t.Run("manual poll after scheduled scan", func(t *testing.T) {
		if err := repo.scheduleOrders(ctx, 10*time.Second); err != nil {
			t.Fatal(err)
		}
		polls := channels.NewRepository(db.Pool).WithRuntimeFeatures(channels.RuntimeFeatures{TikiEnabled: true, TikiOrderImport: true})
		if _, err := polls.RequestOrderPoll(ctx, channel, "manual-1", actor); !errors.Is(err, channels.ErrPollConflict) {
			t.Fatalf("expected active scan to block manual poll, got %v", err)
		}
		finishPoll := func() {
			t.Helper()
			result, err := db.Pool.Exec(ctx, `UPDATE channel_order_poll_requests SET status='completed',finished_at=clock_timestamp() WHERE channel_id=$1::uuid AND status='queued'`, channel)
			if err != nil || result.RowsAffected() != 1 {
				t.Fatalf("expected one queued poll, got %v, %v", result, err)
			}
		}
		finishPoll()
		if _, err := polls.RequestOrderPoll(ctx, channel, "manual-1", actor); err != nil {
			t.Fatal(err)
		}
		finishPoll()
		if _, err := polls.RequestOrderPoll(ctx, channel, "manual-2", actor); !errors.Is(err, channels.ErrPollConflict) {
			t.Fatalf("expected manual poll cooldown, got %v", err)
		}
	})
	scope, token, err := repo.mappingToken(ctx, channel, client)
	if err != nil {
		t.Fatal(err)
	}
	q, err := repo.loadOrderQueue(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.consumeBatch(ctx, q, token, client); err == nil {
		t.Fatal("ambiguous ack was hidden")
	}
	if ackCalls != 1 {
		t.Fatal("blindly retried mutating ack POST")
	}
	var state string
	if err = db.Pool.QueryRow(ctx, `SELECT ack_state FROM tiki_order_batches`).Scan(&state); err != nil || state != "unknown" {
		t.Fatal("ack uncertainty not durable")
	}
	ackFails = false
	if err = repo.consumeBatch(ctx, q, token, client); err != nil {
		t.Fatal(err)
	}
	worker := &OrderWorker{Repo: repo, Client: client, Inbound: orders.NewInboundService(db.Pool).WithTikiOrderImport(true, repo.fingerprint()).
		WithEvents(func(q *dbgen.Queries) outbox.Recorder { return outbox.NewSQLRecorder(q) })}
	receipt, err := worker.claimReceipt(ctx, channel)
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.processReceipt(ctx, q, token, receipt); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&count); err != nil || count != 0 {
		t.Fatal("unmapped order created business data")
	}
	if err = db.Pool.QueryRow(ctx, `SELECT state FROM tiki_order_receipts WHERE id=$1::uuid`, receipt.ID).Scan(&state); err != nil || state != "quarantined" {
		t.Fatal("missing mapping was not durable")
	}
	if _, err = db.Pool.Exec(ctx, `WITH l AS (
		INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,quantity_basis,external_verified_at)
		VALUES($1::uuid,$2::uuid,'CORE-A','11464923','11464923',false,'ats',clock_timestamp()) RETURNING id)
		INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,active)
		SELECT id,$1::uuid,'11464923','8609380684187','CORE-A',1 FROM l`, channel, variant); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_order_receipts SET state='pending',attempts=0,next_attempt_at=clock_timestamp() WHERE id=$1::uuid`, receipt.ID); err != nil {
		t.Fatal(err)
	}
	receipt, err = worker.claimReceipt(ctx, channel)
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.processReceipt(ctx, q, token, receipt); err != nil {
		t.Fatal(err)
	}
	var onHand, price int64
	var events int
	if err = db.Pool.QueryRow(ctx, `SELECT b.on_hand,v.price_minor,(SELECT count(*) FROM sync_events) FROM inventory_balances b
		JOIN product_variants v ON v.id=b.variant_id WHERE b.variant_id=$1::uuid`, variant).Scan(&onHand, &price, &events); err != nil {
		t.Fatal(err)
	}
	if onHand != 19 || price != 100 || events == 0 {
		t.Fatal("shared lifecycle/outbox or Core price ownership was bypassed")
	}
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&count); err != nil || count != 1 {
		t.Fatal("order identity not unique")
	}
	var orderStatus string
	if err = db.Pool.QueryRow(ctx, `SELECT status FROM orders`).Scan(&orderStatus); err != nil || orderStatus != "placed" {
		t.Fatal("waiting seller confirmation was incorrectly promoted to confirmed")
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_order_receipts SET state='pending',attempts=0,next_attempt_at=clock_timestamp() WHERE id=$1::uuid`, receipt.ID); err != nil {
		t.Fatal(err)
	}
	replay, err := worker.claimReceipt(ctx, channel)
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.processReceipt(ctx, q, token, replay); err != nil {
		t.Fatal(err)
	}
	var after int64
	var afterEvents int
	if err = db.Pool.QueryRow(ctx, `SELECT on_hand,(SELECT count(*) FROM sync_events) FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&after, &afterEvents); err != nil || after != onHand || afterEvents != events {
		t.Fatal("replay performed business twice")
	}
	if err = worker.finishReceipt(ctx, q, receipt, nil, orders.CanonicalOrderEvent{}, "STALE_WORKER"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale lease owner wrote a result")
	}
	// A later seller confirmation progresses the existing order without selling stock twice.
	orderDetail = acceptedDetail(t, "queueing")
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_order_receipts SET state='pending',attempts=0,next_attempt_at=clock_timestamp() WHERE id=$1::uuid`, receipt.ID); err != nil {
		t.Fatal(err)
	}
	confirmed, err := worker.claimReceipt(ctx, channel)
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.processReceipt(ctx, q, token, confirmed); err != nil {
		t.Fatal(err)
	}
	if err = db.Pool.QueryRow(ctx, `SELECT status FROM orders`).Scan(&orderStatus); err != nil || orderStatus != "confirmed" {
		t.Fatal("seller confirmation did not progress the imported order")
	}
	if err = db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&after); err != nil || after != onHand {
		t.Fatal("seller confirmation sold stock twice")
	}
	var public OrderIntakeState
	public, err = repo.OrderIntake(ctx, channel, 1)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(public)
	if strings.Contains(string(encoded), "opaque-batch-token") || strings.Contains(string(encoded), "DO-NOT-RETAIN") || strings.Contains(string(encoded), "fixture-token") {
		t.Fatal("private payload leaked through status")
	}
	// Fixed-window recovery discovers codes only, commits the page and later fetches detail.
	if _, err = db.Pool.Exec(ctx, `INSERT INTO tiki_order_backfills(channel_id,request_key,generation,created_from,created_to,requested_by)
		VALUES($1::uuid,'initial', $2,$3,$4,$5::uuid)`, channel, q.Generation, time.Date(2020, 8, 10, 0, 0, 0, 0, time.UTC), time.Date(2020, 8, 16, 0, 0, 0, 0, time.UTC), actor); err != nil {
		t.Fatal(err)
	}
	beforePosts := postCalls
	if err = worker.backfillPage(ctx, q, token); err != nil {
		t.Fatal(err)
	}
	if postCalls != beforePosts {
		t.Fatal("backfill performed a production mutation")
	}
	if err = db.Pool.QueryRow(ctx, `SELECT state FROM tiki_order_backfills`).Scan(&state); err != nil || state != "completed" {
		t.Fatal("backfill checkpoint not durable")
	}
	t.Run("empty_backfill_verifies_order_read_access", func(t *testing.T) {
		original := backfillResponse
		defer func() { backfillStatus, backfillResponse = 200, original }()
		for i, tc := range []struct {
			status   int
			body     string
			verified bool
		}{
			{200, `{"data":[],"paging":{"total":0,"current_page":1,"last_page":0,"per_page":20}}`, true},
			{200, `{"data":[],"paging":{"total":1,"current_page":1,"last_page":1,"per_page":20}}`, false},
			{403, `{}`, false},
		} {
			backfillStatus, backfillResponse = tc.status, tc.body
			if _, err := db.Pool.Exec(ctx, `UPDATE tiki_order_queues SET orders_read_verified_at=NULL WHERE channel_id=$1::uuid`, channel); err != nil {
				t.Fatal(err)
			}
			var id string
			if err := db.Pool.QueryRow(ctx, `INSERT INTO tiki_order_backfills(channel_id,request_key,generation,created_from,created_to,requested_by)
 VALUES($1::uuid,$2,$3,'2020-08-10T00:00:00Z','2020-08-16T00:00:00Z',$4::uuid) RETURNING id::text`, channel, fmt.Sprintf("empty-scan-%d", i), q.Generation, actor).Scan(&id); err != nil {
				t.Fatal(err)
			}
			err := worker.backfillPage(ctx, q, token)
			var verified bool
			if readErr := db.Pool.QueryRow(ctx, `SELECT orders_read_verified_at IS NOT NULL FROM tiki_order_queues WHERE channel_id=$1::uuid`, channel).Scan(&verified); readErr != nil || verified != tc.verified || (err == nil) != tc.verified {
				t.Fatalf("empty scan incorrectly verified access: verified=%v expected=%v err=%v read=%v", verified, tc.verified, err, readErr)
			}
			if _, err := db.Pool.Exec(ctx, `UPDATE tiki_order_backfills SET state='needs_review' WHERE id=$1::uuid AND state='queued'`, id); err != nil {
				t.Fatal(err)
			}
		}
	})
	// Only an authoritative full pre-fulfillment cancellation can restore Core stock.
	cancellation := acceptedDetail(t, "canceled")
	canonical, reason := intakeOrder(cancellation, NormalizationContext{ShopID: q.Shop, ChannelID: q.Channel, SellerID: q.Seller,
		Currency: q.Currency, Source: "polling", ObservedAt: time.Now()}, q.Generation)
	if reason != "" {
		t.Fatal(reason)
	}
	cancelNotice := notification
	cancelNotice.ID, cancelNotice.Type = "88888888-8888-4888-8888-888888888888", "ORDER_STATUS_UPDATED"
	cancelRaw, _ := json.Marshal(cancelNotice)
	store, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.saveReceipt(ctx, store, q, "queue", cancelRaw); err != nil {
		t.Fatal(err)
	}
	if err = store.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// A completed backfill can also have left a pending receipt for this same order.
	// Mark that duplicate via the same intake path first, without another deduction.
	for i := 0; i < 2; i++ {
		item, err := worker.claimReceipt(ctx, channel)
		if err != nil {
			t.Fatal(err)
		}
		if item.Identity == cancelNotice.ID {
			if err = worker.finishReceipt(ctx, q, item, cancellation, canonical, ""); err != nil {
				t.Fatal(err)
			}
		} else if err = worker.processReceipt(ctx, q, token, item); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&after); err != nil || after != 20 {
		t.Fatal("full cancellation did not use shared stock restoration")
	}
	oldScope := q
	if _, err = repo.Connect(ctx, client, actor); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err = repo.requireOrderQueue(ctx, tx, oldScope); !errors.Is(err, ErrConflict) {
		t.Fatal("old connection generation accepted")
	}
}
