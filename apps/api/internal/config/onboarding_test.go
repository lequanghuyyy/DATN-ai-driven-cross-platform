package config

import "testing"

func TestOnboardingFlagDefaultsOffAndValidates(t *testing.T) {
	get := func(key string) string {
		if key == "DB_PASSWORD" {
			return "fixture-test-password"
		}
		return ""
	}
	cfg, e := From(get)
	if e != nil {
		t.Fatal(e)
	}
	if cfg.OnboardingEnabled {
		t.Fatal("onboarding defaulted on")
	}
	for _, value := range []string{"true", "false", "invalid"} {
		cfg, e = From(func(k string) string {
			if k == "ONBOARDING_ENABLED" {
				return value
			}
			return get(k)
		})
		if value == "invalid" {
			if e == nil {
				t.Fatal("bad flag accepted")
			}
		} else if e != nil || cfg.OnboardingEnabled != (value == "true") {
			t.Fatalf("%s %#v %v", value, cfg, e)
		}
	}
}
