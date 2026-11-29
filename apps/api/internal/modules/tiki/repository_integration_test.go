//go:build integration

package tiki

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// All data and HTTP responses here are fixtures in a disposable schema, not live-marketplace evidence.
func TestConnectionMappingRenewalAndDisconnect(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shop, actor, product, variant string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO shops(name) VALUES('Isolated Tiki shop') RETURNING id::text`).Scan(&shop); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('tiki-test@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name,status,currency) VALUES('Core product','active','VND') RETURNING id::text`).Scan(&product); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size) VALUES($1::uuid,'CORE-A','BLACK','M') RETURNING id::text`, product).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,100,5,3)`, variant); err != nil {
		t.Fatal(err)
	}
	cfg := config.TikiConfig{Enabled: true, ClientID: "test", ClientSecret: "fixture-only", ExpectedSellerID: "5678", TokenEncryptionKey: make([]byte, 32)}
	var grants atomic.Int32
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/sc/oauth2/token":
			grants.Add(1)
			return response(200, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`), nil
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"sid":"fixture-sid","name":"Fixture seller","active":1,"operation_models":["dropship"]}`), nil
		case "/integration/v2.1/products":
			return response(200, `{"data":[{"product_id":10,"sku":"TIKI-10","original_sku":"CORE-A","active":1,"price":100000,"inventory":{"inventory_type":"backorder","warehouse_stocks":[]}}],"paging":{"total":1,"per_page":50,"current_page":1,"last_page":1}}`), nil
		case "/integration/v2/products/findBy":
			return response(200, `{"data":[{"product_id":10,"sku":"TIKI-10","original_sku":"CORE-A"}],"paging":{"total":1,"current_page":1,"last_page":1,"per_page":20}}`), nil
		default:
			t.Errorf("unexpected request %s", req.URL.Path)
			return response(404, `{}`), nil
		}
	})
	c.cfg = cfg
	repo := NewRepository(db.Pool, cfg)
	connection, err := repo.Connect(ctx, c, actor)
	if err != nil {
		t.Fatal(err)
	}
	if connection.SellerID != "5678" || connection.Status != "connected" || connection.ProductsReadVerifiedAt != nil {
		t.Fatal("authentication overstated capabilities")
	}
	var ciphertext []byte
	if err = db.Pool.QueryRow(ctx, `SELECT access_token_ciphertext FROM tiki_connections WHERE channel_id=$1::uuid`, connection.ChannelID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ciphertext), "fixture-token") {
		t.Fatal("plaintext token")
	}
	if _, err = repo.Connect(ctx, c, actor); err != nil {
		t.Fatal(err)
	}
	if grants.Load() != 1 {
		t.Fatal("valid connection fetched a second token")
	}
	if err = repo.Verify(ctx, connection.ChannelID, c, actor); err != nil {
		t.Fatal(err)
	}
	preview, err := repo.Mappings(ctx, connection.ChannelID, c, "", actor, false)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Eligible != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if _, err = repo.Mappings(ctx, connection.ChannelID, c, strings.Repeat("0", 64), actor, true); !errors.Is(err, ErrConflict) {
		t.Fatal("stale preview accepted")
	}
	result, err := repo.Mappings(ctx, connection.ChannelID, c, preview.Fingerprint, actor, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Imported != 1 {
		t.Fatal("mapping not imported")
	}
	var allocation, external string
	var onHand, reserved, buffer, version int64
	var events int
	if err = db.Pool.QueryRow(ctx, `SELECT allocation_state,external_product_id FROM channel_listings WHERE channel_id=$1::uuid`, connection.ChannelID).Scan(&allocation, &external); err != nil {
		t.Fatal(err)
	}
	if allocation != "excluded" || external != "10" {
		t.Fatal("mapping entered allocation or lost remote product ID")
	}
	if err = db.Pool.QueryRow(ctx, `SELECT on_hand,reserved,safety_buffer,version FROM inventory_balances WHERE variant_id=$1::uuid`, variant).Scan(&onHand, &reserved, &buffer, &version); err != nil {
		t.Fatal(err)
	}
	if onHand != 100 || reserved != 5 || buffer != 3 || version != 1 {
		t.Fatal("catalog changed Core inventory")
	}
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM sync_events`).Scan(&events); err != nil || events != 0 {
		t.Fatal("catalog emitted inventory writes")
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE tiki_connections SET access_token_expires_at=clock_timestamp()-interval '1 second' WHERE channel_id=$1::uuid`, connection.ChannelID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repo.Catalog(ctx, connection.ChannelID, c, 1); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if grants.Load() != 2 {
		t.Fatalf("renewal stampede: %d grants", grants.Load())
	}
	var auditBefore, auditAfter int
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM tiki_audit WHERE channel_id=$1::uuid`, connection.ChannelID).Scan(&auditBefore); err != nil {
		t.Fatal(err)
	}
	err = repo.withToken(ctx, connection.ChannelID, c, func(tx pgx.Tx, token, shop string) error {
		if err := audit(ctx, tx, connection.ChannelID, actor, "mapping_import"); err != nil {
			return err
		}
		return ErrIdentity
	})
	if !errors.Is(err, ErrIdentity) {
		t.Fatal("identity mismatch not propagated")
	}
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM tiki_audit WHERE channel_id=$1::uuid`, connection.ChannelID).Scan(&auditAfter); err != nil || auditAfter != auditBefore {
		t.Fatal("partial operation committed with authentication failure")
	}
	connection, err = repo.Connect(ctx, c, actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.Disconnect(ctx, connection.ChannelID, actor); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.Catalog(ctx, connection.ChannelID, c, 1); !errors.Is(err, ErrNotConnected) {
		t.Fatal("disconnected channel still used token")
	}
	var hasToken bool
	if err = db.Pool.QueryRow(ctx, `SELECT access_token_ciphertext IS NOT NULL FROM tiki_connections WHERE channel_id=$1::uuid`, connection.ChannelID).Scan(&hasToken); err != nil || hasToken {
		t.Fatal("disconnect retained token")
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO shops(name) VALUES('Second tenant')`); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.Status(ctx, connection.ChannelID); !errors.Is(err, ErrTenant) {
		t.Fatal("multi-shop deployment leaked a connection")
	}
}

func TestTikiMigrationUpDownInEmptyDisposableSchema(t *testing.T) {
	db := testdb.New(t)
	if err := db.Migrate(db.MigrationDir, "down"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(db.MigrationDir, "up"); err != nil {
		t.Fatal(err)
	}
}
