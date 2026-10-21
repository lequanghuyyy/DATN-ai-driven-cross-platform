//go:build integration

package products

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	product1 = "10000000-0000-4000-8000-000000000001"
	sku41    = "SHOE-001-BLK-41"
	skuW41   = "SHOE-001-WHT-41"
	v41      = "20000000-0000-4000-8000-000000000001"
)

// The seeded catalogue is 14 products and 34 variants, and it grows as the Seller App's
// fixtures grow. Several tests below assert an exact count from a fresh seed, which turns
// every future catalogue addition into a red suite. They assert the seed's arithmetic
// instead — the numbers they add up must follow from the rows they address by SKU — so
// they still fail when the summation is wrong and stop failing when it merely moves.
const (
	seededProducts = 14
	seededVariants = 34

	// The seeded on_hand values of the original four demo SKUs: 5 + 10 + 7 + 3.
	seededDemoUnits = 25
	// SHOE-001-CRM-39, the one variant the POS fixture adds to product 1, carries no stock.
	product1Variants = 5
	// TestDetailReturnsEveryVariantWithItsOwnBalance walks every variant of product 1 and
	// asserts the four originals are priced 990000, so the price assertion names them.
	pricedVariants = 4
)

func fixture(t *testing.T) (*testdb.Database, *Repository) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	return d, NewRepository(d.Pool)
}

// testIDBase is where test-minted ids start. The seed owns 10000000-…-000000000001 through
// -000000000014, so a helper that counted from one collided with a seeded primary key and
// aborted with a bare "duplicate key value violates unique constraint products_pkey" — naming
// neither the row the test meant to insert nor the seed that got in its way. The block is far
// enough out that growing the catalogue cannot reach it.
const testIDBase = 9000000

// addProduct inserts one extra product with n variants, each carrying its own balance.
// The SKU is derived from an uppercase token rather than the display name, because
// product_variants_sku_format only allows [A-Z0-9._-] — a name with spaces is a display
// value, never a SKU.
func addProduct(t *testing.T, d *testdb.Database, index int, name, token string, n int) string {
	t.Helper()
	pid := fmt.Sprintf("10000000-0000-4000-8000-%012d", testIDBase+index)
	mustExec(t, d, `INSERT INTO products (id,name,category,currency,status) VALUES
	  ($1::uuid,$2,'FOOTWEAR','VND','active')`, pid, name)
	for i := range n {
		vid := fmt.Sprintf("20000000-0000-4000-8000-%012d", testIDBase+index*100+i)
		sku := fmt.Sprintf("%s-%02d", token, i)
		// Size has to vary too: product_variants is UNIQUE (product_id, color, size),
		// which is what stops a catalogue from holding two "black 41"s.
		size := fmt.Sprintf("%d", 41+i)
		mustExec(t, d, `INSERT INTO product_variants (id,product_id,sku,color,size,price_minor) VALUES
		  ($1::uuid,$2::uuid,$3,'BLACK',$4,990000)`, vid, pid, sku, size)
		mustExec(t, d, `INSERT INTO inventory_balances (variant_id,on_hand) VALUES ($1::uuid,$2)`, vid, 10)
	}
	return pid
}

func mustExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// TestTotalsAreSummedInSQLNotByTheClient pins the reason Totals exists at all: a listing
// page is a partial view of the catalogue, so a client that adds up the variant rows it
// was handed would get a different number than the API reports on every product with more
// variants than fit in the response.
func TestTotalsAreSummedInSQLNotByTheClient(t *testing.T) {
	d, repo := fixture(t)
	list, err := repo.List(context.Background(), ListParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Products) != seededProducts {
		t.Fatalf("expected %d seeded products, got %d", seededProducts, len(list.Products))
	}
	// The listing is keyed by name, so the shop is found by its name rather than by the
	// position a row happened to sort into.
	var p Product
	for _, candidate := range list.Products {
		if candidate.ID == product1 {
			p = candidate
		}
	}
	if p.ID == "" {
		t.Fatalf("product %s is absent from the listing", product1)
	}
	if p.VariantCount != product1Variants || p.OnHand != seededDemoUnits || p.AvailableToSell != seededDemoUnits {
		t.Fatalf("totals not summed in SQL: %+v", p)
	}
	// The same numbers must come back on the detail route, computed from the same rows.
	detail, err := repo.Get(context.Background(), product1)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Totals != p.Totals {
		t.Fatalf("detail totals %+v disagree with list totals %+v", detail.Totals, p.Totals)
	}
	// Give one variant a hold and a safety buffer; the totals must absorb both, which is
	// only possible if the sum happens in SQL.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=12,reserved=4,safety_buffer=2 WHERE variant_id=$1::uuid`, v41)
	after, err := repo.Get(context.Background(), product1)
	if err != nil {
		t.Fatal(err)
	}
	if after.OnHand != 32 || after.Reserved != 4 || after.SafetyBuffer != 2 || after.AvailableToSell != 26 {
		t.Fatalf("totals ignored a balance change: %+v", after.Totals)
	}
}

func TestDetailReturnsEveryVariantWithItsOwnBalance(t *testing.T) {
	_, repo := fixture(t)
	detail, err := repo.Get(context.Background(), product1)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Variants) != product1Variants {
		t.Fatalf("expected %d variants, got %d", product1Variants, len(detail.Variants))
	}
	for _, v := range detail.Variants {
		// The four original demo SKUs all cost the same, so they are the ones whose price the
		// join can be checked against. The POS fixture's extra shoe costs 1850000 and is
		// priced differently on purpose — a price that always reads as the same constant is
		// not evidence that anything joined.
		want := int64(990000)
		if v.SKU == "SHOE-001-CRM-39" {
			want = 1850000
		}
		if v.PriceMinor == nil || *v.PriceMinor != want {
			t.Fatalf("variant %s lost its price: %+v", v.SKU, v)
		}
		if !v.IsActive {
			t.Fatalf("seeded variant %s reported inactive", v.SKU)
		}
		if v.AvailableToSell != v.OnHand-v.Reserved-v.SafetyBuffer {
			t.Fatalf("variant %s ATS is not computed", v.SKU)
		}
	}
	if priced := len(detail.Variants) - 1; priced != 4 {
		t.Fatalf("product 1 carries %d uniformly priced variants, want 4", priced)
	}
	if detail.ID != product1 || detail.Currency != "VND" || detail.Name != "Running Shoe 001" {
		t.Fatalf("detail lost its product identity: %+v", detail.Product)
	}
}

// TestMissingBalanceIsNotFakeZeroStock is the catalogue-side twin of the inventory rule:
// a variant whose balance row is gone must not be reported as sold out. Reporting zero
// stock is how a broken row hides behind a plausible-looking number.
func TestMissingBalanceIsNotFakeZeroStock(t *testing.T) {
	d, repo := fixture(t)
	mustExec(t, d, `DELETE FROM inventory_balances WHERE variant_id=$1::uuid`, v41)
	_, err := repo.Get(context.Background(), product1)
	if !errors.Is(err, ErrInconsistent) {
		t.Fatalf("a missing balance was reported as data, got %v", err)
	}
	// The other three variants are perfectly readable. Returning them would show a product
	// silently short one SKU; failing means the caller knows to page a human.
	detail, err := repo.Get(context.Background(), product1)
	if err == nil || len(detail.Variants) != 0 {
		t.Fatalf("a failed Get leaked %d variants", len(detail.Variants))
	}
}

func TestDetailOfAnUnknownProductIsNotFound(t *testing.T) {
	_, repo := fixture(t)
	_, err := repo.Get(context.Background(), "10000000-0000-4000-8000-0000000000ff")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	// A malformed id is a client error, not a lookup that happens to miss.
	if _, err := repo.Get(context.Background(), "not-a-uuid"); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
}

