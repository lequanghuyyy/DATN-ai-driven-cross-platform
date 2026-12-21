package ai

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// modeWorld is one SKU on two channels: Lazada sells six a day, Shopify one, for 28 days.
func modeWorld(stock int64, mode string) *skuInputs {
	in := &skuInputs{variantID: "v", sku: "TEE-RED-M", budget: stock, ats: stock, stockMode: mode, perChannel: map[string][]float64{}, n: 28,
		listings: []dbgen.VariantSKUTransferListingsRow{
			{ListingID: "listing-a", ChannelCode: "lazada", ChannelStatus: "connected", Quota: 5, InSync: true},
			{ListingID: "listing-b", ChannelCode: "shopify", ChannelStatus: "connected", Quota: 5, InSync: true},
		}}
	for _, l := range in.listings {
		in.listingIDs, in.channelCodes = append(in.listingIDs, l.ListingID), append(in.channelCodes, l.ChannelCode)
		daily := make([]float64, 28)
		for i := range daily {
			daily[i] = map[string]float64{"lazada": 6, "shopify": 1}[l.ChannelCode]
		}
		in.perChannel[l.ChannelCode] = daily
	}
	sort.Strings(in.listingIDs)
	sort.Strings(in.channelCodes)
	return in
}

func modeForecast(in *skuInputs, shadow SKUForecastShadow) dbgen.GetSKUForecastByPeriodRow {
	raw, _ := json.Marshal(skuForecastSnapshot{
		SKUForecastShadow: shadow, Distribution: "nb2", Dispersion: stockModeReleaseAlpha,
		Trace: SKUForecastTrace{ModelVersion: stockModeRelease, ModelSHA256: stockModeReleaseSHA},
	})
	return dbgen.GetSKUForecastByPeriodRow{ID: "f", Status: "ok", Method: SKUForecastLGBM, Expected: pgtype.Float8{Float64: 6.4, Valid: true},
		ListingIds: in.listingIDs, ChannelCodes: in.channelCodes, Shadow: raw}
}

var modeShadow = SKUForecastShadow{
	Mean7:   &SKUForecastDist{Expected: 7, Distribution: "poisson"},
	Mean7NB: &SKUForecastDist{Expected: 7, Distribution: "nb2", Dispersion: 0.43},
	LgbmNB:  &SKUForecastDist{Expected: 6.4, Distribution: "nb2", Dispersion: stockModeReleaseAlpha},
}

var modeDefaults = stockModeEnv{selected: StockModeSuggest, coefficient: stockModeLegacyCoefficient, orderDelay: stockModeDefaultDelaySecs}

func TestStockModeUsesThePublishedMethodAndReleaseCoefficient(t *testing.T) {
	in := modeWorld(2, StockModeSplit)
	row := modeForecast(in, modeShadow)
	env := modeDefaults
	env.coefficient = 40
	_, _, detail := buildStockModeAdvice(in, row, env, false)
	if detail.Coefficient != 5 || detail.ForecastSource != "lgbm_nb" || detail.ModelSHA256 != stockModeReleaseSHA || *detail.Dispersion != stockModeReleaseAlpha {
		t.Fatalf("release: %+v", detail)
	}
	// A legacy snapshot has no trace. Its source must still match the published number.
	row.Shadow, _ = json.Marshal(modeShadow)
	for _, method := range []string{SKUForecastMean7, SKUForecastPoisson, SKUForecastLGBM} {
		row.Method = method
		_, _, detail = buildStockModeAdvice(in, row, env, false)
		if detail.ForecastSource != method || *detail.Expected != row.Expected.Float64 || detail.Coefficient != 40 {
			t.Fatalf("legacy %s snapshot used another source: %+v", method, detail)
		}
	}
	row.Shadow = []byte("{}")
	if _, ok := stockModeForecast(row); ok {
		t.Fatal("LightGBM without a spread cannot drive a decision")
	}
}

