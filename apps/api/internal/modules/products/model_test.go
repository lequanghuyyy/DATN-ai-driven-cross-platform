package products

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// squash removes every run of whitespace so a SQL literal compares equal however it is
// laid out. Used only where a check is about which values appear, never about how.
func squash(s string) string { return whitespace.ReplaceAllString(s, "") }

var whitespace = regexp.MustCompile(`\s+`)

// TestSQLProductStatusGuardMatchesTheGoTable is the one test that makes the duplicated edge
// list safe to keep. WriteProductStatus spells the same legal moves in its WHERE clause,
// because that is what enforces them under concurrency — but a table in Go and a table in
// SQL can drift, and the drift is invisible until production rejects a transition the UI
// offers. If the two ever disagree, this fails.
func TestSQLProductStatusGuardMatchesTheGoTable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "db", "queries", "products.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// All whitespace is squeezed out before comparing. The literals here contain no spaces,
	// so removing whitespace cannot turn one edge into another — but it does mean this test
	// checks the EDGES rather than the formatting. A guard that matches except for a newline
	// after a comma is a passing guard; a test that fails on that would have taught its
	// readers to reformat SQL instead of to look for the bug.
	guard := squash(string(raw))
	for from, allowed := range productTransitions {
		for to := range allowed {
			edge := fmt.Sprintf("('%s','%s')", from, to)
			if !strings.Contains(guard, edge) {
				t.Errorf("SQL guard is missing the legal edge %s that the Go table allows", edge)
			}
		}
	}
	// The reverse direction matters just as much: an edge in SQL that Go does not know
	// about would let a caller past the 400 and into a 409, and — worse — an edge that
	// silently skips draft would let a deleted listing be republished by a typo.
	for _, edge := range []string{
		"('archived','active')", "('archived','draft')", "('draft','archived')",
		"('draft','out_of_stock')", "('out_of_stock','archived')", "('out_of_stock','draft')",
		"('active','draft')", "('active','active')", "('draft','draft')",
	} {
		if strings.Contains(guard, edge) {
			t.Errorf("SQL guard allows %s but the Go table does not", edge)
		}
	}
}

// targetStatus is only as trustworthy as the table above it, and the table is only checked
// for internal consistency by this test. Every legal move in the diagram must be accepted;
// every pair that is not in the diagram must be refused, INCLUDING a move to the status a
// product is already in.
func TestProductLifecycleRefusesEveryMoveItDoesNotDraw(t *testing.T) {
	all := []string{StatusDraft, StatusActive, StatusArchived, StatusOutOfStock}
	for _, from := range all {
		for _, to := range all {
			_, allowed := targetStatus(from, to)
			if want := productTransitions[from][to]; allowed != want {
				t.Errorf("targetStatus(%q, %q) = %v, the table says %v", from, to, allowed, want)
			}
			if from == to && allowed {
				t.Errorf("a product at %q must not be able to move to %q", from, to)
			}
		}
	}
	// An unknown from-status must be refused, not defaulted. defaulting would mean a
	// product whose status somehow is not one of the four moves freely, which is the exact
	// silent pass this table exists to prevent.
	if _, allowed := targetStatus("delisted", StatusActive); allowed {
		t.Error("an unknown status must not be able to move anywhere")
	}
}

// archived is terminal and draft is unreachable. Both are the reason the UI cannot offer
// "un-archive", so they are pinned here rather than left to a reader of the diagram.
func TestArchivedIsTerminalAndDraftIsUnreachable(t *testing.T) {
	for _, to := range []string{StatusDraft, StatusActive, StatusArchived, StatusOutOfStock} {
		if _, ok := targetStatus(StatusArchived, to); ok {
			t.Errorf("an archived product must not be able to move to %q", to)
		}
	}
	for _, from := range []string{StatusActive, StatusArchived, StatusOutOfStock} {
		if _, ok := targetStatus(from, StatusDraft); ok {
			t.Errorf("a product at %q must not be able to go back to draft", from)
		}
	}
}

