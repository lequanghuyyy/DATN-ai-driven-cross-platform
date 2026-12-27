package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

const (
	skuPeriodHour            = 8 // periods start at 08:00 Asia/Ho_Chi_Minh
	skuApprovalWindow        = 60 * time.Minute
	skuQuotaUnknown          = int64(-1)
	SKUReasonQuotaUnset      = "quota_unknown"
	SKUReasonStarted         = "period_already_started"
	SKUReasonLate            = "approval_window_closed"
	SKUReasonUsed            = "transfer_already_used_in_period"
	SKUReasonNotInSync       = "allocation_not_in_sync"
	SKUBlockDuplicateChannel = "duplicate_channel"
	SKUBlockScopeChange      = "forecast_scope_mismatch"
)

var (
	ErrSKUNotFound = errors.New("sku transfer proposal not found")
	ErrSKUConflict = errors.New("sku transfer proposal cannot be changed in its current state")
	ErrSKUStale    = errors.New("sku transfer proposal no longer matches the current stock or quotas")

	vnZone = time.FixedZone("ICT", 7*3600)
)

// TransferPreviewer turns an approved-for-preview pair into a projected allocation plan through the existing
// inventory preview. It is injected so this package does not depend on the syncing module.
type TransferPreviewer func(ctx context.Context, variantID string, listingIDs []string, source, dest string, quantity int64, actor string) (planID string, plan any, err error)

// WithTransferPreviewer enables POST /ai/sku-transfer/proposals/{id}/preview.
func (s *Service) WithTransferPreviewer(p TransferPreviewer) *Service {
	if s != nil {
		s.transferPreview = p
	}
	return s
}

// SKUTransferResult is the advisory answer. It never changes stock.
type SKUTransferResult struct {
	ID            string             `json:"id,omitempty"`
	CreatedAt     string             `json:"created_at,omitempty"`
	VariantID     string             `json:"variant_id"`
	SKU           string             `json:"sku"`
	PeriodStart   string             `json:"period_start"`
	PeriodEnd     string             `json:"period_end"`
	ApprovalUntil string             `json:"approval_until"`
	ReferenceOnly bool               `json:"reference_only"`
	ReferenceWhy  string             `json:"reference_reason,omitempty"`
	ATS           int64              `json:"available_to_sell"`
	POSDedicated  int64              `json:"pos_dedicated_quota"`
	OnlineBudget  int64              `json:"online_budget"`
	QuotaTotal    int64              `json:"quota_total"`
	ForecastID    string             `json:"forecast_id,omitempty"`
	Forecast      *SKUForecastResult `json:"forecast,omitempty"`
	Decision      SKUDecision        `json:"decision"`
	Channels      []SKUChannelView   `json:"channels"`
	Advisory      string             `json:"advisory"`
	// Lifecycle, filled when an existing proposal is read.
	Status       string `json:"status,omitempty"`
	PlanID       string `json:"plan_id,omitempty"`
	PlanStatus   string `json:"plan_status,omitempty"`
	RejectedAt   string `json:"rejected_at,omitempty"`
	RejectReason string `json:"reject_reason,omitempty"`
}

type SKUChannelView struct {
	ListingID string  `json:"listing_id"`
	Channel   string  `json:"channel"`
	Quota     int64   `json:"quota"`
	After     int64   `json:"quota_after"`
	Share     float64 `json:"share"`
	Expected  float64 `json:"expected_units"`
	Risk      float64 `json:"short_risk"`
	Healthy   bool    `json:"healthy"`
}

const skuAdvisory = "Chỉ là đề xuất. Chưa thay đổi tồn kho hay quota trên kênh nào; duyệt bằng cách xem trước phân bổ rồi thực thi."

// skuCutoff is the latest 08:00 ICT at or before now.
func skuCutoff(now time.Time) time.Time {
	l := now.In(vnZone)
	c := time.Date(l.Year(), l.Month(), l.Day(), skuPeriodHour, 0, 0, 0, vnZone)
	if c.After(l) {
		c = c.AddDate(0, 0, -1)
	}
	return c
}

func (s *Service) skuLocal() *LocalProvider {
	if p, ok := s.provider.(*LocalProvider); ok && p != nil {
		return p
	}
	if p, ok := s.fallback.(*LocalProvider); ok && p != nil {
		return p
	}
	return nil
}