func TestMean7FallbackTraceAndQuantiles(t *testing.T) {
	f := mean7Fallback(&skuInputs{n: 8, total: []float64{500, 1, 1, 1, 1, 1, 1, 1}}, "forecast_service_unavailable")
	if f.Method != "mean7" || f.Expected != 7.5/7 || f.P10 != 0 || f.P50 != 1 || f.P90 != 2 || f.ModelSHA256 != "" || f.FallbackReason != "forecast_service_unavailable" {
		t.Fatalf("fallback: %+v", f)
	}
	f.Method, f.ModelVersion, f.Distribution, f.Dispersion = SKUForecastLGBM, stockModeRelease, "nb2", stockModeReleaseAlpha
	if validSKUAnswer(f, SKUForecastLGBM, 8) {
		t.Fatal("release without matching hash accepted")
	}
	f.ModelSHA256 = stockModeReleaseSHA
	if !validSKUAnswer(f, SKUForecastLGBM, 8) {
		t.Fatal("valid release rejected")
	}
	f.Dispersion = .31
	if validSKUAnswer(f, SKUForecastLGBM, 8) {
		t.Fatal("wrong dispersion accepted")
	}
}

func TestDuplicateChannelCannotDriveStockMode(t *testing.T) {
	in := modeWorld(50, StockModeSplit)
	in.listings[1].ChannelCode = in.listings[0].ChannelCode
	in.channelCodes = in.channelCodes[:1]
	mode, reason, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false)
	if mode != StockModeSplit || reason != SKUBlockDuplicateChannel || detail.Gap != nil {
		t.Fatalf("duplicate channel: %s %s", mode, reason)
	}
}

func TestStockModeAdviceWithPlentyOfStockIsShared(t *testing.T) {
	in := modeWorld(60, StockModeSplit)
	mode, reason, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false)
	if mode != StockModeShared || reason != StockModeReasonRule {
		t.Fatalf("60 units against about 6 a day: %s (%s)", mode, reason)
	}
	if detail.Stock != 60 || detail.ForecastSource != "lgbm_nb" || *detail.Expected != 6.4 || detail.Coefficient != 5 || detail.DelaySeconds != 300 || detail.PushMeasured {
		t.Fatalf("stored figures: %+v", detail)
	}
	if detail.Gap == nil || *detail.Gap > 0 || *detail.SellOutChance > 0.01 {
		t.Fatalf("gap %v, sell-out chance %v", detail.Gap, detail.SellOutChance)
	}
	var parts int64
	for _, c := range detail.Channels {
		if c.QuotaIfSplit == nil || c.QuotaNow != 5 {
			t.Fatalf("channel %+v", c)
		}
		parts += *c.QuotaIfSplit
	}
	if parts != 60 {
		t.Fatalf("the parts shown for a split add up to %d, not the stock", parts)
	}
	if a, b := detail.Channels[0], detail.Channels[1]; a.Channel != "lazada" || !(a.Share > 0.8) || !closeTo(a.Share+b.Share, 1) {
		t.Fatalf("shares %v / %v, want Lazada with most of the sales", a.Share, b.Share)
	}
}

func TestStockModeAdviceWithTheLastUnitsAndASlowSyncIsSplit(t *testing.T) {
	in := modeWorld(2, StockModeShared)
	env := modeDefaults
	env.orderDelay = 3600
	mode, reason, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, false)
	if mode != StockModeSplit || reason != StockModeReasonRule || !(*detail.Gap > 0) || !(*detail.SellOutChance > 0.9) {
		t.Fatalf("2 units against about 6 a day with a 60-minute delay: %s (%s) %+v", mode, reason, detail)
	}
	if got := []int64{*detail.Channels[0].QuotaIfSplit, *detail.Channels[1].QuotaIfSplit}; !reflect.DeepEqual(got, []int64{1, 1}) {
		t.Fatalf("parts %v, want one unit on each channel", got)
	}
	// The same SKU with the default 5-minute delay stays shared: the delay is what makes the last units risky.
	if mode, _, _ := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false); mode != StockModeShared {
		t.Fatalf("with a 5-minute delay: %s, want shared", mode)
	}
}

