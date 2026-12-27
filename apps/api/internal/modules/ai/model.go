// Package ai serves the forecasting screen.
//
// It exists because "AI" was, until now, a screen of typed fixtures with no code behind it,
// while the report described a model-calling layer as finished. This package is that layer —
// and its most important property is what it does when there is no provider to call.
//
// A forecast is a claim about the future. Inventing one is not a degraded mode of this
// service; it is the failure this service exists to prevent. So with no provider configured
// the endpoint returns the OBSERVED demand history, which the core can state as fact, marks
// the forecast as absent, and says plainly that nothing was called. Every number on the
// response is either a stored fact or explicitly null.
//
// Nothing here runs inside a stock transaction. The provider is an outbound network call with
// unbounded latency, and a transaction holding a reservation's row is the last place that
// should ever be waiting on one.
package ai

import (
	"context"
	"errors"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

var (
	// ErrProviderUnavailable means no provider is configured. It is NOT a fallback signal:
	// callers must surface it, never treat it as "forecast failed, guess anyway".
	ErrProviderUnavailable = errors.New("ai provider is not configured")
	ErrProviderFailed      = errors.New("ai provider call failed")
	ErrInvalidResponse     = errors.New("ai provider returned an unusable response")
	ErrValidation          = errors.New("invalid forecast query")
	ErrInconsistent        = errors.New("forecast integrity error")
)

// Horizon is the number of days the caller wants a forecast for, bounded because a request
// for a year of daily predictions is not a forecast anyone acts on.
const (
	MinHorizon = 1
	MaxHorizon = 90
)

type Filter struct {
	Category string
	Horizon  int
}

// Observation is what the core recorded. UnitsSold counts units, not order lines, and the
// price columns are included so a reader can check that a forecast was not asked to learn a
// price it should be told.
type Observation struct {
	VariantID    string `json:"variant_id"`
	SKU          string `json:"sku"`
	Category     string `json:"category"`
	OnHand       int64  `json:"on_hand"`
	Reserved     int64  `json:"reserved"`
	SafetyBuffer int64  `json:"safety_buffer"`
	UnitsSold    int64  `json:"units_sold"`
	PricedLines  int64  `json:"priced_lines"`

	// The fields below are inputs for providers that learn from the daily series. They are not
	// part of the response: the published observation stays the 28-day total the screen shows.
	ProductID string     `json:"-"`
	Size      string     `json:"-"`
	Daily     []DayUnits `json:"-"`
}

// DayUnits is one UTC day of one variant's sales. Days with no sales are absent.
type DayUnits struct {
	Date           time.Time
	Units          int64
	Orders         int64
	UnitPriceMinor int64
}

// Forecast is the provider's claim. It is a pointer on the response rather than a zero-valued
// struct precisely so that "no forecast" and "a forecast of nothing" cannot look alike.
type Forecast struct {
	VariantID   string  `json:"variant_id"`
	SKU         string  `json:"sku"`
	HorizonDays int     `json:"horizon_days"`
	Units       float64 `json:"expected_units"`
	Lower       float64 `json:"lower_units"`
	Upper       float64 `json:"upper_units"`
	Confidence  float64 `json:"confidence"`
	Rationale   string  `json:"rationale"`
	// Method names what produced the number (ses, lstm, ensemble, ses_fallback...). Empty for
	// providers that do not say.
	Method string `json:"method,omitempty"`
	// Q95 is the 95th-percentile demand, the figure to stock against when a stock-out costs more
	// than an unsold unit. Zero means the provider did not give one.
	Q95 float64 `json:"q95_units,omitempty"`
	// Buffer is a suggestion only. Nothing in this package writes stock or safety_buffer.
	Buffer *BufferSuggestion `json:"buffer_suggestion,omitempty"`
}

// Rejection is a forecast the guard refused, with the reason. It is reported, never dropped quietly.
type Rejection struct {
	SKU    string `json:"sku"`
	Reason string `json:"reason"`
}

// Omission is a SKU the provider declined to forecast (for example, too little history).
type Omission struct {
	SKU    string `json:"sku"`
	Reason string `json:"reason"`
}

// SeriesRequest is what a history-aware provider is given.
type SeriesRequest struct {
	Observations []Observation
	AsOf         time.Time // last complete day of history
	Horizon      int
	// Method is the forecasting method the seller chose (auto, ses, naive). Empty means auto.
	Method string
}

// SeriesResult is what a history-aware provider answers.
type SeriesResult struct {
	Forecasts    []Forecast
	Omitted      []Omission
	ModelVersion string
	Simulated    bool // the model was trained on simulated data
}

// HistoryProvider is a Provider that learns from daily series rather than a 28-day total.
type HistoryProvider interface {
	Provider
	HistoryDays() int
	ForecastSeries(ctx context.Context, request SeriesRequest) (SeriesResult, error)
}

// Provider is the seam a real model is called through. Keeping it an interface is what makes
// the absence of a provider a configuration state rather than a compile error — and it is the
// only place in the API where an outbound call is ever made.
type Provider interface {
	Name() string
	Model() string
	Forecast(ctx context.Context, observations []Observation, horizonDays int) ([]Forecast, error)
}

type Recommendation struct {
	HorizonDays int    `json:"horizon_days"`
	WindowDays  int    `json:"window_days"`
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	// Ready is true only when a provider answered this request. It is never true because
	// a fallback ran.
	Ready              bool          `json:"ready"`
	Reason             string        `json:"reason,omitempty"`
	GeneratedAt        time.Time     `json:"generated_at"`
	Source             string        `json:"source"`
	CategoryOptions    []string      `json:"category_options"`
	Observations       []Observation `json:"observations"`
	AllocationVariants []Observation `json:"allocation_variants,omitempty"`
	Forecasts          []Forecast    `json:"forecasts"`

	ModelVersion string `json:"model_version,omitempty"`
	// RequestedMethod is the method the seller selected for this feature. What actually answered is in
	// Provider/Model and in each forecast's Method; a fallback never overwrites this.
	RequestedMethod string `json:"requested_method"`
	// RunID points at the audit row (ai_forecast_runs) for this request.
	RunID string `json:"run_id,omitempty"`
	AsOf  string `json:"as_of,omitempty"`
	// FallbackFrom names the primary provider when it failed and a fallback answered.
	FallbackFrom          string      `json:"fallback_from,omitempty"`
	SimulatedTrainingData bool        `json:"simulated_training_data,omitempty"`
	Rejected              []Rejection `json:"rejected"`
	Omitted               []Omission  `json:"omitted"`
}

type Service struct {
	operationalScope     bool
	restockEnabled       bool
	replayEnabled        bool
	replayProductionSKUs []string
	hmDemo               bool
	repo                 *Repository
	provider             Provider
	fallback             Provider
	timeout              time.Duration
	buffer               BufferConfig
	monitor              *SyncMonitor
	now                  func() time.Time
	transferPreview      TransferPreviewer
	modeApplier          StockModeApplier
}

func NewService(db dbgen.DBTX, provider Provider, timeout time.Duration) *Service {
	service := &Service{repo: NewRepository(db), timeout: timeout, now: time.Now}
	// Typed-nil guard. NewHTTPProviderFromEnv returns *HTTPProvider, and handing a nil
	// pointer to a parameter of interface type produces a NON-nil interface holding a nil
	// value — so `provider != nil` is true while every call through it panics, and the
	// capability flag reports Ready() on a deployment with no provider at all. That is
	// exactly the kind of flag this codebase refuses to publish.
	switch typed := provider.(type) {
	case nil:
		return service
	case *HTTPProvider:
		if typed == nil {
			return service
		}
	case *LocalProvider:
		if typed == nil {
			return service
		}
	}
	service.provider = provider
	return service
}

// WithFallback attaches a provider that answers only when the primary fails. The response says so
// (fallback_from); a fallback is never presented as the primary.
func (s *Service) WithFallback(fallback Provider) *Service {
	if typed, ok := fallback.(*HTTPProvider); ok && typed == nil {
		return s
	}
	s.fallback = fallback
	return s
}

// WithBuffer sets the dynamic-buffer policy used for suggestions (default: disabled).
func (s *Service) WithBuffer(config BufferConfig) *Service {
	s.buffer = config
	return s
}

// Ready reports whether a provider is attached. The system capability flag reads this, so
// `ai_ready` in GET /api/v1/system can only be true when a call would actually be made.
func (s *Service) Ready() bool {
	return s != nil && s.provider != nil
}
