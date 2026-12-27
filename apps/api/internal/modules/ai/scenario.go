package ai

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// JSON null is missing evidence, never an observed zero.
type scenarioCount int

func (n *scenarioCount) UnmarshalJSON(b []byte) error {
	var v int
	if string(b) == "null" || json.Unmarshal(b, &v) != nil || v < 0 || v > 10000 {
		return ErrValidation
	}
	*n = scenarioCount(v)
	return nil
}

type scenarioDay struct {
	Date     string         `json:"date"`
	Quantity *scenarioCount `json:"quantity"`
}

type scenarioColumn struct {
	ID      string          `json:"channel_id"`
	Percent *scenarioCount  `json:"percent,omitempty"`
	After   *scenarioCount  `json:"after_day_14,omitempty"`
	Daily   []scenarioCount `json:"daily,omitempty"`
}

type scenarioInput struct {
	SimulatedReceipt scenarioCount    `json:"simulated_receipt,omitempty"`
	Variant          string           `json:"variant_id"`
	Version          string           `json:"snapshot_version"`
	SKU              string           `json:"sku"`
	Target           string           `json:"target_date"`
	Source           string           `json:"source"`
	Dataset          string           `json:"dataset_version,omitempty"`
	Seed             *int32           `json:"seed"`
	Days             []scenarioDay    `json:"days"`
	Channels         []scenarioColumn `json:"channels"`
}

type scenarioAdvice struct {
	Recommendation string `json:"recommendation"`
	Reason         string `json:"reason"`
}

type scenarioResult struct {
	BeforeReceipt  *scenarioAdvice      `json:"before_receipt,omitempty"`
	ReviewKey      string               `json:"review_key,omitempty"`
	Source         string               `json:"source"`
	CanApply       bool                 `json:"can_apply"`
	ReadAt         time.Time            `json:"read_at"`
	Variant        scenarioVariant      `json:"variant"`
	Input          scenarioInput        `json:"input"`
	Generator      string               `json:"generator"`
	History        map[string][]float64 `json:"history_by_channel_id"`
	MissingDelay   []string             `json:"missing_delay"`
	Forecast       *SKUForecastResult   `json:"forecast"`
	Recommendation string               `json:"recommendation"`
	Reason         string               `json:"reason"`
	Detail         StockModeDetail      `json:"detail"`
	Sparse         bool                 `json:"sparse"`
}

func scenarioSeries(p scenarioInput, v scenarioVariant) (*skuInputs, error) {
	if p.SimulatedReceipt < 0 || p.SimulatedReceipt > 10000 || v.Budget >= math.MaxInt64-int64(p.SimulatedReceipt) {
		return nil, ErrValidation
	}
	target, err := time.Parse(time.DateOnly, p.Target)
	n := len(p.Days)
	if err != nil || target.Year() < 1900 || n == 0 || n > skuLookback || len(p.Channels) != len(v.Channels) || len(v.Channels) < 1 || len(v.Channels) > SKUMaxListings || p.SKU != v.SKU ||
		(p.Source != "synthetic" && p.Source != "hm_user" && p.Source != "manual") ||
		p.Seed == nil || *p.Seed < 0 || *p.Seed > 2147483646 {
		return nil, ErrValidation
	}
	// Check source metadata without making a provenance claim about user-supplied quantities.
	if p.Source == "hm_user" {
		if _, err := hex.DecodeString(p.Dataset); err != nil || len(p.Dataset) != 64 || !strings.HasPrefix(v.SKU, "HM-") {
			return nil, ErrValidation
		}
	} else if p.Dataset != "" {
		return nil, ErrValidation
	}
	in := &skuInputs{variantID: v.ID, sku: v.SKU, cutoff: target, budget: v.Budget, stockMode: v.Mode, held: v.Held, n: n, total: make([]float64, n), perChannel: map[string][]float64{}}
	cols := map[string]scenarioColumn{}
	direct := p.Source == "manual"
	change := p.Channels[0].After != nil
	var first, last int
	for _, col := range p.Channels {
		if _, ok := cols[col.ID]; ok {
			return nil, ErrValidation
		}
		cols[col.ID] = col
		if direct {
			if col.Percent != nil || col.After != nil || len(col.Daily) != n {
				return nil, ErrValidation
			}
			continue
		}
		if col.Percent == nil || (col.After != nil) != change || col.Daily != nil {
			return nil, ErrValidation
		}
		first += int(*col.Percent)
		if change {
			last += int(*col.After)
		}
	}
	if !direct && (first != 100 || (change && (last != 100 || n <= 14))) {
		return nil, ErrValidation
	}
	for _, l := range v.Channels {
		if _, ok := cols[l.ID]; !ok {
			return nil, ErrValidation
		}
		in.listings = append(in.listings, dbgen.VariantSKUTransferListingsRow{ListingID: l.Listing, ChannelCode: l.Code, Quota: l.Quota, InSync: true})
		in.channelCodes = append(in.channelCodes, l.Code)
		in.perChannel[l.Code] = make([]float64, n)
	}
	// Sample once per unit, in the stable server-side order, irrespective of JSON order.
	rng := rand.New(rand.NewSource(int64(*p.Seed)))
	for i, d := range p.Days {
		if d.Quantity == nil || d.Date != target.AddDate(0, 0, i-n).Format(time.DateOnly) {
			return nil, ErrValidation
		}
		qty := int(*d.Quantity)
		in.total[i] = float64(qty)
		if direct {
			sum := 0
			for _, l := range v.Channels {
				q := cols[l.ID].Daily[i]
				in.perChannel[l.Code][i] = float64(q)
				sum += int(q)
			}
			if sum != qty {
				return nil, ErrValidation
			}
			continue
		}
		for j := 0; j < qty; j++ {
			draw := rng.Intn(100)
			for _, l := range v.Channels {
				col := cols[l.ID]
				pct := col.Percent
				if change && i >= 14 {
					pct = col.After
				}
				draw -= int(*pct)
				if draw < 0 {
					in.perChannel[l.Code][i]++
					break
				}
			}
		}
	}
	return in, nil
}

