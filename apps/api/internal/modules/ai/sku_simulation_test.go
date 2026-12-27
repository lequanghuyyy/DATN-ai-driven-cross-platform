package ai

import (
	"encoding/json"
	"testing"
	"time"
)

func TestReplayShiftsEachSKUsLastSaleToNow(t *testing.T) {
	var samples map[string]dailySample
	if err := json.Unmarshal(hmForecastDataset, &samples); err != nil || len(samples) != 183 {
		t.Fatal(len(samples), err)
	}
	for sku, sample := range samples {
		if len(sample.Units) != skuLookback || sample.Units[skuLookback-1] <= 0 {
			t.Fatalf("bad history for %s", sku)
		}
	}
	sample := samples["HM-822789-LIGHT-PINK"]
	if sample.LastSale != "2020-05-07" {
		t.Fatal(sample.LastSale)
	}
	for _, tt := range []struct {
		hour int
		day  string
	}{{7, "2026-12-31"}, {8, "2027-01-01"}, {23, "2027-01-01"}} {
		now := time.Date(2026, 12, 31, tt.hour, 0, 0, 0, vnZone)
		in, h := sample.replay(now, "id", "HM-822789-LIGHT-PINK")
		if h.Date != tt.day || !in.cutoff.After(now) || len(h.Points) != 28 || in.total[27] != 1 || in.total[26] != 0 {
			t.Fatal(h)
		}
		for i, p := range h.Points {
			if p.Date != in.cutoff.AddDate(0, 0, i-28).Format(time.DateOnly) || p.Sold != in.total[i] {
				t.Fatal(i, p)
			}
		}
	}
}
