package syncing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errListingLeaseLost = errors.New("listing lease ownership was lost")

// withListingLease serializes EDA and polling publications for one listing across goroutines
// and API instances. The advisory lock uses a dedicated PostgreSQL connection instead of a
// pool connection, so the callback can still use the pool when DB_MAX_CONNS=1. PostgreSQL
// releases the session lock when that connection closes after cancellation, a process crash,
// or an unlock error. No transaction or row lock is held while the adapter runs.
//
// A session lock is intentionally held until the adapter returns; unlike an expiring lease it
// cannot silently admit a second publisher while a slow request is still running. If an
// adapter ignores cancellation after its caller dies, remote ordering still depends on that
// adapter's conditional-write support and must be reconciled by read-back.
func withListingLease(ctx context.Context, pool *pgxpool.Pool, listingID string, work func(func(context.Context) error) error) (workErr error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	locked := false
	defer func() {
		if locked {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			var unlocked bool
			err := conn.QueryRow(unlockCtx,
				`SELECT pg_advisory_unlock(hashtextextended('inventory-listing:' || $1::text, 0))`, listingID).
				Scan(&unlocked)
			cancel()
			if err != nil || !unlocked {
				// The dedicated session is always closed below and is never returned to the
				// application pool, so PostgreSQL drops any lock that might remain.
				if err == nil {
					err = errors.New("PostgreSQL reported that the session did not own the listing lock")
				}
				workErr = errors.Join(workErr, fmt.Errorf("release listing lease: %w", err))
			}
		}
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx,
		`SELECT pg_advisory_lock(hashtextextended('inventory-listing:' || $1::text, 0))`, listingID); err != nil {
		// A cancelled query can race with lock acquisition. Closing the session in the defer
		// releases it regardless of which side won that race.
		return err
	}
	locked = true
	verify := func(verifyCtx context.Context) error {
		var owned bool
		if err := conn.QueryRow(verifyCtx, `SELECT EXISTS (
			SELECT 1 FROM pg_locks WHERE pid = pg_backend_pid()
			AND locktype = 'advisory' AND granted
		)`).Scan(&owned); err != nil {
			return errors.Join(errListingLeaseLost, err)
		}
		if !owned {
			return errListingLeaseLost
		}
		return nil
	}
	return work(verify)
}