// skuInputs is everything known at the cutoff for one variant. History starts no earlier than the variant's first
// order: days before it are unknown, not zero, so a product created yesterday has one period of history, not 28.
// WithHMDemo is wired only after the server verifies the isolated database.
func (s *Service) WithHMDemo() *Service { s.hmDemo = true; return s }

func (s *Service) WithOperationalScope() *Service { s.operationalScope = true; return s }

type skuInputs struct {
	demoDelay     *float64
	demoBatch     string
	invalidQuota  bool
	variant       pgtype.UUID
	variantID     string
	sku           string
	cutoff        time.Time
	ats, pos      int64
	budget, quota int64
	listings      []dbgen.VariantSKUTransferListingsRow
	perChannel    map[string][]float64
	total         []float64
	n             int
	listingIDs    []string
	channelCodes  []string
	quotaUnknown  bool
	notInSync     bool
	hasOrders     bool
	// stockMode is how the listings hold this variant's stock right now: "split" (each its own part) or "shared".
	stockMode string
	// held is online stock the seller withdrew from the channels; the engine keeps it off them.
	held int64
	// counter is the shop counter, one more seller of the same stock.
	counter skuCounter
	// onlineSince is when the first listing was linked. Counter sales before it are not evidence that nothing was
	// sold online, so the history starts there. Zero when unknown.
	onlineSince time.Time
}

