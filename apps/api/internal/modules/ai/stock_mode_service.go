package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Stock mode advice in the product (AI-01).
//
// Once per 08:00 period and per SKU sold on two to four channels, the service runs the rule of stock_mode.go on the
// figures it already has (online stock, the stored 24-hour forecast with its spread, each channel's share of recent
// sales, the measured sync delay) and stores the answer. Reading the advice changes nothing. Applying it creates an
// ordinary allocation plan through the sync module, with the same checks and channel read-backs as a plan a person
// makes by hand.
const (
	// stockModeDefaultCoefficient: the value the study's validation data chose on all four datasets for the rule
	// without automatic transfers, when an oversold unit costs three lost sales.
	stockModeDefaultCoefficient = 20.0
	// stockModeDefaultDelaySecs: the study's middle scenario (five minutes) for an order to reach the system.
	stockModeDefaultDelaySecs = 300.0
	// stockModeAutoAttempts bounds how often the worker retries one SKU's change in a period.
	stockModeAutoAttempts = 3
	stockModeProfileDays  = 7
	stockModeMaxListed    = 500
	stockModeApplyBatch   = 200

	stockModeAppliedBySeller = "seller"
	stockModeAppliedByAuto   = "auto"
)

// Dispersion of the 7-day mean on the study's training data (alpha = exp(a + b*ln mu), clipped). Used only when the
// forecast service is too old to send a dispersion of its own.
const (
	stockModeFallbackA = -0.08208188849227852
	stockModeFallbackB = -0.388882233345005
)

var (
	ErrStockModeNotFound    = errors.New("no stock mode advice for this variant in the current period")
	ErrStockModeBusy        = errors.New("a stock mode change for this variant is still running")
	ErrStockModeBlocked     = errors.New("the allocation plan for this stock mode cannot be executed")
	ErrStockModeUnavailable = errors.New("stock mode changes are not available in this deployment")
	ErrStockModeOff         = errors.New("stock mode advice is switched off")
)

// StockModeApplier turns advice into a running allocation plan. It is injected so this package does not depend on
// the syncing module. weights is nil for shared stock; for split stock it maps a channel code to its part.
type StockModeApplier func(ctx context.Context, variantID string, listingIDs []string, mode string, weights map[string]int64, actor string) (planID string, err error)

// WithStockModeApplier enables applying advice (by a person or, in auto mode, by the worker). Call it before the
// worker starts.
func (s *Service) WithStockModeApplier(a StockModeApplier) *Service {
	if s != nil {
		s.modeApplier = a
	}
	return s
}

// StockModeChannel is one listing in the advice.
type StockModeChannel struct {
	ListingID string  `json:"listing_id"`
	Channel   string  `json:"channel"`
	Share     float64 `json:"share"`     // of recent sales; 0 when unknown
	QuotaNow  int64   `json:"quota_now"` // what the listing shows now
	// QuotaIfSplit is the part this listing would get; nil when the rule did not run.
	QuotaIfSplit *int64 `json:"quota_if_split"`
}

// StockModeDetail is every figure the advice was computed from, stored with it.
type StockModeDetail struct {
	Stock            int64    `json:"stock"`
	Expected         *float64 `json:"expected"`        // forecast for the 24 hours; nil without a usable forecast
	Dispersion       *float64 `json:"dispersion"`      // NB2 alpha of that forecast
	ForecastSource   string   `json:"forecast_source"` // lgbm_nb, mean7_nb or mean7
	DelaySeconds     float64  `json:"delay_seconds"`   // order delay + push delay
	OrderDelay       float64  `json:"order_delay_seconds"`
	PushDelay        float64  `json:"push_delay_seconds"`
	PushMeasured     bool     `json:"push_delay_measured"`
	Coefficient      float64  `json:"coefficient"`
	Gap              *float64 `json:"gap"`
	ExpectedOversold *float64 `json:"expected_oversold"`
	ExpectedLost     *float64 `json:"expected_lost"`
	SellOutChance    *float64 `json:"sell_out_chance"`
	PreviousSplit    bool     `json:"previous_split"`
	CatchUp          bool     `json:"catch_up"`
	// Resplit is true when the SKU was split, stays split, and the parts the channels hold differ from today's parts.
	// Applying it divides the stock again (AI-02: kept parts strand units on slow channels until the next restock).
	Resplit  bool               `json:"resplit"`
	Channels []StockModeChannel `json:"channels"`
}

