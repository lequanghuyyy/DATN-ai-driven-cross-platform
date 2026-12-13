package syncing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ChangeFeed turns committed rows into "re-read this" frames.
//
// It exists because delivery is not the only reason a screen is stale. A stock adjustment or
// a status transition can commit while delivery is disabled, slow, or waiting on a retry; the
// page still has to learn about it. The feed reads only rows PostgreSQL has already committed,
// so it cannot announce a change that rolled back, and it never marks anything delivered.
//
// It is not a second queue: the rows remain the source of truth and the cursor is in memory.
// After a restart the cursor is primed to the current tail instead of replaying history; a
// client that reconnects re-reads its snapshot anyway, which is what makes a lost notification
// safe.
type ChangeFeed struct {
	pool     *pgxpool.Pool
	hub      *Hub
	logger   *slog.Logger
	Interval time.Duration
	// Window bounds how far back each pass looks. Without it every pass re-read every
	// sync_events and orders row ever written, so cost and the two in-memory maps grew without
	// bound. A row that commits later than Window after it was stamped can be missed; a
	// reconnecting client re-reads its snapshot, which is what makes that loss safe.
	Window time.Duration

	primed bool
	// PostgreSQL sequences and row timestamps are assigned before commit, so neither can
	// safely be used as a high-water mark. Track rows we have observed and re-scan the
	// committed source tables; this also discovers a lower sequence value that commits late.
	seenInventory map[int64]string
	knownOrders   map[string]orderFeedState
}

// defaultFeedWindow is long enough to absorb a transaction that stays open for minutes
// between stamping a row and committing it, and short enough to keep each pass cheap.
const defaultFeedWindow = 15 * time.Minute

type orderFeedState struct {
	status    string
	updatedAt time.Time
}

func NewChangeFeed(pool *pgxpool.Pool, hub *Hub, logger *slog.Logger) *ChangeFeed {
	if logger == nil {
		logger = slog.Default()
	}
	return &ChangeFeed{
		pool: pool, hub: hub, logger: logger,
		Interval:      time.Second,
		seenInventory: make(map[int64]string), knownOrders: make(map[string]orderFeedState),
	}
}

func (f *ChangeFeed) Run(ctx context.Context) error {
	if f == nil || f.pool == nil || f.Interval <= 0 {
		return ErrUnavailable
	}
	ticker := time.NewTicker(f.Interval)
	defer ticker.Stop()
	for {
		if _, err := f.Step(ctx); err != nil && !errors.Is(err, context.Canceled) {
			f.logger.Error("realtime change feed step failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Step is exported so a test can drive the feed without waiting on its timer.
func (f *ChangeFeed) Step(ctx context.Context) (int, error) {
	if f == nil || f.pool == nil {
		return 0, ErrUnavailable
	}
	if !f.primed {
		if err := f.prime(ctx); err != nil {
			return 0, err
		}
		f.primed = true
		return 0, nil
	}

	inventory, err := f.publishInventory(ctx)
	if err != nil {
		return inventory, err
	}
	orders, err := f.publishOrders(ctx)
	return inventory + orders, err
}

// prime records what already exists inside the window without announcing it.
func (f *ChangeFeed) prime(ctx context.Context) error {
	if _, err := f.scanInventory(ctx, false); err != nil {
		return err
	}
	_, err := f.scanOrders(ctx, false)
	return err
}

func (f *ChangeFeed) publishInventory(ctx context.Context) (int, error) {
	return f.scanInventory(ctx, true)
}

func (f *ChangeFeed) publishOrders(ctx context.Context) (int, error) {
	return f.scanOrders(ctx, true)
}

func (f *ChangeFeed) window() time.Duration {
	if f.Window <= 0 {
		return defaultFeedWindow
	}
	return f.Window
}

// scanInventory reads the rows that can still change from a screen's point of view: anything
// stamped or delivered inside the window, anything still waiting, and anything this feed last
// saw waiting (so a pending -> dead transition on an old row is still announced once). The
// seen map is rebuilt from the result, so it can only hold rows from that set.
func (f *ChangeFeed) scanInventory(ctx context.Context, announce bool) (int, error) {
	open := make([]int64, 0)
	for id, state := range f.seenInventory {
		if state == "pending" || state == "failed" {
			open = append(open, id)
		}
	}
	rows, err := f.pool.Query(ctx, `
		SELECT id, event_id::text, variant_id::text, sku, operation, source, version,
		       state,
		       COALESCE(correlation_id::text, ''), occurred_at
		FROM sync_events
		WHERE occurred_at >= clock_timestamp() - make_interval(secs => $1::double precision)
		   OR delivered_at >= clock_timestamp() - make_interval(secs => $1::double precision)
		   OR state IN ('pending','failed')
		   OR id = ANY($2::bigint[])
		ORDER BY id`, f.window().Seconds(), open)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	next := make(map[int64]string, len(f.seenInventory))
	var published int
	for rows.Next() {
		var id, version int64
		var eventID, variantID, sku, operation, source, state, correlation string
		var occurredAt time.Time
		if err := rows.Scan(&id, &eventID, &variantID, &sku, &operation, &source, &version, &state, &correlation, &occurredAt); err != nil {
			return published, err
		}
		previous, seen := f.seenInventory[id]
		next[id] = state
		if seen && previous == state {
			continue
		}
		if !announce {
			continue
		}
		domains := []string{"inventory", "sync"}
		if correlation != "" {
			domains = append(domains, "orders")
		}
		f.hub.PublishChange(Change{
			Entity: "inventory", Domains: domains, SKU: sku, VariantID: variantID,
			OrderID: correlation, EventID: eventID, Operation: operation, Version: version,
			At: occurredAt.UTC().Format(time.RFC3339Nano),
		})
		published++
	}
	if err := rows.Err(); err != nil {
		return published, err
	}
	f.seenInventory = next
	return published, nil
}

func (f *ChangeFeed) scanOrders(ctx context.Context, announce bool) (int, error) {
	rows, err := f.pool.Query(ctx, `
		SELECT id::text, status, updated_at
		FROM orders
		WHERE updated_at >= clock_timestamp() - make_interval(secs => $1::double precision)`, f.window().Seconds())
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	next := make(map[string]orderFeedState, len(f.knownOrders))
	var published int
	for rows.Next() {
		var id, status string
		var updatedAt time.Time
		if err := rows.Scan(&id, &status, &updatedAt); err != nil {
			return published, err
		}
		state := orderFeedState{status: status, updatedAt: updatedAt}
		previous, known := f.knownOrders[id]
		next[id] = state
		if known && previous == state {
			continue
		}
		if !announce {
			continue
		}
		f.hub.PublishChange(Change{
			Entity: "orders", Domains: []string{"orders", "sync"}, OrderID: id,
			Operation: status, At: updatedAt.UTC().Format(time.RFC3339Nano),
		})
		published++
	}
	if err := rows.Err(); err != nil {
		return published, err
	}
	f.knownOrders = next
	return published, nil
}