func (s *Service) gatherSKUInputs(ctx context.Context, variantID string, cutoff time.Time) (*skuInputs, error) {
	linked, err := s.checkOperational(ctx, variantID, cutoff, false)
	if err != nil {
		return nil, err
	}
	in, err := s.readSKUStock(ctx, variantID, cutoff)
	if err != nil {
		return nil, err
	}
	if linked != nil {
		in.onlineSince = linked.since
	}
	if len(in.listings) > 0 && !slices.Contains(in.channelCodes, counterChannel) {
		if in.counter.sells, err = s.repo.queries.VariantSoldAtCounter(ctx, dbgen.VariantSoldAtCounterParams{VariantID: in.variant,
			Since: pgtype.Timestamptz{Time: cutoff.AddDate(0, 0, -skuLookback), Valid: true}, Until: pgtype.Timestamptz{Time: cutoff, Valid: true}}); err != nil {
			return nil, err
		}
	}
	if err := s.loadSKUHistory(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// readSKUStock reads live budgets and listing state without mixing sales
// histories. Each caller independently verifies its allowed channel scope.
func (s *Service) readSKUStock(ctx context.Context, variantID string, cutoff time.Time) (*skuInputs, error) {
	in := &skuInputs{variantID: variantID, cutoff: cutoff, listingIDs: []string{}, channelCodes: []string{}, perChannel: map[string][]float64{}}
	if err := in.variant.Scan(variantID); err != nil {
		return nil, ErrValidation
	}
	stock, err := s.repo.queries.VariantAllocationInputs(ctx, in.variant)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrVariantNotFound
	}
	if err != nil {
		return nil, err
	}
	in.sku = stock.SKU
	in.ats = max(0, stock.OnHand-stock.Reserved-stock.SafetyBuffer)
	// Reserve the planned POS remainder and keep seller-withdrawn stock off the channels.
	in.pos = stock.PosPlanningRemaining
	in.held = stock.HeldOnline
	in.budget = max(0, in.ats-in.pos-in.held)
	in.stockMode = stock.StockMode
	if in.listings, err = s.repo.queries.VariantSKUTransferListings(ctx, in.variant); err != nil {
		return nil, err
	}
	for _, l := range in.listings {
		in.listingIDs = append(in.listingIDs, l.ListingID)
		in.channelCodes = append(in.channelCodes, l.ChannelCode)
		if !l.InSync {
			in.notInSync = true
		}
		if l.Quota == skuQuotaUnknown {
			in.quotaUnknown = true
		} else {
			in.quota += l.Quota
		}
	}
	if s.hmDemo && len(in.listings) == 0 {
		// Imported daily aggregates without an online assignment are a separate
		// demand series. They cannot contribute sales shares for real channels.
		in.channelCodes = []string{"hm-history"}
	}
	if in.stockMode == StockModeShared {
		for _, l := range in.listings {
			if l.Quota > in.budget {
				in.invalidQuota = true
			}
		}
	} else if in.quota > in.budget {
		in.invalidQuota = true
	}
	sort.Strings(in.listingIDs)
	sort.Strings(in.channelCodes)
	in.channelCodes = slices.Compact(in.channelCodes)
	in.counter = skuCounter{dedicated: stock.PosMode == string(posquota.Dedicated), pending: stock.PosPending, revision: stock.PosRevision}
	in.counter.manual = in.counter.dedicated && !stock.PosSetByAdvice
	if in.counter.dedicated {
		in.counter.remaining = in.pos
		if !in.counter.manual {
			in.counter.returned = max(0, in.ats-in.held) - in.budget
		}
	}
	return in, nil
}

// Build only the series covered by the forecast. A past forecast keeps its original channel scope.
func (s *Service) loadSKUHistory(ctx context.Context, in *skuInputs) error {
	if s.hmDemo {
		if found, err := s.demoSeries(ctx, in); found || err != nil {
			return err
		}
	}
	cutoff := in.cutoff
	codes := in.scope()
	first, err := s.repo.queries.VariantFirstOrderAt(ctx, dbgen.VariantFirstOrderAtParams{
		VariantID: in.variant, ChannelCodes: codes})
	if err != nil {
		return err
	}
	if !first.Valid {
		return nil
	}
	if in.counter.sells && first.Time.Before(in.onlineSince) {
		// The counter sold before any listing was linked. Those days say nothing about online demand.
		start := in.onlineSince
		online, err := s.repo.queries.VariantFirstOrderAt(ctx, dbgen.VariantFirstOrderAtParams{VariantID: in.variant, ChannelCodes: in.channelCodes})
		if err != nil {
			return err
		}
		if online.Valid && online.Time.Before(start) {
			start = online.Time
		}
		first.Time = start
	}
	in.hasOrders = true
	in.n = min(skuLookback, int(cutoff.Sub(skuCutoff(first.Time.UTC())).Hours()/24))
	if in.n < 1 {
		in.n = 0
		return nil
	}
	start := cutoff.AddDate(0, 0, -in.n)
	rows, err := s.repo.queries.VariantChannelPeriodUnits(ctx, dbgen.VariantChannelPeriodUnitsParams{VariantID: in.variant,
		Since: pgtype.Timestamptz{Time: start, Valid: true}, Until: pgtype.Timestamptz{Time: cutoff, Valid: true}})
	if err != nil {
		return err
	}
	for _, code := range codes {
		in.perChannel[code] = make([]float64, in.n)
	}
	in.total = make([]float64, in.n)
	for _, r := range rows {
		series, ok := in.perChannel[r.ChannelCode]
		if !ok || !r.Period.Valid {
			continue // an order on a channel that is neither a participating listing nor the counter is out of scope
		}
		t := r.Period.Time
		idx := int(time.Date(t.Year(), t.Month(), t.Day(), skuPeriodHour, 0, 0, 0, vnZone).Sub(start).Hours() / 24)
		if idx >= 0 && idx < in.n {
			series[idx] += float64(r.Units)
			in.total[idx] += float64(r.Units)
		}
	}
	return nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

var errSKUForecastUnavailable = errors.New("sku forecast unavailable")

// ensureSKUForecast returns the one published forecast for this variant and period, creating it on first use. A
// second call never recomputes: the stored row is what everyone downstream (proposal, UI, label) refers to.
func (s *Service) ensureSKUForecast(ctx context.Context, in *skuInputs, catchUp bool) (dbgen.GetSKUForecastByPeriodRow, error) {
	period := pgtype.Timestamptz{Time: in.cutoff, Valid: true}
	get := func() (dbgen.GetSKUForecastByPeriodRow, error) {
		return s.repo.queries.GetSKUForecastByPeriod(ctx, dbgen.GetSKUForecastByPeriodParams{VariantID: in.variant, PeriodStart: period})
	}
	if row, err := get(); err == nil {
		return row, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return row, err
	}
	params := dbgen.InsertSKUForecastParams{VariantID: in.variant, PeriodStart: period, Strategy: SKUTransferStrategy, Status: "insufficient_history",
		PeriodsUsable: int32(in.n), ListingIds: in.listingIDs, ChannelCodes: in.scope(), Shadow: []byte("{}"), CatchUp: catchUp}
	if in.n >= skuMinCommon {
		predictions, err := s.predictSKUs(ctx, in.cutoff, []*skuInputs{in})
		if err != nil {
			return dbgen.GetSKUForecastByPeriodRow{}, err
		}
		f := predictions[in.variantID]
		shadow, err := json.Marshal(skuForecastSnapshot{SKUForecastShadow: f.Shadow, Trace: f.SKUForecastTrace,
			Distribution: f.Distribution, Dispersion: f.Dispersion})
		if err != nil {
			return dbgen.GetSKUForecastByPeriodRow{}, err
		}
		params.Status, params.Method = "ok", pgtype.Text{String: f.Method, Valid: true}
		params.Expected = pgtype.Float8{Float64: f.Expected, Valid: true}
		params.P10, params.P50, params.P90 = pgtype.Float8{Float64: f.P10, Valid: true}, pgtype.Float8{Float64: f.P50, Valid: true}, pgtype.Float8{Float64: f.P90, Valid: true}
		params.LowConfidence, params.Shadow = f.LowConfidence || in.n < skuLookback, shadow
	}
	if _, err := s.repo.queries.InsertSKUForecast(ctx, params); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return dbgen.GetSKUForecastByPeriodRow{}, err
	}
	return get()
}

// predictSKUs is the AI-01 inference path for a single published SKU or a replay batch.
// The caller owns persistence. A simulation never publishes a forecast or stock advice.
func (s *Service) predictSKUs(ctx context.Context, cutoff time.Time, inputs []*skuInputs) (map[string]SKUForecastResult, error) {
	local := s.skuLocal()
	if local == nil {
		return nil, errSKUForecastUnavailable
	}
	method, _ := s.selection(ctx, FeatureDailySKUForecast)
	items := make([]SKUForecastItem, 0, len(inputs))
	wd := (int(cutoff.Weekday()) + 6) % 7
	for _, in := range inputs {
		items = append(items, SKUForecastItem{Key: in.variantID, History: in.total, Weekday: wd})
	}
	out, callErr := local.ForecastSKUs(ctx, cutoff.Format(time.DateOnly), method, items)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	predictions := make(map[string]SKUForecastResult, len(inputs))
	for _, in := range inputs {
		f := out[in.variantID]
		if callErr != nil {
			f = mean7Fallback(in, "forecast_service_unavailable")
		} else if !validSKUAnswer(f, method, in.n) {
			f = mean7Fallback(in, "invalid_forecast_response")
		}
		f.RequestedMethod = method
		if f.Method == SKUForecastMean7 && method != f.Method && f.FallbackReason == "" {
			f.FallbackReason = method + "_unavailable"
			if method == SKUForecastLGBM {
				f.FallbackReason = "lgbm_unavailable"
			}
		}

		predictions[in.variantID] = f
	}
	return predictions, nil
}

func validSKUAnswer(f SKUForecastResult, requested string, n int) bool {
	if f.Status != "ok" || f.PeriodsUsable != n || !(f.Expected > 0) || math.IsInf(f.Expected, 0) ||
		f.P10 < 0 || f.P10 > f.P50 || f.P50 > f.P90 || (f.Method != requested && f.Method != SKUForecastMean7) {
		return false
	}
	if f.Method == SKUForecastLGBM {
		return f.Distribution == "nb2" && f.Dispersion > 0 && !math.IsInf(f.Dispersion, 0) &&
			(f.ModelVersion != stockModeRelease && f.ModelSHA256 != stockModeReleaseSHA || isStockModeRelease(&f))
	}
	return f.Dispersion == 0
}

// A configured service can fail before it returns its own fallback. Publish the same smoothed
// Mean7 and Poisson quantiles in that case. The demand tail is monotone in the integer cutoff.
func mean7Fallback(in *skuInputs, reason string) SKUForecastResult {
	total := 0.5
	for _, units := range in.total[len(in.total)-7:] {
		total += units
	}
	mu := total / 7
	quantile := func(p float64) float64 {
		hi := int(mu + 12*math.Sqrt(mu) + 10)
		return float64(sort.Search(hi, func(i int) bool {
			tail, _ := demandTail(mu, 0, int64(i+1))
			return tail <= 1-p
		}))
	}
	d := SKUForecastDist{Expected: mu, Distribution: "poisson", P10: quantile(.1), P50: quantile(.5), P90: quantile(.9)}
	return SKUForecastResult{Key: in.variantID, Status: "ok", Method: SKUForecastMean7, PeriodsUsable: in.n,
		SKUForecastDist: d, Shadow: SKUForecastShadow{Mean7: &d},
		SKUForecastTrace: SKUForecastTrace{ModelVersion: "mean7_smoothed.v1", SchemaVersion: "sku24h.v1", FallbackReason: reason}}
}

func forecastView(r dbgen.GetSKUForecastByPeriodRow) *SKUForecastResult {
	f := &SKUForecastResult{ID: r.ID, Key: r.VariantID, Status: r.Status, Method: r.Method, PeriodsUsable: int(r.PeriodsUsable), LowConfidence: r.LowConfidence, CatchUp: r.CatchUp}
	if r.Expected.Valid {
		f.Expected, f.P10, f.P50, f.P90 = r.Expected.Float64, r.P10.Float64, r.P50.Float64, r.P90.Float64
	}
	if r.Status != "ok" {
		f.Needed = skuMinCommon
	}
	var snapshot skuForecastSnapshot
	if json.Unmarshal(r.Shadow, &snapshot) == nil {
		f.Shadow, f.SKUForecastTrace = snapshot.SKUForecastShadow, snapshot.Trace
		f.Distribution, f.Dispersion = snapshot.Distribution, snapshot.Dispersion
		if f.Distribution == "" && r.Method == SKUForecastLGBM && f.Shadow.LgbmNB != nil && f.Shadow.LgbmNB.Expected == f.Expected {
			f.Distribution, f.Dispersion = f.Shadow.LgbmNB.Distribution, f.Shadow.LgbmNB.Dispersion
		}
	}
	if r.ActualProvisional.Valid {
		v := r.ActualProvisional.Int64
		f.ActualProvisional = &v
	}
	if r.ActualUnits.Valid {
		v := r.ActualUnits.Int64
		f.ActualUnits = &v
		f.LabeledAt = r.LabeledAt.Time.UTC().Format(time.RFC3339)
	}
	return f
}

// ProposeSKUTransfer builds one 24-hour, one-SKU advice from the stored forecast of the current period and records it.
func (s *Service) ProposeSKUTransfer(ctx context.Context, variantID, actor string) (SKUTransferResult, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return SKUTransferResult{}, ErrInconsistent
	}
	variantID = strings.ToLower(strings.TrimSpace(variantID))
	if !uuidPattern.MatchString(variantID) {
		return SKUTransferResult{}, ErrValidation
	}
	now := s.now().UTC()
	cutoff := skuCutoff(now)
	in, err := s.gatherSKUInputs(ctx, variantID, cutoff)
	if err != nil {
		return SKUTransferResult{}, err
	}
	// POSDedicated (pos_dedicated_quota) carries what the engine keeps for a dedicated POS when it plans, which is what
	// the POS has not sold yet; the name is older than that meaning and kept for compatibility.
	res := SKUTransferResult{VariantID: variantID, SKU: in.sku, PeriodStart: cutoff.Format(time.RFC3339), PeriodEnd: cutoff.Add(24 * time.Hour).Format(time.RFC3339),
		ApprovalUntil: cutoff.Add(skuApprovalWindow).Format(time.RFC3339), Channels: []SKUChannelView{}, Advisory: skuAdvisory,
		ATS: in.ats, POSDedicated: in.pos, OnlineBudget: in.budget, QuotaTotal: in.quota}
	for _, l := range in.listings {
		res.Channels = append(res.Channels, SKUChannelView{ListingID: l.ListingID, Channel: l.ChannelCode, Quota: l.Quota, After: l.Quota})
	}
	sort.Slice(res.Channels, func(i, j int) bool { return res.Channels[i].ListingID < res.Channels[j].ListingID })
	limits := DefaultSKULimits()
	blocked := func(reason string) (SKUTransferResult, error) {
		res.Decision = SKUDecision{Action: "blocked", Reason: reason, Strategy: SKUTransferStrategy, Threshold: limits.Threshold, PeriodsUsed: in.n}
		s.recordSKUProposal(ctx, &res, actor, cutoff)
		return res, nil
	}
	if len(in.listings) < 2 {
		return blocked(SKUBlockSingleListing)
	}
	if len(in.listings) > SKUMaxListings {
		return blocked(SKUBlockScope)
	}
	if len(in.channelCodes) != len(in.listings) {
		return blocked(SKUBlockDuplicateChannel)
	}
	if in.quotaUnknown {
		return blocked(SKUReasonQuotaUnset)
	}
	if in.stockMode == StockModeShared {
		// Every listing shows the whole stock, so there are no parts to move between channels.
		return blocked(SKUBlockSharedStock)
	}
	row, err := s.ensureSKUForecast(ctx, in, now.After(cutoff.Add(skuApprovalWindow)))
	if errors.Is(err, errSKUForecastUnavailable) {
		return blocked(SKUBlockForecast)
	}
	if err != nil {
		return SKUTransferResult{}, err
	}
	res.ForecastID, res.Forecast = row.ID, forecastView(row)
	if !sameStrings(row.ListingIds, in.listingIDs) || !sameStrings(row.ChannelCodes, in.scope()) {
		// The listings changed after the forecast was published. Do not re-split a total that described another set.
		return blocked(SKUBlockScopeChange)
	}
	if row.Status != "ok" {
		return blocked(SKUBlockInsufficient)
	}
	recent, baseline, err := s.profileHealth(ctx, proposalHealthMinutes, now)
	if err != nil {
		return SKUTransferResult{}, err
	}
	channels := make([]SKUChannel, 0, len(in.listings))
	for _, l := range in.listings {
		state, _ := ClassifyChannel(recent[l.ChannelCode], baseline[l.ChannelCode])
		healthy := state != ChannelAlarm && l.ChannelStatus != "error" && l.ChannelStatus != "disconnected"
		channels = append(channels, SKUChannel{ID: l.ListingID, Quota: l.Quota, Daily: in.perChannel[l.ChannelCode], Healthy: healthy})
	}
	// The listings only meet the online part of the forecast; the counter serves the rest.
	res.Decision = DecideSKUTransfer(row.Expected.Float64*in.onlineShare(), channels, in.budget, limits)

	// Advice built at the cutoff is only actionable for a short window, only while nothing has sold since, and only once.
	sold, soldErr := s.repo.queries.VariantUnitsSince(ctx, dbgen.VariantUnitsSinceParams{VariantID: in.variant, Since: pgtype.Timestamptz{Time: cutoff, Valid: true}})
	used, usedErr := s.repo.queries.SKUTransferUsedInPeriod(ctx, dbgen.SKUTransferUsedInPeriodParams{VariantID: in.variant, PeriodStart: pgtype.Timestamptz{Time: cutoff, Valid: true}})
	switch {
	case in.notInSync:
		res.ReferenceOnly, res.ReferenceWhy = true, SKUReasonNotInSync
	case usedErr == nil && used:
		res.ReferenceOnly, res.ReferenceWhy = true, SKUReasonUsed
	case soldErr == nil && sold > 0:
		res.ReferenceOnly, res.ReferenceWhy = true, SKUReasonStarted
	case now.After(cutoff.Add(skuApprovalWindow)):
		res.ReferenceOnly, res.ReferenceWhy = true, SKUReasonLate
	}
	healthy := map[string]bool{}
	for _, ch := range channels {
		healthy[ch.ID] = ch.Healthy
	}
	for i := range res.Channels {
		c := &res.Channels[i]
		c.Share, c.Expected, c.Risk, c.Healthy = res.Decision.Weights[c.ListingID], res.Decision.Lambda[c.ListingID], res.Decision.RiskBefore[c.ListingID], healthy[c.ListingID]
		if res.Decision.Action == "transfer" {
			switch c.ListingID {
			case res.Decision.Source:
				c.After -= res.Decision.Units
			case res.Decision.Dest:
				c.After += res.Decision.Units
			}
		}
	}
	s.recordSKUProposal(ctx, &res, actor, cutoff)
	return res, nil
}

