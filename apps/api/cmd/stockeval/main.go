// Command stockeval runs only on the frozen local H&M panel. No DB or network.
package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type item struct {
	ID int64
	Y  [112]pair
}
type cluster struct {
	Group int
	Items []item
}
type condition struct {
	Seed, Level, Delay int
	Burst, Outage      bool
}
type fixture struct {
	Mode, Delay, Down, Stock int
	V                        pair
	W                        [2]float64
	Times                    []float64
	Channels                 []int
	Want                     [7]int64
}
type config struct {
	Days, Offset, Groups int
	Conditions           []condition
	Arms                 []string
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func read(path string, v any) {
	f, err := os.Open(path)
	check(err)
	defer f.Close()
	check(json.NewDecoder(f).Decode(v))
}

func verify(root string, trees forest) {
	var refs []reference
	var cases []fixture
	read(filepath.Join(root, "reference.json"), &refs)
	read(filepath.Join(root, "events.json"), &cases)
	if len(refs) != 2048 || len(cases) != 1200 || len(trees) != 240 {
		panic("reference size")
	}
	maxError := 0.
	for _, x := range refs {
		v := trees.predict(x.X, x.Weekday)
		maxError = max(maxError, math.Abs(v-x.Mu))
		if math.Abs(v-x.Mu) > 1e-10 {
			panic(fmt.Sprintf("mu %v vs %v %+v", v, x.Mu, x))
		}
	}
	for i, x := range cases {
		var orders []event
		for j, t := range x.Times {
			orders = append(orders, event{at: t, c: x.Channels[j]})
		}
		a := action{split: x.Mode > 0, transfer: x.Mode == 2, visible: x.V}
		_, r := play(x.Stock, a, x.W, orders, environment{float64(x.Delay) / 2, x.Down, 3600, 14400, false}, nil)
		if [7]int64(r[:7]) != x.Want {
			panic(fmt.Sprintf("day %d got %v want %v", i, r[:7], x.Want))
		}
	}
	fmt.Printf("Python checks: forecasts=%d max_abs=%g AI02=%d\n", len(refs), maxError, len(cases))
}

type scenario struct {
	phase int
	init  float64
	rng   *rand.Rand
	day   tape
}

var levels = [3][2]float64{{.6, 1.1}, {1, 1.6}, {1.6, 2.4}}

func simulate(x item, cfg config, trees forest, b *cache, grid []counts) {
	trajectories := make([][arms]state, len(cfg.Conditions))
	var draws [4]scenario
	for i := range draws {
		rng := rand.New(rand.NewSource(x.ID*100 + int64(11+i)))
		draws[i] = scenario{phase: rng.Intn(14), init: .1 + .9*rng.Float64(), rng: rng}
	}
	origin := cfg.Offset + 28
	var h history
	demand := 0
	for j, p := range x.Y[cfg.Offset:origin] {
		h[j] = [2]uint16{uint16(p[0]), uint16(p[1])}
		demand += p[0] + p[1]
	}
	for i := range trajectories {
		for j := range names {
			trajectories[i][j].h = h
		}
	}
	buf := make(queue, 0, 128)
	for d := range cfg.Days {
		b.reset()
		p := x.Y[origin+d]
		n := p[0] + p[1]
		if cap(buf) < 4*n+64 {
			buf = make(queue, 0, 4*n+64)
		}
		for i := range draws {
			draws[i].day = makeTape(draws[i].rng, p)
		}
		for i, cond := range cfg.Conditions {
			z := &draws[cond.Seed-11]
			lohi := levels[cond.Level]
			target := float64(demand) * .5 * (lohi[0] + (lohi[1]-lohi[0])*z.day.supply)
			tr := &trajectories[i]
			receipt := 0
			if d == 0 {
				receipt = int(math.Round(target * z.init))
			} else if (d+z.phase)%14 == 0 {
				receipt = max(0, int(math.Round(target))-tr[s0].stock)
			}
			orders := z.day.uniform
			if cond.Burst {
				orders = z.day.burst
			}
			e := environment{half: float64(cond.Delay) / 2, down: -1, start: z.day.start, end: z.day.start + 10800}
			if cond.Outage {
				e.down = z.day.down
			}
			var daily [arms]counts
			var decisions [arms]action
			for j := range names {
				s := &tr[j]
				s.stock += receipt
				id, ok := b.ids[s.h]
				if !ok {
					id = len(b.values)
					b.ids[s.h] = id
					b.values = append(b.values, summarize(s.h, (2+d)%7, trees, b.forecasts))
				}
				f := &b.values[id]
				a := b.decide(j, id, s.stock, cond.Delay, s.split)
				decisions[j] = a
				sold, r := play(s.stock, a, f.weights, orders, e, buf)
				if r[delivered]+r[closing] != int64(s.stock) || r[request] != int64(n) {
					panic("inventory or demand mismatch")
				}
				if s.stock > 0 {
					r[stocked]++
					if f.sales == 0 {
						r[missing]++
					}
					if a.visible == (pair{s.stock, s.stock}) {
						r[zeroReserve]++
					}
				}
				if a.split {
					r[splitDays]++
				}
				if a.split != s.split {
					r[changes]++
				}
				if a.eligible {
					r[eligible]++
				}
				if a.flip {
					r[flipped]++
				}
				r[receipts] = int64(receipt)
				s.stock = int(r[closing])
				s.split = a.split
				copy(s.h[:], s.h[1:])
				s.h[27] = [2]uint16{uint16(sold[0]), uint16(sold[1])}
				daily[j] = r
				dst := &grid[(i*cfg.Days+d)*arms+j]
				for k, v := range r {
					dst[k] += v
				}
			}
			if cond.Delay == 300 && !cond.Outage {
				for _, j := range []int{m0, g0} {
					if decisions[j] != decisions[j+1] || daily[j] != daily[j+1] || tr[j] != tr[j+1] {
						panic("300s control")
					}
				}
			}
		}
		old := x.Y[origin+d-28]
		demand += n - old[0] - old[1]
	}
}

// A cluster is the checkpoint and the resampling unit. The compressed file
// contains little-endian totals followed by daily nonnegative varints.
func save(path string, cfg config, grid []counts) {
	f, err := os.Create(path + ".tmp")
	check(err)
	out, err := gzip.NewWriterLevel(f, gzip.BestSpeed)
	check(err)
	totals := make([]counts, len(cfg.Conditions)*arms)
	data := make([]byte, 0, 65536)
	for i, r := range grid {
		t := &totals[(i/arms/cfg.Days)*arms+i%arms]
		for k, v := range r {
			t[k] += v
		}
	}
	for _, r := range totals {
		for _, v := range r {
			data = binary.LittleEndian.AppendUint64(data, uint64(v))
		}
	}
	for _, r := range grid {
		for _, v := range r {
			data = binary.AppendUvarint(data, uint64(v))
		}
		if len(data) >= 65536 {
			_, err = out.Write(data)
			check(err)
			data = data[:0]
		}
	}
	_, err = out.Write(data)
	check(err)
	check(out.Close())
	check(f.Close())
	check(os.Rename(path+".tmp", path))
	f, err = os.Open(path)
	check(err)
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	check(err)
	check(f.Close())
	check(os.WriteFile(path+".sha256", []byte(fmt.Sprintf("%x", sum.Sum(nil))), 0644))
}
func cached(path string) bool {
	want, err := os.ReadFile(path + ".sha256")
	if err != nil {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	check(err)
	return fmt.Sprintf("%x", sum.Sum(nil)) == string(want)
}

func main() {
	root := flag.String("root", "", "directory created by prepare.py")
	run := flag.String("run", "pilot", "locked run directory")
	workers := flag.Int("workers", 5, "parallel clusters")
	counter := flag.Bool("counter", false, "replay with the shop counter as a seller, input from prepare_counter.py")
	groups := flag.Int("groups", 0, "with -counter: only the first groups of the panel")
	flag.Parse()
	if *counter {
		counterMain(*root, *groups, *workers)
		return
	}
	var trees forest
	read(filepath.Join(*root, "forest.json"), &trees)
	verify(*root, trees)
	dir := filepath.Join(*root, *run)
	var cfg config
	read(filepath.Join(dir, "config.json"), &cfg)
	if len(cfg.Arms) != arms || *workers < 1 {
		panic("invalid config")
	}
	for j, name := range names {
		if name != cfg.Arms[j] {
			panic("arm order")
		}
	}
	var panel []cluster
	read(filepath.Join(*root, "panel.json"), &panel)
	start := time.Now()
	jobs := make(chan cluster)
	var wg sync.WaitGroup
	for range *workers {
		wg.Go(func() {
			b := cache{rules: make(map[key]action), buffers: make(map[reserveKey]pair), ids: make(map[history]int), forecasts: make(map[window]float64)}
			grid := make([]counts, len(cfg.Conditions)*cfg.Days*arms)
			for group := range jobs {
				path := filepath.Join(dir, fmt.Sprintf("%d.gz", group.Group))
				if cached(path) {
					continue
				}
				clear(grid)
				for _, x := range group.Items {
					simulate(x, cfg, trees, &b, grid)
				}
				save(path, cfg, grid)
			}
		})
	}
	for i, g := range panel[:cfg.Groups] {
		jobs <- g
		if (i+1)%200 == 0 {
			fmt.Println(i+1, time.Since(start))
		}
	}
	close(jobs)
	wg.Wait()
	fmt.Println("clusters", cfg.Groups, "elapsed", time.Since(start))
}
