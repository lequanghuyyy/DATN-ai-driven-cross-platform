package orders

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cart(reference string, lines ...Line) CreateRequest {
	return CreateRequest{Reference: reference, Lines: lines}
}

// TestDuplicateSkusAreMergedIntoOneHold is the anti-oversell rule expressed on the request.
// Two lines for the same SKU must not each pass the ATS check against the same stock: with
// 1 unit on hand, "1 black 41" + "1 black 41" must be refused, not sold twice.
func TestDuplicateSkusAreMergedIntoOneHold(t *testing.T) {
	got, err := cart("DUPE", Line{SKU: "SHOE-001-BLK-41", Quantity: 1}, Line{SKU: "SHOE-001-BLK-41", Quantity: 2}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 1 {
		t.Fatalf("duplicate SKU stayed as %d lines: %+v", len(got.Lines), got.Lines)
	}
	if got.Lines[0].Quantity != 3 {
		t.Fatalf("quantities were not summed: %+v", got.Lines[0])
	}
	// Three lines in three orders of appearance still merge to one, and the first
	// occurrence fixes the position — the merge must not reorder the cart.
	multi, err := cart("MULTI",
		Line{SKU: "AAA-01", Quantity: 1},
		Line{SKU: "BBB-01", Quantity: 1},
		Line{SKU: "AAA-01", Quantity: 1},
		Line{SKU: "CCC-01", Quantity: 1},
	).normalized()
	if err != nil {
		t.Fatal(err)
	}
	var skus []string
	for _, l := range multi.Lines {
		skus = append(skus, l.SKU)
	}
	if strings.Join(skus, ",") != "AAA-01,BBB-01,CCC-01" {
		t.Fatalf("merge reordered or lost lines: %v", skus)
	}
	for _, l := range multi.Lines {
		if l.SKU == "AAA-01" && l.Quantity != 2 {
			t.Fatalf("AAA-01 quantity %d, want 2", l.Quantity)
		}
	}
}

// TestQuantityCeilingIsCheckedOnTheSumNotOnEachLine stops a client splitting one huge
// quantity across 50 lines to slip past the per-line limit: the aggregate is what becomes
// a reservations.quantity integer column, and int32 cannot hold it.
func TestQuantityCeilingIsCheckedOnTheSumNotOnEachLine(t *testing.T) {
	const ceiling = 1<<31 - 1
	// One line under the ceiling is fine on its own.
	if _, err := cart("BIG", Line{SKU: "SHOE-001-BLK-41", Quantity: ceiling}).normalized(); err != nil {
		t.Fatalf("a single legal quantity was refused: %v", err)
	}
	// Two lines that each pass but sum past the ceiling must be refused.
	split := []Line{
		{SKU: "SHOE-001-BLK-41", Quantity: ceiling},
		{SKU: "SHOE-001-WHT-41", Quantity: 1},
	}
	if _, err := cart("OVERFLOW", split...).normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("an over-ceiling aggregate was accepted, got %v", err)
	}
	// The same trick with one SKU repeated: merging is what makes the sum visible.
	repeated := []Line{{SKU: "SHOE-001-BLK-41", Quantity: ceiling}, {SKU: "SHOE-001-BLK-41", Quantity: 1}}
	if _, err := cart("OVERFLOW2", repeated...).normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("an over-ceiling merged aggregate was accepted, got %v", err)
	}
}

func TestRequestValidationRejectsUnusableCarts(t *testing.T) {
	cases := []struct {
		name  string
		input CreateRequest
	}{
		{"no reference", cart("", Line{SKU: "SHOE-001-BLK-41", Quantity: 1})},
		{"reference with space", cart("ORD 1", Line{SKU: "SHOE-001-BLK-41", Quantity: 1})},
		{"reference too long", cart(strings.Repeat("A", 65), Line{SKU: "SHOE-001-BLK-41", Quantity: 1})},
		{"no lines", cart("EMPTY")},
		{"zero quantity", cart("ZERO", Line{SKU: "SHOE-001-BLK-41", Quantity: 0})},
		{"negative quantity", cart("NEG", Line{SKU: "SHOE-001-BLK-41", Quantity: -1})},
		{"empty SKU", cart("NOSKU", Line{SKU: "", Quantity: 1})},
		{"lowercase SKU", cart("LOWER", Line{SKU: "shoe-001-blk-41", Quantity: 1})},
		{"SKU with space", cart("SPACE", Line{SKU: "SHOE 001", Quantity: 1})},
		{"SKU too long", cart("LONG", Line{SKU: strings.Repeat("A", 65), Quantity: 1})},
		{"bad channel", CreateRequest{Reference: "X", ChannelCode: "POS Shop!", Lines: []Line{{SKU: "A-01", Quantity: 1}}}},
		{"too many lines", cart("MANY", manyLines(maxLines+1)...)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := c.input.normalized(); !errors.Is(err, ErrValidation) {
				t.Fatalf("accepted an invalid cart, got %v", err)
			}
		})
	}
	// Exactly at the ceiling is legal: maxLines is a blast-radius limit, not an off-by-one.
	if _, err := cart("MAX", manyLines(maxLines)...).normalized(); err != nil {
		t.Fatalf("refused a cart of exactly %d lines: %v", maxLines, err)
	}
}

