package main

// Replay with the shop counter as a seller of the same stock, see docs/ai/stock-mode/counter/PROTOCOL.md.
// The two-channel replay in events.go stays as it was: its published results depend on it.

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ai"
)

// Sellers: the online listings first, the counter always last (seat 2).
const (
	seats = 3
	till  = seats - 1
)

const (
	cShared = iota // everyone always sells from one common stock
	cOld           // the app before this change: forecast and split for the listings only, over the whole stock
	cFixed         // a fixed reserve for the counter at every delivery, the rest as cOld
	cNew           // the counter is one more seller
	cSplit         // cNew without the rule: always split
	cArms
)

var counterNames = [cArms]string{"S0", "OLD", "FIX", "NEW", "S1"}

const (
	kRequest = iota
	kDelivered
	kOver
	kCounterRequest
	kCounterDelivered
	kSplitDays
	kFields
)

type trio [seats]int
type tally [kFields]int64
type past [28][seats]uint16

// plan is one morning's arrangement.
type plan struct {
	split    bool // each listing holds its own part
	own      bool // the counter holds its own part
	part     trio // parts of the listings when split
	quota    int  // the counter's part when own
	advised  bool // the mode the rule keeps for its tie-break next morning
	listings int
}

// apportion divides units the way a saved allocation policy does (syncing.QuotaPolicy.Allocate): largest remainder,
// ties to the earlier listing.
func apportion(units int, weight trio, n int) trio {
	var out trio
	total := 0
	for c := range n {
		total += weight[c]
	}
	if units <= 0 {
		return out
	}
	if total == 0 {
		return out
	}
	var rest [seats]int
	left := units
	for c := range n {
		out[c] = units * weight[c] / total
		rest[c] = units * weight[c] % total
		left -= out[c]
	}
	for ; left > 0; left-- {
		best := -1
		for c := range n {
			if rest[c] >= 0 && (best < 0 || rest[c] > rest[best]) {
				best = c
			}
		}
		out[best]++
		rest[best] = -1
	}
	return out
}

// playCounter runs one day. The counter works on the system's own stock, so its sale is known at once; a listing's
// order needs half the delay to arrive and every update needs the other half to reach a listing.
func playCounter(stock int, p plan, orders []event, e environment, buf queue) (trio, tally) {
	var sold trio
	var r tally
	n := p.listings
	pool := stock // units behind the listings, and behind a counter without its own part
	quota := 0
	if p.own {
		quota = min(p.quota, stock)
		pool -= quota
	}
	central := pool
	visible := trio{}
	target := p.part
	for c := range n {
		visible[c] = pool
		if p.split {
			visible[c] = p.part[c]
		}
	}
	pending := buf[:0]
	resync := func(at float64) {
		total := 0
		for c := range n {
			total += target[c]
		}
		if central == total {
			return
		}
		if central > total {
			more := apportion(central-total, p.part, n)
			for c := range n {
				if more[c] > 0 {
					target[c] += more[c]
					pending.push(event{e.arrive(at, c), delta, c, more[c]})
				}
			}
			return
		}
		limit := apportion(central, p.part, n)
		for c := range n {
			if target[c] > limit[c] {
				pending.push(event{e.arrive(at, c), delta, c, limit[c] - target[c]})
				target[c] = limit[c]
			}
		}
	}
	// spread tells the other listings that one unit of the common stock is gone.
	spread := func(at float64, from int) {
		for c := range n {
			if c != from {
				pending.push(event{e.arrive(at, c), delta, c, -1})
			}
		}
	}
	for len(orders) > 0 || len(pending) > 0 {
		if len(pending) > 0 && (len(orders) == 0 || pending[0].at <= orders[0].at) {
			m := pending[0]
			pending = pending[1:]
			if m.kind == delta {
				visible[m.c] += m.n
				continue
			}
			if central == 0 {
				continue // the last units went elsewhere; this order was already counted as sold twice
			}
			central--
			if p.split {
				target[m.c] = max(0, target[m.c]-1)
				resync(m.at)
			} else {
				spread(m.at, m.c)
			}
			continue
		}
		o := orders[0]
		orders = orders[1:]
		r[kRequest]++
		if o.c == till {
			r[kCounterRequest]++
			if p.own {
				if quota > 0 {
					quota--
					sold[till]++
					r[kDelivered]++
					r[kCounterDelivered]++
				}
				continue
			}
			if central <= 0 {
				continue
			}
			central--
			if pool > 0 {
				pool--
				sold[till]++
				r[kDelivered]++
				r[kCounterDelivered]++
			} else {
				r[kOver]++
			}
			if p.split {
				resync(o.at)
			} else {
				spread(o.at, -1)
			}
			continue
		}
		if visible[o.c] <= 0 {
			continue
		}
		visible[o.c]--
		if pool > 0 {
			pool--
			sold[o.c]++
			r[kDelivered]++
		} else {
			r[kOver]++
		}
		if n > 1 || !p.own {
			pending.push(event{e.arrive(o.at, o.c), ingest, o.c, 1})
		}
	}
	left := pool + quota
	if int(r[kDelivered])+left != stock || pool < 0 || quota < 0 || p.split && p.own && r[kOver] > 0 {
		panic("counter day: conservation")
	}
	return sold, r
}

