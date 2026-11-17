//go:build integration

package lazada

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestChannelCancellationRestoresImportedLazadaOrderOnce(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	if err := seed.Apply(ctx, db.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	const shopID = "10000000-0000-4000-8000-0000000000f1"
	const channelID = "30000000-0000-4000-8000-000000000003"
	const variantID = "20000000-0000-4000-8000-000000000001"
	const sku = "SHOE-001-BLK-41"
	for _, statement := range []string{
		`INSERT INTO shops(id,name,currency) VALUES('` + shopID + `','Test','VND')`,
		`INSERT INTO channels(id,shop_id,code,name,type,environment,status) VALUES('` + channelID + `','` + shopID + `','lazada','Lazada','marketplace','production','connected')`,
		`INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status) VALUES('` + channelID + `','` + shopID + `','seller','vn','connected')`,
		`UPDATE inventory_balances SET on_hand=5,reserved=0,safety_buffer=0 WHERE variant_id='` + variantID + `'`,
		`INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,external_verified_at,quantity_basis,listed,allocation_state)
		 VALUES('` + channelID + `','` + variantID + `','` + sku + `','71','72',clock_timestamp(),'ats',true,'participating')`,
	} {
		if _, err := db.Pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	status := "pending"
	updated := time.Now().UTC().Add(-time.Minute)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/order/get":
			fmt.Fprintf(w, `{"code":"0","data":{"order_id":"901","order_number":"901","currency":"VND","created_at":%q,"updated_at":%q}}`, updated.Format(time.RFC3339Nano), updated.Format(time.RFC3339Nano))
		case "/order/items/get":
			fmt.Fprintf(w, `{"code":"0","data":[{"order_item_id":"1","order_id":"901","sku_id":"72","product_id":"71","sku":%q,"status":%q,"currency":"VND"}]}`, sku, status)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewClient(config.LazadaConfig{AppKey: "test", AppSecret: "test"})
	client.apiBase = server.URL
	poller := &OrderPoller{Pool: db.Pool, Client: client, Inbound: orders.NewInboundService(db.Pool)}
	header := orderHeader{ID: "901", Currency: "VND"}
	if err := poller.processOrder(ctx, channelID, shopID, "test", header); err != nil {
		t.Fatal(err)
	}
	status = "canceled"
	updated = updated.Add(time.Second)
	for i := 0; i < 2; i++ {
		if err := poller.processOrder(ctx, channelID, shopID, "test", header); err != nil {
			t.Fatal(err)
		}
	}
	var onHand, restored int64
	var orderStatus string
	if err := db.Pool.QueryRow(ctx, `SELECT b.on_hand,o.status,
		(SELECT count(*) FROM sync_events e WHERE e.operation='restored' AND e.correlation_id=o.id)
		FROM inventory_balances b JOIN order_items oi ON oi.variant_id=b.variant_id
		JOIN orders o ON o.id=oi.order_id WHERE b.variant_id=$1::uuid AND o.channel_id=$2::uuid`, variantID, channelID).
		Scan(&onHand, &orderStatus, &restored); err != nil {
		t.Fatal(err)
	}
	if onHand != 5 || orderStatus != "cancelled" || restored != 1 {
		t.Fatalf("onHand=%d orderStatus=%s restored=%d, want 5/cancelled/1", onHand, orderStatus, restored)
	}
}