func TestStockModeAdviceAddsTheMeasuredPushDelayOfTheSlowestChannel(t *testing.T) {
	in := modeWorld(2, StockModeSplit)
	p95 := func(ms float64, samples int64) ChannelProfile {
		return ChannelProfile{LatencySamples: samples, LatencyP95Ms: &ms}
	}
	env := modeDefaults
	env.profiles = map[string]ChannelProfile{"lazada": p95(90_000, 40), "shopify": p95(1_200, 40), "tiki": p95(900_000, 40)}
	_, _, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, false)
	if !detail.PushMeasured || detail.PushDelay != 90 || detail.OrderDelay != 300 || detail.DelaySeconds != 390 {
		t.Fatalf("delay = %+v, want 300 s for orders plus Lazada's 90 s (Tiki does not sell this SKU)", detail)
	}
	// Too few deliveries to trust: only the configured order delay is used, and the advice says it was not measured.
	env.profiles = map[string]ChannelProfile{"lazada": p95(90_000, 3)}
	if _, _, detail = buildStockModeAdvice(in, modeForecast(in, modeShadow), env, false); detail.PushMeasured || detail.DelaySeconds != 300 {
		t.Fatalf("a p95 from 3 samples was used: %+v", detail)
	}
}

func TestStockModeAdviceWithoutEvidenceDoesNotRunTheRule(t *testing.T) {
	// No stock: there is nothing to protect or to strand, so the SKU keeps the mode it has.
	for _, current := range []string{StockModeShared, StockModeSplit} {
		in := modeWorld(0, current)
		mode, reason, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false)
		if mode != current || reason != StockModeReasonNoStock || detail.Gap != nil {
			t.Fatalf("no stock in %s mode: %s (%s)", current, mode, reason)
		}
	}
	// Insufficient evidence cannot change the current mode.
	in := modeWorld(3, StockModeSplit)
	row := modeForecast(in, modeShadow)
	row.Status, row.Shadow = "insufficient_history", []byte("{}")
	if mode, reason, detail := buildStockModeAdvice(in, row, modeDefaults, false); mode != StockModeSplit || reason != StockModeReasonNoHistory || detail.Expected != nil {
		t.Fatalf("no forecast: %s (%s)", mode, reason)
	}
	// Nothing sold on any channel: the shares would be the smoothing term alone, which is not evidence.
	in = modeWorld(3, StockModeSplit)
	for code := range in.perChannel {
		in.perChannel[code] = make([]float64, 28)
	}
	if mode, reason, _ := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false); mode != StockModeSplit || reason != SKUBlockNoSalesEvidence {
		t.Fatalf("no sales: %s (%s)", mode, reason)
	}
	// The listings changed after the forecast was published: keep the mode, say why.
	in = modeWorld(3, StockModeSplit)
	row = modeForecast(in, modeShadow)
	row.ListingIds = []string{"listing-a", "listing-z"}
	if mode, reason, _ := buildStockModeAdvice(in, row, modeDefaults, false); mode != StockModeSplit || reason != SKUBlockScopeChange {
		t.Fatalf("changed listings: %s (%s)", mode, reason)
	}
}

func TestStockModeWeightsFollowTheForecastWhenAvailable(t *testing.T) {
	in := modeWorld(10, StockModeShared)
	detail := StockModeDetail{Channels: []StockModeChannel{{ListingID: "listing-a", Channel: "lazada", Share: 0.8}, {ListingID: "listing-b", Channel: "shopify", Share: 0.2}}}
	// Without a forecast the parts follow the shares: each channel first gets one unit, the other eight follow the
	// shares (6.4 and 1.6), the odd unit goes to the larger remainder: 7 and 3, exactly what SplitQuota gives.
	if got := stockModeWeights(in, detail); !reflect.DeepEqual(got, map[string]int64{"lazada": 7, "shopify": 3}) {
		t.Fatalf("weights for 10 units = %v, want 7 and 3", got)
	}
	// With the forecast stored in the advice (about 6 a day), the parts are divided by it: Shopify sells about 1.2 a
	// day and rarely a 3rd unit, so the 8th goes to Lazada.
	mu, alpha := 6.0, 0.3
	detail.Expected, detail.Dispersion = &mu, &alpha
	if got := stockModeWeights(in, detail); !reflect.DeepEqual(got, map[string]int64{"lazada": 8, "shopify": 2}) {
		t.Fatalf("weights for 10 units with the forecast = %v, want 8 and 2", got)
	}
	// One unit: it goes to the busy channel and the other gets no weight (a plan weight must be positive).
	in.budget = 1
	if got := stockModeWeights(in, detail); !reflect.DeepEqual(got, map[string]int64{"lazada": 1}) {
		t.Fatalf("weights for 1 unit = %v", got)
	}
	// Stock ran out between the advice and the click: keep the proportions for when stock returns.
	in.budget = 0
	if got := stockModeWeights(in, detail); !reflect.DeepEqual(got, map[string]int64{"lazada": 800, "shopify": 200}) {
		t.Fatalf("weights without stock = %v", got)
	}
	if got := stockModeWeights(in, StockModeDetail{Channels: []StockModeChannel{{ListingID: "listing-a"}, {ListingID: "listing-b"}}}); got != nil {
		t.Fatalf("weights without any share = %v, want none so the plan splits equally", got)
	}
}

