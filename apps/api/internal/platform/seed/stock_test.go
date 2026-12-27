//go:build integration

package seed

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// The catalogue has to cover every canonical SKU the Seller App fixtures name, or wiring a
// screen to the API turns a working screen into a 404. The fixture list lives in TypeScript,
// so it cannot be imported here; the SKU format below is pinned instead and every seed row is
// checked against it, which catches a malformed SKU here rather than as a 400 at payment.
var canonicalSKU = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)

// variantRow is one INSERT tuple in catalog.sql, parsed rather than counted so a test can
// make claims about the CONTENTS of the seed and not just its size.
var variantRow = regexp.MustCompile(`'(20000000-[0-9a-f-]+)','(10000000-[0-9a-f-]+)','([A-Z0-9][A-Z0-9._-]*)','([A-Z0-9][A-Z0-9._-]*)','([A-Z0-9][A-Z0-9._-]*)',([0-9]+)`)

var productRow = regexp.MustCompile(`'(10000000-[0-9a-f-]+)','([^']+)','([A-Z]+)','([^']+)',\s*'([^']*)',\s*'([A-Z0-9][A-Z0-9._-]*)','([A-Z]{3})','(active|draft|archived|out_of_stock)'`)

type seededVariant struct {
	id, productID, sku, color, size string
	priceMinor                      int
}

// sqlOnly strips comments and blank lines, and turns every run of whitespace into a single
// space. The row regexes below match one value list entry, which necessarily stops at the
// first comma — so a comment sitting between entries would otherwise be mistaken for the
// tail of the previous tuple. Catalog.sql is heavily commented on purpose; a parser that
// cannot read those comments would have pushed that explanation out of the file.
var sqlLineComment = regexp.MustCompile(`(?m)--[^\n]*`)

func parseCatalog(t *testing.T) (products []seededVariant, variants []seededVariant, balances map[string]int) {
	t.Helper()
	products, variants, balances = nil, nil, map[string]int{}
	body := strings.TrimSpace(sqlLineComment.ReplaceAllString(catalog, ""))
	for _, m := range productRow.FindAllStringSubmatch(body, -1) {
		products = append(products, seededVariant{id: m[1], sku: m[6]})
	}
	for _, m := range variantRow.FindAllStringSubmatch(body, -1) {
		variants = append(variants, seededVariant{id: m[1], productID: m[2], sku: m[3], color: m[4], size: m[5], priceMinor: atoi(m[6])})
	}
	balanceBlock := body[strings.Index(body, "INSERT INTO inventory_balances"):]
	for _, m := range balanceRow.FindAllStringSubmatch(balanceBlock, -1) {
		balances[m[1]] = atoi(m[2])
	}
	return
}

// balanceRow matches one inventory_balances tuple: id, on_hand, reserved, safety_buffer.
var balanceRow = regexp.MustCompile(`'(20000000-[0-9a-f-]+)',([0-9]+),([0-9]+),([0-9]+)`)

// atoi is used only on matches of [0-9]+ taken from catalog.sql, which is this file's own
// fixture data. A parse failure would silently become a zero stock level, so it is checked.
func atoi(digits string) int {
	n, err := strconv.Atoi(digits)
	if err != nil {
		panic("seed test: " + digits + " is not a number: " + err.Error())
	}
	return n
}