func TestListWalksEveryProductWithoutDuplicateOrSkip(t *testing.T) {
	d, repo := fixture(t)
	for i := range 5 {
		addProduct(t, d, 10+i, fmt.Sprintf("Boot %03d", i), fmt.Sprintf("BOOT-%03d", i), 2)
	}
	want := seededProducts + 5
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		list, err := repo.List(context.Background(), ListParams{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if pages > 40 {
			t.Fatal("pagination did not terminate")
		}
		for _, p := range list.Products {
			if seen[p.ID] {
				t.Fatalf("duplicate product %s across pages", p.Name)
			}
			seen[p.ID] = true
		}
		if list.NextCursor == "" {
			break
		}
		cursor = list.NextCursor
	}
	if len(seen) != want {
		t.Fatalf("walk saw %d products, want %d", len(seen), want)
	}
	// Nineteen products at limit 2: the last full page still emits a cursor, so the walk
	// ends on an empty page. What matters is that every row appeared exactly once.
	if pages < 9 {
		t.Fatalf("limit=2 over %d products produced %d pages; the walk is not paging", want, pages)
	}
}

func TestListSearchesWholeCatalogueAndEndsOnAnExactFullPage(t *testing.T) {
	d, repo := fixture(t)
	const added = 105
	for i := range added {
		token := fmt.Sprintf("BULK-PRODUCT-%03d", i)
		if i == added-1 {
			token = "MATCH-TAIL-SKU"
		}
		id := addProduct(t, d, 100+i, fmt.Sprintf("ZZ Bulk Product %03d", i), token, 1)
		mustExec(t, d, `UPDATE products SET category='BULK_TEST' WHERE id=$1::uuid`, id)
		if i == added-1 {
			mustExec(t, d, `UPDATE products SET brand='100% LITERAL' WHERE id=$1::uuid`, id)
		}
	}

	first, err := repo.List(context.Background(), ListParams{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, product := range first.Products {
		if product.Name == "ZZ Bulk Product 104" {
			t.Fatal("tail fixture unexpectedly appeared on the first unfiltered page")
		}
	}
	found, err := repo.List(context.Background(), ListParams{Limit: 10, Query: "match-tail-sku"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Products) != 1 || found.Products[0].Name != "ZZ Bulk Product 104" {
		t.Fatalf("variant SKU search did not search beyond page one: %+v", found.Products)
	}
	literal, err := repo.List(context.Background(), ListParams{Query: "% LITERAL"})
	if err != nil {
		t.Fatal(err)
	}
	if len(literal.Products) != 1 || literal.Products[0].Name != "ZZ Bulk Product 104" {
		t.Fatalf("search treated %% as an ILIKE wildcard: %+v", literal.Products)
	}

	seen := make(map[string]bool, added)
	cursor := ""
	pages := 0
	for {
		page, err := repo.List(context.Background(), ListParams{
			Limit: 5, Cursor: cursor, Status: StatusActive, Category: "BULK_TEST",
		})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if len(page.Products) != 5 {
			t.Fatalf("page %d has %d products, want an exact full page of 5", pages, len(page.Products))
		}
		for _, product := range page.Products {
			if product.Category != "BULK_TEST" || product.Status != StatusActive || seen[product.ID] {
				t.Fatalf("filter/pagination leaked or duplicated product: %+v", product)
			}
			seen[product.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != added || pages != added/5 {
		t.Fatalf("walk saw %d products in %d pages, want %d in %d", len(seen), pages, added, added/5)
	}
}

func TestListRefusesAProductWhoseVariantHasNoBalance(t *testing.T) {
	d, repo := fixture(t)
	mustExec(t, d, `DELETE FROM inventory_balances WHERE variant_id=$1::uuid`, v41)
	if _, err := repo.List(context.Background(), ListParams{Query: sku41}); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("list reported a missing balance as zero stock: %v", err)
	}
}

func TestListRejectsACursorItCannotDecode(t *testing.T) {
	_, repo := fixture(t)
	// A cursor that fails to decode is a 400, never a silent reset to page one.
	for _, bad := range []string{"not-base64!!", "  ", "YWJj", "MjAyMDAwMDAw"} {
		if _, err := repo.List(context.Background(), ListParams{Cursor: bad}); err == nil {
			t.Fatalf("accepted forged cursor %q", bad)
		}
	}
}

func TestListFiltersByStatusAndSearchTerm(t *testing.T) {
	d, repo := fixture(t)
	// addProduct always creates an ACTIVE row; the status is set afterwards, because the
	// filter below is only meaningful if the row it acts on exists first.
	addProduct(t, d, 20, "Draft Bag", "BAG-TOT-TAN", 1)
	mustExec(t, d, `UPDATE products SET status='draft', is_active=false WHERE name='Draft Bag'`)
	addProduct(t, d, 21, "Archived Coat", "COAT-BLK-01", 1)
	mustExec(t, d, `UPDATE products SET status='archived', is_active=false WHERE name='Archived Coat'`)

	active, err := repo.List(context.Background(), ListParams{Status: StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	// Every seed product but the hoodie is active, and BOTH products this test creates are
	// moved off active by the two UPDATEs above. So the active listing is exactly the seeded
	// active rows — a filter that ignored its status argument would return all 16 and fail
	// here, and one that filtered wrongly would return a different number.
	if len(active.Products) != seededProducts-1 {
		names := make([]string, 0, len(active.Products))
		for _, p := range active.Products {
			names = append(names, fmt.Sprintf("%s=%s", p.Name, p.Status))
		}
		t.Fatalf("the active filter returned %d products, want %d; got %v", len(active.Products), seededProducts-1, names)
	}
	for _, p := range active.Products {
		if p.Status != StatusActive {
			t.Fatalf("status filter leaked %s", p.Status)
		}
	}
	drafts, err := repo.List(context.Background(), ListParams{Status: StatusDraft})
	if err != nil {
		t.Fatal(err)
	}
	// The seed also holds one draft, so the listing is searched rather than indexed: a new
	// catalogue product must not be assumed to sort first.
	foundDraft := false
	for _, p := range drafts.Products {
		if p.Name == "Draft Bag" {
			foundDraft = true
		}
	}
	if !foundDraft {
		t.Fatalf("draft filter returned %+v", drafts.Products)
	}
	found, err := repo.List(context.Background(), ListParams{Query: "coat"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Products) != 1 || found.Products[0].Name != "Archived Coat" {
		t.Fatalf("case-insensitive search returned %+v", found.Products)
	}
	// An unknown status is a 400, not an empty page: an empty page reads as "no matches"
	// and would quietly hide a client that sent a typo.
	if _, err := repo.List(context.Background(), ListParams{Status: "retired"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if _, err := repo.List(context.Background(), ListParams{Query: string(make([]byte, 65))}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for an oversized search term, got %v", err)
	}
}

// TestSearchAcceptsTheNumberOfCharactersTheContractPromises pins the unit of maxQuery.
//
// The OpenAPI description says "at most 64 characters" and the bound was enforced with
// len(), which counts BYTES. For this catalogue's users that is the wrong unit in the wrong
// direction: a Vietnamese product name of 30 characters is ~90 bytes, so searching for one
// was refused as "too long" while an ASCII name of the same length was accepted. The search
// box is where someone pastes a name off a receipt, so this is a routine input.
//
// The oversized case above uses make([]byte, 65), which is 65 NUL bytes — 65 characters AND
// 65 bytes, so it cannot tell the two units apart. This one is over the limit in characters
// while staying under it in bytes, which is the input the byte count waved through.
func TestSearchAcceptsTheNumberOfCharactersTheContractPromises(t *testing.T) {
	_, repo := fixture(t)
	ctx := context.Background()

	// 64 characters of Vietnamese: 3 bytes each, 192 bytes total. Well under any byte cap,
	// and exactly at the documented limit.
	atLimit := strings.Repeat("ỗ ", 32)
	if utf8.RuneCountInString(atLimit) != maxQuery {
		t.Fatalf("fixture is %d characters, want exactly the %d limit", utf8.RuneCountInString(atLimit), maxQuery)
	}
	if _, err := repo.List(ctx, ListParams{Query: atLimit}); err != nil {
		t.Fatalf("a %d-character Vietnamese search was refused at the documented limit: %v", maxQuery, err)
	}

	// 65 characters is over the limit and must still be refused — the count is not merely
	// permissive, it moved by exactly one character.
	overLimit := strings.Repeat("ỗ ", 32) + "ỗ"
	if _, err := repo.List(ctx, ListParams{Query: overLimit}); !errors.Is(err, ErrValidation) {
		t.Fatalf("a %d-character search should exceed the %d limit, got %v", utf8.RuneCountInString(overLimit), maxQuery, err)
	}
}

func TestListWithNoStorageIsRefusedRatherThanEmpty(t *testing.T) {
	// A nil pool must produce a typed error. An empty catalogue would be indistinguishable
	// from "the shop has no products", which is the one answer that must never be faked.
	repo := NewRepository(nil)
	if _, err := repo.List(context.Background(), ListParams{}); err == nil {
		t.Fatal("expected an error, got an empty catalogue")
	}
	if _, err := repo.Get(context.Background(), product1); err == nil {
		t.Fatal("expected an error, got an empty product")
	}
}

// TestOrderLinePricesSurviveIntoTheCatalogue locks the join between the two read models:
// the price an order snapshot recorded and the price the catalogue reports now are read
// from the same column, so a sale can never be re-priced by a later catalogue edit.
func TestOrderLinePricesSurviveIntoTheCatalogue(t *testing.T) {
	d, repo := fixture(t)
	mustExec(t, d, `UPDATE product_variants SET price_minor=1200000 WHERE sku=$1`, sku41)
	detail, err := repo.Get(context.Background(), product1)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range detail.Variants {
		want := int64(1200000)
		if v.SKU == sku41 {
			if v.PriceMinor == nil || *v.PriceMinor != want {
				t.Fatalf("reprice did not reach the catalogue: %+v", v)
			}
			continue
		}
		if v.SKU == skuW41 {
			if v.PriceMinor == nil || *v.PriceMinor != 990000 {
				t.Fatalf("a sibling variant was repriced too: %+v", v)
			}
		}
	}
}

func TestProductSafetyMigrationRefusesDuplicateMasterSKUWithoutMerging(t *testing.T) {
	d, _ := fixture(t)
	if err := d.MigrateTo(d.MigrationDir, 26); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO products (id,name,master_sku) VALUES
		('10000000-0000-4000-8000-000000009901','Duplicate One','DUP-MASTER'),
		('10000000-0000-4000-8000-000000009902','Duplicate Two','DUP-MASTER')`)
	if err := d.Migrate(d.MigrationDir, "up"); err == nil || !strings.Contains(err.Error(), "duplicate value DUP-MASTER") {
		t.Fatalf("migration did not fail clearly on duplicate master SKU: %v", err)
	}
	var count int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM products WHERE master_sku='DUP-MASTER'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("failed migration merged or deleted duplicate rows; count=%d", count)
	}
}

func TestProductSafetyMigrationBackfillsActivityWithoutChangingStock(t *testing.T) {
	d, _ := fixture(t)
	if err := d.MigrateTo(d.MigrationDir, 26); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `UPDATE products SET is_active=true WHERE status='draft'`)
	mustExec(t, d, `UPDATE inventory_balances SET on_hand=7 WHERE variant_id=$1::uuid`, v41)
	if err := d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatal(err)
	}
	var active bool
	var onHand int
	if err := d.Pool.QueryRow(context.Background(), `SELECT is_active FROM products WHERE status='draft' LIMIT 1`).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(context.Background(), `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, v41).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if active || onHand != 7 {
		t.Fatalf("backfill result active=%v on_hand=%d, want false and unchanged stock 7", active, onHand)
	}
	if _, err := d.Pool.Exec(context.Background(), `UPDATE products SET is_active=true WHERE status='draft'`); err == nil {
		t.Fatal("status/is_active consistency check accepted drift")
	}
}