// A SKU that is split and stays split gets today's parts again when the parts it holds have drifted (AI-02): without
// this, a channel that sold its part stays at zero until the next restock while the other still holds stock.
func TestStockModeAdviceResplitsSplitStockWhosePartsDrifted(t *testing.T) {
	env := modeDefaults
	env.orderDelay = 3600
	world := func(mode string, lazada, shopify int64) *skuInputs {
		in := modeWorld(lazada+shopify, mode)
		in.listings[0].Quota, in.listings[1].Quota = lazada, shopify
		return in
	}
	// Lazada sold its part down to 1 while Shopify, which sells one a day, still holds 7.
	in := world(StockModeSplit, 1, 7)
	// At k=5 this case now favours shared stock at one hour. A longer delay makes a resplit worthwhile.
	if mode, _, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, true); mode != StockModeShared || detail.Coefficient != 5 || detail.Resplit {
		t.Fatalf("one hour, released model: %s, k=%g, resplit=%v", mode, detail.Coefficient, detail.Resplit)
	}
	env.orderDelay = 4 * 3600
	mode, reason, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, true)
	if mode != StockModeSplit || reason != StockModeReasonRule {
		t.Fatalf("8 units, about 6 a day, a four-hour delay: %s (%s)", mode, reason)
	}
	parts := []int64{*detail.Channels[0].QuotaIfSplit, *detail.Channels[1].QuotaIfSplit}
	if !detail.Resplit || parts[0]+parts[1] != 8 || parts[0] <= parts[1] {
		t.Fatalf("resplit %v, today's parts %v: want Lazada to get most of the 8 back", detail.Resplit, parts)
	}
	// Parts already equal to today's: nothing to do.
	in = world(StockModeSplit, parts[0], parts[1])
	if _, _, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, true); detail.Resplit {
		t.Fatalf("parts %v already in place, still marked for a resplit", parts)
	}
	// A shared SKU that should be split changes mode; that is not a resplit.
	in = world(StockModeShared, 1, 7)
	if mode, _, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, true); mode != StockModeSplit || detail.Resplit {
		t.Fatalf("shared to split: %s, resplit %v", mode, detail.Resplit)
	}
	// A split SKU that should be shared changes mode too.
	in = world(StockModeSplit, 50, 10)
	if mode, _, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false); mode != StockModeShared || detail.Resplit {
		t.Fatalf("split to shared: %s, resplit %v", mode, detail.Resplit)
	}
	// A seller hold prevents a resplit even when the remaining parts have drifted.
	in = world(StockModeSplit, 1, 5)
	in.ats, in.held = 8, 2
	if mode, _, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, true); mode != StockModeSplit || detail.Resplit {
		t.Fatalf("with stock held back: %s, resplit %v", mode, detail.Resplit)
	}
	// Two listings on the same channel code: the plan's weights are per code and cannot give each its own part.
	in = world(StockModeSplit, 1, 7)
	in.listings[1].ChannelCode = "lazada"
	in.channelCodes = []string{"lazada", "lazada"}
	if _, _, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), env, true); detail.Resplit {
		t.Fatalf("two listings on one channel code were marked for a resplit")
	}
}

