//go:build integration

package tiki

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// All HTTP responses are synthetic; the shared allocation engine and PostgreSQL are real.
func TestTikiCreateTrackPublishAndSharedAllocation(t *testing.T) {
	db := testdb.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var shop, actor, product, variant string
	for _, q := range []struct {
		sql  string
		dest *string
	}{
		{`INSERT INTO shops(name) VALUES('Tiki operations fixture') RETURNING id::text`, &shop},
		{`INSERT INTO users(email,password_hash,role) VALUES('operations@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`, &actor},
		{`INSERT INTO products(name,description,status,currency) VALUES('Core fixture','Core content','active','VND') RETURNING id::text`, &product},
	} {
		if err := db.Pool.QueryRow(ctx, q.sql).Scan(q.dest); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'CORE-A','RED','M',100) RETURNING id::text`, product).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,20,2,1)`, variant); err != nil {
		t.Fatal(err)
	}
	cfg := config.TikiConfig{Enabled: true, WriteEnabled: true, ProductWriteEnabled: true, InventoryWriteEnabled: true, OrderImportEnabled: true, QueueConsumeEnabled: true, ClientID: "app-id", ClientSecret: "fixture-secret", ExpectedSellerID: "5678", TokenEncryptionKey: make([]byte, 32)}
	active := 0
	quantity := int64(0)
	reserved := int64(0)
	posts, stockWrites, activeWrites := 0, 0, 0
	tracking := "awaiting_approve"
	requestInfo := `{"request_id":"77","state":"approved","kind":"create_product","products":[{"product_id":123,"sku":"TK-123","original_sku":"CORE-A"}]}`
	loseStockResponse := false
	client := fixtureClient(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/sc/oauth2/token":
			return response(200, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`), nil
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"sid":"fixture-sid","name":"Fixture","active":1,"operation_models":["backorder"]}`), nil
		case "/integration/v2/sellers/me/warehouses":
			return response(200, `{"data":[{"id":42,"status":1,"type":1}],"paging":{"total":1,"per_page":20,"current_page":1,"last_page":1}}`), nil
		case "/integration/v2/categories/9":
			return response(200, `{"id":9,"is_primary":true,"is_product_listing_enabled":true}`), nil
		case "/integration/v2/categories/9/attributes":
			return response(200, `{"data":[{"id":7,"code":"bulky","is_required":true,"input_type":"boolean","data_type":"int"}]}`), nil
		case "/integration/v2/requests/requiredDocs":
			return response(403, ``), nil
		case "/integration/v2/products/findBy":
			return response(200, `{"data":[],"paging":{"total":0,"per_page":20,"current_page":1,"last_page":0}}`), nil
		case "/integration/v2.1/requests":
			posts++
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["meta_data"].(map[string]any)["is_auto_turn_on"] != false {
				t.Fatal("auto activation")
			}
			v := body["variants"].([]any)[0].(map[string]any)
			if v["warehouse_stocks"].([]any)[0].(map[string]any)["qtyAvailable"] != float64(0) || v["sku"] != "CORE-A" {
				t.Fatal("unsafe initial quantity or SKU")
			}
			return response(200, `{"track_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","state":"queuing"}`), nil
		case "/integration/v2/tracking/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa":
			return response(200, `{"track_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","request_id":"77","state":"`+tracking+`"}`), nil
		case "/integration/v2/requests/77":
			return response(200, requestInfo), nil
		case "/integration/v2.1/products/123":
			return response(200, fmt.Sprintf(`{"id":123,"sku":"TK-123","original_sku":"CORE-A","seller":{"id":5678},"price":100,"active":"%d","inventory":{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":%d,"quantity_reserved":%d,"quantity_sellable":%d}]}}`, active, quantity, reserved, quantity-reserved)), nil
		case "/integration/v2.1/products/updateSku":
			var body map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["price"] != nil || body["seller_warehouse"] != nil || len(body) != 2 {
				t.Fatalf("mixed mutation %v", body)
			}
			if body["active"] != nil {
				activeWrites++
				if err := json.Unmarshal(body["active"], &active); err != nil {
					t.Fatal(err)
				}
			} else {
				stockWrites++
				var stocks []struct {
					Warehouse RemoteID `json:"warehouse_id"`
					Quantity  int64    `json:"qty_available"`
				}
				if json.Unmarshal(body["warehouse_quantities"], &stocks) != nil || len(stocks) != 1 || stocks[0].Warehouse != "42" {
					t.Fatal("incomplete warehouse payload")
				}
				if loseStockResponse {
					return nil, errors.New("synthetic connection lost")
				}
				quantity = stocks[0].Quantity
			}
			return response(200, `{"state":"approved"}`), nil
		}
		t.Fatalf("unexpected HTTP %s %s", req.Method, req.URL.Path)
		return nil, nil
	})
	var imageBody bytes.Buffer
	if err := png.Encode(&imageBody, image.NewRGBA(image.Rect(0, 0, 500, 500))); err != nil {
		t.Fatal(err)
	}
	client.mediaHTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "" {
			t.Fatal("token sent to media host")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(imageBody.Bytes()))}, nil
	})}
	repo := NewRepository(db.Pool, cfg)
	connection, err := repo.Connect(ctx, client, actor)
	if err != nil {
		t.Fatal(err)
	}
	channel := connection.ChannelID
	var productVersion int64
	if err = db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, product).Scan(&productVersion); err != nil {
		t.Fatal(err)
	}
	spec := &PublicationSpec{CategoryID: "9", Attributes: map[string]string{"bulky": "0"}, Certificates: []Certificate{}, ImageURLs: []string{"https://media.example.org/image.png"}, OperationModel: "backorder", WarehouseIDs: []string{"42"}, OptionAttributes: []string{}, InitialState: "inactive"}
	payload := DeliveryPayload{Operation: "draft", Spec: spec, ProductVersion: productVersion, Core: PublicationProjection{Name: "Core fixture", Description: "Core content", Currency: "VND", Variants: []PublicationVariant{{SKU: "CORE-A", Price: "100", Source: "core"}}}}
	enqueue := func(key string, payload DeliveryPayload) string {
		raw, _ := json.Marshal(payload)
		var id string
		if err := db.Pool.QueryRow(ctx, `INSERT INTO channel_publication_requests(channel_id,product_id,product_version,operation,state,actor_user_id,request_key,fingerprint,confirmed_at) VALUES($1::uuid,$2::uuid,$3,$4::varchar(24),'queued',$5::uuid,$6,repeat('a',64),CASE WHEN $4::varchar(24) IN ('publish','unpublish') THEN clock_timestamp() END) RETURNING id::text`, channel, product, productVersion, payload.Operation, actor, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `INSERT INTO tiki_publication_deliveries(request_id,channel_id,product_id,generation,credential_fingerprint,payload) SELECT $1::uuid,channel_id,$2::uuid,generation,credential_fingerprint,$3::jsonb FROM tiki_connections WHERE channel_id=$4::uuid`, id, product, raw, channel); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO channel_product_publications(channel_id,product_id,product_version,publication_state) VALUES($1::uuid,$2::uuid,$3,'queued')`, channel, product, productVersion); err != nil {
		t.Fatal(err)
	}
	worker := PublicationWorker{Repo: repo, Client: client}
	step := func() {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, `UPDATE tiki_publication_deliveries SET next_poll_at=clock_timestamp()-interval '1 second'`); err != nil {
			t.Fatal(err)
		}
		if _, err := worker.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	payload.Spec.Attributes = map[string]string{}
	invalidID := enqueue("invalid-create-fixture", payload)
	step()
	var invalidState string
	if err = db.Pool.QueryRow(ctx, `SELECT state FROM channel_publication_requests WHERE id=$1::uuid`, invalidID).Scan(&invalidState); err != nil || invalidState != "preflight_failed" || posts != 0 {
		t.Fatalf("invalid create sent or cannot be corrected: %s %v", invalidState, err)
	}
	payload.Spec.Attributes = map[string]string{"bulky": "0"}
	createID := enqueue("create-fixture", payload)
	step()
	step()
	var state string
	var count int
	if err = db.Pool.QueryRow(ctx, `SELECT state FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, createID).Scan(&state); err != nil || state != "tracking" || posts != 1 {
		t.Fatalf("receipt marked successful %s %d %v", state, posts, err)
	}
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings`).Scan(&count); err != nil || count != 0 {
		t.Fatal("mapped before approval", err)
	}
	tracking = "approved"
	validRequestInfo := requestInfo
	for _, invalid := range []string{
		`{"request_id":"78","state":"approved","kind":"create_product","products":[{"product_id":123,"sku":"TK-123","original_sku":"CORE-A"}]}`,
		`{"request_id":"77","state":"md_awaiting_approve","kind":"create_product","products":[{"product_id":123,"sku":"TK-123","original_sku":"CORE-A"}]}`,
		`{"request_id":"77","state":"approved","kind":"update_product","products":[{"product_id":123,"sku":"TK-123","original_sku":"CORE-A"}]}`,
		`{"request_id":"77","state":"approved","kind":"create_product","products":[]}`,
		`{"request_id":"77","state":"approved","kind":"create_product","products":[{"product_id":123,"sku":"TK-123","original_sku":"CORE-A"},{"product_id":124,"sku":"TK-124","original_sku":"CORE-B"}]}`,
		`{"request_id":"77","state":"approved","kind":"create_product","products":[{"product_id":123,"sku":"TK-123","original_sku":"OTHER-SKU"}]}`,
	} {
		requestInfo = invalid
		step()
		if err = db.Pool.QueryRow(ctx, `SELECT state FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, createID).Scan(&state); err != nil || state != "unknown" || posts != 1 {
			t.Fatalf("invalid request identity accepted or resent: %s %d %v", state, posts, err)
		}
		if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM channel_listings`).Scan(&count); err != nil || count != 0 {
			t.Fatal("mapped invalid request identity", err)
		}
	}
	requestInfo = validRequestInfo
	step()
	if err = db.Pool.QueryRow(ctx, `SELECT state FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, createID).Scan(&state); err != nil || state != "verified" {
		t.Fatalf("approval did not verify %s %v", state, err)
	}
	var mapped bool
	if err = db.Pool.QueryRow(ctx, `SELECT p.mapping_state='mapped' AND p.catalog_sync_state='verified' AND p.publication_state='draft'
 AND p.remote_product_id='123' AND p.last_error_code IS NULL AND r.state='verified' AND d.state='verified'
 AND EXISTS(SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN tiki_listing_metadata m ON m.listing_id=l.id
 WHERE l.channel_id=p.channel_id AND v.product_id=p.product_id AND l.external_product_id='123' AND l.external_verified_at IS NOT NULL AND m.tiki_sku='TK-123' AND m.warehouse_id='42')
 FROM channel_product_publications p JOIN channel_publication_requests r ON r.id=$1::uuid JOIN tiki_publication_deliveries d ON d.request_id=r.id
 WHERE p.channel_id=r.channel_id AND p.product_id=r.product_id`, createID).Scan(&mapped); err != nil || !mapped || posts != 1 {
		t.Fatalf("approved string-active product did not update mapping/catalog status or was resent: mapped=%v posts=%d err=%v", mapped, posts, err)
	}
	var documentsUnknown bool
	if err = db.Pool.QueryRow(ctx, `SELECT d.payload->>'documents_status'='permission_denied' AND r.response->>'documents_status'='permission_denied' FROM tiki_publication_deliveries d JOIN channel_publication_requests r ON r.id=d.request_id WHERE d.request_id=$1::uuid`, createID).Scan(&documentsUnknown); err != nil || !documentsUnknown {
		t.Fatal("document lookup denial was lost or falsely marked verified", err)
	}
	payload.Operation = "publish"
	payload.RemoteProductID = "123"
	payload.RemoteSKU = "TK-123"
	enqueue("publish-fixture", payload)
	step()
	if active != 1 || activeWrites != 1 || stockWrites != 0 || quantity != 0 {
		t.Fatal("publish changed stock")
	}
	var listing string
	if err = db.Pool.QueryRow(ctx, `SELECT id::text FROM channel_listings WHERE channel_id=$1::uuid`, channel).Scan(&listing); err != nil {
		t.Fatal(err)
	}
	adapter := NewInventoryAdapter(repo, client)
	router := syncing.NewAdapterRouter(db.Pool, nil, nil, map[string]syncing.AdapterPair{"tiki": {Environment: "production", Deliverer: adapter, Reader: adapter, InventoryWriteEnabled: true}})
	if _, err = db.Pool.Exec(ctx, `INSERT INTO tiki_order_queues(channel_id,queue_code,generation,credential_fingerprint,seller_sid,enabled,consume_events,approved_by,last_pull_at,orders_read_verified_at) SELECT channel_id,gen_random_uuid(),generation,credential_fingerprint,sid,true,true,$2::uuid,clock_timestamp(),clock_timestamp() FROM tiki_connections WHERE channel_id=$1::uuid`, channel, actor); err != nil {
		t.Fatal(err)
	}
	service := syncing.NewInventoryResyncService(db.Pool, router).WithAllocationReader(router)
	preview, err := service.PreviewAllocation(ctx, syncing.AllocationPreviewRequest{VariantID: variant, ListingIDs: []string{listing}, ActorUserID: actor, Interactive: true})
	if err != nil || !preview.CanExecute {
		t.Fatalf("shared allocation blocked %+v %v", preview, err)
	}
	orchestrator := syncing.NewAllocationOrchestrator(db.Pool, router, router, nil, nil)
	if _, err = orchestrator.StartAllocation(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		if _, err = orchestrator.Step(ctx); err != nil {
			t.Fatal(err)
		}
		execution, err := orchestrator.GetAllocationExecution(ctx, preview.ID)
		if err != nil {
			t.Fatal(err)
		}
		if execution.Status == "verified" || execution.Status == "completed" {
			break
		}
		if execution.Status != "applying" {
			t.Fatalf("allocation stopped %+v", execution)
		}
	}
	execution, err := orchestrator.GetAllocationExecution(ctx, preview.ID)
	if err != nil || execution.Status != "verified" && execution.Status != "completed" || quantity != 17 || stockWrites != 1 {
		t.Fatalf("allocation not verified %+v qty=%d writes=%d err=%v", execution, quantity, stockWrites, err)
	}
	var onHand, coreReserved int64
	if err = db.Pool.QueryRow(ctx, `SELECT on_hand,reserved FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&onHand, &coreReserved); err != nil || onHand != 20 || coreReserved != 2 {
		t.Fatal("remote delivery modified Core stock", err)
	}
	// Unknown sends must never repeat a PUT, even with a different job ID or repair.
	var version, revision int64
	if err = db.Pool.QueryRow(ctx, `SELECT b.version,s.current_revision FROM inventory_balances b JOIN variant_allocation_state s ON s.variant_id=b.variant_id WHERE b.variant_id=$1::uuid`, variant).Scan(&version, &revision); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=16 WHERE id=$1::uuid`, listing); err != nil {
		t.Fatal(err)
	}
	req := syncing.PushRequest{ChannelID: channel, ListingID: listing, VariantID: variant, SKU: "CORE-A", ExternalSKU: "CORE-A", Quantity: 16, OnHand: 20, Version: version, AllocationRevision: revision, EventID: "uncertain-fixture", ChannelCode: "tiki"}
	loseStockResponse = true
	result, err := adapter.Push(ctx, req)
	if err == nil || result.Accepted || stockWrites != 2 {
		t.Fatal("lost response not blocked")
	}
	req.EventID = "new-job"
	_, _ = adapter.Push(ctx, req)
	if stockWrites != 2 {
		t.Fatal("unknown write resent")
	}
	quantity = 16
	loseStockResponse = false
	result, err = adapter.Push(ctx, req)
	if err != nil || !result.Accepted || stockWrites != 2 {
		t.Fatalf("read-only recovery failed %+v %v", result, err)
	}
	reserved = 1
	req.EventID = "reserved-job"
	_, err = adapter.Push(ctx, req)
	var deferred *syncing.DeferredError
	if !errors.As(err, &deferred) || stockWrites != 2 {
		t.Fatal("remote holds bypassed")
	}
	reserved = 0
	inc := req
	inc.Quantity = 17
	inc.EventID = "stale-intake"
	if _, err = db.Pool.Exec(ctx, `UPDATE channel_listings SET target_quantity=17 WHERE id=$1::uuid`, listing); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_order_queues SET last_pull_at=clock_timestamp()-interval '10 minutes'`); err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Push(ctx, inc)
	if !errors.As(err, &deferred) || stockWrites != 2 {
		t.Fatal("stale order intake bypassed")
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_order_queues SET last_pull_at=clock_timestamp()`); err != nil {
		t.Fatal(err)
	}
	quantity = 15
	inc.EventID = "unaccounted-sale"
	_, err = adapter.Push(ctx, inc)
	if !errors.As(err, &deferred) || stockWrites != 2 {
		t.Fatal("unaccounted remote decrease bypassed")
	}
	quantity = 16
	if _, err = db.Pool.Exec(ctx, `UPDATE inventory_balances SET version=version+1 WHERE variant_id=$1::uuid`, variant); err != nil {
		t.Fatal(err)
	}
	req.EventID = "stale-job"
	_, err = adapter.Push(ctx, req)
	var superseded *syncing.SupersededError
	if !errors.As(err, &superseded) || stockWrites != 2 {
		t.Fatal("stale allocation bypassed")
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_publication_deliveries SET state='sending',track_id=NULL,updated_at=clock_timestamp()-interval '3 minutes' WHERE request_id=$1::uuid`, createID); err != nil {
		t.Fatal(err)
	}
	step()
	if err = db.Pool.QueryRow(ctx, `SELECT state FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, createID).Scan(&state); err != nil || state != "unknown" || posts != 1 {
		t.Fatal("crashed create resent", err)
	}
}
