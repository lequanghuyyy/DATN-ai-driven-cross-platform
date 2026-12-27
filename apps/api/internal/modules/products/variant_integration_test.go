//go:build integration

package products

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	productA = "10000000-0000-4000-8000-000000000001"
	variantA = "20000000-0000-4000-8000-000000000001"
	skuA     = "SHOE-001-BLK-41"
)

func variantFixture(t *testing.T) (*testdb.Database, *Service) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	return d, NewService(d.Pool)
}

func str(s string) *string { return &s }
func boolean(b bool) *bool { return &b }

func TestUpdateVariantRenamesWithinOneTransaction(t *testing.T) {
	_, service := variantFixture(t)
	updated, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{
		Color:  str("BROWN"),
		Reason: "corrected at the till",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Color != "BROWN" {
		t.Errorf("color = %q, want BROWN", updated.Color)
	}
	if updated.SKU != skuA {
		t.Errorf("SKU = %q, want it untouched at %q", updated.SKU, skuA)
	}
}

// A rename is the one edit a human reads out loud at the counter, so it carries a reason. The
// colour fix does not, because a typo in a colour is self-evident.
func TestUpdateVariantRefusesARenameWithoutAReason(t *testing.T) {
	_, service := variantFixture(t)
	_, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{SKU: str("SHOE-001-BLK-43")})
	if err != ErrReasonRequired {
		t.Fatalf("err = %v, want ErrReasonRequired; an unexplained SKU rename leaves nothing to reconcile against", err)
	}
}

func TestUpdateVariantRejectsAnEmptyRequestAndBadShapes(t *testing.T) {
	_, service := variantFixture(t)
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{Reason: "nothing to change"}); err != ErrValidation {
		t.Errorf("empty update err = %v, want ErrValidation", err)
	}
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-2", UpdateVariantRequest{Color: str("")}); err != ErrValidation {
		t.Errorf("blank colour err = %v, want ErrValidation; there is no variant with no colour", err)
	}
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-3", UpdateVariantRequest{Color: str("brown")}); err != ErrValidation {
		t.Errorf("lowercase colour err = %v, want ErrValidation; the CHECK constraint is uppercase", err)
	}
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-4", UpdateVariantRequest{SKU: str("SHOE-1")}); err != ErrReasonRequired && err != ErrValidation {
		t.Errorf("valid-shaped rename without reason err = %v", err)
	}
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-5", UpdateVariantRequest{Color: str("TAN"), Reason: strings.Repeat("x", 501)}); err != ErrValidation {
		t.Errorf("501-character reason err = %v, want ErrValidation", err)
	}
}

func TestUpdateVariantRejectsADuplicateSKU(t *testing.T) {
	_, service := variantFixture(t)
	_, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{
		SKU: str("SHOE-001-BLK-42"), Reason: "merge the two colourways",
	})
	if err != ErrVariantConflict {
		t.Fatalf("err = %v, want ErrVariantConflict; two variants with one SKU cannot both be reserved against", err)
	}
}

// Deactivating a sold variant would hide a SKU that still appears on historical order lines.
// Renaming stays allowed, because order_items keeps its own snapshot.
func TestUpdateVariantRefusesToDeactivateSomethingAlreadySold(t *testing.T) {
	d, service := variantFixture(t)
	mustExec(t, d, `INSERT INTO orders (reference,channel_code,status,payment_status,item_count,total_minor)
		VALUES ('V-1','pos','confirmed','paid',1,100000)`)
	mustExec(t, d, `INSERT INTO order_items (order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor)
		SELECT o.id, $1::uuid, gen_random_uuid(), $2, 'Sold Shoe', 1, 100000 FROM orders o WHERE o.reference='V-1'`,
		variantA, skuA)

	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{IsActive: boolean(false)}); err != ErrVariantSold {
		t.Fatalf("err = %v, want ErrVariantSold", err)
	}
	// A rename is still fine on the same variant: the order line carries its own snapshot.
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-2", UpdateVariantRequest{SKU: str("SHOE-001-BLK-49"), Reason: "rebranded for autumn"}); err != nil {
		t.Errorf("rename of a sold variant failed: %v; the order line snapshot makes it safe", err)
	}
}