func TestStockModeStatusReadsTheLiveModeAndThePlan(t *testing.T) {
	for _, c := range []struct {
		current, recommended, plan, lastError string
		resplit                               bool
		want                                  string
	}{
		{"split", "shared", "", "", false, "suggested"},
		{"split", "shared", "applying", "", false, "applying"},
		{"shared", "shared", "completed", "", false, "in_effect"},
		{"shared", "shared", "", "", false, "in_effect"},
		{"split", "shared", "failed", "", false, "failed"},
		{"split", "shared", "paused", "", false, "failed"},
		{"split", "shared", "", "plan_blocked", false, "failed"},
		// The plan finished but somebody switched the SKU back afterwards: it is a suggestion again.
		{"split", "shared", "completed", "", false, "suggested"},
		// Split and staying split, but today's parts are not in place yet.
		{"split", "split", "", "", false, "in_effect"},
		{"split", "split", "", "", true, "suggested"},
		{"split", "split", "applying", "", true, "applying"},
		{"split", "split", "completed", "", true, "in_effect"},
		{"split", "split", "blocked", "", true, "failed"},
		{"split", "split", "", "plan_blocked", true, "failed"},
		// The SKU was switched to shared after the advice: it is a change of mode again, not a resplit.
		{"shared", "split", "", "", true, "suggested"},
	} {
		if got := stockModeStatus(c.current, c.recommended, c.plan, c.lastError, c.resplit); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestStockModeSettingAcceptsOnlyItsTwoNumbers(t *testing.T) {
	clean, err := validateParams(FeatureStockMode, StockModeSuggest, map[string]any{StockModeParamCoefficient: 40.0, StockModeParamDelay: 60.0})
	if err != nil || clean[StockModeParamCoefficient] != 40.0 || clean[StockModeParamDelay] != 60.0 {
		t.Fatalf("valid params: %v %v", clean, err)
	}
	for name, params := range map[string]map[string]any{
		"coefficient below 1":  {StockModeParamCoefficient: 0.5},
		"coefficient too big":  {StockModeParamCoefficient: 5000.0},
		"negative delay":       {StockModeParamDelay: -1.0},
		"delay above one day":  {StockModeParamDelay: 100000.0},
		"text for a number":    {StockModeParamCoefficient: "20"},
		"an unknown parameter": {"threshold": 3.0},
	} {
		if _, err := validateParams(FeatureStockMode, StockModeAuto, params); !errors.Is(err, ErrBadParams) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := validateParams(FeatureStockMode, StockModeOff, map[string]any{StockModeParamCoefficient: 20.0}); !errors.Is(err, ErrBadParams) {
		t.Errorf("parameters saved with the feature switched off: %v", err)
	}
	if got := paramNumber(map[string]any{}, StockModeParamCoefficient, 20); got != 20 {
		t.Errorf("default coefficient = %v", got)
	}
}

func TestForecastIsSeparateFromModeEligibility(t *testing.T) {
	cases := []struct {
		name, reason string
		change       func(*skuInputs)
	}{
		{"no listing", "no_listing", func(i *skuInputs) { i.listings = nil; i.channelCodes = []string{"hm-history"} }},
		{"one", "single_listing", func(i *skuInputs) { i.listings = i.listings[:1]; i.channelCodes = i.channelCodes[:1] }},
		{"joining", "not_in_sync", func(i *skuInputs) { i.notInSync = true }},
		{"unknown", "quota_unknown", func(i *skuInputs) { i.quotaUnknown = true }},
		{"over budget", "invalid_quota", func(i *skuInputs) { i.invalidQuota = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i := modeWorld(22, StockModeShared)
			tc.change(i)
			got, why, d := buildStockModeAdvice(i, modeForecast(i, modeShadow), stockModeEnv{}, false)
			if got != StockModeShared || why != tc.reason || d.Expected == nil || d.Gap != nil {
				t.Fatalf("mode %s reason %s detail %+v", got, why, d)
			}
		})
	}
}
