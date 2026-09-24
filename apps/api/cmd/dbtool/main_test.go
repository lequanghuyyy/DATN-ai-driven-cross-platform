package main

import (
	"strings"
	"testing"
)

func TestRejectUnsafeOrUnknownCommand(t *testing.T) {
	t.Setenv("DB_PASSWORD", "test-only-not-real")
	t.Setenv("APP_ENV", "test")
	for _, args := range [][]string{nil, {"reset"}, {"down"}, {"down", "wrong-confirmation"}, {"up", "extra"}} {
		if err := run(args); err == nil {
			t.Fatalf("unsafe arguments accepted: %v", args)
		}
	}
}

func TestProductionCannotSeedOrDown(t *testing.T) {
	t.Setenv("DB_PASSWORD", "test-only-not-real")
	t.Setenv("APP_ENV", "production")
	t.Setenv("DB_SSLMODE", "verify-full")
	if err := run([]string{"seed"}); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("production seed: %v", err)
	}
	if err := run([]string{"down", "--confirm-destructive"}); err == nil {
		t.Fatal("production down accepted")
	}
}