func TestUpdateVariantReplaysTheSameKeyAndRefusesAReusedOne(t *testing.T) {
	_, service := variantFixture(t)
	first, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{Color: str("TAN")})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{Color: str("TAN")})
	if err != nil {
		t.Fatal(err)
	}
	if replay.Color != first.Color || replay.ID != first.ID {
		t.Errorf("replay = %+v, want the stored response %+v", replay, first)
	}
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{Color: str("NAVY")}); err != ErrIdempotencyConflict {
		t.Errorf("same key, different input err = %v, want ErrIdempotencyConflict", err)
	}
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{Color: str("TAN"), IsActive: boolean(false)}); err != ErrIdempotencyConflict {
		t.Errorf("fingerprint collapsed nil and false active pointers: %v", err)
	}
}

func TestUpdateVariantReturnsCanonicalMetadataBalanceAndBothActivityFlags(t *testing.T) {
	d, service := variantFixture(t)
	mustExec(t, d, `UPDATE products SET status='draft', is_active=false WHERE id=$1::uuid`, productA)
	updated, err := service.UpdateVariant(context.Background(), productA, variantA, "canonical-response", UpdateVariantRequest{Color: str("TAN")})
	if err != nil {
		t.Fatal(err)
	}
	if updated.PriceMinor == nil || updated.ColorDescription == "" {
		t.Fatalf("PATCH response lost price or description: %+v", updated)
	}
	if !updated.VariantIsActive || updated.IsActive {
		t.Fatalf("own/effective activity was not distinguished: %+v", updated)
	}
	if updated.AvailableToSell != updated.OnHand-updated.Reserved-updated.SafetyBuffer {
		t.Fatalf("PATCH response has a non-canonical balance: %+v", updated)
	}
}

// The catalogue route must not be able to move stock. Stock changes write an outbox event; a
// catalogue edit that changed on_hand would leave the event log describing a history that
// never happened.
func TestUpdateVariantDoesNotMoveStock(t *testing.T) {
	d, service := variantFixture(t)
	var before int32
	if err := d.Pool.QueryRow(context.Background(), `SELECT on_hand FROM inventory_balances WHERE variant_id = $1::uuid`, variantA).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{Color: str("TAN"), IsActive: boolean(true)}); err != nil {
		t.Fatal(err)
	}
	var after int32
	if err := d.Pool.QueryRow(context.Background(), `SELECT on_hand FROM inventory_balances WHERE variant_id = $1::uuid`, variantA).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("on_hand moved from %d to %d during a catalogue edit", before, after)
	}
}

