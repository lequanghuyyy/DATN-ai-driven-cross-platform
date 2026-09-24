//go:build integration

// Package testdb isolates every integration test in a randomly named schema.
// It never truncates or drops the user's public schema.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/database"
)

type Database struct {
	Pool         *pgxpool.Pool
	URL          string
	Schema       string
	MigrationDir string
}

func New(t *testing.T) *Database {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != "test" {
		t.Fatal("integration tests require APP_ENV=test and permission to create disposable schemas")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var raw [12]byte
	if _, err = rand.Read(raw[:]); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	schema := "datt_test_" + hex.EncodeToString(raw[:])
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal("cannot create isolated test schema")
	}
	u, _ := url.Parse(cfg.DatabaseURL())
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
		t.Fatal(err)
	}
	_, file, _, _ := runtime.Caller(0)
	d := &Database{Pool: pool, URL: u.String(), Schema: schema, MigrationDir: filepath.Join(filepath.Dir(file), "..", "..", "db", "migrations")}
	t.Cleanup(func() {
		pool.Close()
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error("failed to remove isolated test schema")
		}
		admin.Close()
	})
	if err = d.Migrate(d.MigrationDir, "up"); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *Database) Migrate(dir, action string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	bin := os.Getenv("GOOSE_BIN")
	if bin == "" {
		bin = "goose"
	}
	cmd := exec.CommandContext(ctx, bin, "-dir", dir, action)
	cmd.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+d.URL)
	output, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.ReplaceAll(string(output), d.URL, "[database URL redacted]")
		if pass := os.Getenv("DB_PASSWORD"); pass != "" {
			text = strings.ReplaceAll(text, pass, "[redacted]")
		}
		return fmt.Errorf("goose %s failed: %v %s", action, err, text)
	}
	return nil
}
