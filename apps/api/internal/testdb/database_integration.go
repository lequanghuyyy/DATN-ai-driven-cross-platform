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
	return newDatabase(t, nil)
}

// NewWithMigrationVersions creates the same disposable isolated schema as New, but applies
// only the explicitly requested migration files. This is useful for testing an independent
// module when an unrelated historical migration is broken on a clean database.
func NewWithMigrationVersions(t *testing.T, versions ...int64) *Database {
	if len(versions) == 0 {
		t.Fatal("at least one migration version is required")
	}
	return newDatabase(t, versions)
}

func newDatabase(t *testing.T, versions []int64) *Database {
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
	migrationDir := filepath.Join(filepath.Dir(file), "..", "..", "db", "migrations")
	if versions != nil {
		selectedDir, tempErr := os.MkdirTemp("", "datt-test-migrations-")
		if tempErr != nil {
			pool.Close()
			_, _ = admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
			admin.Close()
			t.Fatal("cannot create temporary migration directory")
		}
		t.Cleanup(func() { _ = os.RemoveAll(selectedDir) })
		for _, version := range versions {
			matches, globErr := filepath.Glob(filepath.Join(migrationDir, fmt.Sprintf("%05d_*.sql", version)))
			if globErr != nil || len(matches) != 1 {
				t.Fatalf("expected exactly one migration for version %d", version)
			}
			destination := filepath.Join(selectedDir, filepath.Base(matches[0]))
			content, readErr := os.ReadFile(matches[0])
			if readErr != nil || os.WriteFile(destination, content, 0o600) != nil {
				t.Fatalf("cannot prepare migration %d", version)
			}
		}
		migrationDir = selectedDir
	}
	d := &Database{Pool: pool, URL: u.String(), Schema: schema, MigrationDir: migrationDir}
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

// migrationSlots bounds how many goose migrations may run against one database at the same
// time. `go test ./...` starts one test binary per package, and each package migrated its
// schema by spawning goose, so a full run used to launch a dozen DDL storms at once. On a
// development machine that is enough load for PostgreSQL or the container to stall for a
// minute; when that happened, several packages were killed mid-migration at the old 60s
// timeout and the suite failed as a group. Four slots keeps most of the parallelism while
// making the peak self-inflicted load bounded.
const (
	migrationSlots    = 4
	migrationLockKind = 0x64617474 // "datt"
	// migrationTimeout is 5 minutes, not 60 seconds. It is not a guess: a measured failure
	// left every connection idle for ~89s with no database error, so the budget has to clear
	// a host/container pause and still have room for the migration itself.
	migrationTimeout = 5 * time.Minute
)

func (d *Database) Migrate(dir, action string) error {
	release, err := d.acquireMigrationSlot()
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), migrationTimeout)
	defer cancel()
	bin := os.Getenv("GOOSE_BIN")
	if bin == "" {
		bin = "goose"
	}
	// Split the action: exec.Command passes each element as one argv entry, so a
	// multi-word action such as "down-to 5" must not arrive as a single "down-to 5"
	// argument, which goose rejects as an unknown command.
	args := append([]string{bin, "-dir", dir}, strings.Fields(action)...)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+d.URL)
	output, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.ReplaceAll(string(output), d.URL, "[database URL redacted]")
		if pass := os.Getenv("DB_PASSWORD"); pass != "" {
			text = strings.ReplaceAll(text, pass, "[redacted]")
		}
		if ctx.Err() != nil {
			return fmt.Errorf("goose %s did not finish within %s (the database stayed silent rather than refusing) %s", action, migrationTimeout, text)
		}
		return fmt.Errorf("goose %s failed: %v %s", action, err, text)
	}
	return nil
}

// acquireMigrationSlot takes one of migrationSlots database-wide advisory locks. The lock is
// held on a dedicated pooled connection for the duration of the goose run and released
// afterwards; a killed test process releases it automatically because session advisory locks
// die with the session. Waiting is bounded by the same budget as the migration itself.
func (d *Database) acquireMigrationSlot() (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), migrationTimeout)
	conn, err := d.Pool.Acquire(ctx)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("cannot acquire a migration-lock connection: %w", err)
	}
	release := func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1,$2)", migrationLockKind, 0)
		cancel()
		conn.Release()
	}
	for {
		for slot := int32(1); slot <= migrationSlots; slot++ {
			var locked bool
			if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1,$2)", migrationLockKind, slot).Scan(&locked); err != nil {
				release()
				return nil, fmt.Errorf("cannot take a migration lock: %w", err)
			}
			if locked {
				slot := slot
				return func() {
					_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1,$2)", migrationLockKind, slot)
					cancel()
					conn.Release()
				}, nil
			}
		}
		if err := sleepOrDone(ctx, 100*time.Millisecond); err != nil {
			release()
			return nil, err
		}
	}
}

func sleepOrDone(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// MigrateTo lands on an exact migration version. Prefer this over N repeated "down"
// calls whenever a test asserts which migration refused to roll back: counting steps
// silently retargets the assertion as soon as a new migration is added, and the guard
// under test then goes unchecked.
func (d *Database) MigrateTo(dir string, version int64) error {
	return d.Migrate(dir, fmt.Sprintf("down-to %d", version))
}

// MigrateBackUp re-applies every migration after a test deliberately rolled some of them
// back.
//
// A test that calls MigrateTo leaves its schema permanently downgraded, and the damage is
// invisible from inside that test: it passes, and the NEXT test in the package fails for a
// reason that names a table its own fixture never created. Sharing one schema is what makes
// this necessary — a fresh schema per test is what would make it unnecessary. Restoring here
// rather than at each call site means the cleanup cannot be forgotten: a test that rolls the
// schema back and then panics still leaves the package usable.
func (d *Database) MigrateBackUp(dir string) error {
	return d.Migrate(dir, "up")
}