func (s *Service) recordSKUProposal(ctx context.Context, res *SKUTransferResult, actor string, cutoff time.Time) {
	after := map[string]int64{}
	for _, c := range res.Channels {
		after[c.ListingID] = c.After
	}
	weights, _ := json.Marshal(after)
	detail, _ := json.Marshal(res)
	var variant, actorID pgtype.UUID
	_ = variant.Scan(res.VariantID)
	if uuidPattern.MatchString(actor) {
		_ = actorID.Scan(actor)
	}
	row, err := s.repo.queries.InsertAIAllocationProposal(context.WithoutCancel(ctx), dbgen.InsertAIAllocationProposalParams{
		VariantID: variant, Strategy: SKUTransferStrategy, RequestedStrategy: SKUTransferStrategy, AvailableToSell: res.ATS,
		Weights: weights, Detail: detail, Actor: actorID})
	if err != nil {
		slog.Warn("sku transfer proposal audit write failed", "error", err.Error())
		return
	}
	res.ID = row.ID
	res.CreatedAt = row.CreatedAt.Time.UTC().Format(time.RFC3339)
	res.Status = "proposed"
	d := res.Decision
	params := dbgen.InsertSKUTransferDecisionParams{Action: d.Action, Units: d.Units, ReferenceOnly: res.ReferenceOnly,
		PeriodStart: pgtype.Timestamptz{Time: cutoff, Valid: true}, VariantID: variant}
	_ = params.ProposalID.Scan(row.ID)
	if res.ForecastID != "" {
		_ = params.ForecastID.Scan(res.ForecastID)
	}
	reason := d.Reason
	if res.ReferenceOnly && reason == "" {
		reason = res.ReferenceWhy
	}
	params.Reason = pgtype.Text{String: reason, Valid: reason != ""}
	if d.Action == "transfer" {
		_ = params.SourceListingID.Scan(d.Source)
		_ = params.DestListingID.Scan(d.Dest)
	} else {
		params.Units = 0
	}
	if err := s.repo.queries.InsertSKUTransferDecision(context.WithoutCancel(ctx), params); err != nil {
		slog.Warn("sku transfer decision write failed", "error", err.Error())
	}
}

