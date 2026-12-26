//go:build integration

package shopify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

type revokeRateCoordinator struct {
	inner     GraphQLRateCoordinator
	authority *testfixtures.PermissionDatabase
	calls     int
}

func (c *revokeRateCoordinator) Acquire(ctx context.Context, s, a, n, h string) (GraphQLRatePermit, error) {
	p, e := c.inner.Acquire(ctx, s, a, n, h)
	c.calls++
	if e == nil && c.calls == 2 {
		c.authority.Allowed.Store(false)
	}
	return p, e
}
func TestOnboardingR1RealPermitRevocationAndReadRecovery(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	db := &testfixtures.PermissionDatabase{}
	db.Allowed.Store(true)
	requests := 0
	client := authorityClient(gateHTTP(func(*http.Request) (*http.Response, error) {
		requests++
		return authorityResponse(200, `{"data":{"ok":true}}`), nil
	}))
	client.coordinator = &revokeRateCoordinator{inner: NewPostgresRateCoordinator(d.Pool), authority: db}
	bound := writegate.Bind(ctx, db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", VariantID: "22222222-2222-4222-8222-222222222222"})
	if _, e := client.graphql(bound, "query Before { ok }", nil, true); e != nil {
		t.Fatal(e)
	}
	_, e := client.graphql(bound, "# comment\nmutation M { ok }", nil, true)
	if !writegate.IsBlocked(e) || requests != 1 {
		t.Fatalf("revocation reached HTTP: %d %v", requests, e)
	}
	// Only this pool's connections: other tests hold advisory locks in the same database.
	var locks int
	var backends []int32
	idle := d.Pool.AcquireAllIdle(ctx)
	for _, connection := range idle {
		backends = append(backends, int32(connection.Conn().PgConn().PID()))
		connection.Release()
	}
	if e = d.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted AND pid=ANY($1::int[])`, backends).Scan(&locks); e != nil || len(backends) == 0 {
		t.Fatalf("read locks of %d connections: %v", len(backends), e)
	}
	if locks != 0 || d.Pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("leaked lock=%d acquired=%d", locks, d.Pool.Stat().AcquiredConns())
	}
	if _, e = client.graphql(bound, "query After { ok }", nil, true); e != nil || requests != 2 || d.Pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("next read deferred/leaked: %v requests=%d", e, requests)
	}
}

func TestOnboardingR2R3SandboxCoreIdentityAndProductContexts(t *testing.T) {
	for _, mode := range []string{"active_one", "not_activated", "unmanaged_two", "active_two", "parent_scope"} {
		t.Run(mode, func(t *testing.T) {
			d := testdb.New(t)
			p := d.Pool
			ctx := context.Background()
			shop := testfixtures.ID(t, p, `INSERT INTO shops(name) VALUES('Authored sandbox') RETURNING id::text`)
			actor := testfixtures.ID(t, p, `INSERT INTO users(email,password_hash,role) VALUES('sandbox@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`)
			channel := testfixtures.ID(t, p, `INSERT INTO channels(shop_id,code,name,type,environment,status) VALUES($1::uuid,'shopify','Sandbox','website','sandbox','connected') RETURNING id::text`, shop)
			testfixtures.SQL(t, p, `INSERT INTO shopify_connections(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version) VALUES('fixture.myshopify.com','gid://shopify/Shop/888',$1::uuid,$2::uuid,'Fixture','VND','2026-10')`, shop, channel)
			n := 1
			if mode == "unmanaged_two" || mode == "active_two" || mode == "parent_scope" {
				n = 2
			}
			var ids, variants []string
			for i := 0; i < n; i++ {
				ids = append(ids, testfixtures.ID(t, p, `INSERT INTO products(name,description,status,currency,brand,category) VALUES('Core','Content','active','VND','Fixture','Footwear') RETURNING id::text`))
			}
			for i, sku := range SandboxCanonicalSKUs {
				color, size := "BLK", "41"
				if strings.Contains(sku, "WHT") {
					color = "WHT"
				}
				if strings.HasSuffix(sku, "42") {
					size = "42"
				}
				pi := 0
				if n == 2 {
					pi = i / 2
				}
				variants = append(variants, testfixtures.ID(t, p, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,$2,$3,$4,100) RETURNING id::text`, ids[pi], sku, color, size))
			}
			if mode != "unmanaged_two" {
				scope := testfixtures.OnboardingScope(t, p, shop, actor, channel, "shopify", "sandbox")
				if mode != "not_activated" {
					for _, v := range variants {
						testfixtures.Activate(t, p, actor, scope, channel, v)
					}
				}
			}
			a := &ShopifyAdapter{config: config.ShopifyConfig{ShopDomain: "fixture.myshopify.com"}, repo: NewRepository(p)}
			exports, e := a.sandboxCoreProducts(ctx)
			if e != nil {
				t.Fatal(e)
			}
			for _, x := range exports {
				if x.CoreID == x.ID || !productUUIDPattern.MatchString(x.CoreID) {
					t.Fatal("Core ID lost or replaced by sandbox ID")
				}
			}
			remote := map[string]any{}
			byID := map[string]coreProductExport{}
			for _, x := range exports {
				byID[x.ID] = x
			}
			writes := 0
			a.client = authorityClient(gateHTTP(func(r *http.Request) (*http.Response, error) {
				var b struct {
					Query     string
					Variables map[string]json.RawMessage
				}
				if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
					t.Fatal(e)
				}
				var data any
				switch {
				case strings.Contains(b.Query, "OctoFlowProductIDDefinition"):
					data = map[string]any{"metafieldDefinitions": map[string]any{"nodes": []any{map[string]any{"namespace": "octoflow", "key": "core_product_id", "type": map[string]string{"name": "id"}}}}}
				case strings.Contains(b.Query, "OctoFlowFirstDraftSKU"):
					data = map[string]any{"productVariants": map[string]any{"nodes": []any{}, "pageInfo": map[string]any{"hasNextPage": false}}}
				case strings.Contains(b.Query, "OctoFlowProductSet"):
					writes++
					var id struct {
						CustomID struct {
							Value string `json:"value"`
						} `json:"customId"`
					}
					_ = json.Unmarshal(b.Variables["identifier"], &id)
					x, ok := byID[id.CustomID.Value]
					if !ok {
						t.Fatal("wrong remote identity")
					}
					gid := fmt.Sprintf("gid://shopify/Product/%d", writes)
					nodes := []any{}
					for j, v := range x.Variants {
						nodes = append(nodes, map[string]any{"id": fmt.Sprintf("gid://shopify/ProductVariant/%d", writes*100+j+1), "sku": v.SKU, "price": "100", "barcode": v.Barcode, "inventoryItem": map[string]any{"id": fmt.Sprintf("gid://shopify/InventoryItem/%d", writes*100+j+1)}, "selectedOptions": []any{map[string]string{"name": "Color", "value": v.Color}, map[string]string{"name": "Size", "value": v.Size}}})
					}
					remote[x.ID] = map[string]any{"id": gid, "title": x.Title, "status": "DRAFT", "variants": map[string]any{"nodes": nodes}}
					data = map[string]any{"productSet": map[string]any{"product": map[string]any{"id": gid, "title": x.Title, "status": "DRAFT"}}}
				case strings.Contains(b.Query, "OctoFlowSandboxProductByIdentifier"):
					var id struct {
						CustomID struct {
							Value string `json:"value"`
						} `json:"customId"`
					}
					_ = json.Unmarshal(b.Variables["identifier"], &id)
					data = map[string]any{"product": remote[id.CustomID.Value]}
				default:
					t.Fatalf("unexpected fake operation: %s", b.Query)
				}
				body, _ := json.Marshal(map[string]any{"data": data})
				return authorityResponse(200, string(body)), nil
			}))
			if mode == "parent_scope" {
				ctx = writegate.Bind(ctx, p, writegate.Target{ChannelID: channel, ProductID: exports[0].CoreID})
			}
			_, created, e := a.ensureSandboxProducts(ctx, &VerificationReport{}, exports)
			want := n
			if mode == "not_activated" {
				want = 0
			}
			if mode == "parent_scope" {
				want = 1
			}
			blocked := mode == "not_activated" || mode == "parent_scope"
			if writes != want || blocked && !writegate.IsBlocked(e) || !blocked && (e != nil || !created) {
				t.Fatalf("%s writes=%d expected=%d created=%t err=%v", mode, writes, want, created, e)
			}
		})
	}
}
