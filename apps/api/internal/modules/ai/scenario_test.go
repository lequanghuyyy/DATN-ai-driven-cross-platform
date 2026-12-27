package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type scenarioModel struct {
	called int
	item   SKUForecastItem
	fail   bool
}

func (m *scenarioModel) ForecastSKUs(_ context.Context, cutoff, method string, items []SKUForecastItem) (map[string]SKUForecastResult, error) {
	m.called++
	if m.fail || len(items) != 1 || method != SKUForecastLGBM || cutoff != "2020-08-19" || items[0].Weekday != 2 {
		return nil, errors.New("bad call")
	}
	m.item = items[0]
	return map[string]SKUForecastResult{m.item.Key: {Key: m.item.Key, Status: "ok", Method: SKUForecastLGBM, PeriodsUsable: len(m.item.History),
		SKUForecastTrace: SKUForecastTrace{ModelVersion: stockModeRelease, ModelSHA256: stockModeReleaseSHA},
		SKUForecastDist:  SKUForecastDist{Expected: 6, Distribution: "nb2", Dispersion: stockModeReleaseAlpha, P50: 5, P90: 11}}}, nil
}

func units(n int) *scenarioCount { v := scenarioCount(n); return &v }
func scenarioFixture(n int) (scenarioInput, scenarioVariant, scenarioSnapshot) {
	target := time.Date(2020, 8, 19, 0, 0, 0, 0, time.UTC)
	seed := int32(42)
	p := scenarioInput{Variant: "v", Version: "a", SKU: "white", Seed: &seed, Target: target.Format(time.DateOnly), Source: "synthetic"}
	v := scenarioVariant{ID: "v", SKU: p.SKU, Version: "a", Mode: StockModeShared, Budget: 12}
	for _, code := range scenarioCodes {
		v.Channels = append(v.Channels, scenarioLink{ID: "id-" + code, Listing: "list-" + code, Code: code, Quota: 12})
		p.Channels = append(p.Channels, scenarioColumn{ID: "id-" + code, Percent: units(25)})
	}
	for i := 0; i < n; i++ {
		p.Days = append(p.Days, scenarioDay{target.AddDate(0, 0, i-n).Format(time.DateOnly), units(6)})
	}
	return p, v, scenarioSnapshot{Variants: []scenarioVariant{v}, env: stockModeEnv{coefficient: 20, orderDelay: 300}}
}

func TestScenarioHistoryBoundaries(t *testing.T) {
	for _, n := range []int{0, 6, 7, 14, 21, 27, 28, 29} {
		p, v, snap := scenarioFixture(n)
		m := &scenarioModel{}
		r, err := runScenario(t.Context(), p, v, snap, m)
		switch {
		case n == 0 || n > 28:
			if !errors.Is(err, ErrValidation) {
				t.Fatal(n, err)
			}
		case n < 7:
			if err != nil || r.Reason != StockModeReasonNoHistory || m.called != 0 {
				t.Fatal(n, err, r.Reason)
			}
		default:
			if err != nil || r.CanApply || r.Source != "SIMULATED" || r.Forecast.LowConfidence != (n < 28) || r.Detail.Coefficient != 5 || m.called != 1 {
				t.Fatal(n, err)
			}
			for i, q := range m.item.History {
				total := 0.0
				for _, ch := range v.Channels {
					total += r.History[ch.ID][i]
				}
				if total != q || total != 6 {
					t.Fatal("lost quantity", i)
				}
			}
		}
	}
}

