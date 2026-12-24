package main

import (
	"math"
	"math/rand"
	"sort"
)

// Two-channel specialization of ai02/may_ai02.py day_engine. Timestamps
// are seconds. Each policy only observes its own successful deliveries.
const (
	request = iota
	delivered
	over
	blocked
	empty
	writes
	moves
	units
	waitMS
	waiting
	splitDays
	changes
	eligible
	flipped
	zeroReserve
	stocked
	receipts
	closing
	missing
	fields
)

type counts [fields]int64
type action struct {
	split, transfer, eligible, flip bool
	visible                         pair
}
type event struct {
	at         float64
	kind, c, n int
}

const (
	ingest = iota
	delta
	debit
	confirm
)

type environment struct {
	half       float64
	down       int
	start, end float64
	// Used to test the absence of a confirmation, never enabled in the grid.
	loseAck bool
}

func (e environment) arrive(t float64, c int) float64 {
	t += e.half
	if e.down == c && t >= e.start && t < e.end {
		return e.end
	}
	return t
}

// Stable queue, usually only one outstanding message per SKU.
type queue []event

func (q *queue) push(x event) {
	a := append(*q, x)
	i := len(a) - 1
	for i > 0 && a[i-1].at > x.at {
		a[i] = a[i-1]
		i--
	}
	a[i] = x
	*q = a
}

func play(stock int, a action, w [2]float64, orders []event, e environment, buf queue) (pair, counts) {
	var sold pair
	var r counts
	r[request] = int64(len(orders))
	visible, known, central := a.visible, a.visible, stock
	pending := buf[:0]
	var want [2]bool
	var busy bool
	var src, dst, reserved, attempts int
	var started, creditAt float64
	credited := -1
	var lastSale [2]float64
	for len(orders) > 0 || len(pending) > 0 {
		if len(pending) == 0 || len(orders) > 0 && orders[0].at < pending[0].at {
			o := orders[0]
			orders = orders[1:]
			c := o.c
			if visible[c] <= 0 {
				if stock > 0 {
					r[blocked]++
					if busy && dst == c || credited == c && o.at < creditAt {
						r[waiting]++
					}
				} else {
					r[empty]++
				}
				continue
			}
			visible[c]--
			if stock > 0 {
				stock--
				sold[c]++
				r[delivered]++
			} else {
				r[over]++
			}
			if !a.split || a.transfer {
				pending.push(event{e.arrive(o.at, c), ingest, c, int(math.Round(o.at * 1000))})
			}
			continue
		}
		m := pending[0]
		pending = pending[1:]
		c := m.c
		switch m.kind {
		case delta:
			visible[c] += m.n
			continue
		case ingest:
			if central == 0 {
				continue
			}
			central--
			if !a.split {
				pending.push(event{e.arrive(m.at, 1-c), delta, 1 - c, -1})
				r[writes]++
				continue
			}
			known[c]--
			// A sale can still arrive while the source debit is unconfirmed.
			if known[c] <= 0 {
				want[c] = true
				lastSale[c] = float64(m.n) / 1000
			}
		case debit:
			taken := min(visible[c], m.n)
			visible[c] -= taken
			if !e.loseAck {
				pending.push(event{m.at + e.half, confirm, c, taken})
			}
			continue
		case confirm:
			known[src] += reserved - m.n
			known[dst] += m.n
			if m.n > 0 {
				at := e.arrive(m.at, dst)
				creditAt, credited = at, dst
				pending.push(event{at, delta, dst, m.n})
				r[writes]++
				r[moves]++
				r[units] += int64(m.n)
				r[waitMS] += int64(math.Round(1000 * (at - started)))
				want[dst] = false
			}
			busy = false
		}
		if !busy && attempts < 8*(int(r[request])+8) {
			for d := range want {
				if !want[d] || known[d] > 0 || known[1-d] <= 0 {
					continue
				}
				src, dst = 1-d, d
				started = lastSale[dst]
				reserved = min(known[src], max(1, int(math.Round(float64(known[src])*w[dst]/(w[0]+w[1])))))
				known[src] -= reserved
				busy = true
				attempts++
				pending.push(event{e.arrive(m.at, src), debit, src, reserved})
				r[writes]++
				break
			}
		}
	}
	if r[request] != r[delivered]+r[over]+r[blocked]+r[empty] || stock < 0 ||
		a.split && (r[over] > 0 || (!e.loseAck && visible[0]+visible[1] != stock)) ||
		(!a.split || a.transfer) && central != stock {
		panic("event conservation")
	}
	r[closing] = int64(stock)
	return sold, r
}

type tape struct {
	uniform, burst []event
	start          float64
	down           int
	supply         float64
}

func makeTape(rng *rand.Rand, p pair) tape {
	t := tape{supply: rng.Float64(), down: -1}
	if rng.Float64() < 0.2 {
		t.down = rng.Intn(2)
	}
	t.start = rng.Float64() * 21 * 3600
	for c, n := range p {
		for range n {
			o := event{at: rng.Float64() * 86400, c: c}
			t.uniform = append(t.uniform, o)
			if rng.Float64() < 0.6 {
				o.at = 0.83*86400 + rng.Float64()*3600
			}
			t.burst = append(t.burst, o)
		}
	}
	for _, events := range [][]event{t.uniform, t.burst} {
		if len(events) > 1 {
			sort.SliceStable(events, func(i, j int) bool { return events[i].at < events[j].at })
		}
	}
	return t
}