func lifecycleStatus(status, planStatus string) string {
	switch {
	case status == "rejected":
		return "rejected"
	case planStatus == "completed":
		return "completed"
	case planStatus == "applying":
		return "executing"
	case planStatus == "failed" || planStatus == "blocked":
		return "plan_" + planStatus
	}
	return status
}

// GetSKUTransfer reads a stored proposal exactly as it was shown, plus where it is in its life.
func (s *Service) GetSKUTransfer(ctx context.Context, proposalID string) (SKUTransferResult, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return SKUTransferResult{}, ErrInconsistent
	}
	proposalID = strings.ToLower(strings.TrimSpace(proposalID))
	var id pgtype.UUID
	if !uuidPattern.MatchString(proposalID) || id.Scan(proposalID) != nil {
		return SKUTransferResult{}, ErrValidation
	}
	row, err := s.repo.queries.GetSKUTransferDecision(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return SKUTransferResult{}, ErrSKUNotFound
	}
	if err != nil {
		return SKUTransferResult{}, err
	}
	var res SKUTransferResult
	if err := json.Unmarshal(row.Detail, &res); err != nil {
		return SKUTransferResult{}, ErrInconsistent
	}
	res.ID, res.Status, res.PlanID, res.PlanStatus = row.ProposalID, lifecycleStatus(row.Status, row.PlanStatus), row.PlanID, row.PlanStatus
	if row.RejectedAt.Valid {
		res.RejectedAt, res.RejectReason = row.RejectedAt.Time.UTC().Format(time.RFC3339), row.RejectReason
	}
	return res, nil
}

