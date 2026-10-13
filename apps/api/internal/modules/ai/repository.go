package ai

import (
	"context"
	"errors"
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
	now := time.Now().UTC()
	since := now.AddDate(0, 0, -windowDays)
	rows, err := s.repo.queries.ReportDemandHistory(ctx, dbgen.ReportDemandHistoryParams{
		Since:          pgtype.Timestamptz{Time: since, Valid: true},
		CategoryFilter: pgtext(filter.Category),
		RowLimit:       50,
	})
	if err != nil {
		return Recommendation{}, err
	}
	observations := make([]Observation, 0, len(rows))
	categories := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	for _, row := range rows {
		observations = append(observations, Observation{
			VariantID: row.VariantID, SKU: row.SKU, Category: row.Category,
			OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer,
			UnitsSold: row.UnitsSold, PricedLines: row.PricedLines,
		})
		if row.Category != "" && !seen[row.Category] {
			seen[row.Category] = true
			categories = append(categories, row.Category)
		}
	}
	recommendation := Recommendation{
		HorizonDays:     horizon,
		WindowDays:      windowDays,
		GeneratedAt:     now,
		Source:          "core-database",
		CategoryOptions: categories,
		Observations:    observations,
		Forecasts:       []Forecast{},
	}

	// No provider attached: the observed history is still returned, and `ready` stays false.
	// The alternative — running a local heuristic and labelling it a forecast — is the exact
	// thing this package was written to stop.
	if s.provider == nil {
		recommendation.Provider = ""
		recommendation.Model = ""
		recommendation.Ready = false
		recommendation.Reason = "no_ai_provider_configured"
		return recommendation, nil
	}
	recommendation.Provider = s.provider.Name()
	recommendation.Model = s.provider.Model()

	timeout := s.timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	forecasts, err := s.provider.Forecast(callCtx, observations, horizon)
	if err != nil {
		// The provider was called and failed. That is reported as a failure, NOT downgraded to
		// an empty forecast that reads like a considered answer.
		if errors.Is(err, ErrProviderUnavailable) {
			recommendation.Ready = false
			recommendation.Reason = "no_ai_provider_configured"
			return recommendation, nil
		}
		return Recommendation{}, err
	}
	recommendation.Ready = true
	recommendation.Reason = ""
	for _, forecast := range forecasts {
		// Bind each forecast to a variant the caller can act on. A forecast for a SKU that
		// is not in the observation set has nothing to reorder against.
		for _, observation := range observations {
			if observation.SKU == forecast.SKU {
				forecast.VariantID = observation.VariantID
				recommendation.Forecasts = append(recommendation.Forecasts, forecast)
				break
			}
		}
	}
	return recommendation, nil
}
