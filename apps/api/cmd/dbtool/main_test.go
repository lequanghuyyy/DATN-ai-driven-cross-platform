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
	t.Setenv("WEB_ORIGINS", "https://seller.example")
	t.Setenv("WEBVIEW_ORIGINS", "capacitor://localhost")
	if err := run([]string{"seed"}); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("production seed: %v", err)
	}
	if err := run([]string{"down", "--confirm-destructive"}); err == nil {
		t.Fatal("production down accepted")
	}
}

func TestReadPasswordNeverUsesCommandArguments(t *testing.T) {
	password, err := readPassword(strings.NewReader("a-safe-password\n"), func(string) string { return "" })
	if err != nil || password != "a-safe-password" {
		t.Fatalf("password=%q err=%v", password, err)
	}
	if _, err := readPassword(strings.NewReader("short"), func(string) string { return "" }); err == nil {
		t.Fatal("short password accepted")
	}
}