func TestEverySeedRowIsWellFormed(t *testing.T) {
	products, variants, balances := parseCatalog(t)
	if len(products) == 0 || len(variants) == 0 {
		t.Fatal("the parse found no seed rows; the regex has drifted from catalog.sql")
	}
	seenSKU := map[string]string{}
	seenVariantID := map[string]string{}
	for _, v := range variants {
		if !canonicalSKU.MatchString(v.sku) {
			t.Errorf("SKU %q would be refused by product_variants_sku_format", v.sku)
		}
		// The schema's UNIQUE constraints, checked here because a violated UNIQUE aborts the
		// whole seed transaction and the error names a constraint rather than a SKU.
		if other, dup := seenSKU[v.sku]; dup {
			t.Errorf("SKU %q is seeded twice: variants %s and %s", v.sku, other, v.id)
		}
		seenSKU[v.sku] = v.id
		if other, dup := seenVariantID[v.id]; dup {
			t.Errorf("variant id %s is seeded twice: SKUs %s and %s", v.id, other, v.sku)
		}
		seenVariantID[v.id] = v.sku
		if _, ok := balances[v.id]; !ok {
			t.Errorf("variant %s (%s) has no seeded balance; GET /api/v1/inventory answers 503 for the whole page", v.id, v.sku)
		}
		if v.priceMinor <= 0 {
			t.Errorf("variant %s (%s) is seeded with price %d; an order could not total it", v.id, v.sku, v.priceMinor)
		}
	}
	for id := range balances {
		if _, ok := seenVariantID[id]; !ok {
			t.Errorf("balance seeded for %s, which is not a seeded variant", id)
		}
	}
	seenProduct := map[string]bool{}
	for _, p := range products {
		if seenProduct[p.id] {
			t.Errorf("product id %s is seeded twice", p.id)
		}
		seenProduct[p.id] = true
	}
	for _, v := range variants {
		if !seenProduct[v.productID] {
			t.Errorf("variant %s hangs off product %s, which the seed does not create", v.id, v.productID)
		}
	}
	// The schema's UNIQUE (product_id, color, size) refuses a second variant that differs
	// only by SKU. Two variants of one product in one colour and size is a modelling error
	// the database catches, but it catches it by aborting the WHOLE seed, so it is worth
	// naming here instead of surfacing as a bare constraint violation.
	type attributeKey struct{ productID, color, size string }
	seenAttributes := map[attributeKey]string{}
	for _, v := range variants {
		key := attributeKey{v.productID, v.color, v.size}
		if other, dup := seenAttributes[key]; dup {
			t.Errorf("variants %s and %s share product %s with colour %s and size %s", other, v.sku, v.productID, v.color, v.size)
		}
		seenAttributes[key] = v.sku
	}
}

// Every SKU the Seller App fixtures name, so a screen wired to the API finds the same rows
// the fixture fallback showed. A POS basket built from the fixture has to sell.
//
// SHOE-001-BLK-42 is the SKU the inventory, orders, sync, reports and AI fixtures all share,
// so it is the one whose absence would be felt immediately.
func TestSeedCoversEveryFixtureSku(t *testing.T) {
	_, variants, _ := parseCatalog(t)
	seeded := map[string]bool{}
	for _, v := range variants {
		seeded[v.sku] = true
	}
	for _, sku := range []string{
		// Inventory, orders, sync, reports and AI fixtures.
		"SHOE-001-BLK-41", "SHOE-001-BLK-42", "SHOE-001-WHT-41", "SHOE-001-WHT-42",
		// Product fixtures: bottles, wallet, socks, tee, hoodie, overshirt. The bottle is
		// spelled BOT-750 here and BTL-750 in the inventory fixture; both exist.
		"BOT-750-STL", "BOT-750-OLV", "BTL-750-BLK",
		"WLT-ZIP-BLK", "WLT-ZIP-TAN",
		"SCK-GRIP-BLK", "SCK-GRIP-WHT",
		"TEE-OVS-CREAM-M", "TEE-OVS-CREAM-L", "TEE-OVS-WHT-M", "TEE-OVS-WHT-L",
		"TEE-OVS-BLK-M", "TEE-OVS-BLK-L",
		"HD-FTR-BLK-M", "HD-FTR-BLK-L", "HD-FTR-GRY-M", "HD-FTR-GRY-L",
		"SHT-CORD-OLV-S", "SHT-CORD-OLV-M", "SHT-CORD-OLV-L", "SHT-CORD-TAN-M", "SHT-CORD-TAN-L",
		// POS fixture: the six sellable basket lines.
		"SHOE-001-CRM-39", "BAG-TOT-TAN-01", "SHOE-OXF-BRN-41", "BAG-CRB-OLV-M", "APP-LSH-CHR-L",
		// Inventory management fixture, whose SKUs the product fixture does not use.
		"TEE-OVS-CRM-L", "TEE-OVS-BLK-XL", "WLT-ZIP-TAN-01", "BTL-750-BLK",
	} {
		if !seeded[sku] {
			t.Errorf("the Seller App fixtures use %s but the seed does not create it", sku)
		}
	}
}

