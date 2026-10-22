package syncing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// withListingLease serializes EDA and polling publications for one listing across goroutines
// and API instances. PostgreSQL owns the session advisory lock, so process/connection death
// releases it without a cleanup worker. The connection is reserved, but no transaction or
// row lock is held, while the adapter runs.
//
// A session lock is intentionally held until the adapter returns; unlike an expiring lease it
// cannot silently admit a second publisher while a slow request is still running. If an
// adapter ignores cancellation after its caller dies, remote ordering still depends on that
// adapter's conditional-write support and must be reconciled by read-back.
func withListingLease(ctx context.Context, pool *pgxpool.Pool, listingID string, work func() error) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	locked := false
	defer func() {
		if locked {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = conn.Exec(unlockCtx,
				`SELECT pg_advisory_unlock(hashtextextended('inventory-listing:' || $1::text, 0))`, listingID)
		}
		conn.Release()
	}()
	if _, err := conn.Exec(ctx,
		`SELECT pg_advisory_lock(hashtextextended('inventory-listing:' || $1::text, 0))`, listingID); err != nil {
		return err
	}
	locked = true
	return work()
}
