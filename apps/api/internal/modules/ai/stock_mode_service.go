package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Stock mode advice in the product (AI-02).
//
// Once per 08:00 period and per SKU with at least two sellers (up to four listings, and the shop counter when it sells
// the SKU too, see sku_counter.go), the service runs the rule of stock_mode.go on the figures it already has (the stock,
// the stored 24-hour forecast with its spread, each seller's share of recent sales, the measured sync delay) and stores
// the answer. Reading the advice changes nothing. Applying it creates an ordinary allocation plan through the sync
// module, with the same checks and channel read-backs as a plan a person makes by hand.
const (
	// k=5 was validated only for the exported H&M walk-forward model and its fixed NB2 dispersion.
	stockModeRelease            = "hm_x22_last_walk_f0"
	stockModeReleaseSHA         = "730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10"
	stockModeReleaseAlpha       = 0.24253659839174654
	stockModeDefaultCoefficient = 5.0
	stockModeLegacyCoefficient  = 20.0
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

var (
	ErrStockModeNotFound    = errors.New("no stock mode advice for this variant in the current period")
	ErrStockModeBusy        = errors.New("a stock mode change for this variant is still running")
	ErrStockModeBlocked     = errors.New("the allocation plan for this stock mode cannot be executed")
	ErrStockModeUnavailable = errors.New("stock mode changes are not available in this deployment")
	ErrStockModeOff         = errors.New("stock mode advice is switched off")
)

// StockModeChange carries the quantities and the final check needed after channel reads.
type StockModeChange struct {
	VariantID  string
	ListingIDs []string
	Mode       string
	Weights    map[string]int64
	// Counter moves the shop counter to its own part or back to the common stock in the same plan; nil leaves it as is.
	Counter       *StockModeCounterTarget
	Actor         string
	Before, After map[string]int64
	BeforeStart   func() error
}

// StockModeApplier is injected so this package does not depend on the syncing module.
type StockModeApplier func(context.Context, StockModeChange) (planID string, err error)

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
	Share     float64 `json:"share"`     // of recent sales, counter included; 0 when unknown
	QuotaNow  int64   `json:"quota_now"` // what the listing shows now
	// QuotaIfSplit is the part this listing would get; nil when the rule did not run.
	QuotaIfSplit *int64 `json:"quota_if_split"`
}

// StockModeDetail is every figure the advice was computed from, stored with it.
type StockModeDetail struct {
	Simulated        bool   `json:"simulated,omitempty"`
	SimulationTarget string `json:"simulation_target,omitempty"`
	SKUForecastTrace
	Restock        bool     `json:"restock,omitempty"`
	ForecastQuota  bool     `json:"forecast_quota,omitempty"`
	Stock          int64    `json:"stock"`
	Expected       *float64 `json:"expected"`        // forecast for the 24 hours; nil without a usable forecast
	Dispersion     *float64 `json:"dispersion"`      // NB2 alpha of that forecast
	ForecastSource string   `json:"forecast_source"` // published method for this period
	DelaySeconds   float64  `json:"delay_seconds"`   // order delay + push delay
	// CounterDelay is the delay the rule used when the counter shares the stock: it learns of a sale sooner than a
	// listing does. Absent without the counter, when the rule uses DelaySeconds.
	CounterDelay     *float64 `json:"counter_delay_seconds,omitempty"`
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
	// Resplit is true when the SKU was split, stays split, and the parts held, the counter's included, differ from today's.
	// Applying it divides the stock again (AI-02: kept parts strand units on slow channels until the next restock).
	Resplit  bool               `json:"resplit"`
	Channels []StockModeChannel `json:"channels"`
	// Counter is the shop counter's line; nil when the counter does not sell this SKU.
	Counter *StockModeCounter `json:"counter,omitempty"`
}

// StockModeItem is one SKU's advice as the screen shows it.
type StockModeItem struct {
	ProductID       string `json:"product_id,omitempty"`
	MasterSKU       string `json:"master_sku,omitempty"`
	POSReserved     int64  `json:"pos_reserved,omitempty"`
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
	WithoutVariants []dbgen.StockModeProductsWithoutVariantsRow `json:"products_without_variants,omitempty"`
	Date            string                                      `json:"date"`
	PeriodStart     string                                      `json:"period_start"`
	PeriodEnd       string                                      `json:"period_end"`
	Current         bool                                        `json:"current"`
	PreviousDate    string                                      `json:"previous_date"`
	NextDate        string                                      `json:"next_date,omitempty"`
	Setting         StockModeSetting                            `json:"setting"`
	Summary         StockModeSummary                            `json:"summary"`
	Items           []StockModeItem                             `json:"items"`
	Advisory        string                                      `json:"advisory"`
}

