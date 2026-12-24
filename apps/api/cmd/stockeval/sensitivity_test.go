package main

import (
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Supplemental analysis, deliberately separate from the locked 18 arms.
// For two shared channels with no reserve, S0 always fulfils min(stock,n):
// each display is at least the physical stock until the last sale.
// This reconstructs the receipt tape without simulating S0 again.
func biasedDelays(x item, cfg config, trees forest, b *cache, rows []counts) {
	origin := cfg.Offset + 28
	var initial history
	prior := 0
	for i, p := range x.Y[cfg.Offset:origin] {
		prior += p[0] + p[1]
		initial[i] = [2]uint16{uint16(p[0]), uint16(p[1])}
	}
	type world struct {
		shared   int
		policies [2]state
	}
	worlds := make([]world, len(cfg.Conditions))
	for i := range worlds {
		for j := range worlds[i].policies {
			worlds[i].policies[j].h = initial
		}
	}
	var draws [4]scenario
	for i := range draws {
		rng := rand.New(rand.NewSource(100*x.ID + 11 + int64(i)))
		draws[i] = scenario{phase: rng.Intn(14), init: .1 + .9*rng.Float64(), rng: rng}
	}
	buf := make(queue, 0, 128)
	for d := range cfg.Days {
		b.reset()
		p := x.Y[origin+d]
		for j := range draws {
			draws[j].day = makeTape(draws[j].rng, p)
		}
		for i, c := range cfg.Conditions {
			z := draws[c.Seed-11]
			w := &worlds[i]
			lohi := levels[c.Level]
			level := float64(prior) * .5 * (lohi[0] + (lohi[1]-lohi[0])*z.day.supply)
			supply := 0
			if d == 0 {
				supply = int(math.Round(level * z.init))
			} else if (d+z.phase)%14 == 0 {
				supply = max(0, int(math.Round(level))-w.shared)
			}
			w.shared = max(0, w.shared+supply-p[0]-p[1])
			orders := z.day.uniform
			if c.Burst {
				orders = z.day.burst
			}
			e := environment{half: float64(c.Delay) / 2, down: -1, start: z.day.start, end: z.day.start + 10800}
			if c.Outage {
				e.down = z.day.down
			}
			for j, assumed := range []int{c.Delay / 2, c.Delay * 2} {
				s := &w.policies[j]
				s.stock += supply
				id, ok := b.ids[s.h]
				if !ok {
					id = len(b.values)
					b.ids[s.h] = id
					b.values = append(b.values, summarize(s.h, (d+2)%7, trees, b.forecasts))
				}
				a := b.decide(g1, id, s.stock, assumed, s.split)
				sold, r := play(s.stock, a, b.values[id].weights, orders, e, buf)
				if int64(s.stock) != r[closing]+r[delivered] {
					panic("balance")
				}
				r[receipts] = int64(supply)
				if a.split {
					r[splitDays]++
				}
				if a.split != s.split {
					r[changes]++
				}
				s.split = a.split
				s.stock = int(r[closing])
				copy(s.h[:], s.h[1:])
				s.h[27] = [2]uint16{uint16(sold[0]), uint16(sold[1])}
				for k, v := range r {
					rows[2*i+j][k] += v
				}
			}
		}
		old := x.Y[origin+d-28]
		prior += p[0] + p[1] - old[0] - old[1]
	}
}

func TestStockModeDelaySensitivity(t *testing.T) {
	root := os.Getenv("STOCK_EVAL_ROOT")
	if root == "" {
		t.Skip("optional replay with biased delay estimates")
	}
	var cfg config
	var trees forest
	var panel []cluster
	read(filepath.Join(root, "full/config.json"), &cfg)
	read(filepath.Join(root, "forest.json"), &trees)
	read(filepath.Join(root, "panel.json"), &panel)
	dest := filepath.Join(root, "delay-v1.bin")
	f, err := os.OpenFile(dest+".tmp", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range 4 {
		wg.Go(func() {
			b := cache{rules: make(map[key]action), ids: make(map[history]int), forecasts: make(map[window]float64)}
			rows := make([]counts, 2*len(cfg.Conditions))
			for i := range jobs {
				clear(rows)
				for _, x := range panel[i].Items {
					biasedDelays(x, cfg, trees, &b, rows)
				}
				data := make([]byte, 0, len(rows)*8*8)
				for _, r := range rows {
					for _, field := range []int{request, delivered, over, blocked, empty, receipts, splitDays, changes} {
						data = binary.LittleEndian.AppendUint64(data, uint64(r[field]))
					}
				}
				_, err := f.WriteAt(data, int64(i*len(data)))
				check(err)
			}
		})
	}
	for i := range cfg.Groups {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	check(f.Close())
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("target already present")
	}
	check(os.Rename(dest+".tmp", dest))
}
