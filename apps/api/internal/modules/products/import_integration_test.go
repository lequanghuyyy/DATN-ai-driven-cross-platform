//go:build integration

package products

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const header = "master_sku,variant_sku,name,category,brand,color,size,currency\n"

func importFixture(t *testing.T) (*testdb.Database, *Service) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	return d, NewService(d.Pool)
}

func countRows(t *testing.T, d *testdb.Database, table string) int {
	t.Helper()
	var n int
	if err := d.Pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestImportCreatesProductsAsDraftAndNeverAsActive(t *testing.T) {
	d, service := importFixture(t)
	products := countRows(t, d, "products")
	variants := countRows(t, d, "product_variants")

	file := header +
		"IMP-A,IMP-A-41,Imported Running Shoe,FOOTWEAR,Northline,BLACK,41,VND\n" +
		"IMP-B,IMP-B-42,Imported Canvas Bag,ACCESSORIES,Northline,TAN,OS,VND\n"

	result, err := service.Import(context.Background(), strings.NewReader(file), false, 1000, "import-create")
	if err != nil {
		t.Fatal(err)
	}
	if result.Created != 2 || result.Attached != 0 || result.Rejected != 0 {
		t.Fatalf("result = %+v, want two created", result)
	}
	if got := countRows(t, d, "products"); got != products+2 {
		t.Errorf("products went from %d to %d, want +2", products, got)
	}
	if got := countRows(t, d, "product_variants"); got != variants+2 {
		t.Errorf("variants went from %d to %d, want +2", variants, got)
	}

	// The single most important property of this route: a bulk file from a spreadsheet must
	// never put something sellable on the shelf that nobody reviewed.
	var active int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM products WHERE master_sku IN ('IMP-A','IMP-B') AND status = 'active'`).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 0 {
		t.Errorf("%d imported products are active; an import must land in 'draft'", active)
	}
	var draft int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM products WHERE master_sku IN ('IMP-A','IMP-B') AND status = 'draft'`).Scan(&draft); err != nil {
		t.Fatal(err)
	}
	if draft != 2 {
		t.Errorf("%d imported products are draft, want 2", draft)
	}
	var inactive int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM products WHERE master_sku IN ('IMP-A','IMP-B') AND is_active=false`).Scan(&inactive); err != nil {
		t.Fatal(err)
	}
	if inactive != 2 {
		t.Errorf("%d imported products are inactive, want 2", inactive)
	}
}

// An imported variant has no balance row, which means it cannot be reserved against. That is
// the correct state for something nobody has counted: stock arrives through an adjustment,
// which is the only path that writes an outbox event.
func TestImportDoesNotInventStock(t *testing.T) {
	d, service := importFixture(t)
	if _, err := service.Import(context.Background(),
		strings.NewReader(header+"IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,B,41,VND\n"), false, 1000, "import-zero-stock"); err != nil {
		t.Fatal(err)
	}
	// The invariant is that the import INVENTS NOTHING, not that it writes no balance row. A
	// balance at zero is the same statement the demo seed makes — nothing has been counted
	// into this SKU — and every variant must have one, because the inventory list refuses to
	// answer while any variant is missing a balance (a row without one is an integrity gap,
	// not zero stock). What must stay zero is the STOCK.
	var onHand int64
	if err := d.Pool.QueryRow(context.Background(), `SELECT b.on_hand
		FROM inventory_balances b JOIN product_variants v ON v.id = b.variant_id WHERE v.sku = 'IMP-A-41'`).Scan(&onHand); err != nil {
		t.Fatal(err)
	}
	if onHand != 0 {
		t.Errorf("the import left on_hand = %d; stock must arrive through an adjustment that writes an event", onHand)
	}
	var events int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*)
		FROM sync_events e JOIN product_variants v ON v.id = e.variant_id WHERE v.sku = 'IMP-A-41'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Errorf("the import wrote %d sync events; a catalogue row is not a stock change", events)
	}
}

func TestImportAttachesAColourwayToAnExistingProduct(t *testing.T) {
	d, service := importFixture(t)
	if _, err := service.Import(context.Background(),
		strings.NewReader(header+"IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,BLACK,41,VND\n"), false, 1000, "import-attach-first"); err != nil {
		t.Fatal(err)
	}
	result, err := service.Import(context.Background(),
		strings.NewReader(header+"IMP-A,IMP-A-42,Imported Shoe,FOOTWEAR,N,BLACK,42,VND\n"), false, 1000, "import-attach-second")
	if err != nil {
		t.Fatal(err)
	}
	if result.Created != 0 || result.Attached != 1 {
		t.Fatalf("result = %+v, want one attached and none created", result)
	}
	var productCount int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM products WHERE master_sku = 'IMP-A'`).Scan(&productCount); err != nil {
		t.Fatal(err)
	}
	if productCount != 1 {
		t.Errorf("the second run created a second product for the same master SKU; %d exist", productCount)
	}
}