func TestTransitionProductRequestRejectsAnythingOutsideTheCheck(t *testing.T) {
	cases := map[string]struct {
		input TransitionProductRequest
		valid bool
	}{
		"a bare status":           {TransitionProductRequest{Status: "active"}, true},
		"a padded status":         {TransitionProductRequest{Status: "  archived  "}, true},
		"an underscore status":    {TransitionProductRequest{Status: "out_of_stock"}, true},
		"an empty status":         {TransitionProductRequest{Status: ""}, false},
		"whitespace only":         {TransitionProductRequest{Status: "   "}, false},
		"a status for a table":    {TransitionProductRequest{Status: "sold_out"}, false},
		"a different casing":      {TransitionProductRequest{Status: "ACTIVE"}, false},
		"a status with a space":   {TransitionProductRequest{Status: "out of stock"}, false},
		"a SQL fragment":          {TransitionProductRequest{Status: "active' OR '1'='1"}, false},
		"a sentence":              {TransitionProductRequest{Status: "please archive this"}, false},
		"a null-looking literal":  {TransitionProductRequest{Status: "null"}, false},
		"a unicode lookalike":     {TransitionProductRequest{Status: "activе"}, false},
		"a leading comma":         {TransitionProductRequest{Status: ",active"}, false},
		"an embedded newline":     {TransitionProductRequest{Status: "active\narchived"}, false},
		"an id instead of status": {TransitionProductRequest{Status: "10000000-0000-4000-8000-000000000001"}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := tc.input.normalized()
			if tc.valid {
				if err != nil {
					t.Fatalf("expected the request to be accepted, got %v", err)
				}
				if strings.TrimSpace(tc.input.Status) != got.Status {
					t.Errorf("status was not trimmed: %q became %q", tc.input.Status, got.Status)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected %q to be refused, it was accepted as %q", tc.input.Status, got.Status)
			}
			if err != ErrValidation {
				t.Errorf("expected ErrValidation so the handler answers 400, got %v", err)
			}
		})
	}
}

// validUUID is the only thing standing between a caller's string and a UUID written into
// product_status_audit, so its boundary is worth pinning: the nil UUID matches the pattern
// and must still be refused, and an over-long or punctuated string must not slip through.
func TestNilUUIDIsNotAValidProductID(t *testing.T) {
	if validUUID("00000000-0000-0000-0000-000000000000") {
		t.Error("the nil UUID is what a cursor sentinel is made of; it must not be a product id")
	}
	for _, good := range []string{
		"10000000-0000-4000-8000-000000000001",
		"10000000-0000-4000-8000-00000000000A",
		"A1B2C3D4-E5F6-4A7B-8C9D-0E1F2A3B4C5D",
	} {
		if !validUUID(good) {
			t.Errorf("%q should be a valid product id", good)
		}
	}
	for _, bad := range []string{
		"",
		"not-a-uuid",
		"10000000-0000-4000-8000-00000000000",    // one char short
		"10000000-0000-4000-8000-0000000000011",  // one char long
		"10000000_0000_4000_8000_000000000001",   // wrong separators
		"10000000-0000-4000-8000-000000000001 ",  // trailing space
		" 10000000-0000-4000-8000-000000000001",  // leading space
		"10000000-0000-4000-8000-000000000001\n", // trailing newline
		"' OR '1'='1",
	} {
		if validUUID(bad) {
			t.Errorf("%q must not be a valid product id", bad)
		}
	}
}

// decodeDetail is the replay path's only defence against a stored response body it cannot
// honour. Each case below is a body this API could not have produced, and handing any of
// them to a caller as though it were our own output is the failure being tested.
func TestAStoredResponseThatCouldNotHaveBeenWrittenIsRefused(t *testing.T) {
	good := Detail{
		Product: Product{
			ID: "10000000-0000-4000-8000-000000000001", Name: "Running Shoe 001",
			Category: "FOOTWEAR", Currency: "VND", Status: StatusActive,
			Totals: Totals{VariantCount: 1, OnHand: 5, AvailableToSell: 5},
		},
		Variants: []Variant{{
			ID: "20000000-0000-4000-8000-000000000001", SKU: "SHOE-001-BLK-41",
			IsActive: true, OnHand: 5, AvailableToSell: 5,
		}},
	}
	encode := func(t *testing.T, mutate func(*Detail)) []byte {
		t.Helper()
		d := good
		d.Variants = append([]Variant(nil), good.Variants...)
		mutate(&d)
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	cases := map[string]func(*Detail){
		"a product id that is one hex digit short": func(d *Detail) { d.ID = "00000000-0000-4000-8000-00000000001" },
		"a product id that is not a UUID at all":   func(d *Detail) { d.ID = "not-a-uuid" },
		"the nil UUID as a product id":             func(d *Detail) { d.ID = "00000000-0000-0000-0000-000000000000" },
		"a status outside the database CHECK":      func(d *Detail) { d.Status = "delisted" },
		"an empty currency":                        func(d *Detail) { d.Currency = "" },
		"a null variants array":                    func(d *Detail) { d.Variants = nil },
		"an available figure that is not derived from the balance": func(d *Detail) {
			d.Variants[0].AvailableToSell = 4
		},
		"a variant whose available figure would be negative": func(d *Detail) {
			d.Variants[0].Reserved = 9
			d.Variants[0].AvailableToSell = 4
		},
	}
	if _, err := decodeDetail(mustEncode(t, good)); err != nil {
		t.Fatalf("the body this API actually writes was refused: %v", err)
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeDetail(encode(t, mutate)); err != ErrInconsistent {
				t.Errorf("expected ErrInconsistent so the caller is told to reconcile, got %v", err)
			}
		})
	}
	for _, raw := range [][]byte{nil, []byte(""), []byte("{"), []byte("[]"), []byte("null")} {
		if _, err := decodeDetail(raw); err != ErrInconsistent {
			t.Errorf("a body of %q was not refused with ErrInconsistent (got %v)", raw, err)
		}
	}
}

