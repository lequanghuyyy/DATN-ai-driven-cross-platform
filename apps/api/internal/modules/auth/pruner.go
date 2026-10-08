package auth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// SessionPruner bounds retention of expired and revoked session hashes.
type SessionPruner struct {
	pool  *pgxpool.Pool
	batch int32
}

func NewSessionPruner(pool *pgxpool.Pool, batch int32) *SessionPruner {
	return &SessionPruner{pool: pool, batch: batch}
}

func (p *SessionPruner) Prune(ctx context.Context) (int64, error) {
	return dbgen.New(p.pool).DeleteExpiredAuthSessions(ctx, p.batch)
}

func (p *SessionPruner) Run(ctx context.Context, interval time.Duration, observe func(int64, error)) {
	run := func() {
		deleted, err := p.Prune(ctx)
		observe(deleted, err)
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
