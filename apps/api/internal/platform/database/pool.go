package database

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"time"
)

// Open validates connectivity at startup. The caller owns and closes the pool.
func Open(ctx context.Context, c config.Config) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(c.DatabaseURL())
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	pc.MaxConns = c.DBMaxConns
	pc.MinConns = 0
	pc.MaxConnLifetime = 30 * time.Minute
	pc.MaxConnIdleTime = 5 * time.Minute
	pc.ConnConfig.ConnectTimeout = c.DBTimeout
	pc.ConnConfig.RuntimeParams["application_name"] = "datt-api"
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, errors.New("cannot initialize database pool")
	}
	probe, cancel := context.WithTimeout(ctx, c.DBTimeout)
	defer cancel()
	if err = pool.Ping(probe); err != nil {
		pool.Close()
		return nil, errors.New("database unavailable: verify local DB service and environment")
	}
	return pool, nil
}
