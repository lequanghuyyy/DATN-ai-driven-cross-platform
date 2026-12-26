package ai

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// withCounter adds a shop counter that sells `daily` units a day to modeWorld's two listings.
func withCounter(in *skuInputs, daily float64) *skuInputs {
	in.counter = skuCounter{sells: true, revision: 1}
	sales := make([]float64, in.n)
	for i := range sales {
		sales[i] = daily
	}
	in.perChannel[counterChannel] = sales
	return in
}

// oneListing keeps only modeWorld's Lazada listing.
func oneListing(in *skuInputs) *skuInputs {
	in.listings, in.listingIDs, in.channelCodes = in.listings[:1], in.listingIDs[:1], in.channelCodes[:1]
	return in
}

func counterForecast(in *skuInputs) dbgen.GetSKUForecastByPeriodRow {
	row := modeForecast(in, modeShadow)
	row.ChannelCodes = in.scope()
	return row
}

func partTotal(d StockModeDetail) int64 {
	var sum int64
	for _, c := range d.Channels {
		sum += *c.QuotaIfSplit
	}
	if d.Counter != nil && d.Counter.QuotaIfSplit != nil {
		sum += *d.Counter.QuotaIfSplit
	}
	return sum
}

// The counter gets its part from the same stock: the parts of all sellers add up to it, never to more.
func TestCounterIsOneMoreSellerOfTheSameStock(t *testing.T) {
	for stock := int64(1); stock <= 40; stock++ {
		in := withCounter(modeWorld(stock, StockModeShared), 3) // Lazada 6, Shopify 1, the counter 3 a day
		if got := in.scope(); !reflect.DeepEqual(got, []string{"lazada", "pos", "shopify"}) {
			t.Fatalf("scope = %v", got)
		}
		_, reason, d := buildStockModeAdvice(in, counterForecast(in), modeDefaults, false)
		if reason != StockModeReasonRule || d.Counter == nil || d.Counter.ManagedBy != counterByAdvice || d.Counter.QuotaNow != nil || d.Counter.QuotaIfSplit == nil {
			t.Fatalf("stock %d: %s, counter %+v", stock, reason, d.Counter)
		}
		if d.Stock != stock || partTotal(d) != stock {
			t.Fatalf("stock %d: the parts add up to %d", stock, partTotal(d))
		}
		if total := d.Channels[0].Share + d.Channels[1].Share + d.Counter.Share; !closeTo(total, 1) || !(d.Counter.Share > d.Channels[1].Share && d.Counter.Share < d.Channels[0].Share) {
			t.Fatalf("shares %v / %v / %v", d.Channels[0].Share, d.Channels[1].Share, d.Counter.Share)
		}
		// The same answer as the rule and the split give for three plain sellers.
		weights := []float64{d.Channels[0].Share, d.Channels[1].Share, d.Counter.Share}
		want := ForecastSplit(stock, 6.4, stockModeReleaseAlpha, weights)
		if got := []int64{*d.Channels[0].QuotaIfSplit, *d.Channels[1].QuotaIfSplit, *d.Counter.QuotaIfSplit}; !slices.Equal(got, want) {
			t.Fatalf("stock %d: parts %v, want %v", stock, got, want)
		}
	}
	// Without counter sales nothing changes: no line, no extra delay, the listings divide everything.
	in := modeWorld(10, StockModeShared)
	if _, _, d := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false); d.Counter != nil || d.CounterDelay != nil || partTotal(d) != 10 {
		t.Fatalf("no counter: %+v", d)
	}
}

// One listing and the counter are two sellers, so the SKU gets advice. The listing's own stored mode says nothing then.
func TestOneListingAndTheCounterAreTwoSellers(t *testing.T) {
	for _, stored := range []string{StockModeShared, StockModeSplit} {
		in := withCounter(oneListing(modeWorld(60, stored)), 3)
		mode, reason, d := buildStockModeAdvice(in, counterForecast(in), modeDefaults, false)
		if mode != StockModeShared || reason != StockModeReasonRule || in.currentMode() != StockModeShared || in.sellers() != 2 || d.Resplit || partTotal(d) != 60 {
			t.Fatalf("stored %s: %s (%s), now %s, %+v", stored, mode, reason, in.currentMode(), d)
		}
		// Little stock and a slow sync: the counter gets its own part.
		env := modeDefaults
		env.orderDelay = 8 * 3600
		in = withCounter(oneListing(modeWorld(6, stored)), 3)
		mode, _, d = buildStockModeAdvice(in, counterForecast(in), env, false)
		target := in.counterTarget(mode, d.Counter)
		if mode != StockModeSplit || target == nil || target.Mode != posquota.Dedicated || target.Quota != *d.Counter.QuotaIfSplit || target.Revision != 1 || partTotal(d) != 6 {
			t.Fatalf("stored %s, 6 units: %s, target %+v, %+v", stored, mode, target, d)
		}
	}
	// Without the counter one listing still has nobody to share with.
	in := oneListing(modeWorld(6, StockModeSplit))
	if _, reason, _ := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false); reason != StockModeReasonSingle {
		t.Fatalf("one listing alone: %s", reason)
	}
}

