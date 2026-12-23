package experiment

import (
	"fmt"
	"slices"
	"testing"
)

func TestRQ1Schedule(t *testing.T) {
	rows := make([]hmRow, 10000)
	for i := range rows {
		rows[i] = hmRow{id: fmt.Sprintf("%08d", len(rows)-i), hist: [2]int{i + 1, 10}}
	}
	for _, c := range rqCases {
		plans := rqSchedules(c, rows)
		k := min(100, c.Limit/c.Channels)
		slots := rqOpen + c.Lag - 1
		for _, p := range plans {
			count := make([]int, slots)
			for _, visits := range p.visits {
				for j, tick := range visits {
					if j > 0 && tick <= visits[j-1] {
						t.Fatal("duplicate or unordered visit")
					}
					count[tick]++
				}
			}
			for _, v := range count {
				if v != k {
					t.Fatalf("%s %s expected %d, got %d", c.Name, p.name, k, v)
				}
			}
			if p.reads != slots*k*c.Channels {
				t.Fatal("read budget")
			}
		}
		if plans[0].firstHour != k || len(plans[0].visits[c.SKUs-1]) != slots || plans[1].firstFull != (c.SKUs+k-1)/k {
			t.Fatal(c.Name)
		}
	}
}
func TestRQ1Boundary(t *testing.T) {
	p := rqPlan{visits: [][]int{{2, 7, 13}}}
	var got []int
	for _, start := range []int{2, 3, 8, 14} {
		got = append(got, p.detect(0, start, 5))
	}
	if !slices.Equal(got, []int{1, 5, 0, 0}) {
		t.Fatalf("delay: %v", got)
	}
	st := channelStock{published: 2}
	if !st.take(2).accepted || st.take(1).accepted || st.available() != 0 {
		t.Fatal("channel should reject after sell-out")
	}
}
func TestRQ1Split(t *testing.T) {
	r := hmRow{id: "5432", hist: [2]int{56, 56}}
	r.orders[0] = [2]int{40, 41}
	for seed := 201; seed < 207; seed++ {
		a, b := rqReplay(r, 2, 0, seed), rqReplay(r, 4, 0, seed)
		if a != rqReplay(r, 2, 0, seed) || b != rqReplay(r, 4, 0, seed) || a.requests != 81 || b.requests != 81 || a.accepted != 2 || b.accepted != 4 {
			t.Fatal(a, b)
		}
		for i := 0; i < 2; i++ {
			if a.exhausted[i] != min(b.exhausted[i], b.exhausted[i+2]) {
				t.Fatal("request time changed")
			}
		}
	}
}