// StockModeItem is one SKU's advice as the screen shows it.
type StockModeItem struct {
	ID              string `json:"id"`
	VariantID       string `json:"variant_id"`
	SKU             string `json:"sku"`
	ProductName     string `json:"product_name"`
	Color           string `json:"color"`
	Size            string `json:"size"`
	CurrentMode     string `json:"current_mode"` // as it is now, not as it was when the advice was computed
	RecommendedMode string `json:"recommended_mode"`
	Reason          string `json:"reason"`
	// Status: in_effect (already in the recommended mode), suggested, applying, or failed.
	Status     string `json:"status"`
	AppliedBy  string `json:"applied_by,omitempty"`
	AppliedAt  string `json:"applied_at,omitempty"`
	PlanID     string `json:"plan_id,omitempty"`
	PlanStatus string `json:"plan_status,omitempty"`
	LastError  string `json:"last_error,omitempty"`
	UpdatedAt  string `json:"updated_at"`
	StockModeDetail
}

type StockModeSetting struct {
	Selected     string  `json:"selected"`
	Coefficient  float64 `json:"coefficient"`
	DelaySeconds float64 `json:"delay_seconds"`
	// CanApply is false when this deployment has no allocation engine wired to the AI module.
	CanApply bool `json:"can_apply"`
}

type StockModeSummary struct {
	Total     int `json:"total"`
	SharedNow int `json:"shared_now"`
	SplitNow  int `json:"split_now"`
	ToShared  int `json:"to_shared"`
	ToSplit   int `json:"to_split"`
	// Resplit counts SKUs that stay split but whose parts should be divided again today.
	Resplit  int `json:"resplit"`
	InEffect int `json:"in_effect"`
	Applying int `json:"applying"`
}

// StockModeReport is the whole "Chế độ tồn kho" tab for one period.
type StockModeReport struct {
	Date         string           `json:"date"`
	PeriodStart  string           `json:"period_start"`
	PeriodEnd    string           `json:"period_end"`
	Current      bool             `json:"current"`
	PreviousDate string           `json:"previous_date"`
	NextDate     string           `json:"next_date,omitempty"`
	Setting      StockModeSetting `json:"setting"`
	Summary      StockModeSummary `json:"summary"`
	Items        []StockModeItem  `json:"items"`
	Advisory     string           `json:"advisory"`
}

// StockModeApplyAll is the answer of "apply every recommendation".
type StockModeApplyAll struct {
	Requested int               `json:"requested"`
	Submitted int               `json:"submitted"`
	Failed    []StockModeFailed `json:"failed"`
	Report    StockModeReport   `json:"report"`
}

type StockModeFailed struct {
	VariantID string `json:"variant_id"`
	Error     string `json:"error"`
}

const stockModeAdvisory = "Lời khuyên dựa trên dự báo 24 giờ và độ trễ đồng bộ đo được. Xem không làm đổi gì; chỉ khi bấm áp dụng (hoặc bật tự áp dụng) thì hệ thống mới tạo kế hoạch phân bổ và đẩy số tồn mới lên kênh."

// stockModeEnv is what one pass needs to know once: the saved choice, its two numbers and each channel's delay.
type stockModeEnv struct {
	selected    string
	coefficient float64
	orderDelay  float64
	profiles    map[string]ChannelProfile
	catchUp     bool
}

func paramNumber(params map[string]any, key string, fallback float64) float64 {
	if v, ok := params[key].(float64); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return fallback
}

