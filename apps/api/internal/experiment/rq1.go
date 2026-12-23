package experiment

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// RQ1 uses a logical clock. One read per listing; auditing is observational,
// so all schedules see exactly the same stock and delayed order stream.
type rqCase struct {
	Name                       string
	SKUs, Channels, Limit, Lag int
}

var rqCases = []rqCase{
	{"EX01", 100, 2, 400, 5}, {"EX02", 1000, 2, 400, 5}, {"EX03", 5000, 2, 400, 5},
	{"EX04", 10000, 2, 400, 5}, {"EX05", 5000, 4, 400, 5}, {"EX06", 5000, 4, 100, 30},
	{"cap_only", 5000, 4, 100, 5}, {"lag_only", 5000, 4, 400, 30},
}

const rqOpen = 720

type rqPlan struct {
	name      string
	visits    [][]int
	firstHour int
	firstFull int
	reads     int
}

func (p rqPlan) detect(i, start, lag int) int {
	v := p.visits[i]
	j := sort.SearchInts(v, start)
	if j == len(v) || v[j] >= start+lag {
		return 0
	}
	return v[j] - start + 1
}
func rqStock(r hmRow, ch, channels int) int {
	// ceil(0.75 * sales / (56 * number of child streams))
	div := 4 * 56 * (channels / 2)
	return max(1, (3*r.hist[ch%2]+div-1)/div)
}
func rqSchedules(c rqCase, rows []hmRow) []rqPlan {
	n := c.SKUs
	k := min(n, 100, c.Limit/c.Channels)
	ids := make([]int, n)
	pace := make([]float64, n)
	for i, r := range rows[:n] {
		ids[i] = i
		for ch := 0; ch < 2; ch++ {
			pace[i] = max(pace[i], float64(r.hist[ch])/float64(rqStock(r, ch, c.Channels)))
		}
	}
	sort.Slice(ids, func(i, j int) bool { return rows[ids[i]].id < rows[ids[j]].id })
	hot := append([]int(nil), ids...)
	sort.SliceStable(hot, func(i, j int) bool { return pace[hot[i]] > pace[hot[j]] })
	hot = hot[:max(k, n/5)]
	var plans []rqPlan
	for _, name := range []string{"fixed", "round", "mixed"} {
		p := rqPlan{name: name, visits: make([][]int, n)}
		seen := 0
		for t := 0; t < rqOpen+c.Lag-1; t++ {
			list, offset := ids, 0
			switch name {
			case "round":
				offset = t * k
			case "mixed":
				offset = (t / 2) * k
				if t%2 == 1 {
					list = hot
				}
			}
			for j := 0; j < k; j++ {
				i := list[(offset+j)%len(list)]
				if len(p.visits[i]) == 0 {
					seen++
				}
				p.visits[i] = append(p.visits[i], t)
				p.reads += c.Channels
			}
			if seen == n && p.firstFull == 0 {
				p.firstFull = t + 1
			}
			if t == 59 {
				p.firstHour = seen
			}
		}
		plans = append(plans, p)
	}
	return plans
}

// Each demand follows the same parent channel and minute across scenarios.
// Splitting uses a separate random bit even on the two-channel path.
type rqDay struct {
	requests, accepted int
	exhausted          [4]int
}

func rqReplay(r hmRow, channels, day, seed int) rqDay {
	id, _ := strconv.ParseUint(r.id, 10, 64)
	rng := rand.New(rand.NewPCG(id, uint64(100*seed+day)))
	var events [4][]int
	d := rqDay{exhausted: [4]int{-1, -1, -1, -1}}
	for src, count := range r.orders[day] {
		d.requests += count
		for j := 0; j < count; j++ {
			at := rng.IntN(rqOpen)
			child := rng.IntN(2)
			ch := src
			if channels == 4 {
				ch += child * 2
			}
			events[ch] = append(events[ch], at)
		}
	}
	for ch := 0; ch < channels; ch++ {
		st := channelStock{published: int64(rqStock(r, ch, channels))}
		sort.Ints(events[ch])
		for _, t := range events[ch] {
			if !st.take(1).accepted {
				break
			}
			d.accepted++
			if st.available() == 0 {
				d.exhausted[ch] = t
			}
		}
	}
	return d
}

// RunRQ1 writes paired event-level and daily evidence to a new directory.
func RunRQ1(path, out string) error {
	rows, err := readHM(path)
	if err != nil {
		return err
	}
	if err = os.Mkdir(out, 0755); err != nil {
		return fmt.Errorf("use a new RQ1 output directory: %w", err)
	}
	f, err := os.Create(filepath.Join(out, "daily.csv"))
	if err != nil {
		return err
	}
	defer f.Close()
	e, err := os.Create(filepath.Join(out, "events.csv"))
	if err != nil {
		return err
	}
	defer e.Close()
	days, events := csv.NewWriter(f), csv.NewWriter(e)
	if err = days.Write([]string{"case", "policy", "seed", "day", "sku", "channels", "budget_per_tick", "lag", "reads", "sku_hour1", "first_full_tick", "requested", "accepted", "episodes", "found", "by5", "sum_minutes"}); err != nil {
		return err
	}
	if err = events.Write([]string{"case", "seed", "day", "sku", "channel", "minute", "fixed", "round", "mixed"}); err != nil {
		return err
	}
	for _, c := range rqCases {
		plans := rqSchedules(c, rows)
		for seed := 201; seed <= 206; seed++ {
			for day := 0; day < rqDays; day++ {
				var total, accepted, episodes int
				var found, by5, minutes [3]int
				for i, r := range rows[:c.SKUs] {
					replay := rqReplay(r, c.Channels, day, seed)
					total += replay.requests
					accepted += replay.accepted
					for ch, t := range replay.exhausted {
						if t < 0 {
							continue
						}
						episodes++
						rec := []string{c.Name, strconv.Itoa(seed), strconv.Itoa(day), r.id, strconv.Itoa(ch + 1), strconv.Itoa(t)}
						for j, p := range plans {
							dt := p.detect(i, t, c.Lag)
							rec = append(rec, strconv.Itoa(dt))
							if dt > 0 {
								found[j]++
								minutes[j] += dt
								if dt <= 5 {
									by5[j]++
								}
							}
						}
						if err = events.Write(rec); err != nil {
							return err
						}
					}
				}
				for j, p := range plans {
					rec := []string{c.Name, p.name}
					for _, v := range []int{seed, day, c.SKUs, c.Channels, c.Limit, c.Lag, p.reads, p.firstHour, p.firstFull, total, accepted, episodes, found[j], by5[j], minutes[j]} {
						rec = append(rec, strconv.Itoa(v))
					}
					if err = days.Write(rec); err != nil {
						return err
					}
				}
			}
		}
	}
	for _, w := range []*csv.Writer{days, events} {
		w.Flush()
		if err = w.Error(); err != nil {
			return err
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	meta, err := json.MarshalIndent(map[string]any{"input_sha256": fmt.Sprintf("%x", sha256.Sum256(raw)), "scenarios": rqCases, "seeds": []int{201, 202, 203, 204, 205, 206}, "days": rqDays, "minutes": rqOpen, "batch": 100, "head": commitSHA()}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "run.json"), meta, 0644)
}
