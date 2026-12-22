package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type Repository struct {
	db      dbgen.DBTX
	queries *dbgen.Queries
}

func NewRepository(db dbgen.DBTX) *Repository {
	return &Repository{db: db, queries: dbgen.New(db)}
}

func pgtext(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

// window is how far back the observed demand is read. Long enough to see a weekly cycle,
// short enough that a SKU discontinued last quarter stops driving today's forecast.
const windowDays = 28

// observationLimit is how many observations the screen shows. Providers that learn from the daily
// series are given every active variant (up to historyVariantLimit), because the service computes
// shop-wide features from the series it receives.
const (
	observationLimit    = 50
	historyVariantLimit = 1000
)

func (s *Service) Recommend(ctx context.Context, filter Filter) (Recommendation, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return Recommendation{}, ErrInconsistent
	}
	horizon := filter.Horizon
	if horizon == 0 {
		horizon = 7
	}
	if horizon < MinHorizon || horizon > MaxHorizon {
		return Recommendation{}, ErrValidation
	}
	now := s.now().UTC()
	option, _ := s.selection(ctx, FeatureDemandForecast)
	scope, err := s.operational(ctx)
	if err != nil {
		return Recommendation{}, err
	}
	rows, err := s.repo.queries.ReportDemandHistory(ctx, dbgen.ReportDemandHistoryParams{ScopeIds: scope.ids(false, false),
		Since:    pgtype.Timestamptz{Time: now.AddDate(0, 0, -windowDays), Valid: true},
		RowLimit: historyVariantLimit,
	})
	if err != nil {
		return Recommendation{}, err
	}
	all := make([]Observation, 0, len(rows))
	categories := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	var picker []Observation
	for _, row := range rows {
		if scope != nil {
			picker = append(picker, Observation{VariantID: row.VariantID, SKU: row.SKU, Category: row.Category, OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer})
			if scope[row.VariantID].reason != "" {
				continue
			}
		}
		all = append(all, Observation{
			VariantID: row.VariantID, SKU: row.SKU, Category: row.Category,
			OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer,
			UnitsSold: row.UnitsSold, PricedLines: row.PricedLines,
			ProductID: row.ProductID, Size: row.Size,
		})
		if row.Category != "" && !seen[row.Category] {
			seen[row.Category] = true
			categories = append(categories, row.Category)
		}
	}
	// The allocation picker shares these observations. Include the entire
	// isolated catalogue even when a low-volume item has no forecast.
	limit := observationLimit
	if s.hmDemo {
		limit = len(all)
	}
	shown := make([]Observation, 0, limit)
	for _, observation := range all {
		if filter.Category != "" && observation.Category != filter.Category {
			continue
		}
		if len(shown) < limit {
			shown = append(shown, observation)
		}
	}
	asOf := now.Truncate(24*time.Hour).AddDate(0, 0, -1) // last complete UTC day
	recommendation := Recommendation{
		HorizonDays:        horizon,
		WindowDays:         windowDays,
		GeneratedAt:        now,
		Source:             "core-database",
		CategoryOptions:    categories,
		Observations:       shown,
		AllocationVariants: picker,
		Forecasts:          []Forecast{},
		Rejected:           []Rejection{},
		Omitted:            []Omission{},
		AsOf:               asOf.Format("2006-01-02"),
		RequestedMethod:    option,
	}

	if scope != nil && len(all) == 0 {
		recommendation.Reason = "unverified_sales"
		return recommendation, nil
	}
	// No provider attached: the observed history is still returned, and `ready` stays false.
	// The alternative — running a local heuristic and labelling it a forecast — is the exact
	// thing this package was written to stop.
	if s.provider == nil {
		recommendation.Ready = false
		recommendation.Reason = "no_ai_provider_configured"
		return recommendation, nil
	}
	// A hosted model has no "SES" or "naive" to select. Running it anyway would record a request for one method
	// and deliver another, so the answer is "not ready" with the reason, and the screen says so.
	if _, local := s.provider.(HistoryProvider); !local && option != ForecastAuto {
		recommendation.Reason = "selected_method_not_supported_by_provider"
		return recommendation, nil
	}

	timeout := s.timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	started := time.Now()
	used := s.provider
	result, historyDays, err := s.callPrimary(callCtx, all, shown, asOf, horizon, option)
	if err != nil {
		if errors.Is(err, ErrProviderUnavailable) {
			recommendation.Reason = "no_ai_provider_configured"
			return recommendation, nil
		}
		// The provider was called and failed. Record it, then try the fallback if one is attached; with
		// none, the failure is reported as a failure and NOT downgraded to an empty forecast that reads
		// like a considered answer.
		s.audit(ctx, auditRecord{requestedOption: option, provider: used.Name(), model: used.Model(), status: "failed", errorCode: errorCode(err), horizon: horizon, asOf: asOf,
			historyDays: historyDays, requested: len(all), duration: time.Since(started)})
		if s.fallback == nil || !(errors.Is(err, ErrProviderFailed) || errors.Is(err, context.DeadlineExceeded)) {
			return Recommendation{}, err
		}
		recommendation.FallbackFrom = used.Name()
		used = s.fallback
		started = time.Now()
		forecasts, fallbackErr := s.fallback.Forecast(callCtx, shown, horizon)
		if fallbackErr != nil {
			s.audit(ctx, auditRecord{requestedOption: option, provider: used.Name(), model: used.Model(), status: "failed", errorCode: errorCode(fallbackErr), horizon: horizon, asOf: asOf,
				requested: len(shown), duration: time.Since(started), fallbackFrom: recommendation.FallbackFrom})
			return Recommendation{}, fallbackErr
		}
		result = SeriesResult{Forecasts: forecasts}
		historyDays = 0
	}
	recommendation.Provider = used.Name()
	recommendation.Model = used.Model()
	recommendation.ModelVersion = result.ModelVersion
	recommendation.SimulatedTrainingData = result.Simulated
	recommendation.Ready = true
	recommendation.Reason = ""

	// The guard sees every SKU the provider could have answered about, with its daily history.
	accepted, rejected := Guard(all, horizon, asOf, result.Forecasts)
	bySKU := make(map[string]Observation, len(all))
	for _, observation := range all {
		bySKU[observation.SKU] = observation
	}
	bufferConfig, delay := s.effectiveBuffer(ctx, now)
	items := make([]auditItem, 0, len(accepted))
	for _, forecast := range accepted {
		observation := bySKU[forecast.SKU]
		forecast.VariantID = observation.VariantID
		// Bind each forecast to a variant the caller can act on, and attach the buffer SUGGESTION. The
		// suggestion is advice: nothing here writes safety_buffer.
		probe := forecast
		suggestion := SuggestBuffer(observation.OnHand, observation.Reserved, &probe, 0, now, bufferConfig)
		suggestion.DelaySeconds, suggestion.DelaySource = delay.seconds, delay.source
		forecast.Buffer = &suggestion
		items = append(items, auditItem{VariantID: forecast.VariantID, SKU: forecast.SKU, Method: methodOrUnknown(forecast.Method), Expected: forecast.Units,
			Lower: forecast.Lower, Upper: forecast.Upper, Q95: maxFloat(forecast.Q95, forecast.Upper)})
		if filter.Category == "" || observation.Category == filter.Category {
			recommendation.Forecasts = append(recommendation.Forecasts, forecast)
		}
	}
	recommendation.Rejected = append(recommendation.Rejected, rejected...)
	recommendation.Omitted = append(recommendation.Omitted, result.Omitted...)
	recommendation.RunID = s.audit(ctx, auditRecord{requestedOption: option, provider: used.Name(), model: used.Model(), version: result.ModelVersion, status: "ok", horizon: horizon,
		asOf: asOf, historyDays: historyDays, requested: len(all), rejected: rejected, omitted: len(result.Omitted),
		fallbackFrom: recommendation.FallbackFrom, simulated: result.Simulated, duration: time.Since(started), items: items})
	return recommendation, nil
}

