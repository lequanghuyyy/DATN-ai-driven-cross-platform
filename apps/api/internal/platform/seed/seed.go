// Package seed inserts demo identities without resetting stock on rerun.
package seed

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed catalog.sql
var catalog string

func Apply(ctx context.Context, pool *pgxpool.Pool, environment string) error {
	if environment != "development" && environment != "test" {
		return errors.New("demo seeding is disabled outside development/test")
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, catalog); err != nil {
		return err
	}
	// Existing UUIDs must not accidentally point at another product or variant.
	expected := []struct{ id, sku, color, size string }{
		{"20000000-0000-4000-8000-000000000001", "SHOE-001-BLK-41", "BLACK", "41"},
		{"20000000-0000-4000-8000-000000000002", "SHOE-001-BLK-42", "BLACK", "42"},
		{"20000000-0000-4000-8000-000000000003", "SHOE-001-WHT-41", "WHITE", "41"},
		{"20000000-0000-4000-8000-000000000004", "SHOE-001-WHT-42", "WHITE", "42"},
	}
	for _, v := range expected {
		var matches bool
		err = tx.QueryRow(ctx, `SELECT sku=$2 AND color=$3 AND size=$4 AND product_id='10000000-0000-4000-8000-000000000001'::uuid FROM product_variants WHERE id=$1::uuid`, v.id, v.sku, v.color, v.size).Scan(&matches)
		if err != nil {
			return err
		}
		if !matches {
			return errors.New("demo UUID conflicts with existing catalog; no changes committed")
		}
	}
	return tx.Commit(ctx)
}