// A quota a person fixed stays exactly as it is. The listings divide the rest and meet only the online part of the demand.
func TestQuotaFixedByHandStaysOutOfTheAdvice(t *testing.T) {
	in := withCounter(modeWorld(10, StockModeSplit), 3)
	in.ats, in.pos, in.budget = 14, 4, 10
	in.counter.dedicated, in.counter.manual, in.counter.remaining = true, true, 4
	mode, reason, d := buildStockModeAdvice(in, counterForecast(in), modeDefaults, false)
	if reason != StockModeReasonRule || d.Stock != 10 || partTotal(d) != 10 || d.CounterDelay != nil {
		t.Fatalf("%s (%s): %+v", mode, reason, d)
	}
	if d.Counter == nil || d.Counter.ManagedBy != counterByHand || *d.Counter.QuotaNow != 4 || d.Counter.QuotaIfSplit != nil || in.counterTarget(StockModeSplit, d.Counter) != nil || in.counterTarget(StockModeShared, d.Counter) != nil {
		t.Fatalf("counter = %+v", d.Counter)
	}
	online := 1 - d.Counter.Share
	weights := []float64{d.Channels[0].Share / online, d.Channels[1].Share / online}
	want := AdviseStockMode(StockModeInput{Stock: 10, Mu: 6.4 * online, Alpha: stockModeReleaseAlpha, Weights: weights, DelaySecs: 300, Coefficient: 5})
	if math.Abs(*d.SellOutChance-want.SellOutChance) > 1e-12 || !closeTo(weights[0]+weights[1], 1) {
		t.Fatalf("sell-out chance %v, want %v from the online demand alone", *d.SellOutChance, want.SellOutChance)
	}
	if got := in.onlineShare(); !closeTo(got, online) {
		t.Fatalf("online share %v, want %v", got, online)
	}
}

// A quota earlier advice gave is not a wall: what is left of it goes back into the stock that is divided this morning.
func TestQuotaGivenByAdviceIsDividedAgain(t *testing.T) {
	world := func(stock, remaining int64) *skuInputs {
		in := withCounter(modeWorld(stock-remaining, StockModeSplit), 3)
		in.ats, in.pos = stock, remaining
		in.counter.dedicated, in.counter.remaining, in.counter.returned, in.counter.revision = true, remaining, remaining, 7
		return in
	}
	env := modeDefaults
	env.orderDelay = 8 * 3600
	in := world(8, 1)
	mode, _, d := buildStockModeAdvice(in, counterForecast(in), env, true)
	if mode != StockModeSplit || d.Stock != 8 || partTotal(d) != 8 || !d.Resplit || *d.Counter.QuotaNow != 1 || *d.Counter.QuotaIfSplit < 2 {
		t.Fatalf("8 units, 1 left at the counter: %s %+v counter %+v", mode, d, d.Counter)
	}
	if target := in.counterTarget(mode, d.Counter); target == nil || target.Revision != 7 || target.Quota != *d.Counter.QuotaIfSplit {
		t.Fatalf("target %+v", target)
	}
	// Every part already in place: nothing to do.
	in = world(8, *d.Counter.QuotaIfSplit)
	in.listings[0].Quota, in.listings[1].Quota = *d.Channels[0].QuotaIfSplit, *d.Channels[1].QuotaIfSplit
	mode, _, d = buildStockModeAdvice(in, counterForecast(in), env, true)
	if mode != StockModeSplit || d.Resplit || in.counterTarget(mode, d.Counter) != nil {
		t.Fatalf("parts in place: %s, resplit %v", mode, d.Resplit)
	}
	// Plenty of stock again: everyone sells from the common stock, the counter included. That is a change of mode even
	// when the listings themselves already share.
	for _, stored := range []string{StockModeSplit, StockModeShared} {
		in = world(80, 3)
		in.stockMode = stored
		mode, _, d = buildStockModeAdvice(in, counterForecast(in), modeDefaults, false)
		target := in.counterTarget(mode, d.Counter)
		if mode != StockModeShared || in.currentMode() != StockModeSplit || d.Stock != 80 || target == nil || target.Mode != posquota.Shared || target.Quota != 0 {
			t.Fatalf("80 units, listings %s: %s, now %s, target %+v", stored, mode, in.currentMode(), target)
		}
	}
	// The counter no longer sells the SKU: its leftover part is still released, by hand-off to the listings.
	in = world(80, 3)
	in.counter.sells = false
	if mode, reason, d := buildStockModeAdvice(in, counterForecast(in), modeDefaults, false); reason != StockModeReasonRule || mode != StockModeShared || in.counterTarget(mode, d.Counter) == nil || partTotal(d) != 80 {
		t.Fatalf("idle counter: %s (%s) %+v", mode, reason, d)
	}
}

