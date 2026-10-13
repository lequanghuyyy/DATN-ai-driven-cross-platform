package ai

import (
	"os"
	"sort"
	"strings"
)

// Feature is one AI capability the Seller App can switch a model for.
//
// The list is a REGISTRY, not a wish list: a feature appears only when this deployment has a
// provider slot for it, and a slot only exists when its credentials are configured. A screen
// offering a model the backend would never call is the exact substitution the 11/10 report
// made and this package exists to prevent.
const (
	FeatureDemandForecast = "demand_forecast"
	FeatureReplenishment  = "replenishment"
	FeaturePriceReview    = "price_review"
)

// features is ordered so the UI renders the same list on every deployment. A map would give
// the same three entries in a different order each boot, which reads as the catalogue changing.
var features = []struct {
	key  string
	slot string
	name string
}{
	{FeatureDemandForecast, "forecast", "Dự báo nhu cầu"},
	{FeatureReplenishment, "replenishment", "Gợi ý bổ sung tồn"},
	{FeaturePriceReview, "price_review", "Rà soát giá"},
}

// FeatureConfig is what the caller may choose per feature, and where it is sent.
//
// Candidates come from the environment, not from a hardcoded list: a model this deployment
// cannot reach is not a choice. With nothing configured the slice is empty and `ready` is
// false, which is why the UI shows a reason instead of a dropdown.
type FeatureConfig struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Provider   string   `json:"provider"`
	Model      string   `json:"model"`
	Ready      bool     `json:"ready"`
	Reason     string   `json:"reason,omitempty"`
	Candidates []string `json:"candidates"`
}

// Registry is the whole answer to "which model does this feature use, and could it use
// another". It is served separately from the forecast result because it must be readable when
// there is no forecast to serve.
type Registry struct {
	Source   string          `json:"source"`
	Features []FeatureConfig `json:"features"`
}

// Registry reads the configuration without touching the database.
//
// Reading configuration is not a write, and a capability question should not fail because the
// database is down — a caller asking "may I use AI here" needs an answer that is about AI.
func (s *Service) Registry() Registry {
	out := Registry{Source: "process-environment", Features: make([]FeatureConfig, 0, len(features))}
	for _, feature := range features {
		entry := FeatureConfig{Key: feature.key, Label: feature.name, Candidates: candidatesFor(feature.slot)}
		provider := NewHTTPProviderFromEnv(feature.slot)
		if provider == nil {
			entry.Reason = "no_ai_provider_configured"
			out.Features = append(out.Features, entry)
			continue
		}
		entry.Provider = provider.Name()
		entry.Model = provider.Model()
		entry.Ready = true
		out.Features = append(out.Features, entry)
	}
	return out
}

// candidatesFor reads the per-feature allow list. Names are sorted so two deployments with
// the same configuration render the same dropdown.
func candidatesFor(slot string) []string {
	raw := strings.TrimSpace(os.Getenv("AI_MODELS_" + strings.ToUpper(slot)))
	if raw == "" {
		return []string{}
	}
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, name := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}