type scenarioForecaster interface {
	ForecastSKUs(context.Context, string, string, []SKUForecastItem) (map[string]SKUForecastResult, error)
}

func runScenario(ctx context.Context, p scenarioInput, v scenarioVariant, snap scenarioSnapshot, model scenarioForecaster) (scenarioResult, error) {
	in, err := scenarioSeries(p, v)
	if err != nil {
		return scenarioResult{}, err
	}
	res := scenarioResult{Source: "SIMULATED", ReadAt: snap.At, Input: p, Variant: v, Generator: "multinomial-go-v1", History: map[string][]float64{}, MissingDelay: []string{}}
	if v.Virtual {
		// Virtual channels have no measured connector latency.
		snap.env.profiles = nil
	}
	if p.Source == "manual" {
		res.Generator = "manual"
	}
	for _, l := range v.Channels {
		res.History[l.ID] = in.perChannel[l.Code]
		if !snap.env.profiles[l.Code].Measured() {
			res.MissingDelay = append(res.MissingDelay, l.Code)
		}
	}
	active := 0
	for _, q := range in.total {
		if q > 0 {
			active++
		}
	}
	res.Sparse = active*2 < in.n
	f := SKUForecastResult{Status: "insufficient_history", Key: v.ID, PeriodsUsable: in.n, Needed: skuMinCommon, LowConfidence: true}
	if in.n >= skuMinCommon && active > 0 {
		item := SKUForecastItem{Key: v.ID, History: in.total, Weekday: (int(in.cutoff.Weekday()) + 6) % 7}
		if model == nil {
			return res, ErrProviderFailed
		}
		out, err := model.ForecastSKUs(ctx, p.Target, SKUForecastLGBM, []SKUForecastItem{item})
		f = out[v.ID]
		if err != nil || f.Key != v.ID || !validSKUAnswer(f, SKUForecastLGBM, in.n) {
			return res, ErrProviderFailed
		}
		f.LowConfidence = f.LowConfidence || in.n < skuLookback
		f.RequestedMethod = SKUForecastLGBM
		if f.Method == SKUForecastMean7 && f.FallbackReason == "" {
			f.FallbackReason = "model_fallback"
		}
		f.ID = ""
		res.Forecast = &f
	}
	advise := func(previousSplit bool) {
		res.Recommendation, res.Reason, res.Detail = calculateStockMode(in, &f, snap.env, previousSplit, true)
		if active == 0 && in.n >= skuMinCommon {
			res.Reason = SKUBlockNoSalesEvidence
		}
	}
	advise(false)
	if p.SimulatedReceipt > 0 {
		// Assume the first recommendation was followed, without touching the real snapshot.
		res.BeforeReceipt = &scenarioAdvice{Recommendation: res.Recommendation, Reason: res.Reason}
		in.budget += int64(p.SimulatedReceipt)
		snap.env.restock = true
		advise(res.Recommendation == StockModeSplit)
	}
	return res, nil
}