type pastStats struct {
	weights   [seats]float64 // recency-weighted sales shares over the sellers in play
	plain     trio           // plain 28-day sales
	total     float64        // forecast of every seller together
	online    float64        // forecast from online sales only, what the app used before
	sold      int
	soldOnl   int
	onlineSum float64
}

func summarizePast(h *past, weekday, listings int, trees forest, memo map[window]float64) pastStats {
	var f pastStats
	var all, online window
	w := [seats]float64{}
	for c := range listings {
		w[c] = .5
	}
	w[till] = .5
	for i := range h {
		for c, y := range h[i] {
			w[c] += float64(y) * decay[27-i]
			f.plain[c] += int(y)
			all[i] += y
			if c != till {
				online[i] += y
			}
		}
	}
	f.soldOnl = f.plain[0] + f.plain[1]
	f.sold = f.soldOnl + f.plain[till]
	sum := w[0] + w[1] + w[till]
	for c := range w {
		f.weights[c] = w[c] / sum
	}
	f.onlineSum = f.weights[0] + f.weights[1]
	predict := func(x window, sold int) float64 {
		if sold == 0 {
			return 0
		}
		mu, ok := memo[x]
		if !ok {
			mu = trees.predict(x, weekday)
			memo[x] = mu
		}
		return mu
	}
	f.total, f.online = predict(all, f.sold), predict(online, f.soldOnl)
	return f
}

type counterState struct {
	h       past
	stock   int
	split   bool
	reserve int
}

// online is the app's rule for the listings alone, on the stock it believes they have.
func onlineRule(p *plan, stock int, f *pastStats, delay float64, prev bool) {
	if p.listings < 2 || stock <= 0 || f.soldOnl == 0 {
		// One listing got no advice, and without sales or stock the mode stays as it is.
		p.split = p.listings > 1 && prev && stock > 0
		p.advised = prev
		if p.split {
			q := ai.SplitQuota(int64(stock), []float64{f.weights[0] / f.onlineSum, f.weights[1] / f.onlineSum})
			p.part = trio{int(q[0]), int(q[1])}
		}
		return
	}
	w := []float64{f.weights[0] / f.onlineSum, f.weights[1] / f.onlineSum}
	a := ai.AdviseForecastStockMode(ai.StockModeInput{Stock: int64(stock), Mu: f.online, Alpha: alpha, Weights: w, DelaySecs: delay, Coefficient: 5, PreviousSplit: prev})
	p.split = a.Mode == ai.StockModeSplit
	p.advised = p.split
	if p.split {
		p.part = trio{int(a.Quota[0]), int(a.Quota[1])}
	}
}

