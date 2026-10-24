package config

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDefaultsAndPasswordEscaping(t *testing.T) {
	password := "local:p@ss/word?"
	c, err := From(func(k string) string {
		if k == "DB_PASSWORD" {
			return password
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(c.DatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := u.User.Password()
	if got != password || c.DBMaxConns != 10 || c.DBPort != 5432 {
		t.Fatalf("incorrect config or password escaping")
	}
}
func TestRejectInvalidConfig(t *testing.T) {
	cases := []struct{ name, key, value string }{
		{"missing password", "DB_PASSWORD", ""}, {"bad port", "DB_PORT", "65536"}, {"zero port", "DB_PORT", "0"},
		{"bad pool", "DB_MAX_CONNS", "-1"}, {"too large pool", "DB_MAX_CONNS", "101"},
		{"bad timeout", "DB_TIMEOUT", "0s"}, {"bad address", "HTTP_ADDR", "oops"},
		{"bad http port", "HTTP_ADDR", "127.0.0.1:0"}, {"bad ssl", "DB_SSLMODE", "trust"},
		{"wildcard origin", "WEB_ORIGINS", "*"}, {"origin path", "WEB_ORIGINS", "https://example.com/path"},
		{"origin credentials", "WEB_ORIGINS", "https://user:pass@example.com"},
		{"null origin", "WEB_ORIGINS", "null"}, {"bad webview origin", "WEBVIEW_ORIGINS", "https://mobile.example"},
		{"production tls", "APP_ENV", "production"}, {"unknown env", "APP_ENV", "staging-typo"},
		{"unparseable retention", "REPLAY_RETENTION", "thirty days"}, {"negative retention", "REPLAY_RETENTION", "-1h"},
		{"retention over a year", "REPLAY_RETENTION", "8761h"}, {"retention under a day", "REPLAY_RETENTION", "6h"},
		{"retention just under a day", "REPLAY_RETENTION", "23h59m"},
		{"unparseable prune interval", "PRUNE_INTERVAL", "hourly"}, {"negative prune interval", "PRUNE_INTERVAL", "-1h"},
		{"prune interval over a day", "PRUNE_INTERVAL", "25h"}, {"zero prune batch", "PRUNE_BATCH", "0"},
		{"negative prune batch", "PRUNE_BATCH", "-1"}, {"prune batch over cap", "PRUNE_BATCH", "10001"},
		{"short auth ttl", "AUTH_SESSION_TTL", "4m"}, {"long auth ttl", "AUTH_SESSION_TTL", "721h"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := From(func(k string) string {
				if k == tc.key {
					return tc.value
				}
				if k == "DB_PASSWORD" {
					return "sensitive-example"
				}
				return ""
			})
			if err == nil {
				t.Fatal("expected rejection")
			}
			if strings.Contains(err.Error(), "sensitive-example") {
				t.Fatal("credential leaked")
			}
		})
	}
}

// TestRetentionDefaultsAreLong pins the shipped defaults, because the safety argument for
// pruning at all rests on them: 30 days is what makes a client retry land inside the replay
// window, and pruning is on by default in EVERY environment.
func TestRetentionDefaultsAreLong(t *testing.T) {
	c, err := From(func(k string) string {
		if k == "DB_PASSWORD" {
			return "sensitive-example"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.ReplayRetention != 30*24*time.Hour {
		t.Fatalf("retention default is %v, want 720h", c.ReplayRetention)
	}
	if c.PruneInterval != time.Hour {
		t.Fatalf("prune interval default is %v, want 1h", c.PruneInterval)
	}
	if c.PruneBatch != 500 {
		t.Fatalf("prune batch default is %d, want 500", c.PruneBatch)
	}
}

// TestRetentionAcceptsTheFloorItselfAndZero checks the two boundary values the rejection
// table cannot express. 24h is the shortest window that is safe, so it must be accepted
// rather than caught by a < instead of a <= — an off-by-one there would refuse the safest
// configuration an operator can choose. 0 disables pruning and must stay legal: a one-shot
// tool pointed at a database being inspected has to be able to say "do not touch this".
func TestRetentionAcceptsTheFloorItselfAndZero(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        time.Duration
	}{
		{"exactly the floor", "24h", 24 * time.Hour},
		{"disabled", "0", 0},
		{"one year", "8760h", 365 * 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := From(func(k string) string {
				switch k {
				case "DB_PASSWORD":
					return "sensitive-example"
				case "REPLAY_RETENTION":
					return tc.value
				}
				return ""
			})
			if err != nil {
				t.Fatalf("%s must be accepted: %v", tc.value, err)
			}
			if c.ReplayRetention != tc.want {
				t.Fatalf("retention is %v, want %v", c.ReplayRetention, tc.want)
			}
		})
	}
}

// TestShortRetentionIsRejectedByTheFloorAndNotByParsing pins WHY a short window is refused.
// A regression that made "6h" fail in ParseDuration rather than in the floor check would
// still pass the rejection table above, and would silently restore the ability to configure
// the one setting that produces silent double-sells.
func TestShortRetentionIsRejectedByTheFloorAndNotByParsing(t *testing.T) {
	_, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "REPLAY_RETENTION":
			return "6h"
		}
		return ""
	})
	if err == nil {
		t.Fatal("a six-hour replay window must not start")
	}
	if !strings.Contains(err.Error(), "24h") {
		t.Fatalf("the refusal does not name the floor, so an operator cannot fix it: %v", err)
	}
}

func TestInventorySyncModeAndAllocationConfig(t *testing.T) {
	c, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "INVENTORY_SYNC_MODE":
			return "polling"
		case "POLL_INTERVAL":
			return "5s"
		case "INVENTORY_ALLOCATION_WEIGHTS":
			return "shopee=35,tiktok=25,pos-web=20"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.InventorySyncMode != "polling" || c.PollInterval != 5*time.Second ||
		c.AllocationWeights["shopee"] != 35 || c.AllocationWeights["tiktok"] != 25 || c.AllocationWeights["pos-web"] != 20 {
		t.Fatalf("unexpected polling config: %+v", c)
	}
}

func TestReconciliationConfigIsIndependentAndValidated(t *testing.T) {
	c, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "INVENTORY_SYNC_MODE":
			return "disabled"
		case "RECONCILIATION_ENABLED":
			return "true"
		case "RECONCILIATION_INTERVAL":
			return "45s"
		case "RECONCILIATION_BATCH_SIZE":
			return "12"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.InventorySyncMode != "disabled" || !c.ReconciliationEnabled || c.ReconciliationInterval != 45*time.Second || c.ReconciliationBatch != 12 {
		t.Fatalf("reconciliation was not configured independently: %+v", c)
	}
	for _, tc := range []struct{ key, value string }{{"RECONCILIATION_ENABLED", "sometimes"}, {"RECONCILIATION_INTERVAL", "0s"}, {"RECONCILIATION_BATCH_SIZE", "0"}} {
		_, err := From(func(k string) string {
			if k == "DB_PASSWORD" {
				return "sensitive-example"
			}
			if k == tc.key {
				return tc.value
			}
			if k == "RECONCILIATION_ENABLED" {
				return "true"
			}
			return ""
		})
		if err == nil {
			t.Fatalf("accepted %s=%q", tc.key, tc.value)
		}
	}
}

func TestInvalidInventorySyncConfigIsRejected(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{key: "INVENTORY_SYNC_MODE", value: "both"},
		{key: "POLL_INTERVAL", value: "-1s"},
		{key: "INVENTORY_ALLOCATION_WEIGHTS", value: "shopee=0"},
		{key: "INVENTORY_ALLOCATION_WEIGHTS", value: "Shopee=35"},
		{key: "INVENTORY_ALLOCATION_WEIGHTS", value: "shopee=1,shopee=2"},
	} {
		_, err := From(func(k string) string {
			if k == "DB_PASSWORD" {
				return "sensitive-example"
			}
			if k == tc.key {
				return tc.value
			}
			return ""
		})
		if err == nil {
			t.Fatalf("accepted %s=%q", tc.key, tc.value)
		}
	}
	_, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "INVENTORY_SYNC_MODE":
			return "polling"
		case "POLL_INTERVAL":
			return "0"
		}
		return ""
	})
	if err == nil {
		t.Fatal("polling mode accepted a disabled interval")
	}
}