func TestPOSDiscountAndPaymentInputValidation(t *testing.T) {
	base := cart("POS-DISCOUNT", Line{SKU: "SHOE-001-BLK-41", Quantity: 1})
	base.DiscountMinor = 100
	if _, err := base.normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("discount without audit reason err=%v", err)
	}
	base.DiscountReason = "Manager approved markdown"
	base.PaymentMethod = "cash"
	base.CashReceivedMinor = 500
	if got, err := base.normalized(); err != nil || got.DiscountMinor != 100 {
		t.Fatalf("valid discounted POS request got=%+v err=%v", got, err)
	}
	base.PaymentMethod = "gateway"
	if _, err := base.normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown payment method err=%v", err)
	}
	base.PaymentMethod = "cash"
	base.ChannelCode = "shopify"
	if _, err := base.normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("marketplace discount/payment detail err=%v", err)
	}
}

func manyLines(n int) []Line {
	lines := make([]Line, 0, n)
	for i := range n {
		// Distinct SKUs: duplicates would merge and defeat the point of the count.
		lines = append(lines, Line{SKU: skuForIndex(i), Quantity: 1})
	}
	return lines
}

func skuForIndex(i int) string {
	// "S0000-01" .. "S0049-01": uppercase, digits and dashes only, inside the 64-char cap.
	return "S" + pad(i) + "-01"
}

