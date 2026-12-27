package ai

import "testing"

func TestSimulatedRestockRequiresEntireVerifiedScope(t *testing.T) {
	const sku = "HM-634426-WHITE"
	s := new(Service).WithRestockSimulations(nil)
	r := replaySnapshot{SKU: sku, Forecast: SKUForecastResult{Status: "ok", Method: SKUForecastMean7, SKUForecastDist: SKUForecastDist{Expected: 3}},
		Links: []replayLink{{Code: "shopify", Environment: "sandbox", Verified: true}, {Code: "woocommerce", Environment: "development", Verified: true}}}
	if reason := s.replayBlock(r); reason != "" {
		t.Fatal(reason)
	}
	r.Links = append(r.Links, replayLink{Code: "tiki", Environment: "production", Verified: true}, replayLink{Code: "lazada", Environment: "production", Verified: true})
	if s.replayBlock(r) == "" {
		t.Fatal("production not allowlisted")
	}
	s.WithRestockSimulations([]string{sku})
	if s.replayBlock(r) == "" {
		t.Fatal("unverified model allowed for production")
	}
	r.Forecast.Method = SKUForecastLGBM
	r.Forecast.Distribution = "nb2"
	r.Forecast.Dispersion = stockModeReleaseAlpha
	r.Forecast.ModelSHA256 = stockModeReleaseSHA
	r.Forecast.ModelVersion = stockModeRelease
	if reason := s.replayBlock(r); reason != "" {
		t.Fatal(reason)
	}
	r.Links[0].Environment = "production"
	if s.replayBlock(r) == "" {
		t.Fatal("production shopify not allowed")
	}
	r.Links[0].Environment = "sandbox"
	r.Links[1].Verified = false
	if s.replayBlock(r) == "" {
		t.Fatal("one unverified channel must block whole plan")
	}
	r.Links[1].Verified = true
	r.Links[1].Code = "shopify"
	if s.replayBlock(r) == "" {
		t.Fatal("ambiguous channel shares")
	}
}

func TestSimulatedRestockPreservesDailyDemand(t *testing.T) {
	links := []replayLink{{Code: "a"}, {Code: "b"}, {Code: "c"}, {Code: "d"}}
	points := make([]SKUHistoryPoint, skuLookback+1)
	points[0].Sold, points[11].Sold, points[skuLookback-1].Sold = 1, 6, 3
	points[skuLookback].Sold = 500 // never use the forecast period itself
	for _, want := range [][]int{{6, 4}, {5, 3, 2}, {4, 3, 2, 1}} {
		daily := replayDaily(links[:len(want)], points)
		for i, units := range want {
			if sumFloats(daily[links[i].Code]) != float64(units) {
				t.Fatal(daily)
			}
		}
		for i, p := range points[:skuLookback] {
			total := 0.0
			for _, row := range daily {
				total += row[i]
			}
			if total != p.Sold {
				t.Fatalf("day %d got %f, expected %f", i, total, p.Sold)
			}
		}
	}
}