func (s *Service) loadStockModeEnv(ctx context.Context, now time.Time) stockModeEnv {
	selected, params := s.selection(ctx, FeatureStockMode)
	env := stockModeEnv{selected: selected, coefficient: paramNumber(params, StockModeParamCoefficient, stockModeDefaultCoefficient),
		orderDelay: paramNumber(params, StockModeParamDelay, stockModeDefaultDelaySecs)}
	if selected == StockModeOff {
		return env
	}
	// A profile that cannot be read is not fatal: the configured order delay alone is then used, and the advice says so.
	if profiles, err := s.ChannelProfiles(ctx, stockModeProfileDays*24*time.Hour, now); err == nil {
		env.profiles = profiles
	}
	return env
}

func stockModeFallbackAlpha(mu float64) float64 {
	if !(mu > 0) {
		return 0
	}
	return math.Exp(math.Max(-12, math.Min(4, stockModeFallbackA+stockModeFallbackB*math.Log(mu))))
}

func usableDist(d *SKUForecastDist) bool {
	return d != nil && d.Expected > 0 && !math.IsInf(d.Expected, 0) && d.Dispersion >= 0 && !math.IsNaN(d.Dispersion) && !math.IsInf(d.Dispersion, 0)
}

// stockModeForecast picks the forecast the rule uses, in the order the study ranked them: LightGBM with its own
// spread, then the 7-day mean with a fitted spread, then the 7-day mean with the fallback spread.
func stockModeForecast(row dbgen.GetSKUForecastByPeriodRow) (mu, alpha float64, source string, ok bool) {
	if row.Status != "ok" {
		return 0, 0, "", false
	}
	var shadow SKUForecastShadow
	_ = json.Unmarshal(row.Shadow, &shadow)
	switch {
	case usableDist(shadow.LgbmNB):
		return shadow.LgbmNB.Expected, shadow.LgbmNB.Dispersion, "lgbm_nb", true
	case usableDist(shadow.Mean7NB):
		return shadow.Mean7NB.Expected, shadow.Mean7NB.Dispersion, "mean7_nb", true
	case shadow.Mean7 != nil && shadow.Mean7.Expected > 0 && !math.IsInf(shadow.Mean7.Expected, 0):
		return shadow.Mean7.Expected, stockModeFallbackAlpha(shadow.Mean7.Expected), "mean7", true
	case row.Expected.Valid && row.Expected.Float64 > 0 && !math.IsInf(row.Expected.Float64, 0):
		return row.Expected.Float64, stockModeFallbackAlpha(row.Expected.Float64), "mean7", true
	}
	return 0, 0, "", false
}