func priceActorContext(t *testing.T, d *testdb.Database, actorID string) context.Context {
	t.Helper()
	mustExec(t, d, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,$2,$3,'ADMIN')`,
		actorID, "price-audit@example.test", strings.Repeat("x", 32))
	return auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: actorID, Email: "price-audit@example.test", Role: auth.RoleAdmin}})
}

func TestUpdateVariantPriceAuditsVersionActorAndShopifyJobWithoutMovingInventory(t *testing.T) {
	d, service := variantFixture(t)
	const actorID = "50000000-0000-4000-8000-000000000001"
	ctx := priceActorContext(t, d, actorID)
	mustExec(t, d, `INSERT INTO shops(id,name,currency) VALUES('50000000-0000-4000-8000-000000000002','Price Sync Test','VND')`)
	mustExec(t, d, `INSERT INTO channels(id,shop_id,code,name,type,environment,status)
		VALUES('50000000-0000-4000-8000-000000000003','50000000-0000-4000-8000-000000000002','shopify','Price Sync Test','website','sandbox','connected')`)
	mustExec(t, d, `INSERT INTO shopify_connections
		(shop_domain,shop_gid,shop_id,channel_id,shop_name,currency,api_version,partner_development,shop_plan_name)
		VALUES('price-sync-test.myshopify.com','gid://shopify/Shop/9901','50000000-0000-4000-8000-000000000002','50000000-0000-4000-8000-000000000003','Price Sync Test','VND','2026-10',true,'Development')`)

	var beforeVersion int64
	var beforeBalanceVersion int64
	var beforePrice pgtype.Int8
	var beforeOnHand int32
	if err := d.Pool.QueryRow(ctx, `SELECT p.shopify_sync_version,v.price_minor,b.version,b.on_hand
		FROM products p JOIN product_variants v ON v.product_id=p.id
		JOIN inventory_balances b ON b.variant_id=v.id WHERE v.id=$1::uuid`, variantA).
		Scan(&beforeVersion, &beforePrice, &beforeBalanceVersion, &beforeOnHand); err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	updated, err := service.UpdateVariant(ctx, productA, variantA, "price-zero", UpdateVariantRequest{
		PriceMinor: OptionalPrice{Set: true, Value: &zero}, ExpectedProductVersion: &beforeVersion,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.PriceMinor == nil || *updated.PriceMinor != 0 {
		t.Fatalf("updated price = %v, want explicit zero", updated.PriceMinor)
	}
	var fromPrice, toPrice pgtype.Int8
	var auditActor string
	var versionBefore, versionAfter int64
	var changedAt time.Time
	if err := d.Pool.QueryRow(ctx, `SELECT from_price_minor,to_price_minor,actor_user_id::text,
		product_version_before,product_version_after,changed_at FROM product_price_audit WHERE request_key='price-zero'`).
		Scan(&fromPrice, &toPrice, &auditActor, &versionBefore, &versionAfter, &changedAt); err != nil {
		t.Fatal(err)
	}
	if !fromPrice.Valid || !toPrice.Valid || toPrice.Int64 != 0 || auditActor != actorID ||
		versionBefore != beforeVersion || versionAfter <= versionBefore || changedAt.IsZero() {
		t.Fatalf("price audit old=%+v new=%+v actor=%q versions=%d->%d at=%s", fromPrice, toPrice, auditActor, versionBefore, versionAfter, changedAt)
	}
	var afterBalanceVersion int64
	var afterOnHand int32
	if err := d.Pool.QueryRow(ctx, `SELECT version,on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, variantA).
		Scan(&afterBalanceVersion, &afterOnHand); err != nil {
		t.Fatal(err)
	}
	if afterBalanceVersion != beforeBalanceVersion || afterOnHand != beforeOnHand {
		t.Fatalf("catalog price update moved inventory: version %d -> %d, on_hand %d -> %d", beforeBalanceVersion, afterBalanceVersion, beforeOnHand, afterOnHand)
	}
	var queued int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_product_sync_jobs
		WHERE product_id=$1::uuid AND product_version=$2`, productA, versionAfter).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 0 {
		t.Fatalf("Shopify product jobs at revision %d = %d before explicit draft, want 0", versionAfter, queued)
	}
	stalePrice := int64(123)
	if _, err := service.UpdateVariant(ctx, productA, variantA, "price-stale", UpdateVariantRequest{
		PriceMinor: OptionalPrice{Set: true, Value: &stalePrice}, ExpectedProductVersion: &beforeVersion,
	}); err != ErrStaleProductVersion {
		t.Fatalf("stale price write = %v, want ErrStaleProductVersion", err)
	}
}

func TestUpdateVariantPriceCanBeCleared(t *testing.T) {
	d, service := variantFixture(t)
	const actorID = "50000000-0000-4000-8000-000000000005"
	ctx := priceActorContext(t, d, actorID)
	if _, err := d.Pool.Exec(ctx, `UPDATE product_variants SET price_minor=777 WHERE id=$1::uuid`, variantA); err != nil {
		t.Fatal(err)
	}
	var revision int64
	if err := d.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productA).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	unauthorizedPrice := int64(888)
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "price-no-actor", UpdateVariantRequest{
		PriceMinor: OptionalPrice{Set: true, Value: &unauthorizedPrice}, ExpectedProductVersion: &revision,
	}); err != ErrActorRequired {
		t.Fatalf("price change without an authenticated actor = %v, want ErrActorRequired", err)
	}
	updated, err := service.UpdateVariant(ctx, productA, variantA, "price-clear", UpdateVariantRequest{
		PriceMinor: OptionalPrice{Set: true}, ExpectedProductVersion: &revision,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.PriceMinor != nil {
		t.Fatalf("cleared price = %v, want null", *updated.PriceMinor)
	}
	var fromPrice, toPrice pgtype.Int8
	if err := d.Pool.QueryRow(ctx, `SELECT from_price_minor,to_price_minor FROM product_price_audit WHERE request_key='price-clear'`).
		Scan(&fromPrice, &toPrice); err != nil {
		t.Fatal(err)
	}
	if !fromPrice.Valid || fromPrice.Int64 != 777 || toPrice.Valid {
		t.Fatalf("clear audit old=%+v new=%+v, want 777 -> NULL", fromPrice, toPrice)
	}
}

func TestProductPriceAuditMigrationRefusesRollbackWithHistory(t *testing.T) {
	d, _ := variantFixture(t)
	const actorID = "50000000-0000-4000-8000-000000000006"
	priceActorContext(t, d, actorID)
	mustExec(t, d, `INSERT INTO product_price_audit (
		product_id,variant_id,request_key,from_price_minor,to_price_minor,
		product_version_before,product_version_after,actor_user_id
	) VALUES ($1::uuid,$2::uuid,'rollback-price',100,200,1,2,$3::uuid)`, productA, variantA, actorID)
	if err := d.MigrateTo(d.MigrationDir, 52); err == nil || !strings.Contains(err.Error(), "Cannot downgrade while product price audit rows exist") {
		t.Fatalf("rollback with price history = %v, want the migration to refuse data loss", err)
	}
}

func TestConcurrentPriceUpdatesRejectTheStaleRevision(t *testing.T) {
	d, service := variantFixture(t)
	const actorID = "50000000-0000-4000-8000-000000000004"
	ctx := priceActorContext(t, d, actorID)
	var revision int64
	if err := d.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productA).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i, amount := range []int64{123456, 654321} {
		wg.Add(1)
		go func(i int, amount int64) {
			defer wg.Done()
			<-start
			_, err := service.UpdateVariant(ctx, productA, variantA, fmt.Sprintf("parallel-price-%d", i), UpdateVariantRequest{
				PriceMinor: OptionalPrice{Set: true, Value: &amount}, ExpectedProductVersion: &revision,
			})
			results <- err
		}(i, amount)
	}
	close(start)
	wg.Wait()
	close(results)
	var successes, stale int
	for err := range results {
		switch err {
		case nil:
			successes++
		case ErrStaleProductVersion:
			stale++
		default:
			t.Fatalf("concurrent price update error = %v", err)
		}
	}
	if successes != 1 || stale != 1 {
		t.Fatalf("concurrent writes had %d successes and %d stale conflicts, want one of each", successes, stale)
	}
	var auditRows int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM product_price_audit WHERE variant_id=$1::uuid`, variantA).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	if auditRows != 1 {
		t.Fatalf("concurrent price audit rows = %d, want 1", auditRows)
	}
}

