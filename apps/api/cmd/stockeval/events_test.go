package main

import "testing"

func TestStockModeInstantShared(t *testing.T) {
	o := []event{{at: 0, c: 1}, {at: 0, c: 0}}
	for _, delay := range []float64{0, 30} {
		_, r := play(1, action{visible: pair{1, 1}}, [2]float64{.5, .5}, o, environment{half: delay / 2, down: -1}, nil)
		if r[delivered] != 1 || r[over] != int64(delay/30) {
			t.Fatal(r)
		}
	}
}

func TestStockModeLastUnit(t *testing.T) {
	a := action{split: true, transfer: true, visible: pair{1, 1}}
	w := [2]float64{.5, .5}
	for _, tc := range []struct {
		name            string
		lose            bool
		orders          []event
		want            pair
		transfers, wait int64
	}{
		{"unit after confirmation", false, []event{{at: 0}, {at: 25}, {at: 60}}, pair{2, 0}, 1, 1},
		{"no confirmation", true, []event{{at: 0}, {at: 65}}, pair{1, 0}, 0, 1},
		{"simultaneous sellouts", false, []event{{at: 0}, {at: 0, c: 1}, {at: 70}}, pair{1, 1}, 0, 0},
		{"source sells before debit", false, []event{{at: 0}, {at: 27, c: 1}, {at: 61}}, pair{1, 1}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, r := play(2, a, w, tc.orders, environment{half: 15, down: -1, loseAck: tc.lose}, nil)
			if got != tc.want || r[moves] != tc.transfers || r[units] != tc.transfers || r[waiting] != tc.wait || r[over] != 0 || r[waitMS] != 60000*tc.transfers {
				t.Fatal(got, r)
			}
		})
	}
}