// buildStockModeAdvice is the decision for one SKU. It reads only its arguments.
func buildStockModeAdvice(in *skuInputs, row dbgen.GetSKUForecastByPeriodRow, env stockModeEnv, previousSplit bool) (recommended, reason string, detail StockModeDetail) {
	current := in.stockMode
	if current != StockModeShared {
		current = StockModeSplit
	}
	detail = StockModeDetail{Stock: in.budget, Coefficient: env.coefficient, OrderDelay: env.orderDelay, PreviousSplit: previousSplit,
		CatchUp: env.catchUp, Channels: make([]StockModeChannel, 0, len(in.listings))}
	// The other channels learn about a sale only after the slowest of them has been updated.
	for _, l := range in.listings {
		if p, ok := env.profiles[l.ChannelCode]; ok && p.Measured() {
			detail.PushMeasured = true
			detail.PushDelay = math.Max(detail.PushDelay, *p.LatencyP95Ms/1000)
		}
	}
	detail.DelaySeconds = detail.OrderDelay + detail.PushDelay

	channels := make([]SKUChannel, 0, len(in.listings))
	for _, l := range in.listings {
		channels = append(channels, SKUChannel{ID: l.ListingID, Quota: l.Quota, Daily: in.perChannel[l.ChannelCode]})
		detail.Channels = append(detail.Channels, StockModeChannel{ListingID: l.ListingID, Channel: l.ChannelCode, QuotaNow: l.Quota})
	}
	shares, _, why := skuSalesShares(channels)
	for i := range detail.Channels {
		detail.Channels[i].Share = shares[detail.Channels[i].ListingID]
	}
	mu, alpha, source, ok := stockModeForecast(row)
	if ok {
		detail.Expected, detail.Dispersion, detail.ForecastSource = &mu, &alpha, source
	}
	switch {
	case !sameStrings(row.ListingIds, in.listingIDs):
		// The listings changed after the forecast was published; the total describes another set of channels.
		return current, SKUBlockScopeChange, detail
	case !ok:
		return StockModeShared, StockModeReasonNoHistory, detail
	case why != "":
		return StockModeShared, why, detail
	case in.budget <= 0:
		return current, StockModeReasonNoStock, detail
	}
	weights := make([]float64, len(in.listings))
	for i, l := range in.listings {
		weights[i] = shares[l.ListingID]
	}
	advice := AdviseStockMode(StockModeInput{Stock: in.budget, Mu: mu, Alpha: alpha, Weights: weights, DelaySecs: detail.DelaySeconds,
		Coefficient: env.coefficient, PreviousSplit: previousSplit})
	detail.Gap, detail.ExpectedOversold, detail.ExpectedLost, detail.SellOutChance = &advice.Gap, &advice.ExpectedOversold, &advice.ExpectedLost, &advice.SellOutChance
	// The rule compared the costs with the parts of the shares alone, as in the study; the parts it would push are
	// divided by the forecast, the split the study chose (AI-02, "toiuu").
	parts := ForecastSplit(in.budget, mu, alpha, weights)
	// A split SKU that stays split is divided again only when the plan would push exactly these parts. Not when the
	// seller holds stock back: a plan with weights puts it back online. Not when two listings share a channel code: the
	// plan's weights are per code, so it cannot give each of them its own part, and the parts would never match.
	resplittable := current == StockModeSplit && advice.Mode == StockModeSplit && in.held == 0 && uniqueStrings(in.channelCodes)
	for i := range detail.Channels {
		q := parts[i]
		detail.Channels[i].QuotaIfSplit = &q
		if resplittable && detail.Channels[i].QuotaNow != q {
			detail.Resplit = true
		}
	}
	return advice.Mode, StockModeReasonRule, detail
}