func mustEncode(t *testing.T, d Detail) []byte {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The guard's stock clause is the second reason WriteProductStatus can match no row, and it
// is the one a reader of the diagram would not predict: marking a product out_of_stock is
// refused while any variant still has sellable stock. That predicate must keep asking the
// same question the whole system asks — on_hand minus reserved minus safety_buffer.
func TestTheWithholdingCheckAsksTheSameQuestionAsAvailableToSell(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "db", "queries", "products.sql"))
	if err != nil {
		t.Fatal(err)
	}
	guard := string(raw)
	pattern := regexp.MustCompile(`b\.on_hand::bigint\s*-\s*b\.reserved::bigint\s*-\s*b\.safety_buffer::bigint\s*>\s*0`)
	if got := pattern.FindAllString(guard, -1); len(got) < 2 {
		t.Fatalf("expected WriteProductStatus and ProductWithheld to share the ATS predicate, found %d uses: %v", len(got), got)
	}
}

func TestVariantFingerprintPreservesPointersAndReason(t *testing.T) {
	color := "TAN"
	inactive := false
	base := UpdateVariantRequest{Color: &color, Reason: "first reason"}
	withFalse := base
	withFalse.IsActive = &inactive
	otherReason := base
	otherReason.Reason = "second reason"

	baseHash, err := fingerprint(base)
	if err != nil {
		t.Fatal(err)
	}
	falseHash, _ := fingerprint(withFalse)
	reasonHash, _ := fingerprint(otherReason)
	if baseHash == falseHash {
		t.Error("fingerprint collapsed a nil boolean pointer and an explicit false")
	}
	if baseHash == reasonHash {
		t.Error("fingerprint omitted reason")
	}
}

func TestVariantReasonOver500CharactersIsValidationError(t *testing.T) {
	color := "TAN"
	_, err := (UpdateVariantRequest{Color: &color, Reason: strings.Repeat("x", 501)}).normalized()
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("501-character reason = %v, want ErrValidation", err)
	}
}

func TestUpdateVariantPricePreservesOmittedNullAndZero(t *testing.T) {
	var omitted UpdateVariantRequest
	if err := json.Unmarshal([]byte(`{"color":"TAN"}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if omitted.PriceMinor.Set {
		t.Fatal("an omitted price was treated as an explicit clear")
	}

	var cleared UpdateVariantRequest
	if err := json.Unmarshal([]byte(`{"price_minor":null,"expected_product_version":7}`), &cleared); err != nil {
		t.Fatal(err)
	}
	if !cleared.PriceMinor.Set || cleared.PriceMinor.Value != nil {
		t.Fatalf("explicit null did not preserve clear intent: %+v", cleared.PriceMinor)
	}
	if _, err := cleared.normalized(); err != nil {
		t.Fatalf("explicit null with an expected revision = %v, want valid", err)
	}

	var zero UpdateVariantRequest
	if err := json.Unmarshal([]byte(`{"price_minor":0,"expected_product_version":7}`), &zero); err != nil {
		t.Fatal(err)
	}
	if !zero.PriceMinor.Set || zero.PriceMinor.Value == nil || *zero.PriceMinor.Value != 0 {
		t.Fatalf("zero price was not retained: %+v", zero.PriceMinor)
	}
	if _, err := zero.normalized(); err != nil {
		t.Fatalf("zero with an expected revision = %v, want valid", err)
	}

	var negative UpdateVariantRequest
	if err := json.Unmarshal([]byte(`{"price_minor":-1,"expected_product_version":7}`), &negative); err != nil {
		t.Fatal(err)
	}
	if _, err := negative.normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("negative price = %v, want validation error", err)
	}

	var noRevision UpdateVariantRequest
	if err := json.Unmarshal([]byte(`{"price_minor":1}`), &noRevision); err != nil {
		t.Fatal(err)
	}
	if _, err := noRevision.normalized(); !errors.Is(err, ErrValidation) {
		t.Fatalf("price without product revision = %v, want validation error", err)
	}
}