func TestScenarioSamplingByIDAndManual(t *testing.T) {
	p, v, snap := scenarioFixture(28)
	m := &scenarioModel{}
	a, err := runScenario(t.Context(), p, v, snap, m)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(p.Channels)
	b, err := runScenario(t.Context(), p, v, snap, m)
	if err != nil || !reflect.DeepEqual(a.History, b.History) || !reflect.DeepEqual(a.Detail, b.Detail) {
		t.Fatal("order affected allocation", err)
	}
	*p.Seed++
	c, err := runScenario(t.Context(), p, v, snap, m)
	if err != nil || reflect.DeepEqual(a.History, c.History) || !reflect.DeepEqual(a.Forecast, c.Forecast) {
		t.Fatal("seed affected demand", err)
	}
	for i := range p.Channels {
		p.Channels[i].Percent = units(0)
		p.Channels[i].After = units(0)
	}
	p.Channels[0].Percent = units(100)
	p.Channels[1].After = units(100)
	change, err := runScenario(t.Context(), p, v, snap, m)
	if err != nil || change.History["id-tiki"][13] != 6 || change.History["id-lazada"][14] != 6 || !reflect.DeepEqual(a.Forecast, change.Forecast) {
		t.Fatal(err)
	}
	p.Source = "manual"
	for i, col := range p.Channels {
		daily := []scenarioCount{}
		for _, q := range change.History[col.ID] {
			daily = append(daily, scenarioCount(q))
		}
		p.Channels[i] = scenarioColumn{ID: col.ID, Daily: daily}
	}
	d, err := runScenario(t.Context(), p, v, snap, m)
	if err != nil || !reflect.DeepEqual(change.Detail, d.Detail) {
		t.Fatal(err)
	}
	p.Channels[0].Daily[0]--
	if _, err := scenarioSeries(p, v); err == nil {
		t.Fatal("manual mismatch")
	}
	p.Channels[0].Percent = units(25)
	if _, err := scenarioSeries(p, v); err == nil {
		t.Fatal("mixed input")
	}
}

func TestScenarioRejectInvalidAndStale(t *testing.T) {
	p, v, snap := scenarioFixture(28)
	for _, bad := range []func(*scenarioInput){
		func(p *scenarioInput) { p.Days[0].Date = p.Days[1].Date },
		func(p *scenarioInput) { p.Days[0].Quantity = nil },
		func(p *scenarioInput) { p.Channels[0].ID = p.Channels[1].ID },
		func(p *scenarioInput) { p.Channels[0].ID = "another-shop" },
		func(p *scenarioInput) { p.Channels[0].Percent = units(99) },
		func(p *scenarioInput) { p.Channels[0].After = units(5) },
		func(p *scenarioInput) { p.SKU = "green" },
		func(p *scenarioInput) { p.Source = "hm_user" },
		func(p *scenarioInput) { p.Dataset = "unexpected" },
	} {
		x, _, _ := scenarioFixture(28)
		bad(&x)
		if _, err := scenarioSeries(x, v); err == nil {
			t.Fatal("invalid input")
		}
	}
	m := &scenarioModel{}
	calls := 0
	h := ScenarioHandler{model: m, read: func(context.Context, string, bool) (scenarioSnapshot, error) {
		calls++
		if calls == 2 {
			snap.Variants[0].Version = "b"
		}
		return snap, nil
	}}
	body, _ := json.Marshal(p)
	post := func(body []byte, want int) {
		w := httptest.NewRecorder()
		h.Preview(w, httptest.NewRequest("POST", "/", bytes.NewReader(body)))
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("want %d, got %d %s", want, w.Code, w.Body)
		}
	}
	post(body, 409)
	post(body, 409)
	if m.called != 1 {
		t.Fatal("stale request reached model")
	}
	for _, bad := range []string{"-1", "0.5", "10001", "null"} {
		post(bytes.Replace(body, []byte(`"quantity":6`), []byte(`"quantity":`+bad), 1), 400)
	}
	post(bytes.Repeat([]byte(" "), 17000), 400)
	post(bytes.Replace(body, []byte("{"), []byte(`{"budget":42,`), 1), 400)
	snap.Variants[0] = v
	m.fail = true
	post(body, 503)
	m.fail = false
	post(body, 200)
}

func TestScenarioStalledTiki(t *testing.T) {
	stock := dbgen.ScenarioStocksRow{VariantID: "test", StalledPlan: "paused", Transitioning: true}
	v := checkedVariant(stock, []dbgen.ScenarioLinksRow{{Code: "tiki", Ready: false}})
	if !strings.Contains(v.Blocked, "Tiki") || v.Version != "" || v.ExecutionEnabled {
		t.Fatal(v)
	}
}