// uniqueStrings is true when no value appears twice; sorted is not required.
func uniqueStrings(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// ensureStockModeAdvice stores the advice of the current period for one SKU. With recompute it replaces advice that
// nobody has applied; without, existing advice is left exactly as it was first shown.
func (s *Service) ensureStockModeAdvice(ctx context.Context, in *skuInputs, row dbgen.GetSKUForecastByPeriodRow, env stockModeEnv, recompute bool) (created bool, err error) {
	period := pgtype.Timestamptz{Time: in.cutoff, Valid: true}
	previous, err := s.repo.queries.PreviousSKUModeRecommendation(ctx, dbgen.PreviousSKUModeRecommendationParams{VariantID: in.variant, PeriodStart: period})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	recommended, reason, detail := buildStockModeAdvice(in, row, env, previous == StockModeSplit)
	encoded, err := json.Marshal(detail)
	if err != nil {
		return false, err
	}
	current := StockModeSplit
	if in.stockMode == StockModeShared {
		current = StockModeShared
	}
	var forecast pgtype.UUID
	_ = forecast.Scan(row.ID)
	_, err = s.repo.queries.InsertSKUModeDecision(ctx, dbgen.InsertSKUModeDecisionParams{VariantID: in.variant, PeriodStart: period, ForecastID: forecast,
		Strategy: StockModeStrategy, ModeAtDecision: current, RecommendedMode: recommended, Reason: reason, Detail: encoded})
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if !recompute {
		return false, nil
	}
	return false, s.repo.queries.RecomputeSKUModeDecision(ctx, dbgen.RecomputeSKUModeDecisionParams{VariantID: in.variant, PeriodStart: period, ForecastID: forecast,
		Strategy: StockModeStrategy, ModeAtDecision: current, RecommendedMode: recommended, Reason: reason, Detail: encoded})
}

// stockModeStatus: a SKU that is in the recommended mode is in effect, unless it stays split and today's parts have not
// been pushed yet (resplit); then it is a suggestion like a change of mode, until a plan for it completes.
func stockModeStatus(current, recommended, planStatus, lastError string, resplit bool) string {
	switch {
	case planStatus == "applying":
		return "applying"
	case current == recommended && (!resplit || current != StockModeSplit || planStatus == "completed"):
		return "in_effect"
	case planStatus == "failed" || planStatus == "blocked" || planStatus == "paused" || lastError != "":
		return "failed"
	}
	return "suggested"
}

func stockModeItem(r dbgen.ListSKUModeDecisionsRow) StockModeItem {
	item := StockModeItem{ID: r.ID, VariantID: r.VariantID, SKU: r.SKU, ProductName: r.ProductName, Color: r.Color, Size: r.Size,
		CurrentMode: r.CurrentMode, RecommendedMode: r.RecommendedMode, Reason: r.Reason, AppliedBy: r.AppliedBy, PlanID: r.PlanID,
		PlanStatus: r.PlanStatus, LastError: r.LastError, UpdatedAt: r.UpdatedAt.Time.UTC().Format(time.RFC3339)}
	if r.AppliedAt.Valid {
		item.AppliedAt = r.AppliedAt.Time.UTC().Format(time.RFC3339)
	}
	_ = json.Unmarshal(r.Detail, &item.StockModeDetail)
	if item.Channels == nil {
		item.Channels = []StockModeChannel{}
	}
	item.Status = stockModeStatus(r.CurrentMode, r.RecommendedMode, r.PlanStatus, r.LastError, item.Resplit)
	return item
}

// ListStockModes reads the advice of one period. date is the calendar day (Asia/Ho_Chi_Minh) the period opens on;
// empty means the period running now. It never computes anything.
func (s *Service) ListStockModes(ctx context.Context, date string, limit, offset int) (StockModeReport, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return StockModeReport{}, ErrInconsistent
	}
	if limit <= 0 || limit > stockModeMaxListed || offset < 0 {
		return StockModeReport{}, ErrValidation
	}
	start, current, err := s.skuPeriodFor(date)
	if err != nil {
		return StockModeReport{}, err
	}
	rows, err := s.repo.queries.ListSKUModeDecisions(ctx, dbgen.ListSKUModeDecisionsParams{PeriodStart: pgtype.Timestamptz{Time: start.UTC(), Valid: true},
		RowLimit: int32(limit), RowOffset: int32(offset)})
	if err != nil {
		return StockModeReport{}, err
	}
	selected, params := s.selection(ctx, FeatureStockMode)
	out := StockModeReport{Date: start.Format("2006-01-02"), PeriodStart: start.Format(time.RFC3339), PeriodEnd: start.Add(24 * time.Hour).Format(time.RFC3339),
		Current: current, PreviousDate: start.AddDate(0, 0, -1).Format("2006-01-02"), Items: make([]StockModeItem, 0, len(rows)), Advisory: stockModeAdvisory,
		Setting: StockModeSetting{Selected: selected, Coefficient: paramNumber(params, StockModeParamCoefficient, stockModeDefaultCoefficient),
			DelaySeconds: paramNumber(params, StockModeParamDelay, stockModeDefaultDelaySecs), CanApply: s.modeApplier != nil}}
	if !current {
		out.NextDate = start.AddDate(0, 0, 1).Format("2006-01-02")
	}
	for _, r := range rows {
		item := stockModeItem(r)
		out.Items = append(out.Items, item)
		out.Summary.Total++
		if item.CurrentMode == StockModeShared {
			out.Summary.SharedNow++
		} else {
			out.Summary.SplitNow++
		}
		switch {
		case item.Status == "applying":
			out.Summary.Applying++
		case item.Status == "in_effect":
			out.Summary.InEffect++
		case item.CurrentMode == item.RecommendedMode:
			out.Summary.Resplit++ // in the recommended mode but not in effect: only today's parts are missing
		case item.RecommendedMode == StockModeShared:
			out.Summary.ToShared++
		default:
			out.Summary.ToSplit++
		}
	}
	return out, nil
}