func TestUpdateVariantReportsAMissingVariantAsNotFound(t *testing.T) {
	_, service := variantFixture(t)
	_, err := service.UpdateVariant(context.Background(), productA, "30000000-0000-4000-8000-000000000099", "key-1", UpdateVariantRequest{Color: str("TAN")})
	if err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestUpdateVariantRefusesAVariantOutsideTheProductInTheURL(t *testing.T) {
	d, service := variantFixture(t)
	wrongProduct := "10000000-0000-4000-8000-000000000099"
	_, err := service.UpdateVariant(context.Background(), wrongProduct, variantA, "wrong-parent", UpdateVariantRequest{Color: str("TAN")})
	if err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound for a variant outside the URL product", err)
	}
	var color string
	if err := d.Pool.QueryRow(context.Background(), `SELECT color FROM product_variants WHERE id=$1::uuid`, variantA).Scan(&color); err != nil {
		t.Fatal(err)
	}
	if color != "BLACK" {
		t.Fatalf("cross-product request changed color to %q", color)
	}
}

func TestVariantHandlerExplainsEveryRefusal(t *testing.T) {
	_, service := variantFixture(t)
	handler := Handler{Writer: service}
	cases := []struct {
		name string
		body string
		key  string
		want int
	}{
		{"no reason on a rename", `{"sku":"SHOE-001-BLK-43"}`, "k1", http.StatusBadRequest},
		{"empty body", `{}`, "k2", http.StatusBadRequest},
		{"blank colour", `{"color":"  "}`, "k3", http.StatusBadRequest},
		{"duplicate sku", `{"sku":"SHOE-001-BLK-42","reason":"merge"}`, "k4", http.StatusConflict},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPatch, "/api/v1/products/"+productA+"/variants/"+variantA, stringReader(testCase.body))
			// The JSON decoder refuses a request without the content type, and answering 415
			// before the handler runs would mask every case below.
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Idempotency-Key", testCase.key)
			// chi puts the path parameter in its own context key; without it the handler
			// reads an empty id and every case would answer 400 for the wrong reason.
			rec := httptest.NewRecorder()
			handler.UpdateVariant(rec, r.WithContext(withProductVariantIDs(r.Context(), productA, variantA)))
			if rec.Code != testCase.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, testCase.want, rec.Body.String())
			}
			if body := rec.Body.String(); body == "" || body[0] != '{' {
				t.Errorf("body is not an error envelope: %s", body)
			}
		})
	}
}