func TestImportCountsARepeatedLineAsUnchanged(t *testing.T) {
	_, service := importFixture(t)
	file := header + "IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,BLACK,41,VND\n"
	if _, err := service.Import(context.Background(), strings.NewReader(file), false, 1000, "import-repeat-first"); err != nil {
		t.Fatal(err)
	}
	result, err := service.Import(context.Background(), strings.NewReader(file), false, 1000, "import-repeat-second")
	if err != nil {
		t.Fatal(err)
	}
	if result.Unchanged != 1 || result.Created != 0 || result.Attached != 0 {
		t.Fatalf("result = %+v, want one unchanged; re-running a file must be safe", result)
	}
}

func TestImportDryRunWritesNothing(t *testing.T) {
	d, service := importFixture(t)
	products := countRows(t, d, "products")
	result, err := service.Import(context.Background(),
		strings.NewReader(header+"IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,BLACK,41,VND\n"), true, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if result.DryRun != true || result.Created != 1 {
		t.Fatalf("result = %+v, want a dry run predicting one creation", result)
	}
	if result.BatchID == "" {
		t.Error("a dry run returned no batch id; the caller cannot quote it when reporting the failure")
	}
	if got := countRows(t, d, "products"); got != products {
		t.Errorf("the dry run wrote %d products", got-products)
	}
	if got := countRows(t, d, "product_import_audit"); got != 0 {
		t.Errorf("the dry run wrote %d audit rows", got)
	}
}

// The dry run resolves identity against the live catalogue, because "this master SKU already
// exists" is the most common rejection and reporting it without writing is the point.
func TestImportDryRunReportsAgainstTheLiveCatalogue(t *testing.T) {
	d, service := importFixture(t)
	if _, err := service.Import(context.Background(),
		strings.NewReader(header+"IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,BLACK,41,VND\n"), false, 1000, "import-live-first"); err != nil {
		t.Fatal(err)
	}
	result, err := service.Import(context.Background(),
		strings.NewReader(header+"IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,BLACK,41,VND\nIMP-B,IMP-B-41,Another,FOOTWEAR,N,BLACK,41,VND\n"), true, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if result.Unchanged != 1 || result.Created != 1 {
		t.Errorf("dry run = %+v, want one unchanged and one new", result)
	}
	_ = d
}

// One bad line rejects the whole file. That is the documented decision, and the reason matters:
// a catalogue import is a human artefact under review, so a half-applied file is a catalogue
// nobody can reproduce from the file that produced it.
func TestImportRejectsTheWholeFileOnOneBadLine(t *testing.T) {
	d, service := importFixture(t)
	products := countRows(t, d, "products")
	file := header +
		"IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,BLACK,41,VND\n" +
		"IMP-B,,Imported Bag,ACCESSORIES,N,TAN,OS,VND\n" +
		"IMP-C,IMP-C-41,Imported Belt,ACCESSORIES,N,BROWN,32,VND\n"

	_, err := service.Import(context.Background(), strings.NewReader(file), false, 1000, "import-bad-line")
	if err == nil {
		t.Fatal("a file with an empty SKU was accepted")
	}
	if !strings.Contains(err.Error(), "line 3") {
		t.Errorf("error %q does not name the offending line; the operator has to count rows to find it", err)
	}
	if got := countRows(t, d, "products"); got != products {
		t.Errorf("products went from %d to %d; a rejected file must leave nothing behind", products, got)
	}
}

func TestImportRejectsASkuThatBelongsToAnotherProduct(t *testing.T) {
	d, service := importFixture(t)
	// A brand new master SKU carrying a SKU that already belongs to somebody else. Creating a
	// second product around it would give one sellable code two products, and every order line
	// pointing at it would then be ambiguous.
	var takenSKU string
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT v.sku FROM product_variants v WHERE v.sku <> 'SHOE-001-BLK-41' LIMIT 1`).Scan(&takenSKU); err != nil {
		t.Fatal(err)
	}
	_, err := service.Import(context.Background(),
		strings.NewReader(header+"IMP-B,"+takenSKU+",Conflicting,FOOTWEAR,N,BLACK,41,VND\n"), false, 1000, "import-conflict")
	if err == nil {
		t.Fatalf("SKU %s already belongs to another product and was accepted anyway", takenSKU)
	}
	if !strings.Contains(err.Error(), "another product") {
		t.Errorf("error = %q, want it to explain the conflict", err)
	}
	// And the rejected file left nothing behind: no orphan product from the new master SKU.
	var orphans int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM products WHERE master_sku = 'IMP-B'`).Scan(&orphans); err != nil {
		t.Fatal(err)
	}
	if orphans != 0 {
		t.Errorf("a rejected import created %d products; the file is all-or-nothing", orphans)
	}
	_ = d
}

func TestImportDryRunChecksTakenSKUForANewMaster(t *testing.T) {
	d, service := importFixture(t)
	var takenSKU string
	if err := d.Pool.QueryRow(context.Background(), `SELECT sku FROM product_variants LIMIT 1`).Scan(&takenSKU); err != nil {
		t.Fatal(err)
	}
	result, err := service.Import(context.Background(),
		strings.NewReader(header+"NEW-MASTER,"+takenSKU+",Conflicting,FOOTWEAR,N,BLACK,50,VND\n"), true, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rejected != 1 || len(result.Problems) != 1 || !strings.Contains(result.Problems[0].Message, "another product") {
		t.Fatalf("dry run accepted a taken SKU under a new master: %+v", result)
	}
}

func TestImportCommitReplaysWithoutDuplicateAudit(t *testing.T) {
	d, service := importFixture(t)
	file := header + "IDEMP-IMP,IDEMP-IMP-41,Imported,FOOTWEAR,N,BLACK,41,VND\n"
	first, err := service.Import(context.Background(), strings.NewReader(file), false, 1000, "import-idempotent")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := service.Import(context.Background(), strings.NewReader(file), false, 1000, "import-idempotent")
	if err != nil {
		t.Fatal(err)
	}
	if replay.BatchID != first.BatchID || replay.Created != first.Created {
		t.Fatalf("replay = %+v, want %+v", replay, first)
	}
	var audits int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_import_audit WHERE import_batch_id=$1::uuid`, first.BatchID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("retry produced %d audit rows, want 1", audits)
	}
	changed := file + "\n"
	if _, err := service.Import(context.Background(), strings.NewReader(changed), false, 1000, "import-idempotent"); err != ErrIdempotencyConflict {
		t.Fatalf("same key with different exact bytes = %v, want ErrIdempotencyConflict", err)
	}
}

func TestImportRefusesAMissingHeaderAndARepeatedSku(t *testing.T) {
	_, service := importFixture(t)
	if _, err := service.Import(context.Background(), strings.NewReader("a,b\n1,2\n"), false, 1000, "import-header"); err == nil {
		t.Error("a file with no required header was accepted")
	}
	dup := header + "IMP-A,IMP-A-41,One,FOOTWEAR,N,BLACK,41,VND\nIMP-A,IMP-A-41,Two,FOOTWEAR,N,BLACK,41,VND\n"
	if _, err := service.Import(context.Background(), strings.NewReader(dup), false, 1000, "import-dup"); err == nil {
		t.Error("a file repeating a SKU was accepted")
	}
	duplicateAttributes := header + "IMP-A,IMP-A-41,One,FOOTWEAR,N,BLACK,41,VND\nIMP-A,IMP-A-OTHER,Two,FOOTWEAR,N,BLACK,41,VND\n"
	if _, err := service.Import(context.Background(), strings.NewReader(duplicateAttributes), false, 1000, "import-dup-attributes"); err == nil {
		t.Error("a file repeating master_sku, color and size was accepted")
	}
}

func TestImportStopsAtMaxRowsAndSkipsBlankLines(t *testing.T) {
	_, service := importFixture(t)
	rows := header + "IMP-A,IMP-A-41,One,FOOTWEAR,N,BLACK,41,VND\n\nIMP-B,IMP-B-41,Two,FOOTWEAR,N,BLACK,41,VND\n"
	result, err := service.Import(context.Background(), strings.NewReader(rows), true, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if result.Created != 2 {
		t.Errorf("created = %d, want 2; a spreadsheet's trailing blank line must not fail the file", result.Created)
	}
	tooMany := header + "IMP-A,IMP-A-41,One,FOOTWEAR,N,BLACK,41,VND\nIMP-B,IMP-B-41,Two,FOOTWEAR,N,BLACK,41,VND\n"
	if _, err := service.Import(context.Background(), strings.NewReader(tooMany), false, 1, "import-max"); err == nil {
		t.Error("a file past max_rows was accepted")
	}
}

func TestImportHandlerDefaultsToADryRun(t *testing.T) {
	_, service := importFixture(t)
	handler := Handler{Writer: service}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/products/import", strings.NewReader(header+"IMP-A,IMP-A-41,One,FOOTWEAR,N,BLACK,41,VND\n"))
	r.Header.Set("Content-Type", "text/csv")
	handler.Import(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"dry_run":true`) {
		t.Errorf("the default was not a dry run: %s", rec.Body.String())
	}
}

func TestImportHandlerRefusesWithoutAWriter(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler{}.Import(rec, httptest.NewRequest(http.MethodPost, "/api/v1/products/import", strings.NewReader(header)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 rather than a panic from a nil writer", rec.Code)
	}
}

func TestImportHandlerRejectsABadDryRunFlag(t *testing.T) {
	_, service := importFixture(t)
	handler := Handler{Writer: service}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/products/import?dry_run=perhaps", strings.NewReader(header))
	r.Header.Set("Content-Type", "text/csv")
	handler.Import(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestImportHandlerRequiresCSVAndHardLimitsChunkedBodies(t *testing.T) {
	_, service := importFixture(t)
	handler := Handler{Writer: service}

	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/products/import", strings.NewReader(header))
	handler.Import(rec, r)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("missing CSV content type status=%d, want 415", rec.Code)
	}

	rec = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodPost, "/api/v1/products/import?dry_run=false", strings.NewReader(header))
	r.Header.Set("Content-Type", "text/csv")
	handler.Import(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("commit without Idempotency-Key status=%d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodPost, "/api/v1/products/import", strings.NewReader(strings.Repeat("x", (5<<20)+1)))
	r.ContentLength = -1
	r.Header.Set("Content-Type", "text/csv; charset=utf-8")
	handler.Import(rec, r)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked oversized body status=%d, want 413", rec.Code)
	}
}

// A dry run that disagrees with its own commit is worse than no dry run: the operator reviews
// numbers that will not be what they get. The disagreement this catches is the obvious one —
// line 2 of a file whose line 1 creates the product, where the dry run reads the live
// catalogue and the write it is predicting has not happened.
func TestImportDryRunAgreesWithItsOwnCommit(t *testing.T) {
	d, service := importFixture(t)
	file := header +
		"IMP-A,IMP-A-41,Imported Shoe,FOOTWEAR,N,BLACK,41,VND\n" +
		"IMP-A,IMP-A-42,Imported Shoe,FOOTWEAR,N,BLACK,42,VND\n"

	preview, err := service.Import(context.Background(), strings.NewReader(file), true, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Created != 1 || preview.Attached != 1 {
		t.Fatalf("dry run = %+v, want one created and one attached; two lines of one product are not two products", preview)
	}
	products := countRows(t, d, "products")

	committed, err := service.Import(context.Background(), strings.NewReader(file), false, 1000, "import-dry-commit")
	if err != nil {
		t.Fatal(err)
	}
	if committed.Created != preview.Created || committed.Attached != preview.Attached {
		t.Errorf("commit = %+v but the dry run promised %+v", committed, preview)
	}
	if got := countRows(t, d, "products"); got != products+1 {
		t.Errorf("the commit created %d products, want 1", got-products)
	}
}