func TestScenarioCatalogScopes(t *testing.T) {
	for n := 0; n <= 4; n++ {
		p, base, snap := scenarioFixture(28)
		stock := dbgen.ScenarioStocksRow{VariantID: base.ID, SKU: "TEST-1", ProductName: "Demo", StockMode: StockModeSplit, Budget: 12}
		var rows []dbgen.ScenarioLinksRow
		for _, c := range base.Channels[:n] {
			rows = append(rows, dbgen.ScenarioLinksRow{VariantID: base.ID, Code: c.Code, Environment: "sandbox", Quota: 12 / int64(n), ChannelID: c.ID, ListingID: c.Listing, Ready: true})
		}
		v := checkedVariant(stock, rows)
		if v.Virtual != (n == 0) || v.Blocked != "" || v.Version == "" || v.ProductName != "Demo" || n > 0 && len(v.Channels) != n || n == 0 && len(v.Channels) != 4 {
			t.Fatal(n, v)
		}
		p.SKU, p.Version, p.Channels = v.SKU, v.Version, nil
		for i, c := range v.Channels {
			if n == 0 && (c.ID != "virtual:"+c.Code || c.Environment != "simulated" || c.Quota != 0) {
				t.Fatal(c)
			}
			percent := 100 / len(v.Channels)
			if i == 0 {
				percent += 100 % len(v.Channels)
			}
			p.Channels = append(p.Channels, scenarioColumn{ID: c.ID, Percent: units(percent)})
		}
		r, err := runScenario(t.Context(), p, v, snap, &scenarioModel{})
		if err != nil || r.Forecast == nil || r.CanApply || len(r.History) != len(v.Channels) {
			t.Fatal(n, err)
		}
		if n == 1 {
			if r.Reason != StockModeReasonSingle {
				t.Fatal(r.Reason)
			}
		} else {
			var total int64
			for _, c := range r.Detail.Channels {
				if c.QuotaIfSplit == nil {
					t.Fatal(n, r.Reason)
				}
				total += *c.QuotaIfSplit
			}
			if total != v.Budget {
				t.Fatal(n, total)
			}
		}
		if n == 0 {
			p.Channels[0].ID = base.Channels[0].ID
			if _, err := scenarioSeries(p, v); err == nil {
				t.Fatal("accepted real channel on virtual SKU")
			}
			stock.Published = true
			if x := checkedVariant(stock, nil); x.Virtual || x.Blocked == "" {
				t.Fatal("silently replaced missing links")
			}
		} else {
			rows[0].Environment = "simulated"
			if x := checkedVariant(stock, rows); x.Virtual || x.Blocked == "" {
				t.Fatal("mixed channel scopes")
			}
		}
	}
}

func TestScenarioStockAndZeroEvidence(t *testing.T) {
	p, v, snap := scenarioFixture(28)
	stock := dbgen.ScenarioStocksRow{VariantID: v.ID, SKU: v.SKU, StockMode: StockModeShared, Budget: 2, PosRemaining: 4, HeldOnline: 2, Published: true, VerifiedLinks: 4}
	rows := []dbgen.ScenarioLinksRow{}
	for _, c := range v.Channels {
		rows = append(rows, dbgen.ScenarioLinksRow{VariantID: v.ID, Code: c.Code, Quota: 2, ChannelID: c.ID, ListingID: c.Listing, Ready: true})
	}
	v = checkedVariant(stock, rows)
	if v.Blocked != "" || v.Budget != 2 || len(v.Channels) != 4 {
		t.Fatal(v)
	}
	if checkedVariant(stock, rows[:3]).Blocked == "" || checkedVariant(stock, append(rows, rows[1])).Blocked == "" {
		t.Fatal("partial or duplicate set")
	}
	rows[1].Ready = false
	if checkedVariant(stock, rows).Blocked == "" {
		t.Fatal("unverified")
	}
	r, err := runScenario(t.Context(), p, v, snap, &scenarioModel{})
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, c := range r.Detail.Channels {
		if c.QuotaIfSplit == nil || *c.QuotaIfSplit < 0 {
			t.Fatal(c)
		}
		sum += *c.QuotaIfSplit
	}
	if sum != 2 {
		t.Fatal(sum)
	}
	v.Budget = 0
	r, err = runScenario(t.Context(), p, v, snap, &scenarioModel{})
	if err != nil || r.Reason != StockModeReasonNoStock {
		t.Fatal(err, r.Reason)
	}
	v.Budget = 2
	for i := range p.Days {
		p.Days[i].Quantity = units(0)
	}
	r, err = runScenario(t.Context(), p, v, snap, nil)
	if err != nil || r.Reason != SKUBlockNoSalesEvidence || r.Forecast != nil || r.Detail.Channels[0].QuotaIfSplit != nil {
		t.Fatal(err, r.Reason)
	}
}

