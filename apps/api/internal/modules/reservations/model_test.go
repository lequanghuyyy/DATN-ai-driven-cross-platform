package reservations

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
)

const testOrder = "30000000-0000-4000-8000-000000000001"

func seconds(n int32) *int32 { return &n }
func validInput() ReserveRequest {
	return ReserveRequest{SKU: "SHOE-001-BLK-42", OrderID: testOrder, Quantity: 1}
}

func TestInputValidationBeforeStorage(t *testing.T) {
	cases := []struct {
		name   string
		change func(*ReserveRequest)
		want   error
	}{
		{"zero quantity", func(r *ReserveRequest) { r.Quantity = 0 }, ErrValidation},
		{"negative quantity", func(r *ReserveRequest) { r.Quantity = -1 }, ErrValidation},
		{"overflow quantity", func(r *ReserveRequest) { r.Quantity = math.MaxInt32 + 1 }, ErrValidation},
		{"bad order UUID", func(r *ReserveRequest) { r.OrderID = "invalid" }, ErrValidation},
		{"nil order UUID", func(r *ReserveRequest) { r.OrderID = "00000000-0000-0000-0000-000000000000" }, ErrValidation},
		{"invalid SKU", func(r *ReserveRequest) { r.SKU = "invalid" }, inventory.ErrInvalidSKU},
		{"TTL zero", func(r *ReserveRequest) { r.TTLSeconds = seconds(0) }, ErrValidation},
		{"TTL below minimum", func(r *ReserveRequest) { r.TTLSeconds = seconds(59) }, ErrValidation},
		{"TTL above maximum", func(r *ReserveRequest) { r.TTLSeconds = seconds(1801) }, ErrValidation},
	}
	s := NewService(nil)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := validInput()
			c.change(&r)
			_, err := s.Reserve(context.Background(), "key", r)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v want %v", err, c.want)
			}
		})
	}
	for _, key := range []string{"", "two keys", "a,b", strings.Repeat("k", 129)} {
		if _, err := s.Reserve(context.Background(), key, validInput()); !errors.Is(err, ErrValidation) {
			t.Fatal("invalid key accepted")
		}
	}
	for _, id := range []string{"", "invalid", "00000000-0000-0000-0000-000000000000"} {
		if _, err := s.Confirm(context.Background(), "key", ConfirmRequest{id}); !errors.Is(err, ErrValidation) {
			t.Fatal("invalid ID accepted")
		}
	}
}

func TestNormalizedCommandFingerprint(t *testing.T) {
	a := validInput()
	a.OrderID = "ABCDEF00-0000-4000-8000-000000000001"
	b := a
	b.OrderID = strings.ToLower(a.OrderID)
	b.TTLSeconds = seconds(900)
	a, err := a.normalized()
	if err != nil {
		t.Fatal(err)
	}
	b, err = b.normalized()
	if err != nil {
		t.Fatal(err)
	}
	ah, _ := fingerprint(a)
	bh, _ := fingerprint(b)
	if ah != bh {
		t.Fatal("default TTL/case changed command identity")
	}
	b.Quantity++
	bh, _ = fingerprint(b)
	if ah == bh {
		t.Fatal("different payload has same fingerprint")
	}
	for _, ttl := range []int32{60, 1800} {
		r := validInput()
		r.TTLSeconds = seconds(ttl)
		if _, err := r.normalized(); err != nil {
			t.Fatal(err)
		}
	}
}
