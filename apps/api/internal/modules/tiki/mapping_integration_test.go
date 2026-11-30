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

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestMappingPreviewFencesRecoveryAndNoCoreMutations(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shop, actor, product, variant, channel string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name) VALUES('Mapping fixture') RETURNING id::text`).Scan(&shop); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('mapping@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,status,currency) VALUES('Core only','active','VND') RETURNING id::text`).Scan(&product); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'CORE-A','BLACK','M',100) RETURNING id::text`, product).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,20,3,1)`, variant); err != nil {
		t.Fatal(err)
	}
	cfg := config.TikiConfig{Enabled: true, ClientID: "fixture", ClientSecret: "fixture-only", ExpectedSellerID: "5678", TokenEncryptionKey: make([]byte, 32)}
	repo := NewRepository(db.Pool, cfg)
	remoteSKU, mode := "CORE-A", "complete"
	active := `,"active":1`
	var changeDuringRead func()
	var requests int
	client := fixtureClient(func(req *http.Request) (*http.Response, error) {
		requests++
		if strings.Contains(req.URL.Path, "/products") && channel != "" {
			// NOWAIT proves the remote call is outside the connection/listing write transaction.
			tx, err := db.Pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = tx.Exec(ctx, `SELECT 1 FROM tiki_connections WHERE channel_id=$1::uuid FOR UPDATE NOWAIT`, channel); err != nil {
				t.Fatalf("remote call held connection lock: %v", err)
			}
			if _, err = tx.Exec(ctx, `LOCK TABLE channel_listings IN SHARE ROW EXCLUSIVE MODE NOWAIT`); err != nil {
				t.Fatalf("remote call held listing lock: %v", err)
			}
			_ = tx.Rollback(ctx)
			if changeDuringRead != nil {
				run := changeDuringRead
				changeDuringRead = nil
				run()
			}
		}
		switch req.URL.Path {
		case "/sc/oauth2/token":
			return response(200, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`), nil
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"name":"Synthetic seller","active":1}`), nil
		case "/integration/v2.1/products":
			if mode == "empty" {
				return response(200, `{"data":[],"paging":{"total":0,"current_page":1,"last_page":0,"per_page":50}}`), nil
			}
			if mode == "partial" {
				if req.URL.Query().Get("page") == "2" {
					return response(200, `{"data":[],"paging":{"total":2,"current_page":2,"last_page":2,"per_page":1}}`), nil
				}
				return response(200, `{"data":[{"product_id":10,"sku":"TK10","original_sku":"CORE-A","active":1}],"paging":{"total":2,"current_page":1,"last_page":2,"per_page":1}}`), nil
			}
			rows := fmt.Sprintf(`[{"product_id":10,"sku":"TK10","original_sku":%q,"price":999999%s}]`, remoteSKU, active)
			total := 1
			if mode == "duplicate" {
				rows = fmt.Sprintf(`[{"product_id":10,"sku":"TK10","original_sku":%q,"active":1},{"product_id":11,"sku":"TK11","original_sku":%q,"active":1}]`, remoteSKU, remoteSKU)
				total = 2
			}
			return response(200, fmt.Sprintf(`{"data":%s,"paging":{"total":%d,"current_page":1,"last_page":1,"per_page":50}}`, rows, total)), nil
		case "/integration/v2/products/findBy":
			return response(200, fmt.Sprintf(`{"data":[{"product_id":10,"sku":"TK10","original_sku":%q}],"paging":{"total":1,"current_page":1,"last_page":1,"per_page":50}}`, remoteSKU)), nil
		case "/integration/v2.1/products/10":
			return response(200, fmt.Sprintf(`{"id":10,"sku":"TK10","seller":{"id":5678}%s}`, active)), nil
		default:
			t.Fatalf("unexpected remote path %s", req.URL.Path)
			return nil, ErrInvalid
		}
	})
	client.cfg = cfg
	connection, err := repo.Connect(ctx, client, actor)
	if err != nil {
		t.Fatal(err)
	}
	channel = connection.ChannelID
	preview := func() MappingReport {
		t.Helper()
		report, err := repo.Mappings(ctx, channel, client, "", actor, false)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	confirm := func(p MappingReport) MappingReport {
		t.Helper()
		report, err := repo.Mappings(ctx, channel, client, p.Fingerprint, actor, true)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	assertStale := func(p MappingReport) {
		t.Helper()
		if _, err := repo.Mappings(ctx, channel, client, p.Fingerprint, actor, true); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale preview accepted: %v", err)
		}
	}
	listingSnapshot := func() string {
		t.Helper()
		var s string
		if err := db.Pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(l) ORDER BY id),'[]'::jsonb)::text FROM channel_listings l WHERE channel_id=$1::uuid`, channel).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	assertCore := func(price int) {
		t.Helper()
		var correct bool
		if err := db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM products)=1 AND (SELECT count(*) FROM product_variants)=1
			AND (SELECT name='Core only' FROM products WHERE id=$1::uuid)
			AND (SELECT price_minor=$3 AND sku='CORE-A' FROM product_variants WHERE id=$2::uuid)
			AND (SELECT on_hand=20 AND reserved=3 AND safety_buffer=1 AND version=1 FROM inventory_balances WHERE variant_id=$2::uuid)
			AND (SELECT count(*) FROM reservations)=0 AND (SELECT count(*) FROM orders)=0 AND (SELECT count(*) FROM sync_events)=0`, product, variant, price).Scan(&correct); err != nil || !correct {
			t.Fatalf("mapping mutated Core or inventory: %v", err)
		}
	}
	p := preview()
	if p.Eligible != 1 || listingSnapshot() != "[]" {
		t.Fatal("preview created mapping or lost candidate")
	}
	assertCore(100)
	result := confirm(p)
	if !result.Confirmed || result.Imported != 1 {
		t.Fatal("confirm missing")
	}
	before := listingSnapshot()
	calls := requests
	if replay := confirm(p); !replay.Replayed || requests != calls || listingSnapshot() != before {
		t.Fatal("repeat confirm was not a no-op")
	}
	assertCore(100)

	t.Run("core change even during remote read is fenced", func(t *testing.T) {
		p := preview()
		changeDuringRead = func() {
			if _, err := db.Pool.Exec(ctx, `UPDATE product_variants SET price_minor=101 WHERE id=$1::uuid`, variant); err != nil {
				t.Fatal(err)
			}
		}
		assertStale(p)
		if listingSnapshot() != before {
			t.Fatal("stale confirm changed mapping")
		}
	})
	t.Run("mapping version and verification lost", func(t *testing.T) {
		p := preview()
		if _, err := db.Pool.Exec(ctx, `UPDATE channel_listings SET external_verified_at=NULL WHERE channel_id=$1::uuid`, channel); err != nil {
			t.Fatal(err)
		}
		assertStale(p)
		p = preview()
		if p.Candidates[0].Verified || !strings.Contains(strings.Join(p.Candidates[0].Warnings, ","), "verification_lost") {
			t.Fatal("lost verification hidden")
		}
		confirm(p)
	})
	t.Run("expiry and generation", func(t *testing.T) {
		p := preview()
		if _, err := db.Pool.Exec(ctx, `UPDATE tiki_mapping_previews SET snapshot_at=clock_timestamp()-interval '10 minutes',expires_at=clock_timestamp()-interval '1 minute' WHERE fingerprint=$1`, p.Fingerprint); err != nil {
			t.Fatal(err)
		}
		assertStale(p)
		p = preview()
		if _, err := repo.Connect(ctx, client, actor); err != nil {
			t.Fatal(err)
		}
		assertStale(p)
		confirm(preview())
	})
	t.Run("incomplete scan never deletes or invalidates existing evidence", func(t *testing.T) {
		p := preview()
		before := listingSnapshot()
		mode = "partial"
		if _, err := repo.Mappings(ctx, channel, client, p.Fingerprint, actor, true); err == nil {
			t.Fatal("partial scan accepted")
		}
		if _, err := repo.Mappings(ctx, channel, client, "", actor, false); err == nil {
			t.Fatal("partial preview accepted")
		}
		if listingSnapshot() != before {
			t.Fatal("partial scan treated products as gone")
		}
		mode = "complete"
	})
	t.Run("changed remote SKU persists issue and retries through same shared workspace", func(t *testing.T) {
		old := preview()
		remoteSKU = "CHANGED"
		assertStale(old)
		p := preview()
		if len(p.Issues) != 1 || p.Issues[0].Reason != "external_sku_changed" {
			t.Fatal("SKU change hidden")
		}
		confirm(p)
		shared := channels.NewRepository(db.Pool).WithRuntimeFeatures(channels.RuntimeFeatures{TikiEnabled: true})
		mappings, err := shared.Mappings(ctx, channel, channels.ListParams{})
		if err != nil || mappings.IssueCount != 1 || mappings.Mappings[0].MappingStatus != "needs_attention" || mappings.Issues[0].Recovery == "" {
			t.Fatalf("shared issues missing: %v", err)
		}
		products, err := shared.Products(ctx, channel, channels.ProductParams{State: "all"})
		if err != nil || products.Products[0].State != "needs_attention" {
			t.Fatalf("shared product state missing: %v", err)
		}
		remoteSKU = "CORE-A"
		confirm(preview())
		mappings, err = shared.Mappings(ctx, channel, channels.ListParams{})
		if err != nil || mappings.IssueCount != 0 || mappings.Mappings[0].MappingStatus != "verified" || mappings.Mappings[0].Listed {
			t.Fatalf("recovery did not refresh shared mapping: %v", err)
		}
		products, err = shared.Products(ctx, channel, channels.ProductParams{State: "all"})
		if err != nil || products.Products[0].State != "active" || products.Products[0].PublicationState != "not_exported" {
			t.Fatalf("mapped conflated with published: %v", err)
		}
	})
	t.Run("duplicate SKU and complete disappearance", func(t *testing.T) {
		mode = "duplicate"
		p := preview()
		if p.Eligible != 0 || len(p.Issues) != 2 || p.Issues[0].Reason != "duplicate_remote_sku" {
			t.Fatal("duplicate SKU not explicit")
		}
		mode = "empty"
		p = preview()
		if len(p.Issues) != 1 || p.Issues[0].Reason != "remote_product_missing" {
			t.Fatal("complete disappearance missing")
		}
		confirm(p)
		mode = "complete"
		confirm(preview())
	})
	t.Run("inactive and unknown are preserved without activating listings", func(t *testing.T) {
		for _, value := range []string{`,"active":0`, ""} {
			active = value
			p := preview()
			if p.Candidates[0].ActiveState == "active" || len(p.Candidates[0].Warnings) == 0 {
				t.Fatal("inactive/unknown hidden")
			}
			confirm(p)
			var saved *int
			var listed bool
			if err := db.Pool.QueryRow(ctx, `SELECT m.active,l.listed FROM tiki_listing_metadata m JOIN channel_listings l ON l.id=m.listing_id WHERE m.channel_id=$1::uuid`, channel).Scan(&saved, &listed); err != nil || listed {
				t.Fatalf("mapping activated publication: %v", err)
			}
			if (saved == nil) != (value == "") {
				t.Fatal("unknown became inactive")
			}
		}
	})
	assertCore(101)
	// Audit includes snapshot/generation and result, never a token or raw payload.
	var audit []byte
	if err := db.Pool.QueryRow(ctx, `SELECT jsonb_agg(details) FROM tiki_audit WHERE channel_id=$1::uuid`, channel).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(audit) || strings.Contains(string(audit), "fixture-token") {
		t.Fatal("unsafe audit")
	}
}
