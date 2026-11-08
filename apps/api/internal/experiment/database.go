package experiment

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
)

// apiRoot is apps/api. It is derived from this file's own location so the runner works from any
// working directory, which is what a CI job and a reviewer's shell would otherwise disagree on.
func apiRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func repoRoot() string { return filepath.Clean(filepath.Join(apiRoot(), "..", "..")) }

// database owns one isolated schema for the whole run. The public schema is never touched:
// every statement the runner issues executes with search_path set to the disposable schema, so
// a bug here can drop the experiment's own tables and nothing else.
type database struct {
	pool         *pgxpool.Pool
	admin        *pgxpool.Pool
	schema       string
	url          string
	migrationDir string
	logger       *slog.Logger
}

func newDatabase(ctx context.Context, cfg config.Config, logger *slog.Logger) (*database, error) {
	if cfg.Env != "test" {
		return nil, fmt.Errorf("experiments require APP_ENV=test, got %q: refusing to migrate or seed a %s database", cfg.Env, cfg.Env)
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	schema := fmt.Sprintf("datt_exp_%s_%s", time.Now().UTC().Format("20060102t150405"), hex.EncodeToString(raw[:]))
	admin, err := pgxpool.New(ctx, cfg.DatabaseURL())
	if err != nil {
		return nil, fmt.Errorf("open admin connection: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := admin.Ping(pingCtx); err != nil {
		admin.Close()
		return nil, fmt.Errorf("cannot reach PostgreSQL at the configured host: %w", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		return nil, fmt.Errorf("cannot create experiment schema: %w", err)
	}
	scoped := cfg.DatabaseURL()
	u, err := url.Parse(scoped)
	if err != nil {
		admin.Close()
		return nil, err
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
		return nil, fmt.Errorf("open scoped connection: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
		return nil, fmt.Errorf("scoped connection cannot see schema %s: %w", schema, err)
	}
	return &database{
		pool: pool, admin: admin, schema: schema, url: u.String(),
		migrationDir: filepath.Join(apiRoot(), "db", "migrations"), logger: logger,
	}, nil
}

func (d *database) close(ctx context.Context, keep bool) {
	d.pool.Close()
	if keep {
		d.logger.Info("keeping experiment schema for inspection", "schema", d.schema)
	} else {
		cleanup, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if _, err := d.admin.Exec(cleanup, "DROP SCHEMA "+pgx.Identifier{d.schema}.Sanitize()+" CASCADE"); err != nil {
			d.logger.Error("failed to drop experiment schema", "schema", d.schema, "error", err)
		}
	}
	d.admin.Close()
}

// migrate runs goose against the scoped connection. It uses the same CLI the integration suite
// uses, so the experiment schema is built by the same migrations the product ships rather than
// by a copy of the DDL that could drift.
func (d *database) migrate(ctx context.Context) error {
	bin := os.Getenv("GOOSE_BIN")
	if bin == "" {
		bin = "goose"
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, "-dir", d.migrationDir, "up")
	cmd.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+d.url)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("goose up failed: %v %s", err, redact(string(output), d.url))
	}
	return nil
}

func redact(text, dbURL string) string {
	text = strings.ReplaceAll(text, dbURL, "[database URL redacted]")
	if pass := os.Getenv("DB_PASSWORD"); pass != "" {
		text = strings.ReplaceAll(text, pass, "[redacted]")
	}
	return text
}

func (d *database) postgresVersion(ctx context.Context) string {
	var version string
	if err := d.pool.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		return "unknown"
	}
	return version
}

// experimentTables are the two tables that exist only for this experiment. They are created here
// at runtime rather than by a migration: a channel's accumulated accepted quantity is a
// property of the simulated channel model, not of the shop's inventory, and a production
// migration that added it would be a migration for a harness that production does not run.
const experimentDDL = `
CREATE TABLE IF NOT EXISTS experiment_channel_stock (
    channel_id uuid PRIMARY KEY,
    channel_code text NOT NULL,
    published_quantity bigint NOT NULL CHECK (published_quantity >= 0),
    accepted_since_publish bigint NOT NULL CHECK (accepted_since_publish >= 0),
    available_quantity bigint NOT NULL,
    last_pushed_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE IF NOT EXISTS experiment_channel_orders (
    run_id text NOT NULL,
    sequence integer NOT NULL,
    source text NOT NULL,
    channel_id text,
    channel_code text,
    external_order_id text,
    external_listing_id text,
    variant_id text,
    sku text,
    quantity bigint NOT NULL,
    channel_published bigint,
    channel_available_before bigint,
    channel_accepted boolean,
    refusal_reason text,
    core_status text,
    core_reason text,
    order_id text,
    oversell_quantity bigint NOT NULL DEFAULT 0,
    latency_ms bigint,
    accepted_at timestamptz,
    core_decided_at timestamptz,
    PRIMARY KEY (run_id, sequence)
);
`

func (d *database) ensureExperimentTables(ctx context.Context) error {
	if _, err := d.pool.Exec(ctx, experimentDDL); err != nil {
		return fmt.Errorf("create experiment tables: %w", err)
	}
	return nil
}

// seedShop writes the fixed identities the manifest names and the two simulated channels the
// experiment allocates between. Both channels carry both variants so the traffic workload has
// more than one listing to distribute across.
func (d *database) seedShop(ctx context.Context) error {
	if err := seed.Apply(ctx, d.pool, "test"); err != nil {
		return fmt.Errorf("seed demo catalogue: %w", err)
	}
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO shops (id, name, currency) VALUES ($1::uuid, 'Experiment Shop', 'VND')
		  ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name`, []any{ShopID}},
		{`INSERT INTO channels (id, shop_id, code, name, type, environment, status)
		  VALUES ($1::uuid, $2::uuid, $3, 'Experiment Channel A', 'marketplace', 'simulated', 'connected')
		  ON CONFLICT (id) DO UPDATE SET code = EXCLUDED.code, environment = 'simulated', status = 'connected'`,
			[]any{ChannelAID, ShopID, "exp-shop-a"}},
		{`INSERT INTO channels (id, shop_id, code, name, type, environment, status)
		  VALUES ($1::uuid, $2::uuid, $3, 'Experiment Channel B', 'marketplace', 'simulated', 'connected')
		  ON CONFLICT (id) DO UPDATE SET code = EXCLUDED.code, environment = 'simulated', status = 'connected'`,
			[]any{ChannelBID, ShopID, "exp-shop-b"}},
		{`INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, quantity_basis, allocation_state)
		  VALUES ($1::uuid, $2::uuid, $3, true, 'ats', 'participating')
		  ON CONFLICT (channel_id, variant_id) DO UPDATE SET external_sku = EXCLUDED.external_sku, listed = true,
		  quantity_basis = 'ats', allocation_state = 'participating'`,
			[]any{ChannelAID, Variant41, externalA41}},
		{`INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, quantity_basis, allocation_state)
		  VALUES ($1::uuid, $2::uuid, $3, true, 'ats', 'participating')
		  ON CONFLICT (channel_id, variant_id) DO UPDATE SET external_sku = EXCLUDED.external_sku, listed = true,
		  quantity_basis = 'ats', allocation_state = 'participating'`,
			[]any{ChannelAID, Variant42, externalA42}},
		{`INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, quantity_basis, allocation_state)
		  VALUES ($1::uuid, $2::uuid, $3, true, 'ats', 'participating')
		  ON CONFLICT (channel_id, variant_id) DO UPDATE SET external_sku = EXCLUDED.external_sku, listed = true,
		  quantity_basis = 'ats', allocation_state = 'participating'`,
			[]any{ChannelBID, Variant41, externalB41}},
		{`INSERT INTO channel_listings (channel_id, variant_id, external_sku, listed, quantity_basis, allocation_state)
		  VALUES ($1::uuid, $2::uuid, $3, true, 'ats', 'participating')
		  ON CONFLICT (channel_id, variant_id) DO UPDATE SET external_sku = EXCLUDED.external_sku, listed = true,
		  quantity_basis = 'ats', allocation_state = 'participating'`,
			[]any{ChannelBID, Variant42, externalB42}},
	}
	for _, statement := range statements {
		if _, err := d.pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			return err
		}
	}
	return nil
}

// setBalance sets one variant's core stock. The seed inserts balances ON CONFLICT DO NOTHING, so
// a runner that did not overwrite them would measure the demo's 5/10 rather than its config.
func (d *database) setBalance(ctx context.Context, variantID string, onHand, safety int64) error {
	_, err := d.pool.Exec(ctx, `UPDATE inventory_balances SET on_hand = $2, reserved = 0, safety_buffer = $3, version = version + 1, updated_at = clock_timestamp() WHERE variant_id = $1::uuid`, variantID, onHand, safety)
	if err != nil {
		return err
	}
	return nil
}

// snapshot reads the Core's own numbers. It is the authority the summary reports: an experiment
// that trusted its own arithmetic instead of the committed balances would be measuring itself.
type coreSnapshot struct {
	OnHand       int64
	Reserved     int64
	SafetyBuffer int64
	Version      int64
	GlobalATS    int64
}

func (d *database) coreSnapshot(ctx context.Context, variantID string) (coreSnapshot, error) {
	var snap coreSnapshot
	err := d.pool.QueryRow(ctx, `SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances WHERE variant_id = $1::uuid`, variantID).
		Scan(&snap.OnHand, &snap.Reserved, &snap.SafetyBuffer, &snap.Version)
	if err != nil {
		return snap, err
	}
	snap.GlobalATS = snap.OnHand - snap.Reserved - snap.SafetyBuffer
	if snap.GlobalATS < 0 {
		snap.GlobalATS = 0
	}
	return snap, nil
}

type listingState struct {
	ChannelCode      string
	ChannelID        string
	ExternalSKU      string
	TargetQuantity   *int64
	TargetVersion    int64
	PushedQuantity   *int64
	ReportedQuantity *int64
	PushedVersion    int64
	PushedAt         *time.Time
}

func (d *database) listingsForVariant(ctx context.Context, variantID string) ([]listingState, error) {
	rows, err := d.pool.Query(ctx, `SELECT c.code, c.id::text, l.external_sku, l.target_quantity, l.target_version,
		l.pushed_quantity, l.reported_quantity, l.pushed_version, l.pushed_at
		FROM channel_listings l JOIN channels c ON c.id = l.channel_id
		WHERE l.variant_id = $1::uuid ORDER BY c.code`, variantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []listingState
	for rows.Next() {
		var state listingState
		if err := rows.Scan(&state.ChannelCode, &state.ChannelID, &state.ExternalSKU, &state.TargetQuantity, &state.TargetVersion, &state.PushedQuantity, &state.ReportedQuantity, &state.PushedVersion, &state.PushedAt); err != nil {
			return nil, err
		}
		out = append(out, state)
	}
	return out, rows.Err()
}

type pollAttempt struct {
	ID               int64   `json:"id"`
	ListingID        string  `json:"listing_id"`
	ChannelCode      string  `json:"channel_code"`
	SnapshotVersion  int64   `json:"snapshot_version"`
	TargetQuantity   int64   `json:"target_quantity"`
	PushedQuantity   *int64  `json:"pushed_quantity,omitempty"`
	ReportedQuantity *int64  `json:"reported_quantity,omitempty"`
	Status           string  `json:"status"`
	Error            *string `json:"error,omitempty"`
	StartedAt        string  `json:"started_at"`
	FinishedAt       *string `json:"finished_at,omitempty"`
	LatencyMS        *int64  `json:"latency_ms,omitempty"`
}

func (d *database) pollAttempts(ctx context.Context) ([]pollAttempt, error) {
	rows, err := d.pool.Query(ctx, `SELECT a.id, a.listing_id::text, c.code, a.snapshot_version, a.target_quantity,
		a.pushed_quantity, a.reported_quantity, a.status, a.error,
		to_char(a.started_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'), to_char(a.finished_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'), a.latency_ms
		FROM inventory_poll_attempts a JOIN channels c ON c.id = a.channel_id ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]pollAttempt, 0)
	for rows.Next() {
		var attempt pollAttempt
		var finished *string
		if err := rows.Scan(&attempt.ID, &attempt.ListingID, &attempt.ChannelCode, &attempt.SnapshotVersion, &attempt.TargetQuantity, &attempt.PushedQuantity, &attempt.ReportedQuantity, &attempt.Status, &attempt.Error, &attempt.StartedAt, &finished, &attempt.LatencyMS); err != nil {
			return nil, err
		}
		attempt.FinishedAt = finished
		out = append(out, attempt)
	}
	return out, rows.Err()
}