// catalog.sql and stock.go hold the same four on_hand numbers twice, once as SQL and once as
// a Go map. They have to agree, or ResetDemoStock quietly puts a demo SKU back to a quantity
// nobody wrote and no test can explain.
func TestEveryResettableVariantIsSeededAtTheSameQuantity(t *testing.T) {
	_, _, balances := parseCatalog(t)
	if len(demoStock) == 0 {
		t.Fatal("demoStock is empty, so ResetDemoStock would do nothing")
	}
	for id, want := range demoStock {
		seededOnHand, ok := balances[id]
		if !ok {
			t.Errorf("ResetDemoStock restores %s but catalog.sql seeds no balance for it", id)
			continue
		}
		if seededOnHand != want {
			t.Errorf("variant %s: catalog.sql seeds on_hand %d, ResetDemoStock restores %d", id, seededOnHand, want)
		}
	}
}

// The seed must not invent inventory. It writes on_hand only for the four original demo SKUs;
// every other variant is seeded at zero, so a fresh demo catalogue has nothing to sell until
// something really stocks it. A seeded quantity here would be a second source of truth for
// stock that no order could ever have moved, and the four SKUs the smoke scripts actually use
// would become the only ones whose numbers can be explained.
func TestOnlyTheOriginalDemoSkusAreSeededWithStock(t *testing.T) {
	_, _, balances := parseCatalog(t)
	for id, onHand := range balances {
		want, resettable := demoStock[id]
		switch {
		case resettable && onHand != want:
			t.Errorf("variant %s is seeded with %d but ResetDemoStock restores %d", id, onHand, want)
		case !resettable && onHand != 0:
			t.Errorf("variant %s is seeded with on_hand %d; only the four original demo SKUs may carry seeded stock", id, onHand)
		}
	}
}

// A balance row exists for EVERY variant, at zero. GET /api/v1/inventory answers 503 for the
// whole page rather than reporting a variant with no balance row as sold out, so a missing
// row would take the whole screen down instead of showing one empty line.
func TestEverySeededVariantHasABalanceRow(t *testing.T) {
	_, variants, balances := parseCatalog(t)
	for _, v := range variants {
		if _, ok := balances[v.id]; !ok {
			t.Errorf("variant %s (%s) has no seeded balance row; GET /api/v1/inventory answers 503 for the entire page", v.id, v.sku)
		}
	}
	if len(balances) != len(variants) {
		t.Errorf("catalog.sql seeds %d balances for %d variants", len(balances), len(variants))
	}
}

// The schema's own budget CHECK (inventory_balances_budget:
// reserved + safety_buffer <= on_hand) rejects the whole seed transaction if violated. The
// seed ships no holds and no buffers, so the only way to fail is a hand-edited number.
func TestSeededBudgetsSatisfyTheDatabaseCheck(t *testing.T) {
	rows := balanceRow.FindAllStringSubmatch(catalog, -1)
	if len(rows) == 0 {
		t.Fatal("no balance rows parsed; the regex has drifted from catalog.sql")
	}
	for _, m := range rows {
		onHand, reserved, safety := atoi(m[2]), atoi(m[3]), atoi(m[4])
		if reserved+safety > onHand {
			t.Errorf("variant %s seeds on_hand=%d reserved=%d buffer=%d, which the budget CHECK refuses", m[1], onHand, reserved, safety)
		}
		if reserved < 0 || safety < 0 || onHand < 0 {
			t.Errorf("variant %s seeds a negative quantity", m[1])
		}
	}
	// The three stock states the UI renders have to be reachable from the seeded data, which
	// they are: the four stocked variants are healthy, and the other thirty are out of stock.
	var healthy, empty int
	for _, m := range rows {
		if atoi(m[2])-atoi(m[3])-atoi(m[4]) == 0 {
			empty++
		} else {
			healthy++
		}
	}
	if healthy == 0 || empty == 0 {
		t.Errorf("the catalogue cannot show both stocked and out-of-stock rows: %d stocked, %d empty", healthy, empty)
	}
}

