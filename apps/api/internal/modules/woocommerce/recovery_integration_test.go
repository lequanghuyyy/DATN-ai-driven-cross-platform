//go:build integration

package woocommerce

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestWooManualRetryQueuesReceiptsAndWritesAudit(t *testing.T) {
	db := testdb.NewWithMigrationVersions(t,
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17,
		22, 23, 24, 25, 28, 33, 36, 39, 41, 42, 50, 51, 52,
	)
	ctx := context.Background()
	shopID := "10000000-0000-4000-8000-0000000000f7"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo Retry Test','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	connection, err := NewRepository(db.Pool).Register(ctx, testEvidence("http://wordpress"))
	if err != nil {
		t.Fatal(err)
	}
	var adminID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('woo-retry-admin@example.test',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO woocommerce_webhook_receipts(channel_id,shop_id,external_order_id,topic,payload_sha256,state,attempt_count,automatic_attempt_count,safe_error_code)
		VALUES($1::uuid,$2::uuid,'701','order.created',repeat('a',64),'dead',$3,$3,'UPSTREAM_5XX')`, connection.ChannelID, shopID, wooMaxAutoRetries); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO woocommerce_order_poll_receipts(channel_id,external_order_id,last_modified_at,external_status,currency,external_total,line_items_sha256,ingestion_status,attempt_count,automatic_attempt_count,safe_error_code)
		VALUES($1::uuid,'701',clock_timestamp(),'processing','VND',100000,repeat('b',64),'dead',$2,$2,'UPSTREAM_5XX')`, connection.ChannelID, wooMaxAutoRetries); err != nil {
		t.Fatal(err)
	}
	result, err := NewRepository(db.Pool).RetryOrder(ctx, connection.ChannelID, "701", adminID, true)
	if err != nil || !result.Confirmed || !result.WebhookQueued || !result.PollingQueued {
		t.Fatalf("manual retry result=%+v err=%v, want both receipts queued", result, err)
	}
	var webhookState, pollState string
	var webhookAttempts, pollAttempts int
	if err := db.Pool.QueryRow(ctx, `SELECT state,automatic_attempt_count FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND external_order_id='701'`, connection.ChannelID).Scan(&webhookState, &webhookAttempts); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT ingestion_status,automatic_attempt_count FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid AND external_order_id='701'`, connection.ChannelID).Scan(&pollState, &pollAttempts); err != nil {
		t.Fatal(err)
	}
	if webhookState != "failed" || pollState != "failed" || webhookAttempts != 0 || pollAttempts != 0 {
		t.Fatalf("queued receipt state/counters webhook=%s/%d poll=%s/%d", webhookState, webhookAttempts, pollState, pollAttempts)
	}
	audit, err := NewRepository(db.Pool).ListRetryAudit(ctx, connection.ChannelID, 100)
	if err != nil || len(audit) != 1 || audit[0].ExternalOrderID != "701" || !audit[0].RetriedWebhook || !audit[0].RetriedPoll || audit[0].RequestedAt.IsZero() {
		t.Fatalf("manual retry audit=%+v err=%v", audit, err)
	}
}