func TestCounterBlocksAdviceWhileItsQuotaIsChanging(t *testing.T) {
	in := withCounter(modeWorld(10, StockModeSplit), 3)
	in.counter.pending = true
	if mode, reason, _ := buildStockModeAdvice(in, counterForecast(in), modeDefaults, false); mode != StockModeSplit || reason != "not_in_sync" {
		t.Fatalf("pending counter: %s (%s)", mode, reason)
	}
	// A forecast made before the counter was counted does not cover its sales, so it cannot divide the stock with it.
	in = withCounter(modeWorld(10, StockModeSplit), 3)
	if _, reason, _ := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false); reason != "forecast_scope_mismatch" {
		t.Fatalf("forecast without the counter: %s", reason)
	}
}

// CounterDelay is the pair-by-pair average of the real delays, weighted by how often each pair meets.
func TestCounterDelayIsTheAverageOverPairsOfSellers(t *testing.T) {
	const order, push = 300.0, 20.0
	for _, w := range [][]float64{{0.7, 0.3}, {0.5, 0.2, 0.3}, {0.6, 0.1, 0.1, 0.2}, {0.3, 0.3, 0.3, 0.05, 0.05}, {0.8, 0.2, 0}} {
		last := len(w) - 1
		var delay, pairs float64
		for i := range w {
			for j := range w {
				if i == j {
					continue
				}
				d := order + push // listing to listing
				if j == last {
					d = order // the counter reads the system's stock, which the listing's order reaches after this long
				} else if i == last {
					d = push // the counter's sale is in the system at once and only has to be pushed
				}
				delay += w[i] * w[j] * d
				pairs += w[i] * w[j]
			}
		}
		if got := CounterDelay(order, push, w); math.Abs(got-delay/pairs) > 1e-9 {
			t.Errorf("%v: %v, want %v", w, got, delay/pairs)
		}
	}
	if got := CounterDelay(order, push, []float64{0.6, 0.4}); got != 160 {
		t.Errorf("one listing and the counter: %v, want half of 320", got)
	}
	if got := CounterDelay(order, push, []float64{0, 1}); got != 320 {
		t.Errorf("only the counter sells: %v", got)
	}
}

// The plan's weights are the listings' own parts. Without this the listings would be given the counter's units as well.
func TestWeightsWithACounterAreTheStoredParts(t *testing.T) {
	in := withCounter(modeWorld(10, StockModeSplit), 3)
	_, _, d := buildStockModeAdvice(in, counterForecast(in), modeDefaults, false)
	d.ForecastQuota = false // even advice without stored forecast parts must not spread the counter's units over the listings
	weights := stockModeWeights(in, d)
	if weights["lazada"]+weights["shopify"]+*d.Counter.QuotaIfSplit != 10 {
		t.Fatalf("weights %v and %d for the counter", weights, *d.Counter.QuotaIfSplit)
	}
}

func TestOperationalScopeCountsTheCounter(t *testing.T) {
	row := dbgen.AIOperationalListingsRow{VariantID: "a", SKU: "a", Code: "tiki", Environment: "production", Linked: true, Verified: true,
		Observed: true, Separated: pgtype.Bool{Bool: true, Valid: true}, ListingID: "l1"}
	alone, shop := row, row
	shop.VariantID, shop.SKU, shop.ListingID, shop.WithCounter = "b", "b", "l2", true
	idx := indexListings([]dbgen.AIOperationalListingsRow{alone, shop})
	if got := idx.ids(true, true); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("divisible SKUs = %v, want the one the counter also sells", got)
	}
	at := time.Date(2026, 10, 26, 1, 0, 0, 0, time.UTC)
	if !idx["b"].matches([]string{"l2"}, []string{"pos", "tiki"}, at) || !idx["b"].matches([]string{"l2"}, []string{"tiki"}, at) || idx["b"].matches([]string{"l2"}, []string{"pos"}, at) {
		t.Fatal("a forecast's listings must match with or without the counter in its scope")
	}
}
