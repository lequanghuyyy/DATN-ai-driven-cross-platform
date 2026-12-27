//go:build integration

package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

type unmappedOrderInbound struct{ orders.InboundCommands }

func (unmappedOrderInbound) Receive(context.Context, orders.ChannelAdapter, []byte) (orders.InboundResult, error) {
	return orders.InboundResult{Status: orders.InboundQuarantined, Reason: "fixture unmapped SKU"}, nil
}

func TestRecentOrdersImportBeforeBlockedHistoryWithoutSkippingCheckpoint(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shopID, channelID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name) VALUES('Order priority fixture') RETURNING id::text`).Scan(&shopID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'lazada','Order priority fixture','marketplace','production','connected') RETURNING id::text`, shopID).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	sealed, err := seal(key, "access:fixture-seller", "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO lazada_connections(channel_id,shop_id,seller_id,country,status,access_token_ciphertext) VALUES($1::uuid,$2::uuid,'fixture-seller','vn','connected',$3)`, channelID, shopID, sealed); err != nil {
		t.Fatal(err)
	}
	cursor := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Second)
	if _, err := db.Pool.Exec(ctx, `INSERT INTO lazada_order_poll_checkpoints(channel_id,cursor_at) VALUES($1::uuid,$2)`, channelID, cursor); err != nil {
		t.Fatal(err)
	}
	updated := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)
	oldUpdated := cursor.Add(time.Hour).Format(time.RFC3339)
	var recentDetailCalls atomic.Int64
	var allowHistory atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			t.Error("order recovery must not mutate the marketplace")
		}
		w.Header().Set("Content-Type", "application/json")
		ids := []string{"1001", "1002"}
		switch req.URL.Path {
		case "/orders/get":
			headerUpdated := updated
			start, parseErr := time.Parse(time.RFC3339, req.URL.Query().Get("update_after"))
			if parseErr != nil {
				t.Error(parseErr)
			}
			if start.Before(cursor.Add(time.Hour)) {
				ids = []string{"1000"}
				headerUpdated = oldUpdated
				end, err := time.Parse(time.RFC3339, req.URL.Query().Get("update_before"))
				if err != nil || end.Sub(start) != 6*time.Hour || req.URL.Query().Get("sort_direction") != "ASC" {
					t.Error("historical recovery must advance a bounded, oldest-first window")
				}
			} else if start.After(time.Now().Add(-48*time.Hour-3*time.Minute)) && req.URL.Query().Get("sort_direction") != "DESC" {
				t.Error("recent recovery must process newest orders first")
			}
			var headers []orderHeader
			for _, id := range ids {
				headers = append(headers, orderHeader{ID: remoteID(id), UpdatedAt: headerUpdated, Currency: "VND"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "0", "data": map[string]any{"countTotal": len(headers), "orders": headers}})
		case "/order/get":
			id := req.URL.Query().Get("order_id")
			if id == "1000" && !allowHistory.Load() {
				fmt.Fprint(w, `{"code":"InsufficientPermission"}`)
				return
			}
			readUpdated := updated
			if id == "1000" {
				readUpdated = oldUpdated
			} else {
				recentDetailCalls.Add(1)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "0", "data": orderHeader{ID: remoteID(id), UpdatedAt: readUpdated, Currency: "VND"}})
		case "/order/items/get":
			id := req.URL.Query().Get("order_id")
			if id != "1000" {
				recentDetailCalls.Add(1)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "0", "data": []orderItem{{ID: remoteID(id + "1"), OrderID: remoteID(id), SKUID: "123", SellerSKU: "FIXTURE", Status: "pending", Currency: "VND"}}})
		default:
			t.Errorf("unexpected request %s", req.URL.Path)
		}
	}))
	defer server.Close()
	client := NewClient(config.LazadaConfig{AppKey: "fixture", AppSecret: "fixture", Country: "vn"})
	client.apiBase = server.URL
	poller := &OrderPoller{Pool: db.Pool, Repo: NewRepository(db.Pool, key), Client: client, Inbound: unmappedOrderInbound{}}
	processed, err := poller.PollChannel(ctx, channelID)
	var apiErr *APIError
	if processed != 2 || !errors.As(err, &apiErr) || apiErr.Code != "InsufficientPermission" {
		t.Fatalf("recent orders were blocked by historical failure: processed=%d error=%v", processed, err)
	}
	var captured int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM lazada_order_receipts WHERE channel_id=$1::uuid AND external_order_id IN ('1001','1002') AND ingestion_status='quarantined'`, channelID).Scan(&captured); err != nil || captured != 2 {
		t.Fatalf("recent order receipts missing: count=%d error=%v", captured, err)
	}
	var checkpointUnchanged bool
	if err := db.Pool.QueryRow(ctx, `SELECT cursor_at=$2 AND last_success_at IS NULL FROM lazada_order_poll_checkpoints WHERE channel_id=$1::uuid`, channelID, cursor).Scan(&checkpointUnchanged); err != nil || !checkpointUnchanged {
		t.Fatalf("unfinished history was skipped: %v", err)
	}
	_, _ = poller.PollChannel(ctx, channelID)
	if recentDetailCalls.Load() != 4 {
		t.Fatalf("unchanged receipts wasted API calls: %d", recentDetailCalls.Load())
	}
	if err := poller.RetryOrder(ctx, channelID, "1001"); err != nil || recentDetailCalls.Load() != 6 {
		t.Fatalf("explicit receipt reload must read back: calls=%d error=%v", recentDetailCalls.Load(), err)
	}
	allowHistory.Store(true)
	if _, err := poller.PollChannel(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	var historyAdvanced bool
	if err := db.Pool.QueryRow(ctx, `SELECT cursor_at=$2 AND last_success_at IS NOT NULL AND last_error_code IS NULL FROM lazada_order_poll_checkpoints WHERE channel_id=$1::uuid`, channelID, cursor.Add(-5*time.Minute).Add(6*time.Hour)).Scan(&historyAdvanced); err != nil || !historyAdvanced {
		t.Fatalf("completed historical window did not advance: %v", err)
	}
	// A stale, unpaid receipt may disappear from the list while the stock hold expires.
	// Once the two windows touch, the next poll must cover only the overlap.
	if _, err = db.Pool.Exec(ctx, `WITH recent AS (
 UPDATE lazada_order_poll_checkpoints SET cursor_at=now()-interval '49 hours' WHERE channel_id=$1::uuid
 ), placed AS (
 INSERT INTO orders(channel_id,shop_id,external_id,reference,channel_code,status,payment_status,fulfillment_status,item_count,total_minor,placed_at,updated_at)
 VALUES($1::uuid,$2::uuid,'1003','hold-refresh','lazada','placed','pending','pending',1,1000,now()-interval '40 minutes',now()) RETURNING id
 )
 INSERT INTO lazada_order_receipts(channel_id,external_order_id,core_order_id,native_status,ingestion_status,last_remote_updated_at,last_seen_at)
 SELECT $1,'1003',id,'unpaid','processed',now()-interval '40 minutes',now()-interval '35 minutes' FROM placed`, channelID, shopID); err != nil {
		t.Fatal(err)
	}
	calls := recentDetailCalls.Load()
	if _, err = poller.PollChannel(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if recentDetailCalls.Load() != calls+2 {
		t.Fatalf("expected one detail and item refresh for unpaid receipt: calls=%d", recentDetailCalls.Load()-calls)
	}
	if err = db.Pool.QueryRow(ctx, `SELECT cursor_at>now()-interval '3 minutes' FROM lazada_order_poll_checkpoints WHERE channel_id=$1::uuid`, channelID).Scan(&historyAdvanced); err != nil || !historyAdvanced {
		t.Fatalf("stuck at the 48h overlap: %v", err)
	}
	if _, err = poller.PollChannel(ctx, channelID); err != nil || recentDetailCalls.Load() != calls+2 {
		t.Fatalf("refreshed an unchanged order twice: %v", err)
	}
}