// StockModeApplyAll reports the outcome of an explicitly selected batch or a worker pass.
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

const stockModeAdvisory = "Gợi ý dựa trên dự báo 24 giờ và độ trễ đơn hàng đã cấu hình. Hệ thống cộng thêm thời gian cập nhật trên kênh khi có đủ số đo. Chỉ khi áp dụng thủ công hoặc tự động, hệ thống mới lập kế hoạch thay đổi tồn kho."

// stockModeEnv is what one pass needs to know once: the saved choice, its two numbers and each channel's delay.
type stockModeEnv struct {
	restock       bool
	forecastQuota bool
	selected      string
	coefficient   float64
	orderDelay    float64
	profiles      map[string]ChannelProfile
	catchUp       bool
}

func paramNumber(params map[string]any, key string, fallback float64) float64 {
	if v, ok := params[key].(float64); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return fallback
}

func (s *Service) loadStockModeEnv(ctx context.Context, now time.Time) stockModeEnv {
	selected, params := s.selection(ctx, FeatureStockMode)
	env := stockModeEnv{selected: selected, coefficient: paramNumber(params, StockModeParamCoefficient, stockModeLegacyCoefficient),
		forecastQuota: os.Getenv("AI_STOCK_MODE_FORECAST_QUOTA") == "1",
		orderDelay:    paramNumber(params, StockModeParamDelay, stockModeDefaultDelaySecs)}
	if selected == StockModeOff {
		return env
	}
	// A profile that cannot be read is not fatal: the configured order delay alone is then used, and the advice says so.
	if profiles, err := s.ChannelProfiles(ctx, stockModeProfileDays*24*time.Hour, now); err == nil {
		env.profiles = profiles
	}
	return env
}

func isStockModeRelease(f *SKUForecastResult) bool {
	return f.Method == SKUForecastLGBM && f.ModelVersion == stockModeRelease && f.ModelSHA256 == stockModeReleaseSHA &&
		f.Distribution == "nb2" && math.Abs(f.Dispersion-stockModeReleaseAlpha) < 1e-12
}

// Only the published forecast drives stock decisions. A shadow is an observation for comparison.
func stockModeForecast(row dbgen.GetSKUForecastByPeriodRow) (*SKUForecastResult, bool) {
	f := forecastView(row)
	return f, usableStockForecast(f)
}

func usableStockForecast(f *SKUForecastResult) bool {
	if f.Status != "ok" || !(f.Expected > 0) || math.IsInf(f.Expected, 0) {
		return false
	}
	switch f.Method {
	case SKUForecastLGBM:
		return f.Distribution == "nb2" && f.Dispersion > 0 && !math.IsInf(f.Dispersion, 0)
	case SKUForecastMean7, SKUForecastPoisson:
		return f.Dispersion == 0
	}
	return false
}

// buildStockModeAdvice is the decision for one SKU. It reads only its arguments.
func buildStockModeAdvice(in *skuInputs, row dbgen.GetSKUForecastByPeriodRow, env stockModeEnv, previousSplit bool) (recommended, reason string, detail StockModeDetail) {
	env.catchUp = env.catchUp || row.CatchUp
	sameScope := sameStrings(row.ListingIds, in.listingIDs) && sameStrings(row.ChannelCodes, in.scope())
	return calculateStockMode(in, forecastView(row), env, previousSplit, sameScope)
}