func counterPlan(arm, listings int, s *counterState, f *pastStats, delay float64) plan {
	p := plan{listings: listings, advised: s.split}
	switch arm {
	case cShared:
		return p
	case cOld:
		onlineRule(&p, s.stock, f, delay, s.split)
		return p
	case cFixed:
		p.own, p.quota = true, min(s.reserve, s.stock)
		onlineRule(&p, s.stock-p.quota, f, delay, s.split)
		return p
	}
	if s.stock <= 0 {
		return p
	}
	w := make([]float64, 0, seats)
	w = append(append(w, f.weights[:listings]...), f.weights[till])
	split, quota := arm == cSplit || s.split, []int64(nil)
	if f.sold == 0 {
		quota = ai.SplitQuota(int64(s.stock), w)
	} else if arm == cSplit {
		quota = ai.ForecastSplit(int64(s.stock), f.total, alpha, w)
	} else {
		a := ai.AdviseForecastStockMode(ai.StockModeInput{Stock: int64(s.stock), Mu: f.total, Alpha: alpha, Weights: w,
			DelaySecs: ai.CounterDelay(delay/2, delay/2, w), Coefficient: 5, PreviousSplit: s.split})
		split, quota = a.Mode == ai.StockModeSplit, a.Quota
	}
	p.advised = split
	if split {
		p.split, p.own, p.quota = true, true, int(quota[listings])
		for c := range listings {
			p.part[c] = int(quota[c])
		}
	}
	return p
}

type counterSetup struct {
	Name     string
	Listings int
	ShareA   float64
}

type dayDraw struct {
	uniform, burst []event
	supply, start  float64
	down           int
}

func drawDay(rng *rand.Rand, n trio, listings int) dayDraw {
	t := dayDraw{supply: rng.Float64(), down: -1}
	if rng.Float64() < .2 {
		t.down = rng.Intn(listings)
	}
	t.start = rng.Float64() * 21 * 3600
	for c, count := range n {
		for range count {
			o := event{at: rng.Float64() * 86400, c: c}
			t.uniform = append(t.uniform, o)
			if rng.Float64() < .6 {
				o.at = .83*86400 + rng.Float64()*3600
			}
			t.burst = append(t.burst, o)
		}
	}
	for _, events := range [][]event{t.uniform, t.burst} {
		sort.SliceStable(events, func(i, j int) bool { return events[i].at < events[j].at })
	}
	return t
}

func simulateCounter(x item, setup counterSetup, conditions []condition, days int, trees forest, out []tally) {
	// One split of the online orders per SKU, the same for every condition and arm.
	var y [112]trio
	share := rand.New(rand.NewSource(x.ID*1000 + 7))
	for d, v := range x.Y {
		for range v[1] {
			if setup.Listings == 1 || share.Float64() < setup.ShareA {
				y[d][0]++
			} else {
				y[d][1]++
			}
		}
		y[d][till] = v[0]
	}
	const offset, origin = 28, 56
	var h past
	demand := 0
	for j := range h {
		for c := range h[j] {
			h[j][c] = uint16(y[offset+j][c])
			demand += y[offset+j][c]
		}
	}
	type draw struct {
		phase int
		init  float64
		rng   *rand.Rand
		day   dayDraw
	}
	var draws [4]draw
	for i := range draws {
		rng := rand.New(rand.NewSource(x.ID*100 + int64(11+i)))
		draws[i] = draw{phase: rng.Intn(14), init: .1 + .9*rng.Float64(), rng: rng}
	}
	states := make([][cArms]counterState, len(conditions))
	for i := range states {
		for a := range states[i] {
			states[i][a].h = h
		}
	}
	memo := map[window]float64{}
	stats := map[past]*pastStats{}
	buf := make(queue, 0, 512)
	for d := range days {
		clear(memo)
		clear(stats)
		today := y[origin+d]
		for i := range draws {
			draws[i].day = drawDay(draws[i].rng, today, setup.Listings)
		}
		for i, cond := range conditions {
			z := &draws[cond.Seed-11]
			lohi := levels[cond.Level]
			aim := float64(demand) * .5 * (lohi[0] + (lohi[1]-lohi[0])*z.day.supply)
			receipt := 0
			if d == 0 {
				receipt = int(math.Round(aim * z.init))
			} else if (d+z.phase)%14 == 0 {
				receipt = max(0, int(math.Round(aim))-states[i][cShared].stock)
			}
			orders := z.day.uniform
			if cond.Burst {
				orders = z.day.burst
			}
			e := environment{half: float64(cond.Delay) / 2, down: -1, start: z.day.start, end: z.day.start + 10800}
			if cond.Outage {
				e.down = z.day.down
			}
			for a := range counterNames {
				s := &states[i][a]
				s.stock += receipt
				f := stats[s.h]
				if f == nil {
					v := summarizePast(&s.h, (2+d)%7, setup.Listings, trees, memo)
					f = &v
					stats[s.h] = f
				}
				if receipt > 0 || d == 0 {
					s.reserve = 0
					if f.sold > 0 {
						s.reserve = int(math.Round(float64(s.stock) * float64(f.plain[till]) / float64(f.sold)))
					}
				}
				p := counterPlan(a, setup.Listings, s, f, float64(cond.Delay))
				sold, r := playCounter(s.stock, p, orders, e, buf)
				if p.split || p.own && a != cFixed {
					r[kSplitDays] = 1
				}
				s.stock -= int(r[kDelivered])
				s.reserve = max(0, s.reserve-sold[till])
				s.split = p.advised
				copy(s.h[:], s.h[1:])
				for c := range sold {
					s.h[27][c] = uint16(sold[c])
				}
				t := &out[i*int(cArms)+a]
				for k, v := range r {
					t[k] += v
				}
			}
		}
		for c := range today {
			demand += today[c] - y[origin+d-28][c]
		}
	}
}

