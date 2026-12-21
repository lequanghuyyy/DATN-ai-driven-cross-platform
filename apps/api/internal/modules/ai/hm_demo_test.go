package ai

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHMScenarioRequiresExplicitStock(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"variant_id":"10000000-0000-4000-8000-0000000000f1","period":"2026-10-30","from":"2026-10-25","version":0,"channels":0,"daily":1,"share_a":50,"flash":1,"delay":0}`))
	req.Header.Set("Content-Type", "application/json")
	h := HMDemoHandler{Service: &Service{hmDemo: true, now: func() time.Time { return time.Date(2026, 10, 30, 9, 0, 0, 0, vnZone) }}}
	h.Run(w, req)
	if w.Code != 400 {
		t.Fatalf("implicit stock reset got %d", w.Code)
	}
}

func TestHMScenarioPartitionsWithoutExtraSales(t *testing.T) {
	cutoff := time.Date(2026, 10, 30, 8, 0, 0, 0, vnZone)
	p := HMDemoInput{VariantID: "10000000-0000-4000-8000-0000000000f1", Period: "2026-10-30", From: "2026-10-21", Daily: 1, Flash: 2, Channels: 2, ShareA: 60, Delay: 123}
	if p.days(cutoff) != 9 || p.days(cutoff.AddDate(0, 0, 1)) != 0 {
		t.Fatal("invalid day boundary")
	}
	for _, codes := range [][]string{{"hm-history"}, {"hm-demo-a"}, {"hm-demo-a", "hm-demo-b"}} {
		in := &skuInputs{cutoff: cutoff, channelCodes: codes, perChannel: map[string][]float64{}}
		p.series(in)
		var first float64
		for i, n := range in.total {
			all := 0.0
			for _, code := range codes {
				all += in.perChannel[code][i]
			}
			if n != all || i < 8 && n != 1 || i == 8 && n != 2 {
				t.Fatal("wrong number of daily units")
			}
			first += in.perChannel[codes[0]][i]
		}
		if !in.hasOrders || *in.demoDelay != 123 || len(codes) == 2 && first != 6 || len(codes) == 1 && first != 10 {
			t.Fatal("incorrect split or latency")
		}
	}
	p.Daily = 0
	in := &skuInputs{cutoff: cutoff}
	p.series(in)
	if in.hasOrders {
		t.Fatal("zero demand invented order evidence")
	}
	p.From = "2026-10-01"
	if p.days(cutoff) != 0 {
		t.Fatal("overlong history accepted")
	}
}