// callPrimary asks the primary provider. A history-aware provider is given the daily series of every
// active variant; any other provider is given the screen's observations, as before.
func (s *Service) callPrimary(ctx context.Context, all, shown []Observation, asOf time.Time, horizon int, method string) (SeriesResult, int, error) {
	history, ok := s.provider.(HistoryProvider)
	if !ok {
		forecasts, err := s.provider.Forecast(ctx, shown, horizon)
		return SeriesResult{Forecasts: forecasts}, 0, err
	}
	days := history.HistoryDays()
	var ids []string
	if s.operationalScope {
		ids = []string{}
		for _, item := range all {
			ids = append(ids, item.VariantID)
		}
	}
	rows, err := s.repo.queries.ReportDailyUnits(ctx, dbgen.ReportDailyUnitsParams{ScopeIds: ids,
		Since: pgtype.Timestamptz{Time: asOf.AddDate(0, 0, -(days - 1)), Valid: true},
		Until: pgtype.Timestamptz{Time: asOf.AddDate(0, 0, 1), Valid: true},
	})
	if err != nil {
		return SeriesResult{}, days, err
	}
	index := make(map[string]int, len(all))
	for i, observation := range all {
		index[observation.VariantID] = i
	}
	for _, row := range rows {
		i, known := index[row.VariantID]
		if !known {
			continue
		}
		all[i].Daily = append(all[i].Daily, DayUnits{Date: row.Day.Time.UTC(), Units: row.Units, Orders: row.Orders, UnitPriceMinor: row.UnitPriceMinor})
	}
	result, err := history.ForecastSeries(ctx, SeriesRequest{Observations: all, AsOf: asOf, Horizon: horizon, Method: method})
	return result, days, err
}

