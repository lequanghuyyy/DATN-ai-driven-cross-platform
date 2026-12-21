package seed

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"os"
)

func DemoEnabled(c config.Config) (bool, error) {
	switch os.Getenv("HM_DEMO") {
	case "", "false":
		return false, nil
	case "true":
		if c.Env != "development" || c.DBName != "hm_demo" || c.Shopify.Enabled || c.Lazada.Enabled || c.Tiki.Enabled || c.Ebay.Enabled || c.WooCommerce.Enabled || c.OnboardingEnabled {
			return false, errors.New("H&M demo requires a dedicated development database without external connectors")
		}
		return true, nil
	default:
		return false, errors.New("invalid HM_DEMO")
	}
}

// Verify the marker even when HM_DEMO was omitted. A demo backup must never
// silently become the data source for production workers, metrics or forecasts.
func ValidateRuntime(ctx context.Context, pool *pgxpool.Pool, demo bool) error {
	var marked, ready, mixed bool
	err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM hm_demo_scope),
      EXISTS(SELECT FROM hm_demo_scope WHERE ready AND current_database()='hm_demo'),
      CASE WHEN $1::boolean THEN EXISTS(SELECT FROM channels WHERE environment<>'simulated' OR code NOT IN ('hm-demo-a','hm-demo-b'))
      ELSE EXISTS(SELECT FROM orders WHERE reference LIKE 'hmhist:%' OR reference LIKE 'hmsim:%' OR channel_code IN ('hm-history','hm-demo-a','hm-demo-b'))
        OR EXISTS(SELECT FROM channels WHERE code IN ('hm-demo-a','hm-demo-b')) END`, demo).Scan(&marked, &ready, &mixed)
	if err != nil {
		return fmt.Errorf("check H&M isolation (run migrations first): %w", err)
	}
	if demo != marked || demo && !ready || mixed {
		return errors.New("database has incompatible H&M demo data; use an isolated database (see docs/data/catalog-hm/README.md)")
	}
	return nil
}

func checkHistoryTarget(ctx context.Context, pool *pgxpool.Pool, env string) error {
	var allowed bool
	err := pool.QueryRow(ctx, `SELECT (current_database()='hm_demo' AND EXISTS(SELECT FROM hm_demo_scope) AND $1::bool)
      OR (current_schema() ~ '^datt_test_[0-9a-f]+$' AND $2::bool)`, os.Getenv("HM_DEMO") == "true" && env == "development", env == "test").Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return errors.New("historical sales and simulated stock require the isolated H&M demo database")
	}
	return nil
}

func BeginHMDemo(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `LOCK TABLE hm_demo_scope IN EXCLUSIVE MODE`); err != nil {
		return false, err
	}
	var clean, marked, ready bool
	if err = tx.QueryRow(ctx, `SELECT current_database()='hm_demo' AND NOT EXISTS(SELECT FROM products) AND NOT EXISTS(SELECT FROM orders)
        AND NOT EXISTS(SELECT FROM channels) AND NOT EXISTS(SELECT FROM users),
        EXISTS(SELECT FROM hm_demo_scope WHERE current_database()='hm_demo'), EXISTS(SELECT FROM hm_demo_scope WHERE ready)`).Scan(&clean, &marked, &ready); err != nil {
		return false, err
	}
	if !marked {
		if !clean {
			return false, errors.New("refusing to initialise an existing shop")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO hm_demo_scope DEFAULT VALUES`); err != nil {
			return false, err
		}
	}
	return ready, tx.Commit(ctx)
}
