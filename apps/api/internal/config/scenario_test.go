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

func TestScenarioExecutionRequiresBothFlagsAndAnExplicitSKU(t *testing.T) {
	for _, tc := range []struct {
		env, preview, scope, skus string
		want                      int
	}{
		{"development", "true", "true", "", 0},
		{"development", "true", "true", "* ", 0},
		{"development", "true", "true", " A, B, ", 2},
		{"test", "true", "true", "A", 0},
		{"development", "false", "true", "A", 0},
		{"development", "true", "false", "A", 0},
	} {
		env := map[string]string{"APP_ENV": tc.env, "DB_PASSWORD": "test-fixture-password", "AI_SCENARIO_PREVIEW_ENABLED": tc.preview, "AI_OPERATIONAL_SCOPE_ENABLED": tc.scope, "AI_SCENARIO_EXECUTION_SKUS": tc.skus}
		c, err := From(func(k string) string { return env[k] })
		if err != nil || len(c.AIScenarioSKUs) != tc.want {
			t.Fatal(tc, err)
		}
	}
}
