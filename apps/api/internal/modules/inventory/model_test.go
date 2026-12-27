package inventory

import (
	"math"
	"strings"
	"testing"
)

func TestCanonicalSKU(t *testing.T) {
	for _, v := range []string{"SHOE-001-BLK-42", "A", "A_1.2", strings.Repeat("A", 64)} {
		if ValidateSKU(v) != nil {
			t.Errorf("valid SKU rejected: %s", v)
		}
	}
	for _, v := range []string{"", "shoe-001", " A", "A ", "-A", "A/B", "A?B", "A' OR 1=1--", strings.Repeat("A", 65)} {
		if ValidateSKU(v) == nil {
			t.Errorf("invalid SKU accepted: %q", v)
		}
	}
}

func TestBalance(t *testing.T) {
	cases := []struct {
		name string
		b    Balance
		want int64
		bad  bool
	}{
		{"empty", Balance{0, 0, 0}, 0, false},
		{"nonzero counters", Balance{10, 2, 1}, 7, false},
		{"all reserved", Balance{1, 1, 0}, 0, false},
		{"all buffered", Balance{5, 0, 5}, 0, false},
		{"negative physical", Balance{-1, 0, 0}, 0, true},
		{"negative reserved", Balance{1, -1, 0}, 0, true},
		{"negative buffer", Balance{1, 0, -1}, 0, true},
		{"overreserved", Balance{1, 2, 0}, 0, true},
		{"overbudget", Balance{10, 9, 2}, 0, true},
		{"addition overflow", Balance{math.MaxInt64, math.MaxInt64, 1}, 0, true},
		{"large valid", Balance{math.MaxInt64, 0, 0}, math.MaxInt64, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.b.AvailableToSell()
			if (err != nil) != c.bad || got != c.want {
				t.Fatalf("got %d, %v; want %d bad=%v", got, err, c.want, c.bad)
			}
		})
	}
}

// Executable specification examples, not implementation of reservation writes.
func TestDocumentedLifecycleBalances(t *testing.T) {
	states := []struct {
		step string
		b    Balance
		ats  int64
	}{
		{"start", Balance{10, 0, 1}, 9},
		{"after reserve 2", Balance{10, 2, 1}, 7},
		{"after confirm held 2", Balance{8, 0, 1}, 7},
		{"after release held 2 from original reservation", Balance{10, 0, 1}, 9},
		{"fully reserved before confirm", Balance{1, 1, 0}, 0},
		{"fully reserved after confirm", Balance{0, 0, 0}, 0},
	}
	for _, s := range states {
		t.Run(s.step, func(t *testing.T) {
			got, err := s.b.AvailableToSell()
			if err != nil || got != s.ats {
				t.Fatalf("%d %v", got, err)
			}
		})
	}
}