// The four original demo UUIDs are addressed directly by the integration tests and the write
// smoke scripts. An id that moved would point them at a different variant and turn every
// assertion about SHOE-001-BLK-42 into an assertion about whatever took its place.
func TestTheOriginalFourVariantIdsHaveNotMoved(t *testing.T) {
	_, variants, _ := parseCatalog(t)
	byID := map[string]seededVariant{}
	for _, v := range variants {
		byID[v.id] = v
	}
	for _, want := range []struct{ id, sku string }{
		{"20000000-0000-4000-8000-000000000001", "SHOE-001-BLK-41"},
		{"20000000-0000-4000-8000-000000000002", "SHOE-001-BLK-42"},
		{"20000000-0000-4000-8000-000000000003", "SHOE-001-WHT-41"},
		{"20000000-0000-4000-8000-000000000004", "SHOE-001-WHT-42"},
	} {
		got, ok := byID[want.id]
		if !ok {
			t.Errorf("variant id %s is no longer seeded", want.id)
			continue
		}
		if got.sku != want.sku {
			t.Errorf("variant id %s now holds %s; the tests and smoke scripts expect %s", want.id, got.sku, want.sku)
		}
	}
}

// TestSeedIsIdempotentAndNeverRestoresSoldStock is the promise a routine seed makes: running
// it again leaves the shop's stock exactly as it is. Balances are inserted ON CONFLICT DO
// NOTHING precisely so a rerun cannot hand back what a smoke run just sold.
func TestSeedIsIdempotentAndNeverRestoresSoldStock(t *testing.T) {
	d, ctx := seeded(t)
	const sold = "20000000-0000-4000-8000-000000000002"
	var before int
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, sold).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand=on_hand-4, version=version+1 WHERE variant_id=$1::uuid`, sold); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	var after int
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, sold).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before-4 {
		t.Fatalf("reseeding restored stock: on_hand went %d -> %d, want %d", before, after, before-4)
	}
	// ResetDemoStock is the explicit way back, and it only works in development/test.
	if err := ResetDemoStock(ctx, d.Pool, "test"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, sold).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != demoStock[sold] {
		t.Fatalf("ResetDemoStock left on_hand=%d, want %d", after, demoStock[sold])
	}
	// ...and refuses everywhere else, so this can never be run against real stock.
	if err := ResetDemoStock(ctx, d.Pool, "production"); err == nil {
		t.Fatal("ResetDemoStock ran outside development/test")
	}
	if err := Apply(ctx, d.Pool, "production"); err == nil {
		t.Fatal("Apply seeded outside development/test")
	}
}

// A hold on any one demo SKU stops the whole reset before it writes anything. Half a
// catalogue restored is the state that makes a smoke script fail intermittently.
func TestResetRefusesEverythingWhenAnyDemoSkuIsHeld(t *testing.T) {
	d, ctx := seeded(t)
	const held = "20000000-0000-4000-8000-000000000002"
	const other = "20000000-0000-4000-8000-000000000001"
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET on_hand=1, reserved=0, version=version+1 WHERE variant_id=$1::uuid`, other); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE inventory_balances SET reserved=2, version=version+1 WHERE variant_id=$1::uuid`, held); err != nil {
		t.Fatal(err)
	}
	if err := ResetDemoStock(ctx, d.Pool, "test"); err == nil {
		t.Fatal("a reset ran against held stock")
	}
	var after int
	if err := d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, other).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != 1 {
		t.Fatalf("the refused reset still wrote: on_hand=%d, want 1", after)
	}
}

// seeded gives a migrated, seeded database. Every test that needs stock starts here rather
// than at testdb.New, because a balance row that does not exist is a different failure from
// one that exists with the wrong number.
func seeded(t *testing.T) (*testdb.Database, context.Context) {
	t.Helper()
	d := testdb.New(t)
	ctx := context.Background()
	if err := Apply(ctx, d.Pool, "test"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return d, ctx
}