// pad renders i as exactly four digits. The SKU must stay inside the column's length cap,
// so a wider number would produce a value the database rejects rather than a longer test.
func pad(i int) string {
	out := []byte("0000")
	for pos := 3; pos >= 0 && i > 0; pos-- {
		out[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(out)
}

func TestDefaultChannelIsPOS(t *testing.T) {
	got, err := cart("CH", Line{SKU: "SHOE-001-BLK-41", Quantity: 1}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	if got.ChannelCode != "pos" {
		t.Fatalf("default channel is %q, want pos", got.ChannelCode)
	}
	// An explicit channel survives.
	got, err = CreateRequest{Reference: "CH", ChannelCode: "shopee",
		Lines: []Line{{SKU: "SHOE-001-BLK-41", Quantity: 1}}}.normalized()
	if err != nil {
		t.Fatal(err)
	}
	if got.ChannelCode != "shopee" {
		t.Fatalf("explicit channel became %q", got.ChannelCode)
	}
}

// TestFreeTextIsTrimmedAndCapped matters because "" and a blank string are different
// facts: "" means "not supplied" and is stored as NULL, while "   " would otherwise be
// stored as a customer name that reads like real data.
func TestFreeTextIsTrimmedAndCapped(t *testing.T) {
	got, err := CreateRequest{Reference: "T", CustomerName: "  Ada  ", CustomerPhone: "\t0900 123 456\n",
		Lines: []Line{{SKU: "SHOE-001-BLK-41", Quantity: 1}}}.normalized()
	if err != nil {
		t.Fatal(err)
	}
	if got.CustomerName != "Ada" {
		t.Fatalf("name %q was not trimmed", got.CustomerName)
	}
	if got.CustomerPhone != "0900 123 456" {
		t.Fatalf("phone %q was not trimmed", got.CustomerPhone)
	}
	// A whitespace-only value collapses to "" so the caller stores NULL.
	got, err = CreateRequest{Reference: "T", CustomerName: "   ",
		Lines: []Line{{SKU: "SHOE-001-BLK-41", Quantity: 1}}}.normalized()
	if err != nil {
		t.Fatal(err)
	}
	if got.CustomerName != "" {
		t.Fatalf("blank name stayed %q", got.CustomerName)
	}
	// Over the column width: capped, not rejected, and the cut is trimmed so it does not
	// end in a dangling space.
	long := text("  "+strings.Repeat("x", 300)+"  ", 8)
	if long != "xxxxxxxx" {
		t.Fatalf("text() returned %q", long)
	}
	if text("  ", 8) != "" {
		t.Fatal("text() kept a whitespace-only value")
	}
}

func TestNilUUIDIsNotAValidIdentifier(t *testing.T) {
	// The nil UUID is what reservations.order_id explicitly CHECKs against, so it must
	// never be accepted as an order id here either.
	if validUUID("00000000-0000-0000-0000-000000000000") {
		t.Fatal("the nil uuid was accepted")
	}
	if !validUUID("10000000-0000-4000-8000-000000000001") {
		t.Fatal("a real uuid was refused")
	}
	if validUUID("not-a-uuid") || validUUID("") {
		t.Fatal("malformed input was accepted")
	}
}

func TestTransitionRequestRejectsWhatItCannotExplain(t *testing.T) {
	cases := []struct {
		name  string
		input TransitionRequest
		want  error
	}{
		{"cancelled without a reason", TransitionRequest{Status: "cancelled"}, ErrValidation},
		{"cancelled with a whitespace reason", TransitionRequest{Status: "cancelled", Reason: "   "}, ErrValidation},
		{"unknown status", TransitionRequest{Status: "returned"}, ErrValidation},
		{"empty status", TransitionRequest{}, ErrValidation},
		{"placed is where an order starts, not a target", TransitionRequest{Status: "placed"}, ErrValidation},
	}
	for _, c := range cases {
		if _, err := c.input.normalized(); !errors.Is(err, c.want) {
			t.Fatalf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

// A fulfilment step carries no reason. Keeping one would put it in the idempotency
// fingerprint, so a client that re-sent the same key with a stray comment would get a
// conflict on an operation that had already succeeded.
func TestFulfilmentStepDropsTheReasonItDoesNotNeed(t *testing.T) {
	got, err := TransitionRequest{Status: "packed", Reason: "packed by Mai"}.normalized()
	if err != nil {
		t.Fatal(err)
	}
	if got.Reason != "" {
		t.Fatalf("a fulfilment step kept a reason: %q", got.Reason)
	}
	cancel, err := TransitionRequest{Status: "cancelled", Reason: "  customer changed their mind  "}.normalized()
	if err != nil {
		t.Fatal(err)
	}
	if cancel.Reason != "customer changed their mind" {
		t.Fatalf("reason was not trimmed: %q", cancel.Reason)
	}
}

// TestSQLTransitionGuardMatchesTheGoTable is the one test that makes the duplicated edge
// list safe to keep. TransitionOrderStatus spells out the same legal moves in its WHERE
// clause, because that is what enforces them under concurrency — but a table in Go and a
// table in SQL can drift, and the drift is invisible until production rejects a transition
// the UI offers. If the two ever disagree, this fails.
func TestSQLTransitionGuardMatchesTheGoTable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "db", "queries", "orders.sql"))
	if err != nil {
		t.Fatal(err)
	}
	guard := string(raw)
	for from, allowed := range orderTransitions {
		for to := range allowed {
			edge := fmt.Sprintf("('%s','%s')", from, to)
			if !strings.Contains(guard, edge) {
				t.Errorf("SQL guard is missing the legal edge %s that the Go table allows", edge)
			}
		}
	}
	// The reverse direction matters just as much: an edge in SQL that Go does not know
	// about would let a caller past the 400 and into a 409.
	for _, edge := range []string{"('delivered','cancelled')", "('shipped','cancelled')", "('cancelled','placed')", "('delivered','shipped')"} {
		if strings.Contains(guard, edge) {
			t.Errorf("SQL guard allows %s but the Go table does not", edge)
		}
	}
}

// A cancelled order's units come back, a delivered one's do not. That difference is the
// whole reason cancel exists, so it is pinned here in the cheapest possible place.
func TestOnlyUnshipedOrdersCanBeCancelled(t *testing.T) {
	cancellable := []string{"placed", "confirmed", "packed"}
	for _, from := range cancellable {
		if _, ok := transitionFulfillment(from, "cancelled"); !ok {
			t.Errorf("an order at %q should be cancellable", from)
		}
	}
	for _, from := range []string{"shipped", "delivered", "cancelled"} {
		if _, ok := transitionFulfillment(from, "cancelled"); ok {
			t.Errorf("an order at %q must not be cancellable: the goods are not in the shop", from)
		}
	}
	if next, ok := transitionFulfillment("delivered", "cancelled"); ok {
		t.Errorf("a delivered order was cancellable, fulfilment would become %q", next)
	}
}
