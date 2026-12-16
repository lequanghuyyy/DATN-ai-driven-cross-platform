//go:build integration

package tiki

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasTikiInventoryNativeTarget(t *testing.T) {
	for _, mode := range []string{"clean", "sku", "seller", "warehouse", "fulfillment", "changed_supported_model", "draft"} {
		t.Run(mode, func(t *testing.T) {
			d := testdb.New(t)
			cfg := config.TikiConfig{Enabled: true, WriteEnabled: true, InventoryWriteEnabled: true, ExpectedSellerID: "5678", ClientID: "app-id", ClientSecret: "fixture-secret", TokenEncryptionKey: make([]byte, 32)}
			f := testfixtures.NewAlias(t, d.Pool, "tiki", CredentialFingerprint(cfg))
			f.Activate(t)
			token, e := seal(cfg.TokenEncryptionKey, tokenAAD(f.Shop, f.Channel, "5678", CredentialFingerprint(cfg)), "fixture-token")
			if e != nil {
				t.Fatal(e)
			}
			testfixtures.SQL(t, d.Pool, `UPDATE tiki_connections SET access_token_ciphertext=$2,access_token_expires_at=$3 WHERE channel_id=$1::uuid`, f.Channel, token, time.Now().Add(time.Hour))
			quantity := int64(7)
			writes := 0
			sku, warehouse, model, seller, status := f.ExternalSKU, "42", "backorder", "5678", 1
			client := fixtureClient(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/integration/v2/sellers/me/warehouses":
					return response(200, `{"data":[{"id":42,"status":1,"type":1}],"paging":{"total":1,"per_page":20,"current_page":1,"last_page":1}}`), nil
				case "/integration/v2.1/products/100":
					return response(200, fmt.Sprintf(`{"id":100,"sku":"TK-18","original_sku":%q,"seller":{"id":%s},"price":100,"active":%d,"inventory":{"inventory_type":%q,"warehouse_stocks":[{"warehouse_id":%s,"quantity_available":%d,"quantity_reserved":0,"quantity_sellable":%d}]}}`, sku, seller, status, model, warehouse, quantity, quantity)), nil
				case "/integration/v2.1/products/updateSku":
					if r.Method != "PUT" {
						t.Fatal(r.Method)
					}
					var body map[string]json.RawMessage
					if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
						t.Fatal(e)
					}
					var product RemoteID
					_ = json.Unmarshal(body["product_id"], &product)
					var rows []struct {
						Warehouse RemoteID `json:"warehouse_id"`
						Quantity  int64    `json:"qty_available"`
					}
					_ = json.Unmarshal(body["warehouse_quantities"], &rows)
					if len(body) != 2 || product != "100" || len(rows) != 1 || rows[0].Warehouse != "42" || rows[0].Quantity != 5 {
						t.Fatal("wrong native target/payload", body)
					}
					quantity = 5
					writes++
					return response(200, `{"state":"approved"}`), nil
				}
				t.Fatal("unexpected HTTP", r.Method, r.URL)
				return nil, nil
			})
			a := NewInventoryAdapter(NewRepository(d.Pool, cfg), client)
			req := syncing.PushRequest{ChannelID: f.Channel, ChannelCode: "tiki", ListingID: f.Listing, VariantID: f.Variant, SKU: f.CoreSKU, ExternalSKU: f.ExternalSKU, Quantity: 5, OnHand: 20, Version: 1, AllocationRevision: 1, EventID: "authored-alias"}
			for _, kind := range []string{"sku", "seller", "warehouse", "fulfillment", "changed_supported_model", "draft"} {
				if kind != mode {
					continue
				}
				t.Run(kind, func(t *testing.T) {
					switch kind {
					case "sku":
						sku = "REUSED"
					case "seller":
						seller = "9999"
					case "warehouse":
						warehouse = "43"
					case "fulfillment":
						model = "tiki"
					case "changed_supported_model":
						model = "cross_border"
					case "draft":
						status = 0
					}
					if _, e := a.Push(context.Background(), req); e == nil {
						t.Fatal("bad native state accepted")
					}
					if writes != 0 {
						t.Fatal("side effect before refusal")
					}
					sku, warehouse, model, seller, status = f.ExternalSKU, "42", "backorder", "5678", 1
				})
			}
			if mode != "clean" {
				return
			}
			out, e := a.Push(context.Background(), req)
			if e != nil || !out.Accepted || writes != 1 || quantity != 5 {
				t.Fatal(out, e, writes, quantity)
			}
			f.AssertCoreUnchanged(t)
		})
	}
}

func TestAliasTikiRebuildParksBeforeHTTP(t *testing.T) {
	d := testdb.New(t)
	cfg := config.TikiConfig{Enabled: true, WriteEnabled: true, ProductWriteEnabled: true, ExpectedSellerID: "5678", ClientID: "app-id", ClientSecret: "fixture-secret", TokenEncryptionKey: make([]byte, 32)}
	f := testfixtures.NewAlias(t, d.Pool, "tiki", CredentialFingerprint(cfg))
	f.Activate(t)
	id := testfixtures.ID(t, d.Pool, `INSERT INTO channel_publication_requests(channel_id,product_id,product_version,operation,state,actor_user_id,request_key,fingerprint) VALUES($1::uuid,$2::uuid,1,'draft','queued',$3::uuid,'alias-rebuild',repeat('a',64)) RETURNING id::text`, f.Channel, f.Product, f.Actor)
	testfixtures.SQL(t, d.Pool, `INSERT INTO tiki_publication_deliveries(request_id,channel_id,product_id,generation,credential_fingerprint,payload) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4,'{}')`, id, f.Channel, f.Product, CredentialFingerprint(cfg))
	calls := 0
	client := fixtureClient(func(*http.Request) (*http.Response, error) {
		calls++
		t.Fatal("alias rebuild reached HTTP")
		return nil, nil
	})
	w := PublicationWorker{Repo: NewRepository(d.Pool, cfg), Client: client}
	_, _ = w.Step(context.Background())
	var state string
	if e := d.Pool.QueryRow(context.Background(), `SELECT state FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, id).Scan(&state); e != nil || state != "failed" || calls != 0 {
		t.Fatal(state, e, calls)
	}
	if worked, e := w.Step(context.Background()); e != nil || worked {
		t.Fatal("parked alias blocked next iteration", worked, e)
	}
}