// SKUTransferSummary is one line of the history list.
type SKUTransferSummary struct {
	ID          string `json:"id"`
	VariantID   string `json:"variant_id"`
	SKU         string `json:"sku"`
	PeriodStart string `json:"period_start"`
	Action      string `json:"action"`
	Reason      string `json:"reason,omitempty"`
	Units       int64  `json:"units"`
	Reference   bool   `json:"reference_only"`
	Status      string `json:"status"`
	PlanID      string `json:"plan_id,omitempty"`
	CreatedAt   string `json:"created_at"`
}

func (s *Service) ListSKUTransfers(ctx context.Context, variantID string, limit, offset int) ([]SKUTransferSummary, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return nil, ErrInconsistent
	}
	var variant pgtype.UUID
	if variantID = strings.ToLower(strings.TrimSpace(variantID)); variantID != "" {
		if !uuidPattern.MatchString(variantID) || variant.Scan(variantID) != nil {
			return nil, ErrValidation
		}
	}
	if limit <= 0 || limit > 100 || offset < 0 {
		return nil, ErrValidation
	}
	rows, err := s.repo.queries.ListSKUTransferDecisions(ctx, dbgen.ListSKUTransferDecisionsParams{VariantID: variant, RowLimit: int32(limit), RowOffset: int32(offset)})
	if err != nil {
		return nil, err
	}
	out := make([]SKUTransferSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, SKUTransferSummary{ID: r.ProposalID, VariantID: r.VariantID, SKU: r.SKU, PeriodStart: r.PeriodStart.Time.UTC().Format(time.RFC3339), Action: r.Action,
			Reason: r.Reason, Units: r.Units, Reference: r.ReferenceOnly, Status: lifecycleStatus(r.Status, r.PlanStatus), PlanID: r.PlanID, CreatedAt: r.CreatedAt.Time.UTC().Format(time.RFC3339)})
	}
	return out, nil
}