func TestVariantHandlerRefusesWithoutAWriter(t *testing.T) {
	r := httptest.NewRequest(http.MethodPatch, "/api/v1/products/"+productA+"/variants/"+variantA, stringReader(`{"color":"TAN"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "k1")
	rec := httptest.NewRecorder()
	Handler{}.UpdateVariant(rec, r.WithContext(withProductVariantIDs(r.Context(), productA, variantA)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 rather than a 500 from a nil writer", rec.Code)
	}
}

func stringReader(s string) *strings.Reader { return strings.NewReader(s) }

// Setting the path parameters directly keeps the handler tests off a whole router while still
// proving the variant is constrained by its product parent.
func withProductVariantIDs(ctx context.Context, productID, variantID string) context.Context {
	route := chi.NewRouteContext()
	route.URLParams.Add("productId", productID)
	route.URLParams.Add("variantId", variantID)
	return context.WithValue(ctx, chi.RouteCtxKey, route)
}

// The audit row is the reason this route exists rather than being a bare UPDATE: without it a
// renamed SKU leaves nothing to reconcile against when a till operator says the barcode stopped
// scanning a week later.
func TestUpdateVariantRecordsWhyInTheSameTransaction(t *testing.T) {
	d, service := variantFixture(t)
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{
		SKU: str("SHOE-001-BLK-49"), Reason: "rebranded for autumn",
	}); err != nil {
		t.Fatal(err)
	}
	var fromSKU, toSKU, fromColor, toColor, reason string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT from_sku, to_sku, from_color, to_color, reason FROM variant_update_audit WHERE variant_id = $1::uuid`, variantA,
	).Scan(&fromSKU, &toSKU, &fromColor, &toColor, &reason); err != nil {
		t.Fatal(err)
	}
	if fromSKU != skuA || toSKU != "SHOE-001-BLK-49" {
		t.Errorf("audit pair = %q -> %q, want %q -> SHOE-001-BLK-49", fromSKU, toSKU, skuA)
	}
	if fromColor != "BLACK" || toColor != "BLACK" {
		t.Errorf("audit colour pair = %q -> %q; the before value must be read from the row, not from the request", fromColor, toColor)
	}
	if reason != "rebranded for autumn" {
		t.Errorf("reason = %q, want the caller's own words", reason)
	}
}

// A colour fix with no reason is allowed — it is self-evident — but the audit row still has to
// say what moved, because the column is NOT NULL and an empty string would be a blank audit
// line rather than a missing one.
func TestUpdateVariantAuditNamesTheChangeWhenNoReasonIsGiven(t *testing.T) {
	d, service := variantFixture(t)
	if _, err := service.UpdateVariant(context.Background(), productA, variantA, "key-1", UpdateVariantRequest{Color: str("TAN")}); err != nil {
		t.Fatal(err)
	}
	var reason string
	if err := d.Pool.QueryRow(context.Background(), `SELECT reason FROM variant_update_audit WHERE variant_id = $1::uuid`, variantA).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reason, "color") {
		t.Errorf("reason = %q, want it to name the field that moved", reason)
	}
}
