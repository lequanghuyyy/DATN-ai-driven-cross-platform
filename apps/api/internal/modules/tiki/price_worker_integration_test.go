//go:build integration

package tiki

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/pricing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestSharedPriceIntentDeliveryAndCrashRecovery(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var shop, actor, product, variant string
	for _, q := range []struct {
		sql  string
		dest *string
	}{
		{`INSERT INTO shops(name) VALUES('Price fixture') RETURNING id::text`, &shop},
		{`INSERT INTO users(email,password_hash,role) VALUES('price@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`, &actor},
		{`INSERT INTO products(name,status,currency) VALUES('Price fixture','active','VND') RETURNING id::text`, &product},
	} {
		if err := db.Pool.QueryRow(ctx, q.sql).Scan(q.dest); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,'CORE-A','RED','M',100) RETURNING id::text`, product).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	cfg := config.TikiConfig{Enabled: true, WriteEnabled: true, PriceWriteEnabled: true, ClientID: "fixture", ClientSecret: "fixture", ExpectedSellerID: "5678", TokenEncryptionKey: make([]byte, 32)}
	remotePrice := "100"
	puts := 0
	client := fixtureClient(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/sc/oauth2/token":
			return response(200, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`), nil
		case "/integration/v2/sellers/me":
			return response(200, `{"id":5678,"name":"Fixture","active":1}`), nil
		case "/integration/v2.1/products/123":
			return response(200, `{"id":123,"sku":"TK-123","original_sku":"CORE-A","seller":{"id":5678},"price":`+remotePrice+`}`), nil
		case "/integration/v2.1/products/updateSku":
			puts++
			remotePrice = "250"
			return response(200, `{"state":"approved"}`), nil
		}
		t.Fatalf("unexpected request %s", req.URL.Path)
		return nil, nil
	})
	repo := NewRepository(db.Pool, cfg)
	conn, err := repo.Connect(ctx, client, actor)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Pool.Exec(ctx, `WITH l AS (INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,quantity_basis,external_verified_at)
 VALUES($1::uuid,$2::uuid,'CORE-A','123','123',false,'ats',clock_timestamp()) RETURNING id)
 INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku) SELECT id,$1::uuid,'123','TK-123','CORE-A' FROM l`, conn.ChannelID, variant)
	if err != nil {
		t.Fatal(err)
	}
	price := pricing.NewService(db.Pool).WithTikiPriceWrite(true, CredentialFingerprint(cfg))
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: actor, Role: auth.RoleAdmin}})
	saved, err := price.Set(ctx, product, conn.ChannelID, variant, "price-fixture-1", pricing.SetPriceRequest{Currency: "VND", Amount: "250", ExpectedRevision: 0, Reason: "fixture"})
	if err != nil || saved.SyncState != "pending" {
		t.Fatalf("enqueue: %+v %v", saved, err)
	}
	worker := PriceWorker{Repo: repo, Client: client}
	var group sync.WaitGroup
	workerErrors := make(chan error, 6)
	for i := 0; i < 6; i++ {
		group.Add(1)
		go func() { defer group.Done(); _, err := worker.Step(ctx); workerErrors <- err }()
	}
	group.Wait()
	close(workerErrors)
	for err := range workerErrors {
		if err != nil {
			t.Fatal(err)
		}
	}
	var state string
	if err := db.Pool.QueryRow(ctx, `SELECT sync_state FROM channel_variant_prices`).Scan(&state); err != nil || state != "verified" || puts != 1 {
		t.Fatalf("delivery: %s %d %v", state, puts, err)
	}
	// A crash after send may only read. A mismatch remains unknown and blocks newer writes.
	_, err = price.Set(ctx, product, conn.ChannelID, variant, "price-fixture-2", pricing.SetPriceRequest{Currency: "VND", Amount: "300", ExpectedRevision: 1, Reason: "recovery fixture"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Pool.Exec(ctx, `UPDATE channel_price_sync_jobs SET state='sending',updated_at=clock_timestamp()-interval '3 minutes' WHERE revision=2`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT state FROM channel_price_sync_jobs WHERE revision=2`).Scan(&state); err != nil || state != "unknown" || puts != 1 {
		t.Fatalf("ambiguous intent replayed: %s %d %v", state, puts, err)
	}
	saved, err = price.Set(ctx, product, conn.ChannelID, variant, "price-fixture-3", pricing.SetPriceRequest{Currency: "VND", Amount: "350", ExpectedRevision: 2, Reason: "blocked fixture"})
	if err != nil || saved.SyncState != "blocked" {
		t.Fatalf("unknown bypassed: %+v %v", saved, err)
	}
	// Late readback can resolve the old intent without writing or acknowledging revision 3.
	remotePrice = "300"
	if err := price.Reconcile(ctx, product, conn.ChannelID, variant); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT state FROM channel_price_sync_jobs WHERE revision=2`).Scan(&state); err != nil || state != "verified" || puts != 1 {
		t.Fatalf("recovery resent or failed: %s %d %v", state, puts, err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT sync_state FROM channel_variant_prices`).Scan(&state); err != nil || state != "blocked" {
		t.Fatal("old completion acknowledged newer price")
	}
	var corePrice int64
	if err := db.Pool.QueryRow(ctx, `SELECT price_minor FROM product_variants WHERE id=$1::uuid`, variant).Scan(&corePrice); err != nil || corePrice != 100 {
		t.Fatal("Core price changed")
	}
	ledger, err := channels.NewRepository(db.Pool).Activity(ctx, conn.ChannelID, channels.ActivityParams{Domain: "price"})
	if err != nil || len(ledger.Activities) != 3 {
		t.Fatalf("shared history: %d %v", len(ledger.Activities), err)
	}
	for _, item := range ledger.Activities {
		detail, err := channels.NewRepository(db.Pool).ActivityDetail(ctx, conn.ChannelID, item.ID)
		if err != nil || detail.CorrelationID == "" || detail.State != item.State {
			t.Fatalf("shared detail: %+v %v", detail, err)
		}
	}
	for index, amount := range []string{"400", "450"} {
		if _, err := price.Set(ctx, product, conn.ChannelID, variant, "stale-fixture-"+amount, pricing.SetPriceRequest{Currency: "VND", Amount: amount, ExpectedRevision: int64(index + 3), Reason: "supersession fixture"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT state FROM channel_price_sync_jobs WHERE revision=4`).Scan(&state); err != nil || state != "superseded" || puts != 1 {
		t.Fatal("stale price intent wrote remotely")
	}
}