// A scenario uses the same decision rule without publishing a forecast or reading a previous decision.
func calculateStockMode(in *skuInputs, f *SKUForecastResult, env stockModeEnv, previousSplit, sameScope bool) (recommended, reason string, detail StockModeDetail) {
	current := in.currentMode()
	// A quota the advice itself gave the counter is divided again with the rest; one fixed by hand stays out.
	stock := in.budget + in.counter.returned
	detail = StockModeDetail{Stock: stock, Coefficient: env.coefficient, OrderDelay: env.orderDelay, PreviousSplit: previousSplit,
		CatchUp: env.catchUp, Restock: env.restock, Channels: make([]StockModeChannel, 0, len(in.listings)), Counter: in.counterView()}
	// The other channels learn about a sale only after the slowest of them has been updated.
	for _, l := range in.listings {
		if p, ok := env.profiles[l.ChannelCode]; ok && p.Measured() {
			detail.PushMeasured = true
			detail.PushDelay = math.Max(detail.PushDelay, *p.LatencyP95Ms/1000)
		}
	}
	if in.demoDelay != nil {
		detail.OrderDelay = *in.demoDelay
	}
	detail.DelaySeconds = detail.OrderDelay + detail.PushDelay

	for _, l := range in.listings {
		detail.Channels = append(detail.Channels, StockModeChannel{ListingID: l.ListingID, Channel: l.ChannelCode, QuotaNow: l.Quota})
	}
	ok := usableStockForecast(f)
	if ok {
		detail.SKUForecastTrace = f.SKUForecastTrace
		detail.Expected, detail.Dispersion, detail.ForecastSource = &f.Expected, &f.Dispersion, f.Method
		if isStockModeRelease(f) {
			detail.Coefficient = stockModeDefaultCoefficient
		}
	}
	switch {
	case len(in.listings) == 0:
		return current, "no_listing", detail
	case len(in.listings) == 1 && !in.counter.divided():
		return current, StockModeReasonSingle, detail
	case len(in.listings) > SKUMaxListings:
		return current, StockModeReasonTooMany, detail
	case len(in.channelCodes) != len(in.listings):
		return current, SKUBlockDuplicateChannel, detail
	case in.quotaUnknown:
		return current, StockModeReasonQuotaUnknown, detail
	case in.notInSync, in.counter.present() && in.counter.pending:
		return current, "not_in_sync", detail
	case stock <= 0:
		return current, StockModeReasonNoStock, detail
	case in.invalidQuota:
		return current, "invalid_quota", detail
	}
	shares, _, why := skuSalesShares(in.skuChannels())
	for i := range detail.Channels {
		detail.Channels[i].Share = shares[detail.Channels[i].ListingID]
	}
	if detail.Counter != nil {
		detail.Counter.Share = shares[counterChannel]
	}
	switch {
	case !sameScope:
		// The listings changed after the forecast was published; the total describes another set of channels.
		return current, SKUBlockScopeChange, detail
	case f.Status == "insufficient_history":
		return current, StockModeReasonNoHistory, detail
	case !ok:
		return current, StockModeReasonNoForecast, detail
	case why != "":
		return current, why, detail
	}
	mu, delay := f.Expected, detail.DelaySeconds
	weights := make([]float64, len(in.listings), len(in.listings)+1)
	for i, l := range in.listings {
		weights[i] = shares[l.ListingID]
	}
	switch {
	case !in.counter.sells:
	case in.counter.manual:
		// The counter lives on its fixed quota, so the stock divided here only meets the online part of the demand.
		online := 1 - shares[counterChannel]
		mu *= online
		for i := range weights {
			weights[i] /= online
		}
	default:
		weights = append(weights, shares[counterChannel])
		delay = CounterDelay(detail.OrderDelay, detail.PushDelay, weights)
		detail.CounterDelay = &delay
	}
	input := StockModeInput{Stock: stock, Mu: mu, Alpha: f.Dispersion, Weights: weights, DelaySecs: delay,
		Coefficient: detail.Coefficient, PreviousSplit: previousSplit && !env.restock}
	parts := ForecastSplit(stock, mu, f.Dispersion, weights)
	scored := parts
	detail.ForecastQuota = env.forecastQuota || env.restock
	if !detail.ForecastQuota {
		scored = SplitQuota(stock, weights)
	}
	advice := adviseStockModeWithQuota(input, scored)
	detail.Gap, detail.ExpectedOversold, detail.ExpectedLost, detail.SellOutChance = &advice.Gap, &advice.ExpectedOversold, &advice.ExpectedLost, &advice.SellOutChance
	// A restock plan divides only the budget left after withdrawals. Manual
	// morning advice still declines to redistribute a partially held SKU.
	resplittable := current == StockModeSplit && advice.Mode == StockModeSplit && (in.held == 0 || env.restock) && uniqueStrings(in.channelCodes)
	for i := range detail.Channels {
		q := parts[i]
		detail.Channels[i].QuotaIfSplit = &q
		if resplittable && detail.Channels[i].QuotaNow != q {
			detail.Resplit = true
		}
	}
	if len(parts) > len(detail.Channels) {
		q := parts[len(detail.Channels)]
		detail.Counter.QuotaIfSplit = &q
	}
	if resplittable && in.counterTarget(advice.Mode, detail.Counter) != nil {
		detail.Resplit = true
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
	prior := dbgen.PreviousSKUModeRecommendationParams{VariantID: in.variant, PeriodStart: period}
	if s.operationalScope {
		prior.ScopeListings = in.listingIDs
		prior.ScopeChannels = in.scope()
	}
	previous, err := s.repo.queries.PreviousSKUModeRecommendation(ctx, prior)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	recommended, reason, detail := buildStockModeAdvice(in, row, env, previous == StockModeSplit)
	encoded, err := json.Marshal(detail)
	if err != nil {
		return false, err
	}
	current := in.currentMode()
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
	case planStatus == "applying" || planStatus == "projected":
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
		PlanStatus: r.PlanStatus, LastError: r.LastError, UpdatedAt: r.UpdatedAt.Time.UTC().Format(time.RFC3339Nano)}
	if r.AppliedAt.Valid {
		item.AppliedAt = r.AppliedAt.Time.UTC().Format(time.RFC3339)
	}
	_ = json.Unmarshal(r.Detail, &item.StockModeDetail)
	if item.Channels == nil {
		item.Channels = []StockModeChannel{}
	}
	item.Status = stockModeStatus(r.CurrentMode, r.RecommendedMode, r.PlanStatus, r.LastError, item.Resplit)
	if item.Restock && item.PlanStatus != "completed" && item.Status != "applying" {
		item.Status = "failed"
	}
	return item
}

