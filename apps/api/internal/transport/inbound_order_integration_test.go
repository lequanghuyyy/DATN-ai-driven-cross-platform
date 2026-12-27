//go:build integration

package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestInboundReprocessWorksThroughTheAuthenticatedRouter(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	const shopID = "10000000-0000-4000-8000-0000000000e1"
	const channelID = "30000000-0000-4000-8000-0000000000e1"
	const variantID = "20000000-0000-4000-8000-000000000001"
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO shops (id,name,currency) VALUES ($1,'HTTP Inbound Shop','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'http-simulator','HTTP Simulator','marketplace','simulated','connected')`, channelID, shopID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(), `UPDATE inventory_balances SET on_hand=12 WHERE variant_id=$1::uuid`, variantID); err != nil {
		t.Fatal(err)
	}

	deps := Dependencies{
		Auth:      authenticatedTestManager{role: auth.RoleAdmin},
		Inbound:   orders.NewInboundService(d.Pool),
		Channels:  nil,
		Sync:      syncing.NewRepository(d.Pool),
		Simulator: syncing.NewSimulator(d.Pool),
	}
	router := NewWithConfig(health.Handler{DB: d.Pool, Timeout: time.Second, Version: "inbound-http-test"}, RouterConfig{}, slog.New(slog.NewJSONHandler(io.Discard, nil)), &deps)
	payload, err := json.Marshal(orders.CanonicalOrderEvent{
		ShopID: shopID, ChannelID: channelID, ExternalOrderID: "HTTP-ORDER-1", EventID: "HTTP-EVENT-1",
		EventType: orders.InboundCreated, ExternalStatus: "placed", EventTimestamp: time.Now().UTC(), Currency: "VND",
		Lines: []orders.CanonicalOrderLine{{ExternalListingID: "SHOE-001-BLK-41", Quantity: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	post := func(path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testBearer)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	first := post("/api/v1/channels/simulator/orders", payload)
	if first.Code != http.StatusAccepted {
		t.Fatalf("missing mapping response=%d body=%s", first.Code, first.Body.String())
	}
	var firstResult orders.InboundResult
	if err := json.Unmarshal(first.Body.Bytes(), &firstResult); err != nil {
		t.Fatal(err)
	}
	if firstResult.EventRecordID == "" || firstResult.EventID != "HTTP-EVENT-1" {
		t.Fatalf("receive response did not expose both event identities: %+v", firstResult)
	}
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,$2::uuid,'SHOE-001-BLK-41',true)`, channelID, variantID); err != nil {
		t.Fatal(err)
	}
	second := post("/api/v1/channels/simulator/orders/"+firstResult.EventRecordID+"/reprocess", nil)
	if second.Code != http.StatusOK {
		t.Fatalf("reprocess response=%d body=%s", second.Code, second.Body.String())
	}
	var secondResult orders.InboundResult
	if err := json.Unmarshal(second.Body.Bytes(), &secondResult); err != nil {
		t.Fatal(err)
	}
	if secondResult.Status != orders.InboundProcessed || secondResult.OrderID == "" || secondResult.EventRecordID != firstResult.EventRecordID {
		t.Fatalf("unexpected reprocess result: %+v", secondResult)
	}
	third := post("/api/v1/channels/simulator/orders/"+firstResult.EventRecordID+"/reprocess", nil)
	if third.Code != http.StatusOK {
		t.Fatalf("reprocess replay response=%d body=%s", third.Code, third.Body.String())
	}
	var ordersCount int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE shop_id=$1::uuid`, shopID).Scan(&ordersCount); err != nil {
		t.Fatal(err)
	}
	if ordersCount != 1 {
		t.Fatalf("reprocess created %d orders", ordersCount)
	}
	var onHand int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != 11 {
		t.Fatalf("reprocess changed stock to %d, want 11", onHand)
	}
}

func TestInboundOwnershipFailureUsesNotFoundWithoutMutation(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	const shopID = "10000000-0000-4000-8000-0000000000e1"
	const otherShopID = "10000000-0000-4000-8000-0000000000e2"
	const channelID = "30000000-0000-4000-8000-0000000000e1"
	const variantID = "20000000-0000-4000-8000-000000000001"
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO shops (id,name,currency) VALUES
		($1,'HTTP Ownership Shop','VND'),($2,'HTTP Other Shop','VND')`, shopID, otherShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(), `INSERT INTO channels (id,shop_id,code,name,type,environment,status)
		VALUES ($1,$2,'http-other','HTTP Other','marketplace','simulated','connected')`, channelID, otherShopID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(context.Background(), `UPDATE inventory_balances SET on_hand=12 WHERE variant_id=$1::uuid`, variantID); err != nil {
		t.Fatal(err)
	}

	deps := Dependencies{
		Auth:      authenticatedTestManager{role: auth.RoleAdmin},
		Inbound:   orders.NewInboundService(d.Pool),
		Sync:      syncing.NewRepository(d.Pool),
		Simulator: syncing.NewSimulator(d.Pool),
	}
	router := NewWithConfig(health.Handler{DB: d.Pool, Timeout: time.Second, Version: "inbound-ownership-test"}, RouterConfig{}, slog.New(slog.NewJSONHandler(io.Discard, nil)), &deps)
	event, err := json.Marshal(orders.CanonicalOrderEvent{
		ShopID: shopID, ChannelID: channelID, ExternalOrderID: "HTTP-OWNERSHIP-1", EventID: "HTTP-OWNERSHIP-EVENT",
		EventType: orders.InboundCreated, ExternalStatus: "placed", EventTimestamp: time.Now().UTC(), Currency: "VND",
		Lines: []orders.CanonicalOrderLine{{ExternalListingID: "NOT-RESOLVED", Quantity: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/channels/simulator/orders", bytes.NewReader(event))
	req.Header.Set("Authorization", "Bearer "+testBearer)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || rec.Body.String() != "inbound source not found\n" {
		t.Fatalf("ownership failure response=%d body=%q, want generic 404", rec.Code, rec.Body.String())
	}
	var ordersCount int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE shop_id=$1::uuid`, shopID).Scan(&ordersCount); err != nil {
		t.Fatal(err)
	}
	var onHand int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variantID).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if ordersCount != 0 || onHand != 12 {
		t.Fatalf("ownership failure mutated orders/inventory: orders=%d on_hand=%d", ordersCount, onHand)
	}
}