func TestOperationalScopeBeforePaging(t *testing.T) {
	live := dbgen.AIOperationalListingsRow{VariantID: "a", SKU: "a", Code: "tiki", Environment: "production", Linked: true, Verified: true, Observed: true, Separated: pgtype.Bool{Bool: true, Valid: true}, ListingID: "l1"}
	test := live
	test.VariantID = "b"
	test.SKU = "b"
	test.Environment = "sandbox"
	second := live
	second.VariantID = "b"
	second.SKU = "b"
	second.Code = "lazada"
	second.ListingID = "l2"
	sim := live
	sim.VariantID = "c"
	sim.Linked = false
	sim.Environment = "simulated"
	idx := indexListings([]dbgen.AIOperationalListingsRow{sim, test, second, live})
	if !slices.Equal(idx.ids(false, true), []string{"a"}) || len(idx.ids(true, true)) != 0 || !slices.Equal(idx.ids(true, false), []string{"b"}) {
		t.Fatal(idx)
	}
	rows := idx.currentForecasts([]dbgen.ListSKUForecastsRow{{VariantID: "b", ID: "old", Status: "ok"}}, 1, 1)
	if len(rows) != 1 || rows[0].ID != "" || rows[0].Status != "insufficient_history" {
		t.Fatal(rows)
	}
	if reason := idx.catalogReason(dbgen.StockModeCatalogRow{VariantID: "b", Status: "active", IsActive: true}, idx["b"].channels, dbgen.ListSKUModeDecisionsRow{ID: "old"}); reason != "test_channels" {
		t.Fatal(reason)
	}
}

type fallbackScenarioModel struct{}

func (fallbackScenarioModel) ForecastSKUs(_ context.Context, _ string, _ string, items []SKUForecastItem) (map[string]SKUForecastResult, error) {
	item := items[0]
	return map[string]SKUForecastResult{item.Key: {Key: item.Key, Status: "ok", Method: SKUForecastMean7, PeriodsUsable: len(item.History),
		SKUForecastTrace: SKUForecastTrace{FallbackReason: "model_unavailable"},
		SKUForecastDist:  SKUForecastDist{Expected: 2, Distribution: "poisson", P50: 2, P90: 4}}}, nil
}
func TestScenarioFallbackAndShopAccess(t *testing.T) {
	p, v, s := scenarioFixture(28)
	result, err := runScenario(t.Context(), p, v, s, fallbackScenarioModel{})
	if err != nil || result.Detail.Coefficient != stockModeLegacyCoefficient || result.Detail.ForecastSource != SKUForecastMean7 || result.Forecast.FallbackReason != "model_unavailable" {
		t.Fatal(err, result.Detail)
	}
	handler := ScenarioHandler{read: func(context.Context, string, bool) (scenarioSnapshot, error) {
		return scenarioSnapshot{}, errScenarioAccess
	}}
	w := httptest.NewRecorder()
	handler.Variants(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	body, _ := json.Marshal(p)
	w = httptest.NewRecorder()
	handler.Preview(w, httptest.NewRequest("POST", "/", bytes.NewReader(body)))
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestScenarioReceiptBoundaries(t *testing.T) {
	for _, qty := range []string{"-1", "1.2", "10001", "null", `"10"`} {
		var input scenarioInput
		if json.Unmarshal([]byte(`{"simulated_receipt":`+qty+`}`), &input) == nil {
			t.Fatal("accepted receipt", qty)
		}
	}
	p, v, s := scenarioFixture(7)
	p.SimulatedReceipt = 10000
	for i := range p.Days {
		p.Days[i].Quantity = units(0)
	}
	result, err := runScenario(t.Context(), p, v, s, nil)
	if err != nil || result.Forecast != nil || result.BeforeReceipt == nil || result.BeforeReceipt.Reason != SKUBlockNoSalesEvidence || result.Reason != SKUBlockNoSalesEvidence || result.Detail.Stock != 10012 {
		t.Fatal("receipt must not create demand", err, result.Reason)
	}
}
