//go:build integration

package tiki

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestCreateRefusalPreservesEvidenceAndOnlyReleasesDefiniteRejections(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var actor string
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(name) VALUES('Create response fixture')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('create-response@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	status, body, transport, calls := 422, `{"errors":["The selected brand is disabled"]}`, false, 0
	client := fixtureClient(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/sc/oauth2/token":
			return response(200, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`), nil
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"sid":"fixture-sid","name":"Seller","active":1,"operation_models":["dropship"]}`), nil
		case "/integration/v2/sellers/me/warehouses":
			return response(200, `{"data":[{"id":42,"status":1,"type":1}],"paging":{"total":1,"per_page":20,"current_page":1,"last_page":1}}`), nil
		case "/integration/v2/categories/9":
			return response(200, `{"id":9,"is_primary":true,"is_product_listing_enabled":true}`), nil
		case "/integration/v2/categories/9/attributes":
			return response(200, `{"data":[]}`), nil
		case "/integration/v2/requests/requiredDocs":
			return response(403, ``), nil
		case "/integration/v2/products/findBy":
			return response(404, `{}`), nil
		case "/integration/v2/tracking/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa":
			return response(200, `{"track_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","state":"rejected","reason":"Nhà bán chưa đủ quyền danh mục. Cần nâng cấp tài khoản."}`), nil
		case "/integration/v2.1/requests":
			calls++
			if transport {
				return nil, errors.New("lost response")
			}
			r := response(status, body)
			r.Header.Set("X-Request-ID", "safe-create-trace")
			return r, nil
		}
		t.Fatalf("unexpected request %s", req.URL.Path)
		return nil, nil
	})
	var imageBody bytes.Buffer
	if err := png.Encode(&imageBody, image.NewRGBA(image.Rect(0, 0, 500, 500))); err != nil {
		t.Fatal(err)
	}
	client.mediaHTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(imageBody.Bytes()))}, nil
	})}
	cfg := config.TikiConfig{Enabled: true, WriteEnabled: true, ProductWriteEnabled: true, ClientID: "app-id", ClientSecret: "fixture-secret", ExpectedSellerID: "5678", TokenEncryptionKey: make([]byte, 32)}
	repo := NewRepository(db.Pool, cfg)
	connection, err := repo.Connect(ctx, client, actor)
	if err != nil {
		t.Fatal(err)
	}
	worker := PublicationWorker{Repo: repo, Client: client}
	for i, tc := range []struct {
		name                string
		http                int
		body                string
		transport           bool
		state, requestState string
		rejected            bool
	}{
		{"rejected", 422, `{"errors":["The selected brand is disabled"]}`, false, "failed", "preflight_failed", true},
		{"server_failure", 500, `{}`, false, "unknown", "blocked", false},
		{"transport", 0, ``, true, "unknown", "blocked", false},
		{"malformed_ack", 200, `not json`, false, "unknown", "blocked", false},
		{"async_rejected", 200, `{"track_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","state":"queuing"}`, false, "failed", "sync_failed", false},
		{"accepted_null_request_id", 200, `{"track_id":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","state":"queuing","request_id":null}`, false, "tracking", "sync_pending", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body, transport = tc.http, tc.body, tc.transport
			before := calls
			var product, id string
			var version int64
			if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,description,status,currency) VALUES('Core','Content','active','VND') RETURNING id::text,shopify_sync_version`).Scan(&product, &version); err != nil {
				t.Fatal(err)
			}
			if err := db.Pool.QueryRow(ctx, `INSERT INTO channel_publication_requests(channel_id,product_id,product_version,operation,state,actor_user_id,request_key,fingerprint) VALUES($1::uuid,$2::uuid,$3,'draft','queued',$4::uuid,$5,repeat('a',64)) RETURNING id::text`, connection.ChannelID, product, version, actor, fmt.Sprintf("create-response-%d", i)).Scan(&id); err != nil {
				t.Fatal(err)
			}
			payload := fmt.Sprintf(`{"operation":"draft","product_version":%d,"core":{"name":"Core","description":"Content","currency":"VND","variants":[{"sku":"CORE-%d","price":"100","source":"core"}]},"spec":{"category_id":"9","attributes":{},"certificates":[],"image_urls":["https://media.example.org/image.png"],"operation_model":"dropship","warehouse_ids":["42"],"option_attributes":[],"initial_state":"inactive"}}`, version, i)
			if _, err := db.Pool.Exec(ctx, `INSERT INTO tiki_publication_deliveries(request_id,channel_id,product_id,generation,credential_fingerprint,payload) SELECT $1::uuid,channel_id,$2::uuid,generation,credential_fingerprint,$3::jsonb FROM tiki_connections WHERE channel_id=$4::uuid`, id, product, payload, connection.ChannelID); err != nil {
				t.Fatal(err)
			}
			if _, err := worker.Step(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.name == "async_rejected" {
				if _, err := db.Pool.Exec(ctx, `UPDATE tiki_publication_deliveries SET next_poll_at=clock_timestamp()-interval '1 second' WHERE request_id=$1::uuid`, id); err != nil {
					t.Fatal(err)
				}
				if _, err := worker.Step(ctx); err != nil {
					t.Fatal(err)
				}
				var retained bool
				if err := db.Pool.QueryRow(ctx, `SELECT d.payload->>'tracking_reason'=$2 AND r.response->>'tracking_reason'=$2 AND r.attempt_count=2 AND r.last_error_code='TIKI_REQUEST_REJECTED'
 AND EXISTS(SELECT 1 FROM channel_publication_attempts a JOIN channel_publication_evidence e ON e.attempt_id=a.id WHERE a.request_id=r.id AND e.evidence->>'tracking_reason'=$2)
 FROM tiki_publication_deliveries d JOIN channel_publication_requests r ON r.id=d.request_id WHERE d.request_id=$1::uuid`, id, "Nhà bán chưa đủ quyền danh mục. Cần nâng cấp tài khoản.").Scan(&retained); err != nil || !retained {
					t.Fatalf("rejection reason lost between tracking and audit: %v", err)
				}
			}
			var actual, requestState, code string
			var sent bool
			var savedHTTP int
			if err := db.Pool.QueryRow(ctx, `SELECT d.state,r.state,COALESCE(d.safe_error_code,''),d.sent_at IS NOT NULL,COALESCE((r.response->'create_response'->>'http_status')::int,0) FROM tiki_publication_deliveries d JOIN channel_publication_requests r ON r.id=d.request_id WHERE d.request_id=$1::uuid`, id).Scan(&actual, &requestState, &code, &sent, &savedHTTP); err != nil || actual != tc.state || requestState != tc.requestState || !sent || savedHTTP != tc.http || calls != before+1 {
				t.Fatalf("bad outcome state=%s request=%s sent=%v http=%d calls=%d err=%v", actual, requestState, sent, savedHTTP, calls, err)
			}
			if tc.rejected && code != "TIKI_CREATE_BRAND_REJECTED" {
				t.Fatal("rejection reason lost", code)
			}
			// A new explicit corrected request is legal only when refusal is certain.
			tx, err := db.Pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var next string
			if err = tx.QueryRow(ctx, `INSERT INTO channel_publication_requests(channel_id,product_id,product_version,operation,state,actor_user_id,request_key,fingerprint) VALUES($1::uuid,$2::uuid,$3,'draft','queued',$4::uuid,$5,repeat('a',64)) RETURNING id::text`, connection.ChannelID, product, version+1, actor, fmt.Sprintf("corrected-create-%d", i)).Scan(&next); err != nil {
				t.Fatal(err)
			}
			_, insertErr := tx.Exec(ctx, `INSERT INTO tiki_publication_deliveries(request_id,channel_id,product_id,generation,credential_fingerprint,payload) SELECT $1::uuid,channel_id,$2::uuid,generation,credential_fingerprint,$3::jsonb FROM tiki_connections WHERE channel_id=$4::uuid`, next, product, payload, connection.ChannelID)
			_ = tx.Rollback(ctx)
			var constraint *pgconn.PgError
			if tc.rejected && insertErr != nil || !tc.rejected && (!errors.As(insertErr, &constraint) || constraint.ConstraintName != "tiki_one_create_per_product") {
				t.Fatalf("send fence incorrect: %v", insertErr)
			}
		})
	}
}