// RejectSKUTransfer closes a proposal before execution has begun. It records who and why.
func (s *Service) RejectSKUTransfer(ctx context.Context, proposalID, actor, reason string) error {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return ErrInconsistent
	}
	var id, actorID pgtype.UUID
	proposalID = strings.ToLower(strings.TrimSpace(proposalID))
	if !uuidPattern.MatchString(proposalID) || id.Scan(proposalID) != nil {
		return ErrValidation
	}
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 500 {
		return ErrValidation
	}
	if uuidPattern.MatchString(actor) {
		_ = actorID.Scan(actor)
	}
	_, err := s.repo.queries.RejectSKUTransferDecision(ctx, dbgen.RejectSKUTransferDecisionParams{ProposalID: id, Actor: actorID, Reason: pgtype.Text{String: reason, Valid: reason != ""}})
	if errors.Is(err, pgx.ErrNoRows) {
		if _, gerr := s.repo.queries.GetSKUTransferDecision(ctx, id); errors.Is(gerr, pgx.ErrNoRows) {
			return ErrSKUNotFound
		}
		return ErrSKUConflict
	}
	return err
}

// PreviewSKUTransfer projects the proposal's pair as an allocation plan through the existing inventory preview. The
// server, not the client, supplies the pair and the quantity, and refuses a proposal that is stale, rejected, only for
// reference, or whose period already had a transfer.
func (s *Service) PreviewSKUTransfer(ctx context.Context, proposalID, actor string) (any, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) || s.transferPreview == nil {
		return nil, ErrInconsistent
	}
	proposal, err := s.GetSKUTransfer(ctx, proposalID)
	if err != nil {
		return nil, err
	}
	d := proposal.Decision
	if d.Action != "transfer" || proposal.Status == "rejected" || proposal.ReferenceOnly || (proposal.Status != "proposed" && proposal.Status != "previewed") {
		return nil, ErrSKUConflict
	}
	start, err := time.Parse(time.RFC3339, proposal.PeriodStart)
	if err != nil {
		return nil, ErrInconsistent
	}
	now := s.now().UTC()
	if now.After(start.Add(skuApprovalWindow)) || !skuCutoff(now).Equal(start.UTC()) && !skuCutoff(now).Equal(start) {
		return nil, ErrSKUConflict
	}
	// Re-check against the world as it is now: same listings, same quotas, same budget, nothing sold since the cutoff.
	in, err := s.gatherSKUInputs(ctx, proposal.VariantID, start)
	if err != nil {
		return nil, err
	}
	if len(in.channelCodes) != len(in.listings) || in.quotaUnknown || in.notInSync || in.budget != proposal.OnlineBudget || in.quota != proposal.QuotaTotal || len(in.listings) != len(proposal.Channels) {
		return nil, ErrSKUStale
	}
	quotas := map[string]int64{}
	for _, l := range in.listings {
		quotas[l.ListingID] = l.Quota
	}
	for _, c := range proposal.Channels {
		if q, ok := quotas[c.ListingID]; !ok || q != c.Quota {
			return nil, ErrSKUStale
		}
	}
	if sold, err := s.repo.queries.VariantUnitsSince(ctx, dbgen.VariantUnitsSinceParams{VariantID: in.variant, Since: pgtype.Timestamptz{Time: start, Valid: true}}); err != nil || sold > 0 {
		if err != nil {
			return nil, err
		}
		return nil, ErrSKUStale
	}
	if used, err := s.repo.queries.SKUTransferUsedInPeriod(ctx, dbgen.SKUTransferUsedInPeriodParams{VariantID: in.variant, PeriodStart: pgtype.Timestamptz{Time: start, Valid: true}}); err != nil || used {
		if err != nil {
			return nil, err
		}
		return nil, ErrSKUConflict
	}
	planID, plan, err := s.transferPreview(ctx, proposal.VariantID, in.listingIDs, d.Source, d.Dest, d.Units, actor)
	if err != nil {
		return nil, err
	}
	var id, plan2 pgtype.UUID
	if id.Scan(proposal.ID) != nil || plan2.Scan(planID) != nil {
		return nil, ErrInconsistent
	}
	if _, err := s.repo.queries.MarkSKUTransferPreviewed(ctx, dbgen.MarkSKUTransferPreviewedParams{ProposalID: id, PlanID: plan2}); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrSKUConflict // another proposal for this variant and period already holds the preview
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSKUConflict
		}
		return nil, fmt.Errorf("record preview: %w", err)
	}
	return plan, nil
}
