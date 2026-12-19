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
	raw, _ := json.Marshal(shadow)
	return dbgen.GetSKUForecastByPeriodRow{ID: "f", Status: "ok", Method: "mean7", Expected: pgtype.Float8{Float64: 7, Valid: true},
		ListingIds: in.listingIDs, ChannelCodes: in.channelCodes, Shadow: raw}
}

var modeShadow = SKUForecastShadow{
	Mean7:   &SKUForecastDist{Expected: 7, Distribution: "poisson"},
	Mean7NB: &SKUForecastDist{Expected: 7, Distribution: "nb2", Dispersion: 0.43},
	LgbmNB:  &SKUForecastDist{Expected: 6.4, Distribution: "nb2", Dispersion: 0.31},
}

var modeDefaults = stockModeEnv{selected: StockModeSuggest, coefficient: stockModeDefaultCoefficient, orderDelay: stockModeDefaultDelaySecs}

func TestStockModeForecastPrefersTheStudyModelThenFallsBack(t *testing.T) {
	in := modeWorld(40, StockModeSplit)
	mu, alpha, source, ok := stockModeForecast(modeForecast(in, modeShadow))
	if !ok || source != "lgbm_nb" || mu != 6.4 || alpha != 0.31 {
		t.Fatalf("with LightGBM installed: %v %v %q %v", mu, alpha, source, ok)
	}
	withoutLGBM := modeShadow
	withoutLGBM.LgbmNB = nil
	mu, alpha, source, ok = stockModeForecast(modeForecast(in, withoutLGBM))
	if !ok || source != "mean7_nb" || mu != 7 || alpha != 0.43 {
		t.Fatalf("without LightGBM: %v %v %q %v", mu, alpha, source, ok)
	}
	// A forecast service older than this feature sends no dispersion at all: the 7-day mean with the study's spread.
	mu, alpha, source, ok = stockModeForecast(modeForecast(in, SKUForecastShadow{Mean7: &SKUForecastDist{Expected: 7}}))
	if !ok || source != "mean7" || mu != 7 || !closeTo(alpha, stockModeFallbackAlpha(7)) || alpha <= 0 {
		t.Fatalf("old service: %v %v %q %v", mu, alpha, source, ok)
	}
	// A broken LightGBM figure is ignored, not trusted.
	broken := modeShadow
	broken.LgbmNB = &SKUForecastDist{Expected: 0, Dispersion: 0.3}
	if _, _, source, _ = stockModeForecast(modeForecast(in, broken)); source != "mean7_nb" {
		t.Fatalf("a zero LightGBM forecast was used: %q", source)
	}
	row := modeForecast(in, modeShadow)
	row.Status = "insufficient_history"
	if _, _, _, ok = stockModeForecast(row); ok {
		t.Fatal("a forecast without enough history was used")
	}
}

func TestStockModeAdviceWithPlentyOfStockIsShared(t *testing.T) {
	in := modeWorld(60, StockModeSplit)
	mode, reason, detail := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false)
	if mode != StockModeShared || reason != StockModeReasonRule {
		t.Fatalf("60 units against about 6 a day: %s (%s)", mode, reason)
	}
	if detail.Stock != 60 || detail.ForecastSource != "lgbm_nb" || *detail.Expected != 6.4 || detail.Coefficient != 20 || detail.DelaySeconds != 300 || detail.PushMeasured {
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
	// Demand unknown: shared, as in the study.
	in := modeWorld(3, StockModeSplit)
	row := modeForecast(in, modeShadow)
	row.Status, row.Shadow = "insufficient_history", []byte("{}")
	if mode, reason, detail := buildStockModeAdvice(in, row, modeDefaults, false); mode != StockModeShared || reason != StockModeReasonNoHistory || detail.Expected != nil {
		t.Fatalf("no forecast: %s (%s)", mode, reason)
	}
	// Nothing sold on any channel: the shares would be the smoothing term alone, which is not evidence.
	in = modeWorld(3, StockModeSplit)
	for code := range in.perChannel {
		in.perChannel[code] = make([]float64, 28)
	}
	if mode, reason, _ := buildStockModeAdvice(in, modeForecast(in, modeShadow), modeDefaults, false); mode != StockModeShared || reason != SKUBlockNoSalesEvidence {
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

func TestStockModeWeightsAreThePartsTheRuleCompared(t *testing.T) {
	in := modeWorld(10, StockModeShared)
	channels := []StockModeChannel{{ListingID: "listing-a", Channel: "lazada", Share: 0.8}, {ListingID: "listing-b", Channel: "shopify", Share: 0.2}}
	// Each channel first gets one unit, the other eight follow the shares (6.4 and 1.6), the odd unit goes to the
	// larger remainder: 7 and 3, exactly what SplitQuota gives the rule.
	if got := stockModeWeights(in, channels); !reflect.DeepEqual(got, map[string]int64{"lazada": 7, "shopify": 3}) {
		t.Fatalf("weights for 10 units = %v, want the 7 and 3 the rule compared", got)
	}
	if parts := SplitQuota(10, []float64{0.8, 0.2}); !reflect.DeepEqual(parts, []int64{7, 3}) {
		t.Fatalf("the rule's own parts are %v", parts)
	}
	// One unit: it goes to the busy channel and the other gets no weight (a plan weight must be positive).
	in.budget = 1
	if got := stockModeWeights(in, channels); !reflect.DeepEqual(got, map[string]int64{"lazada": 1}) {
		t.Fatalf("weights for 1 unit = %v", got)
	}
	// Stock ran out between the advice and the click: keep the proportions for when stock returns.
	in.budget = 0
	if got := stockModeWeights(in, channels); !reflect.DeepEqual(got, map[string]int64{"lazada": 800, "shopify": 200}) {
		t.Fatalf("weights without stock = %v", got)
	}
	if got := stockModeWeights(in, []StockModeChannel{{ListingID: "listing-a"}, {ListingID: "listing-b"}}); got != nil {
		t.Fatalf("weights without any share = %v, want none so the plan splits equally", got)
	}
}

func TestStockModeStatusReadsTheLiveModeAndThePlan(t *testing.T) {
	for _, c := range []struct{ current, recommended, plan, lastError, want string }{
		{"split", "shared", "", "", "suggested"},
		{"split", "shared", "applying", "", "applying"},
		{"shared", "shared", "completed", "", "in_effect"},
		{"shared", "shared", "", "", "in_effect"},
		{"split", "shared", "failed", "", "failed"},
		{"split", "shared", "paused", "", "failed"},
		{"split", "shared", "", "plan_blocked", "failed"},
		// The plan finished but somebody switched the SKU back afterwards: it is a suggestion again.
		{"split", "shared", "completed", "", "suggested"},
	} {
		if got := stockModeStatus(c.current, c.recommended, c.plan, c.lastError); got != c.want {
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
