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
	// SyncInterval is how often the outbox dispatcher looks for work, and SyncBatch bounds
	// one pass. A zero interval disables the dispatcher, which is a one-shot tool's setting
	// rather than a server's.
	//
	// Like the sweeper, the dispatcher is NOT gated on APP_ENV. It only talks to adapters,
	// and an adapter refuses any channel whose environment is not one it has been built
	// for — so running it everywhere cannot make this deployment write to a marketplace it
	// has no credential for.
	SyncInterval time.Duration
	SyncBatch    int32
	// ReplayRetention and PruneInterval control the replay ledger's retention. They default to
	// ON, unlike every write route: pruning completed idempotency rows deletes no sales
	// history and no live state, and a table that grows without bound eventually stops taking
	// writes, which is the one failure that would take the whole API down with it.
	ReplayRetention time.Duration
	PruneInterval   time.Duration
	PruneBatch      int32
	AllowedOrigins  []string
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

	c.SyncInterval, err = time.ParseDuration(value("SYNC_INTERVAL", "1s"))
	if err != nil || c.SyncInterval < 0 || c.SyncInterval > 10*time.Minute {
		return c, fmt.Errorf("SYNC_INTERVAL must be >=0 and <=10m")
	}
	syncBatch, err := strconv.ParseInt(value("SYNC_BATCH", "100"), 10, 32)
	if err != nil || syncBatch < 1 || syncBatch > 10000 {
		return c, fmt.Errorf("SYNC_BATCH must be 1..10000")
	}
	c.SyncBatch = int32(syncBatch)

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
	switch c.DBSSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return c, fmt.Errorf("DB_SSLMODE is invalid")
	}
	if c.Env == "production" && c.DBSSLMode != "verify-full" {
		return c, fmt.Errorf("production requires DB_SSLMODE=verify-full")
	}
	origins := value("CORS_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173,capacitor://localhost,https://localhost")
	for _, origin := range strings.Split(origins, ",") {
		origin = strings.TrimSpace(origin)
		u, e := url.Parse(origin)
		if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "capacitor") {
			return c, fmt.Errorf("CORS_ORIGINS must contain exact origins, without wildcard/path/credentials")
		}
		c.AllowedOrigins = append(c.AllowedOrigins, origin)
	}
	return c, nil
}

// DatabaseURL escapes reserved password characters. Never write this URL to logs.
func (c Config) DatabaseURL() string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(c.DBUser, c.DBPassword), Host: net.JoinHostPort(c.DBHost, strconv.Itoa(int(c.DBPort))), Path: "/" + c.DBName}
	q := u.Query()
	q.Set("sslmode", c.DBSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}
