// Compiled into the backend test package via -overlay. No service or database is started.
package ai

import (
	"encoding/binary"
	"io"
	"math"
	"os"
	"sync"
	"testing"
)

// Python packs two float64s, four uint16s and 28 pairs of uint16 channel sales.
// Return zero for shared, or one plus the first channel quota for split.
const hmWidth = 136

func hmDecision(row []byte) uint16 {
	le := binary.LittleEndian
	mu := math.Float64frombits(le.Uint64(row))
	alpha := math.Float64frombits(le.Uint64(row[8:]))
	stock := int64(le.Uint16(row[16:]))
	days := int(le.Uint16(row[18:]))
	prev := le.Uint16(row[20:]) != 0
	quotaOnly := le.Uint16(row[22:]) != 0
	var a, b [28]float64
	for i := 0; i < days; i++ {
		a[i] = float64(le.Uint16(row[24+i*4:]))
		b[i] = float64(le.Uint16(row[26+i*4:]))
	}
	shares, _, why := skuSalesShares([]SKUChannel{{ID: "a", Daily: a[:days]}, {ID: "b", Daily: b[:days]}})
	w := []float64{shares["a"], shares["b"]}
	if why != "" {
		// Only the unconditional split control forces a quota without evidence.
		if !quotaOnly {
			return 0
		}
		w[0], w[1] = .5, .5
	}
	var q []int64
	if quotaOnly {
		q = SplitQuota(stock, w)
	} else {
		advice := AdviseStockMode(StockModeInput{Stock: stock, Mu: mu, Alpha: alpha, Weights: w,
			DelaySecs: stockModeDefaultDelaySecs, Coefficient: stockModeDefaultCoefficient,
			AutoTransfer: false, PreviousSplit: prev})
		if advice.Mode == StockModeShared {
			return 0
		}
		q = advice.Quota
	}
	if q[0] < 0 || q[1] < 0 || q[0]+q[1] != stock {
		panic("invalid quota")
	}
	return uint16(q[0] + 1)
}

func TestHMBridge(t *testing.T) {
	if os.Getenv("HM_PIPE") != "1" {
		t.Skip()
	}
	var header [4]byte
	var data, out []byte
	for {
		_, err := io.ReadFull(os.Stdin, header[:])
		if err == io.EOF {
			return
		}
		if err != nil {
			panic(err)
		}
		n := int(binary.LittleEndian.Uint32(header[:]))
		if n > 100000 {
			panic("batch too large")
		}
		if cap(data) < n*hmWidth {
			data = make([]byte, 100000*hmWidth)
			out = make([]byte, 200000)
		}
		if _, err := io.ReadFull(os.Stdin, data[:n*hmWidth]); err != nil {
			panic(err)
		}
		var wg sync.WaitGroup
		for part := 0; part < 4; part++ {
			wg.Add(1)
			go func(lo, hi int) {
				defer wg.Done()
				for i := lo; i < hi; i++ {
					value := hmDecision(data[i*hmWidth : (i+1)*hmWidth])
					binary.LittleEndian.PutUint16(out[i*2:], value)
				}
			}(part*n/4, (part+1)*n/4)
		}
		wg.Wait()
		if _, err := os.Stdout.Write(out[:2*n]); err != nil {
			panic(err)
		}
	}
}

// Compare the direct fast path to the real service with an injected valid forecast.
func TestHMServiceParity(t *testing.T) {
	if stockModeDefaultCoefficient != 20 || stockModeDefaultDelaySecs != 300 ||
		stockModePeakFactor != 2 || stockModeHysteresis != .001 {
		t.Fatal("defaults changed")
	}
	le := binary.LittleEndian
	var row [hmWidth]byte
	split := 0
	for j := 0; j < 2048; j++ {
		days := 7 + j%22
		stock := int64(1 + j%31)
		prev := j%2 == 0
		mu := float64(1+j%75) * .55
		alpha := float64(j%4) * .2
		in := modeWorld(stock, StockModeShared)
		if prev {
			in.stockMode = StockModeSplit
		}
		le.PutUint64(row[:], math.Float64bits(mu))
		le.PutUint64(row[8:], math.Float64bits(alpha))
		le.PutUint16(row[16:], uint16(stock))
		le.PutUint16(row[18:], uint16(days))
		le.PutUint16(row[20:], uint16(1-j%2))
		for k, l := range in.listings {
			daily := make([]float64, days)
			for i := 0; i < days; i++ {
				v := uint16((i*j + k*7 + 1) % (4 + 11*k))
				le.PutUint16(row[24+4*i+2*k:], v)
				daily[i] = float64(v)
			}
			in.perChannel[l.ChannelCode] = daily
		}
		forecast := modeForecast(in, SKUForecastShadow{LgbmNB: &SKUForecastDist{Expected: mu, Dispersion: alpha}})
		mode, why, d := buildStockModeAdvice(in, forecast, modeDefaults, prev)
		if why != StockModeReasonRule || d.DelaySeconds != 300 {
			t.Fatal(j, why)
		}
		want := uint16(0)
		if mode == StockModeSplit {
			want = uint16(*d.Channels[0].QuotaIfSplit) + 1
			split++
		}
		if got := hmDecision(row[:]); got != want {
			t.Fatal(j, got, want)
		}
		le.PutUint16(row[22:], 1)
		if hmDecision(row[:]) != uint16(*d.Channels[0].QuotaIfSplit)+1 {
			t.Fatal("quota", j)
		}
		le.PutUint16(row[22:], 0)
	}
	if split == 0 || split == 2048 {
		t.Fatal("missing decision coverage")
	}
	in := modeWorld(0, StockModeSplit)
	for k := range in.perChannel {
		in.perChannel[k] = make([]float64, 28)
	}
	row0 := modeForecast(in, modeShadow)
	if m, w, _ := buildStockModeAdvice(in, row0, modeDefaults, true); m != StockModeShared || w != SKUBlockNoSalesEvidence {
		t.Fatal(m, w)
	}
	row0.Status = "insufficient_history"
	if m, w, _ := buildStockModeAdvice(in, row0, modeDefaults, true); m != StockModeShared || w != StockModeReasonNoHistory {
		t.Fatal(m, w)
	}
	t.Log("matched 2048 decisions and quotas, split:", split)
}