// RefreshStockModes recomputes the advice of the running period from the stock and sales as they are now. Advice that
// already became a plan is kept. It publishes missing forecasts on the way but never changes stock.
func (s *Service) RefreshStockModes(ctx context.Context) (StockModeReport, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return StockModeReport{}, ErrInconsistent
	}
	now := s.now().UTC()
	cutoff := skuCutoff(now)
	env := s.loadStockModeEnv(ctx, now)
	if env.selected == StockModeOff {
		return StockModeReport{}, ErrStockModeOff
	}
	env.catchUp = now.After(cutoff.Add(skuApprovalWindow))
	ids, err := s.repo.queries.SKUForecastCandidates(ctx)
	if err != nil {
		return StockModeReport{}, err
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return StockModeReport{}, ctx.Err()
		}
		in, err := s.gatherSKUInputs(ctx, id, cutoff)
		if err != nil || len(in.listings) < 2 || len(in.listings) > SKUMaxListings || in.quotaUnknown {
			continue
		}
		row, err := s.ensureSKUForecast(ctx, in, env.catchUp)
		if err != nil {
			continue
		}
		if _, err := s.ensureStockModeAdvice(ctx, in, row, env, true); err != nil {
			slog.Warn("stock mode advice failed", "variant_id", id, "error", err.Error())
		}
	}
	return s.ListStockModes(ctx, "", stockModeMaxListed, 0)
}

func stockModeErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrSKUStale):
		return "allocation_changed"
	case errors.Is(err, ErrStockModeBlocked):
		return "plan_blocked"
	case errors.Is(err, ErrStockModeBusy):
		return "change_running"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	}
	return "apply_failed"
}

// stockModeWeights turns the shares and the forecast stored with the advice into the weights of an allocation plan:
// today's parts for the stock as it is now (ForecastSplit), so the plan pushes what the screen showed. The plan keeps
// these weights, so units that arrive later are shared out in the same proportions until the next morning.
func stockModeWeights(in *skuInputs, detail StockModeDetail) map[string]int64 {
	shares := make(map[string]float64, len(detail.Channels))
	for _, c := range detail.Channels {
		shares[c.ListingID] = c.Share
	}
	weights := make([]float64, len(in.listings))
	var total float64
	for i, l := range in.listings {
		weights[i] = shares[l.ListingID]
		total += weights[i]
	}
	out := map[string]int64{}
	if total > 0 && in.budget > 0 {
		var mu, alpha float64 // no forecast: ForecastSplit falls back to the shares alone
		if detail.Expected != nil && detail.Dispersion != nil {
			mu, alpha = *detail.Expected, *detail.Dispersion
		}
		for i, q := range ForecastSplit(in.budget, mu, alpha, weights) {
			out[in.listings[i].ChannelCode] += q
		}
	} else {
		for i, l := range in.listings {
			out[l.ChannelCode] += int64(math.Round(weights[i] * 1000))
		}
	}
	for code, w := range out {
		if w <= 0 {
			delete(out, code) // the plan gives a channel without a weight nothing, which is what a zero part means
		}
	}
	if len(out) == 0 {
		return nil // no evidence at all: the plan falls back to equal parts
	}
	return out
}

