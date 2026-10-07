// Package config reads and validates environment configuration. It never logs credentials.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env           string
	HTTPAddr      string
	DBHost        string
	DBPort        uint16
	DBName        string
	DBUser        string
	DBPassword    string
	DBSSLMode     string
	DBMaxConns    int32
	DBTimeout     time.Duration
	SweepInterval time.Duration
	SweepBatch    int32
	// ReplayRetention and PruneInterval control the replay ledger's retention. They default to
	// ON, unlike every write route: pruning completed idempotency rows deletes no sales
	// history and no live state, and a table that grows without bound eventually stops taking
	// writes, which is the one failure that would take the whole API down with it.
	ReplayRetention time.Duration
	PruneInterval   time.Duration
	PruneBatch      int32
	WebOrigins      []string
	WebViewOrigins  []string
	AuthSessionTTL  time.Duration
}

func Load() (Config, error) { return From(os.Getenv) }

// From accepts a lookup function so tests do not mutate process-wide environment.
func From(get func(string) string) (Config, error) {
	value := func(key, fallback string) string {
		if v := get(key); v != "" {
			return v
		}
		return fallback
	}
	c := Config{Env: value("APP_ENV", "development"), HTTPAddr: value("HTTP_ADDR", "127.0.0.1:8080"), DBHost: value("DB_HOST", "127.0.0.1"), DBName: value("DB_NAME", "datt"), DBUser: value("DB_USER", "datt"), DBPassword: get("DB_PASSWORD"), DBSSLMode: value("DB_SSLMODE", "disable")}
	if c.Env != "development" && c.Env != "test" && c.Env != "production" {
		return c, fmt.Errorf("APP_ENV must be development, test or production")
	}
	if _, p, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		return c, fmt.Errorf("HTTP_ADDR must be host:port")
	} else if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
		return c, fmt.Errorf("HTTP_ADDR port must be 1..65535")
	}
	if c.DBPassword == "" {
		return c, fmt.Errorf("DB_PASSWORD is required")
	}
	port, err := strconv.ParseUint(value("DB_PORT", "5432"), 10, 16)
	if err != nil || port == 0 {
		return c, fmt.Errorf("DB_PORT must be 1..65535")
	}
	c.DBPort = uint16(port)
	conns, err := strconv.ParseInt(value("DB_MAX_CONNS", "10"), 10, 32)
	if err != nil || conns < 1 || conns > 100 {
		return c, fmt.Errorf("DB_MAX_CONNS must be 1..100")
	}
	c.DBMaxConns = int32(conns)
	c.DBTimeout, err = time.ParseDuration(value("DB_TIMEOUT", "3s"))
	if err != nil || c.DBTimeout <= 0 || c.DBTimeout > 30*time.Second {
		return c, fmt.Errorf("DB_TIMEOUT must be >0 and <=30s")
	}
	// The sweeper runs in EVERY environment, including production: leaked holds are a
	// correctness bug, not a development affordance. A zero value disables it, which is
	// only useful for a one-shot tool that must not move stock.
	c.SweepInterval, err = time.ParseDuration(value("SWEEP_INTERVAL", "30s"))
	if err != nil || c.SweepInterval < 0 || c.SweepInterval > 10*time.Minute {
		return c, fmt.Errorf("SWEEP_INTERVAL must be >=0 and <=10m")
	}
	batch, err := strconv.ParseInt(value("SWEEP_BATCH", "200"), 10, 32)
	if err != nil || batch < 1 || batch > 10000 {
		return c, fmt.Errorf("SWEEP_BATCH must be 1..10000")
	}
	c.SweepBatch = int32(batch)

	// Retention for the replay ledger, on for the same reason the sweeper is. The floor is
	// the important number here: a REPLAY_RETENTION of a few hours is a configuration that
	// looks reasonable and produces silent double-sells for any client whose network is bad
	// for longer than that, so a value under a day is rejected at startup rather than
	// accepted and believed. Zero disables pruning entirely, which is only useful for a
	// one-shot tool against a database being inspected.
	c.ReplayRetention, err = time.ParseDuration(value("REPLAY_RETENTION", "720h"))
	if err != nil || c.ReplayRetention < 0 || c.ReplayRetention > 365*24*time.Hour {
		return c, fmt.Errorf("REPLAY_RETENTION must be >=0 and <=8760h")
	}
	if c.ReplayRetention > 0 && c.ReplayRetention < 24*time.Hour {
		return c, fmt.Errorf("REPLAY_RETENTION under 24h risks a replayed request executing twice")
	}
	c.PruneInterval, err = time.ParseDuration(value("PRUNE_INTERVAL", "1h"))
	if err != nil || c.PruneInterval < 0 || c.PruneInterval > 24*time.Hour {
		return c, fmt.Errorf("PRUNE_INTERVAL must be >=0 and <=24h")
	}
	pruneBatch, err := strconv.ParseInt(value("PRUNE_BATCH", "500"), 10, 32)
	if err != nil || pruneBatch < 1 || pruneBatch > 10000 {
		return c, fmt.Errorf("PRUNE_BATCH must be 1..10000")
	}
	c.PruneBatch = int32(pruneBatch)
	c.AuthSessionTTL, err = time.ParseDuration(value("AUTH_SESSION_TTL", "24h"))
	if err != nil || c.AuthSessionTTL < 5*time.Minute || c.AuthSessionTTL > 30*24*time.Hour {
		return c, fmt.Errorf("AUTH_SESSION_TTL must be between 5m and 720h")
	}
	switch c.DBSSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return c, fmt.Errorf("DB_SSLMODE is invalid")
	}
	if c.Env == "production" && c.DBSSLMode != "verify-full" {
		return c, fmt.Errorf("production requires DB_SSLMODE=verify-full")
	}
	webDefault := "http://localhost:5173,http://127.0.0.1:5173"
	webViewDefault := "capacitor://localhost,https://localhost"
	if c.Env == "production" && (get("WEB_ORIGINS") == "" || get("WEBVIEW_ORIGINS") == "") {
		return c, fmt.Errorf("production requires explicit WEB_ORIGINS and WEBVIEW_ORIGINS")
	}
	c.WebOrigins, err = parseOrigins(value("WEB_ORIGINS", webDefault), func(u *url.URL) bool {
		if u.Scheme != "http" && u.Scheme != "https" {
			return false
		}
		if c.Env == "production" {
			host := strings.ToLower(u.Hostname())
			return u.Scheme == "https" && host != "localhost" && host != "127.0.0.1" && host != "::1"
		}
		return true
	})
	if err != nil {
		return c, fmt.Errorf("WEB_ORIGINS must contain exact browser origins; production requires non-local HTTPS")
	}
	c.WebViewOrigins, err = parseOrigins(value("WEBVIEW_ORIGINS", webViewDefault), func(u *url.URL) bool {
		return u.String() == "capacitor://localhost" || u.String() == "https://localhost"
	})
	if err != nil {
		return c, fmt.Errorf("WEBVIEW_ORIGINS may contain only capacitor://localhost or https://localhost")
	}
	return c, nil
}

func parseOrigins(raw string, allowed func(*url.URL) bool) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("origins are required")
	}
	seen := map[string]bool{}
	var origins []string
	for _, value := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(value)
		u, err := url.Parse(origin)
		if err != nil || origin == "" || origin == "null" || origin == "*" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || !allowed(u) {
			return nil, fmt.Errorf("invalid origin")
		}
		if !seen[origin] {
			seen[origin] = true
			origins = append(origins, origin)
		}
	}
	return origins, nil
}

// DatabaseURL escapes reserved password characters. Never write this URL to logs.
func (c Config) DatabaseURL() string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(c.DBUser, c.DBPassword), Host: net.JoinHostPort(c.DBHost, strconv.Itoa(int(c.DBPort))), Path: "/" + c.DBName}
	q := u.Query()
	q.Set("sslmode", c.DBSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}
