package config

import "testing"

func TestScenarioPreviewRequiresOptInAndDevelopment(t *testing.T) {
	for _, c := range []struct {
		env, preview, scope    string
		wantPreview, wantScope bool
	}{
		{"development", "", "", false, false},
		{"development", "true", "", true, false},
		{"development", "invalid", "true", false, true},
		{"development", "true", "true", true, true},
		{"test", "true", "true", false, true},
	} {
		values := map[string]string{"DB_PASSWORD": "fixture-test-password", "APP_ENV": c.env,
			"AI_SCENARIO_PREVIEW_ENABLED": c.preview, "AI_OPERATIONAL_SCOPE_ENABLED": c.scope}
		cfg, err := From(func(k string) string { return values[k] })
		if err != nil || cfg.AIScenarioPreview != c.wantPreview || cfg.AIOperationalScope != c.wantScope {
			t.Errorf("flags %+v: preview %t scope %t err %v", c, cfg.AIScenarioPreview, cfg.AIOperationalScope, err)
		}
	}
}