// counterMain writes one little-endian int64 block per group: conditions x arms x fields, in panel order.
func counterMain(root string, groups, workers int) {
	var trees forest
	read(filepath.Join(root, "forest.json"), &trees)
	var refs []reference
	read(filepath.Join(root, "reference.json"), &refs)
	worst := 0.
	for _, x := range refs {
		worst = max(worst, math.Abs(trees.predict(x.X, x.Weekday)-x.Mu))
	}
	if len(refs) < 1000 || worst > 1e-9 {
		panic(fmt.Sprintf("the scorer differs from the Python model by %g on %d windows", worst, len(refs)))
	}
	fmt.Printf("scorer matches the Python model on %d windows (max %g)\n", len(refs), worst)
	var panel []cluster
	read(filepath.Join(root, "panel.json"), &panel)
	if groups > 0 && groups < len(panel) {
		panel = panel[:groups]
	}
	var conditions []condition
	for seed := 11; seed < 15; seed++ {
		for level := range levels {
			for _, burst := range []bool{false, true} {
				for _, d := range []int{30, 300, 3600} {
					conditions = append(conditions, condition{seed, level, d, burst, false})
				}
				conditions = append(conditions, condition{seed, level, 30, burst, true})
			}
		}
	}
	setups := []counterSetup{{"two_60_40", 2, .6}, {"one_listing", 1, 1}, {"two_50_50", 2, .5}, {"two_80_20", 2, .8}}
	for _, setup := range setups {
		start := time.Now()
		size := len(conditions) * int(cArms)
		all := make([]tally, len(panel)*size)
		jobs := make(chan int)
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				for g := range jobs {
					for _, x := range panel[g].Items {
						simulateCounter(x, setup, conditions, 56, trees, all[g*size:(g+1)*size])
					}
				}
			})
		}
		for g := range panel {
			jobs <- g
		}
		close(jobs)
		wg.Wait()
		f, err := os.Create(filepath.Join(root, setup.Name+".bin"))
		check(err)
		check(binary.Write(f, binary.LittleEndian, all))
		check(f.Close())
		fmt.Println(setup.Name, len(panel), "groups", time.Since(start).Round(time.Second))
	}
	meta, err := json.Marshal(map[string]any{"Groups": len(panel), "Conditions": conditions, "Arms": counterNames, "Setups": setups,
		"Fields": []string{"request", "delivered", "over", "counter_request", "counter_delivered", "split_days"}})
	check(err)
	check(os.WriteFile(filepath.Join(root, "counter.json"), meta, 0o644))
}