// ListStockModes reads the advice of one period. date is the calendar day (Asia/Ho_Chi_Minh) the period opens on;
// empty means the period running now. It never computes anything.
func (s *Service) ListStockModes(ctx context.Context, date string, limit, offset int) (StockModeReport, error) {
	return s.listStockModes(ctx, date, limit, offset, false)
}

// The seller view pages the catalogue first. Internal approval responses can
// still fetch just the stored decisions, without paging through draft products.
func (s *Service) listStockModes(ctx context.Context, date string, limit, offset int, includeCatalog bool) (StockModeReport, error) {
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
	scope, err := s.operational(ctx)
	if err != nil {
		return StockModeReport{}, err
	}
	var items []StockModeItem
	if current && (includeCatalog || scope != nil) {
		items, err = s.catalogModes(ctx, start, scope, limit, offset)
	} else {
		items, err = s.savedModes(ctx, start, scope, limit, offset)
	}
	if err != nil {
		return StockModeReport{}, err
	}
	selected, params := s.selection(ctx, FeatureStockMode)
	out := StockModeReport{Date: start.Format("2006-01-02"), PeriodStart: start.Format(time.RFC3339), PeriodEnd: start.Add(24 * time.Hour).Format(time.RFC3339),
		Current: current, PreviousDate: start.AddDate(0, 0, -1).Format("2006-01-02"), Items: make([]StockModeItem, 0, len(items)), Advisory: stockModeAdvisory,
		Setting: StockModeSetting{Selected: selected, Coefficient: stockModeDefaultCoefficient,
			DelaySeconds: paramNumber(params, StockModeParamDelay, stockModeDefaultDelaySecs), CanApply: selected != StockModeOff && s.modeApplier != nil}}
	if !current {
		out.NextDate = start.AddDate(0, 0, 1).Format("2006-01-02")
	} else if includeCatalog && offset == 0 {
		out.WithoutVariants, err = s.repo.queries.StockModeProductsWithoutVariants(ctx, scope != nil)
		if err != nil {
			return StockModeReport{}, err
		}
	}
	for _, item := range items {
		// Pre-upgrade rows could say "switch to shared" without a rule result. Never present those
		// as pending changes in the live list. Past periods and submitted plans keep their audit trail.
		if current && item.PlanID == "" && item.Reason != StockModeReasonRule {
			item.RecommendedMode, item.Status = item.CurrentMode, "in_effect"
		}
		out.Items = append(out.Items, item)
		out.Summary.Total++
		if len(item.Channels) == 0 {
			continue
		}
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
	env.catchUp = !now.Before(cutoff.Add(skuApprovalWindow))
	ids, scope, err := s.candidates(ctx, true)
	if err != nil {
		return StockModeReport{}, err
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return StockModeReport{}, ctx.Err()
		}
		in, err := s.gatherSKUInputs(ctx, id, cutoff)
		if err != nil {
			continue
		}
		row, err := s.ensureSKUForecast(ctx, in, env.catchUp)
		if err != nil {
			continue
		}
		if scope != nil && !scope[id].matches(row.ListingIds, row.ChannelCodes, cutoff) {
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
	case errors.Is(err, ErrSKUStale), errors.Is(err, ErrStockModeNotFound):
		return "allocation_changed"
	case errors.Is(err, ErrStockModeOff):
		return "stock_mode_off"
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
	// applyStockMode has revalidated these exact parts against fresh stock and listings. With the counter the parts of
	// the listings do not add up to the stock, so only the stored ones are right.
	if detail.ForecastQuota || detail.Counter != nil {
		out := make(map[string]int64)
		for _, c := range detail.Channels {
			if c.QuotaIfSplit != nil && *c.QuotaIfSplit > 0 {
				out[c.Channel] += *c.QuotaIfSplit
			}
		}
		return out
	}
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

// Both kinds of allocation preview verify the exact targets in the decision.
func (detail StockModeDetail) targets(mode string) (before, after map[string]int64) {
	before, after = make(map[string]int64, len(detail.Channels)), make(map[string]int64, len(detail.Channels))
	for _, ch := range detail.Channels {
		before[ch.ListingID], after[ch.ListingID] = ch.QuotaNow, detail.Stock
		if mode == StockModeSplit {
			// Only called on a fresh cost-rule decision with verified parts.
			after[ch.ListingID] = *ch.QuotaIfSplit
		}
	}
	return before, after
}

// Only the morning worker may act without a reviewed row. Both paths pin the original period.
func (s *Service) applyStockMode(ctx context.Context, variantID, actor string, cutoff time.Time, reviewed *StockModeSelection) (StockModeItem, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return StockModeItem{}, ErrInconsistent
	}
	variantID = strings.ToLower(strings.TrimSpace(variantID))
	if !uuidPattern.MatchString(variantID) {
		return StockModeItem{}, ErrValidation
	}
	var variant pgtype.UUID
	_ = variant.Scan(variantID)
	now := s.now().UTC()
	if !skuCutoff(now).Equal(cutoff) {
		return StockModeItem{}, ErrSKUStale
	}
	if _, err := s.checkOperational(ctx, variantID, cutoff, true); err != nil {
		return StockModeItem{}, err
	}
	by := stockModeAppliedBySeller
	if reviewed == nil {
		by = stockModeAppliedByAuto
	}
	env := s.loadStockModeEnv(ctx, now)
	if env.selected == StockModeOff || by == stockModeAppliedByAuto && env.selected != StockModeAuto {
		return StockModeItem{}, ErrStockModeOff
	}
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
	case item.Status == "applying":
		return item, ErrStockModeBusy
	case reviewed != nil && !reviewed.matches(item):
		return item, ErrSKUStale
	case item.Status == "in_effect" || item.PlanStatus == "completed":
		return item, ErrSKUStale
	case s.modeApplier == nil:
		return item, ErrStockModeUnavailable
	}
	in, err := s.gatherSKUInputs(ctx, variantID, cutoff)
	if err != nil {
		return item, err
	}
	fail := func(cause error) (StockModeItem, error) {
		reviewedAt, _ := time.Parse(time.RFC3339Nano, item.UpdatedAt)
		_ = s.repo.queries.NoteSKUModeDecisionFailure(context.WithoutCancel(ctx), dbgen.NoteSKUModeDecisionFailureParams{VariantID: variant, PeriodStart: period,
			ReviewedAt: pgtype.Timestamptz{Time: reviewedAt, Valid: true},
			LastError:  pgtype.Text{String: stockModeErrorCode(cause), Valid: true}})
		failed, readErr := read()
		if readErr != nil {
			return item, cause
		}
		return failed, cause
	}
	// Never turn an earlier recommendation into a different plan without a fresh review.
	if item.Reason != StockModeReasonRule || in.quotaUnknown || in.notInSync || in.sellers() < 2 || len(in.listings) > SKUMaxListings {
		return fail(ErrSKUStale)
	}
	row, err := s.repo.queries.GetSKUForecastByPeriod(ctx, dbgen.GetSKUForecastByPeriodParams{VariantID: variant, PeriodStart: period})
	if err != nil {
		return item, err
	}
	recommended, reason, fresh := buildStockModeAdvice(in, row, env, item.PreviousSplit)
	if reason != StockModeReasonRule || recommended != item.RecommendedMode || fresh.Stock != item.Stock || fresh.Resplit != item.Resplit ||
		fresh.Coefficient != item.Coefficient || fresh.ForecastSource != item.ForecastSource || fresh.ForecastQuota != item.ForecastQuota ||
		len(fresh.Channels) != len(item.Channels) || in.currentMode() != item.CurrentMode || !fresh.Counter.equal(item.Counter) {
		return fail(ErrSKUStale)
	}
	for i, c := range fresh.Channels {
		previous := item.Channels[i]
		if c.ListingID != previous.ListingID || c.Channel != previous.Channel || c.QuotaNow != previous.QuotaNow || c.Share != previous.Share ||
			(recommended == StockModeSplit && (c.QuotaIfSplit == nil || previous.QuotaIfSplit == nil || *c.QuotaIfSplit != *previous.QuotaIfSplit)) {
			return fail(ErrSKUStale)
		}
	}
	checkWindow := func() error {
		now := s.now()
		if !skuCutoff(now).Equal(cutoff) {
			return ErrSKUStale
		}
		if by == stockModeAppliedByAuto {
			sold, err := s.repo.queries.VariantUnitsSince(ctx, dbgen.VariantUnitsSinceParams{VariantID: variant, Since: period})
			if err != nil {
				return err
			}
			if item.CatchUp || row.CatchUp || sold > 0 || !now.Before(cutoff.Add(skuApprovalWindow)) {
				return ErrSKUStale
			}
		}
		return nil
	}
	if err := checkWindow(); err != nil {
		return fail(err)
	}
	var weights map[string]int64
	if recommended == StockModeSplit {
		weights = stockModeWeights(in, fresh)
	}
	// A live preview may span a refresh, a settings change or the 08:00 boundary.
	beforeStart := func() error {
		if err := checkWindow(); err != nil {
			return err
		}
		selected, _ := s.selection(ctx, FeatureStockMode)
		if selected == StockModeOff || by == stockModeAppliedByAuto && selected != StockModeAuto {
			return ErrStockModeOff
		}
		latest, err := read()
		if err != nil {
			return err
		}
		if latest.Status == "applying" {
			return ErrStockModeBusy
		}
		if latest.ID != item.ID || latest.UpdatedAt != item.UpdatedAt || latest.CurrentMode != item.CurrentMode ||
			latest.RecommendedMode != item.RecommendedMode || latest.Reason != StockModeReasonRule {
			return ErrSKUStale
		}
		return nil
	}
	before, after := fresh.targets(recommended)
	planID, err := s.modeApplier(ctx, StockModeChange{VariantID: variantID, ListingIDs: in.listingIDs,
		Mode: item.RecommendedMode, Weights: weights, Counter: in.counterTarget(recommended, fresh.Counter), Actor: actor,
		Before: before, After: after, BeforeStart: beforeStart})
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

// Only the automatic pass queries pending IDs. Manual approvals provide an explicit list.
func (s *Service) applyPendingStockModes(ctx context.Context, cutoff time.Time) (StockModeApplyAll, error) {
	out := StockModeApplyAll{Failed: []StockModeFailed{}}
	scope, err := s.operational(ctx)
	if err != nil {
		return out, err
	}
	ids, err := s.repo.queries.SKUModeDecisionsToApply(ctx, dbgen.SKUModeDecisionsToApplyParams{ScopeIds: scope.ids(true, true), PeriodStart: pgtype.Timestamptz{Time: cutoff, Valid: true},
		MaxAttempts: stockModeAutoAttempts, RowLimit: stockModeApplyBatch})
	if err != nil {
		return out, err
	}
	for _, id := range ids {
		if !skuCutoff(s.now()).Equal(cutoff) || !s.now().Before(cutoff.Add(skuApprovalWindow)) {
			break
		}
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		out.Requested++
		if _, err := s.applyStockMode(ctx, id, "", cutoff, nil); err != nil {
			out.Failed = append(out.Failed, StockModeFailed{VariantID: id, Error: stockModeErrorCode(err)})
			continue
		}
		out.Submitted++
	}
	return out, nil
}
