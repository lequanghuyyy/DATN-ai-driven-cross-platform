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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/pricing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasTikiPricePreservesNativeCodesAndStock(t *testing.T) {
	d := testdb.New(t)
	cfg := config.TikiConfig{Enabled: true, WriteEnabled: true, PriceWriteEnabled: true, ClientID: "app-id", ClientSecret: "fixture-secret", ExpectedSellerID: "5678", TokenEncryptionKey: make([]byte, 32)}
	f := testfixtures.NewAlias(t, d.Pool, "tiki", CredentialFingerprint(cfg))
	f.Activate(t)
	token, e := seal(cfg.TokenEncryptionKey, tokenAAD(f.Shop, f.Channel, "5678", CredentialFingerprint(cfg)), "fixture-token")
	if e != nil {
		t.Fatal(e)
	}
	testfixtures.SQL(t, d.Pool, `UPDATE tiki_connections SET access_token_ciphertext=$2,access_token_expires_at=$3 WHERE channel_id=$1::uuid`, f.Channel, token, time.Now().Add(time.Hour))
	price := int64(100)
	writes := 0
	client := fixtureClient(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/integration/v2.1/products/100":
			return response(200, fmt.Sprintf(`{"id":100,"sku":"TK-18","original_sku":"SELLER-18","seller":{"id":5678},"price":%d}`, price)), nil
		case "/integration/v2.1/products/updateSku":
			var body map[string]json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&body)
			var id RemoteID
			_ = json.Unmarshal(body["product_id"], &id)
			if len(body) != 2 || id != "100" || string(body["price"]) != "250" {
				t.Fatal("price changed SKU or quantity", body)
			}
			price = 250
			writes++
			return response(200, `{"state":"approved"}`), nil
		}
		t.Fatal("unexpected HTTP", r.URL)
		return nil, nil
	})
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: f.Actor, Role: auth.RoleAdmin}})
	s := pricing.NewService(d.Pool).WithTikiPriceWrite(true, CredentialFingerprint(cfg))
	out, e := s.Set(ctx, f.Product, f.Channel, f.Variant, "alias-price", pricing.SetPriceRequest{Currency: "VND", Amount: "250", ExpectedRevision: 0, Reason: "authored alias price"})
	if e != nil || out.SyncState != "pending" {
		t.Fatal(out, e)
	}
	w := PriceWorker{Repo: NewRepository(d.Pool, cfg), Client: client}
	if _, e = w.Step(ctx); e != nil {
		t.Fatal(e)
	}
	var state, externalSKU, tikiSKU string
	var corePrice, onHand int64
	if e = d.Pool.QueryRow(ctx, `SELECT cp.sync_state,l.external_sku,m.tiki_sku,v.price_minor,b.on_hand FROM channel_variant_prices cp JOIN channel_listings l ON l.channel_id=cp.channel_id AND l.variant_id=cp.variant_id JOIN tiki_listing_metadata m ON m.listing_id=l.id JOIN product_variants v ON v.id=l.variant_id JOIN inventory_balances b ON b.variant_id=v.id`).Scan(&state, &externalSKU, &tikiSKU, &corePrice, &onHand); e != nil {
		t.Fatal(e)
	}
	if writes != 1 || state != "verified" || price != 250 || externalSKU != "SELLER-18" || tikiSKU != "TK-18" || corePrice != 100 || onHand != 20 {
		t.Fatal(writes, state, price, externalSKU, tikiSKU, corePrice, onHand)
	}
}
