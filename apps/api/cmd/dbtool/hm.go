package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"os"
)

// envOr returns the environment value, or fallback when it is empty. The fallbacks are the container mount points.
func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func initHMDemo(ctx context.Context, pool *pgxpool.Pool, cfg config.Config) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(610011)`); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock(610011)`)
	ready, err := seed.BeginHMDemo(ctx, pool)
	if err != nil {
		return err
	}
	const email = "admin@hm.example"
	var admin string
	err = pool.QueryRow(ctx, `SELECT id::text FROM users WHERE email=$1 AND role='ADMIN' AND is_active`, email).Scan(&admin)
	if errors.Is(err, pgx.ErrNoRows) {
		result, err := auth.NewService(pool, cfg.AuthSessionTTL).CreateUser(ctx, email, os.Getenv("AUTH_PASSWORD"), auth.RoleAdmin)
		if err != nil {
			return errors.New("cannot provision H&M demo administrator")
		}
		admin = result.ID
	} else if err != nil {
		return err
	}
	products, variants, err := seed.ApplyHM(ctx, pool, cfg.Env)
	if err != nil {
		return err
	}
	added, missing, err := seed.ImportHMMedia(ctx, pool, envOr("HM_IMAGE_DIR", "/hm/images"), admin)
	if err != nil {
		return err
	}
	fmt.Printf("H&M catalogue: %d products, %d variants, %d new images, %d missing source images. Converted VND prices, FREE size, verify all package attributes.\n", products, variants, added, missing)
	if ready {
		return seed.ValidateRuntime(ctx, pool, true)
	}
	var imported bool
	if err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM orders WHERE reference LIKE 'hmhist:%')`).Scan(&imported); err != nil {
		return err
	}
	if !imported {
		report, err := seed.ApplyHMHistoryFile(ctx, pool, cfg.Env, envOr("HM_SALES_FILE", "/hm/sales.csv"), seed.HistoryOptions{RecentDays: 60})
		if err != nil {
			return err
		}
		fmt.Printf("Imported %d daily sales aggregates, %d units (no padding).\n", report.Orders, report.Units)
	}
	if _, err = seed.ApplyHMStock(ctx, pool, cfg.Env, 1); err != nil {
		return err
	}
	report, err := seed.ApplyAIDemo(ctx, pool, cfg.Env, seed.AIDemoOptions{HMSimulated: true, TopVariants: 5})
	if err != nil {
		return err
	}
	fmt.Printf("Two simulators, %d new listings.\n", report.Listings)
	_, err = pool.Exec(ctx, `UPDATE hm_demo_scope SET ready=true`)
	return err
}