// ApplyStockMode turns the current period's advice for one SKU into a running allocation plan. by is
// stockModeAppliedBySeller or stockModeAppliedByAuto; actor is the user id, empty for the worker.
func (s *Service) ApplyStockMode(ctx context.Context, variantID, actor, by string) (StockModeItem, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return StockModeItem{}, ErrInconsistent
	}
	variantID = strings.ToLower(strings.TrimSpace(variantID))
	if !uuidPattern.MatchString(variantID) {
		return StockModeItem{}, ErrValidation
	}
	var variant pgtype.UUID
	_ = variant.Scan(variantID)
	cutoff := skuCutoff(s.now().UTC())
	period := pgtype.Timestamptz{Time: cutoff, Valid: true}
	read := func() (StockModeItem, error) {
		rows, err := s.repo.queries.ListSKUModeDecisions(ctx, dbgen.ListSKUModeDecisionsParams{PeriodStart: period, VariantID: variant, RowLimit: 1})
		if err != nil {
			return StockModeItem{}, err
		}
		if len(rows) == 0 {
			return StockModeItem{}, ErrStockModeNotFound
		}
		return stockModeItem(rows[0]), nil
	}
	item, err := read()
	if err != nil {
		return StockModeItem{}, err
	}
	switch {
	case item.Status == "in_effect":
		return item, nil // already there; applying twice is not an error
	case item.Status == "applying":
		return item, ErrStockModeBusy
	case s.modeApplier == nil:
		return item, ErrStockModeUnavailable
	}
	in, err := s.gatherSKUInputs(ctx, variantID, cutoff)
	if err != nil {
		return item, err
	}
	fail := func(cause error) (StockModeItem, error) {
		_ = s.repo.queries.NoteSKUModeDecisionFailure(context.WithoutCancel(ctx), dbgen.NoteSKUModeDecisionFailureParams{VariantID: variant, PeriodStart: period,
			LastError: pgtype.Text{String: stockModeErrorCode(cause), Valid: true}})
		failed, readErr := read()
		if readErr != nil {
			return item, cause
		}
		return failed, cause
	}
	advised := make([]string, 0, len(item.Channels))
	for _, c := range item.Channels {
		advised = append(advised, c.ListingID)
	}
	if !sameStrings(advised, in.listingIDs) {
		// A listing joined or left after the advice was computed. The advice no longer describes this SKU.
		return fail(ErrSKUStale)
	}
	var weights map[string]int64
	if item.RecommendedMode == StockModeSplit {
		weights = stockModeWeights(in, item.StockModeDetail)
	}
	planID, err := s.modeApplier(ctx, variantID, in.listingIDs, item.RecommendedMode, weights, actor)
	if err != nil {
		return fail(err)
	}
	var plan, user pgtype.UUID
	if plan.Scan(planID) != nil {
		return fail(ErrInconsistent)
	}
	if uuidPattern.MatchString(actor) {
		_ = user.Scan(actor)
	}
	if _, err := s.repo.queries.MarkSKUModeDecisionSubmitted(ctx, dbgen.MarkSKUModeDecisionSubmittedParams{VariantID: variant, PeriodStart: period,
		PlanID: plan, AppliedBy: pgtype.Text{String: by, Valid: true}, Actor: user}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return item, err
	}
	return read()
}

// applyPendingStockModes applies every recommendation of the period that differs from the SKU's current mode, and
// every split SKU whose parts should be divided again today.
func (s *Service) applyPendingStockModes(ctx context.Context, cutoff time.Time, actor, by string, maxAttempts int32) (StockModeApplyAll, error) {
	out := StockModeApplyAll{Failed: []StockModeFailed{}}
	ids, err := s.repo.queries.SKUModeDecisionsToApply(ctx, dbgen.SKUModeDecisionsToApplyParams{PeriodStart: pgtype.Timestamptz{Time: cutoff, Valid: true},
		MaxAttempts: maxAttempts, RowLimit: stockModeApplyBatch})
	if err != nil {
		return out, err
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		out.Requested++
		if _, err := s.ApplyStockMode(ctx, id, actor, by); err != nil {
			out.Failed = append(out.Failed, StockModeFailed{VariantID: id, Error: stockModeErrorCode(err)})
			continue
		}
		out.Submitted++
	}
	return out, nil
}

// ApplyAllStockModes is the "Áp dụng tất cả" button.
func (s *Service) ApplyAllStockModes(ctx context.Context, actor string) (StockModeApplyAll, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return StockModeApplyAll{}, ErrInconsistent
	}
	if s.modeApplier == nil {
		return StockModeApplyAll{}, ErrStockModeUnavailable
	}
	out, err := s.applyPendingStockModes(ctx, skuCutoff(s.now().UTC()), actor, stockModeAppliedBySeller, math.MaxInt32)
	if err != nil {
		return out, err
	}
	out.Report, err = s.ListStockModes(ctx, "", stockModeMaxListed, 0)
	return out, err
}