func requestedOptionOrAuto(option string) string {
	if option == "" {
		return ForecastAuto
	}
	return option
}

func methodOrUnknown(method string) string {
	if method == "" {
		return "unknown"
	}
	return method
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ErrInvalidResponse):
		return "invalid_response"
	case errors.Is(err, ErrProviderFailed):
		return "provider_failed"
	default:
		return "error"
	}
}

type auditItem struct {
	VariantID string  `json:"variant_id"`
	SKU       string  `json:"sku"`
	Method    string  `json:"method"`
	Expected  float64 `json:"expected_units"`
	Lower     float64 `json:"lower_units"`
	Upper     float64 `json:"upper_units"`
	Q95       float64 `json:"q95_units"`
}

type auditRecord struct {
	provider, model, version, status, errorCode, fallbackFrom, requestedOption string
	horizon, historyDays, requested, omitted                                   int
	rejected                                                                   []Rejection
	asOf                                                                       time.Time
	simulated                                                                  bool
	duration                                                                   time.Duration
	items                                                                      []auditItem
}

// audit writes one ai_forecast_runs row (and its accepted items). It returns the run id, or "" when the
// write failed: an audit failure is logged but must not turn a good forecast into an error, and the
// response then carries no run_id, which is how a reader can tell.
func (s *Service) audit(ctx context.Context, record auditRecord) string {
	rejected := record.rejected
	if rejected == nil {
		rejected = []Rejection{}
	}
	detail, _ := json.Marshal(rejected)
	items := record.items
	if items == nil {
		items = []auditItem{}
	}
	itemsJSON, _ := json.Marshal(items)
	id, err := s.repo.queries.InsertAIForecastRun(context.WithoutCancel(ctx), dbgen.InsertAIForecastRunParams{
		Feature: FeatureDemandForecast, Provider: record.provider, Model: record.model, ModelVersion: record.version,
		Status: record.status, ErrorCode: pgtext(record.errorCode), HorizonDays: int32(record.horizon),
		AsOf: pgtype.Date{Time: record.asOf, Valid: true}, HistoryDays: int32(record.historyDays),
		RequestedSeries: int32(record.requested), Accepted: int32(len(items)), Rejected: int32(len(rejected)),
		Omitted: int32(record.omitted), FallbackFrom: pgtext(record.fallbackFrom), SimulatedTrainingData: record.simulated,
		DurationMs: int32(record.duration.Milliseconds()), RejectedDetail: detail, Items: itemsJSON, RequestedOption: requestedOptionOrAuto(record.requestedOption),
	})
	if err != nil {
		slog.Warn("ai forecast audit write failed", "error", err.Error())
		return ""
	}
	return id
}
