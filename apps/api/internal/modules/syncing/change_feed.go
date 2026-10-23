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

	primed bool
	// PostgreSQL sequences and row timestamps are assigned before commit, so neither can
	// safely be used as a high-water mark. Track rows we have observed and re-scan the
	// committed source tables; this also discovers a lower sequence value that commits late.
	seenInventory map[int64]string
	knownOrders   map[string]orderFeedState
}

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

func (f *ChangeFeed) prime(ctx context.Context) error {
	rows, err := f.pool.Query(ctx, `SELECT id, state FROM sync_events`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var state string
		if err := rows.Scan(&id, &state); err != nil {
			rows.Close()
			return err
		}
		f.seenInventory[id] = state
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	orders, err := f.pool.Query(ctx, `SELECT id::text, status, updated_at FROM orders`)
	if err != nil {
		return err
	}
	defer orders.Close()
	for orders.Next() {
		var id, status string
		var at time.Time
		if err := orders.Scan(&id, &status, &at); err != nil {
			return err
		}
		f.knownOrders[id] = orderFeedState{status: status, updatedAt: at}
	}
	return orders.Err()
}

func (f *ChangeFeed) publishInventory(ctx context.Context) (int, error) {
	rows, err := f.pool.Query(ctx, `
		SELECT id, event_id::text, variant_id::text, sku, operation, source, version,
		       state,
		       COALESCE(correlation_id::text, ''), occurred_at
		FROM sync_events
		ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var published int
	for rows.Next() {
		var id, version int64
		var eventID, variantID, sku, operation, source, state, correlation string
		var occurredAt time.Time
		if err := rows.Scan(&id, &eventID, &variantID, &sku, &operation, &source, &version, &state, &correlation, &occurredAt); err != nil {
			return published, err
		}
		if previous, seen := f.seenInventory[id]; seen && previous == state {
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
		f.seenInventory[id] = state
		published++
	}
	return published, rows.Err()
}

func (f *ChangeFeed) publishOrders(ctx context.Context) (int, error) {
	rows, err := f.pool.Query(ctx, `
		SELECT id::text, status, updated_at
		FROM orders`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var published int
	for rows.Next() {
		var id, status string
		var updatedAt time.Time
		if err := rows.Scan(&id, &status, &updatedAt); err != nil {
			return published, err
		}
		state := orderFeedState{status: status, updatedAt: updatedAt}
		if previous, known := f.knownOrders[id]; known && previous == state {
			continue
		}
		f.hub.PublishChange(Change{
			Entity: "orders", Domains: []string{"orders", "sync"}, OrderID: id,
			Operation: status, At: updatedAt.UTC().Format(time.RFC3339Nano),
		})
		f.knownOrders[id] = state
		published++
	}
	return published, rows.Err()
}
