// Offline numerical scorer for the frozen H&M booster. See prepare.py for
// the conversion and comparison to the production Python feature pipeline.
package main

import "math"

type node struct {
	Feature, Left, Right int
	Value                float64 // threshold or leaf value
}
type forest [][]node
type window [28]uint16
type pair [2]int
type history [28][2]uint16
type reference struct {
	X       window
	Weekday int
	Mu      float64
}

var decay [28]float64

func init() {
	for i := range decay {
		decay[i] = math.Exp2(-float64(i) / 7)
	}
}

func (trees forest) predict(x window, weekday int) float64 {
	var f [22]float64
	var s7, s14, s28, q7, q28, m7, m28, n7, n28, same, ew, ws float64
	last := 28
	for i, weight := range decay {
		y := float64(x[27-i])
		s28 += y
		q28 += y * y
		m28 = max(m28, y)
		ew += weight * y
		ws += weight
		if y > 0 {
			n28++
			last = min(last, i)
		}
		if i < 14 {
			s14 += y
		}
		if i%7 == 6 {
			same += y
		}
		if i < 7 {
			s7 += y
			q7 += y * y
			m7 = max(m7, y)
			if y > 0 {
				n7++
			}
		}
	}
	f[0] = math.Log((s7 + 0.5) / 7)
	f[1] = math.Log((s28 + 0.5) / 28)
	f[2] = math.Log1p(float64(x[27]))
	f[3] = math.Log1p(float64(x[21]))
	f[4] = n28 / 28
	f[5] = math.Log(28)
	for i := 0; i < 5; i++ {
		f[6+i] = math.Log1p(float64(x[26-i]))
	}
	f[11] = math.Log((s14 + 0.5) / 14)
	f[12] = math.Log((same + 0.5) / 4)
	f[13] = math.Log1p(math.Sqrt(max(0, q7/7-(s7/7)*(s7/7))))
	f[14] = math.Log1p(math.Sqrt(max(0, q28/28-(s28/28)*(s28/28))))
	f[15] = math.Log1p(m7)
	f[16] = math.Log1p(m28)
	f[17] = n7
	f[18] = float64(last)
	f[19] = f[0] - math.Log((s14-s7+0.5)/7)
	f[20] = math.Log((ew + 0.5) / ws)
	f[21] = float64(weekday)
	for i, v := range f {
		f[i] = float64(float32(v))
	}
	var score float64
	for _, tree := range trees {
		i := 0
		for {
			n := &tree[i]
			if n.Feature < 0 {
				score += n.Value
				break
			}
			if f[n.Feature] <= n.Value {
				i = n.Left
			} else {
				i = n.Right
			}
		}
	}
	return math.Exp(score)
}

type stats struct {
	weights [2]float64
	week    pair
	sales   int
	mu      float64
}

func summarize(h history, weekday int, trees forest, memo map[window]float64) stats {
	var f stats
	var x window
	w := [2]float64{0.5, 0.5}
	for i, p := range h {
		for c, y := range p {
			w[c] += float64(y) * decay[27-i]
			if i >= 21 {
				f.week[c] += int(y)
			}
			x[i] += y
		}
		f.sales += int(x[i])
	}
	for c := range w {
		f.weights[c] = w[c] / (w[0] + w[1])
	}
	if f.sales > 0 {
		var ok bool
		f.mu, ok = memo[x]
		if !ok {
			f.mu = trees.predict(x, weekday)
			memo[x] = f.mu
		}
	}
	return f
}
