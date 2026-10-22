package syncing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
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
	Batch    int
	Interval time.Duration

	primed          bool
	inventoryCursor int64
	orderCursorAt   time.Time
	orderCursorID   string
}

func NewChangeFeed(pool *pgxpool.Pool, hub *Hub, logger *slog.Logger) *ChangeFeed {
	if logger == nil {
		logger = slog.Default()
	}
	return &ChangeFeed{
		pool: pool, hub: hub, logger: logger,
		Batch: 200, Interval: time.Second,
		orderCursorID: "00000000-0000-0000-0000-000000000000",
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
	if err := f.pool.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM sync_events`).Scan(&f.inventoryCursor); err != nil {
		return err
	}
	var at time.Time
	var id string
	err := f.pool.QueryRow(ctx, `SELECT updated_at, id::text FROM orders ORDER BY updated_at DESC, id DESC LIMIT 1`).Scan(&at, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		// An empty table means "start from the beginning", not "start at this process's clock".
		// The app and database clocks can disagree by more than the gap before the first order
		// is committed, and a cursor ahead of that row would skip it permanently.
		f.orderCursorAt = time.Time{}
		f.orderCursorID = "00000000-0000-0000-0000-000000000000"
		return nil
	}
	if err != nil {
		return err
	}
	f.orderCursorAt = at
	f.orderCursorID = id
	return nil
}

func (f *ChangeFeed) publishInventory(ctx context.Context) (int, error) {
	rows, err := f.pool.Query(ctx, `
		SELECT id, event_id::text, variant_id::text, sku, operation, source, version,
		       COALESCE(correlation_id::text, ''), occurred_at
		FROM sync_events
		WHERE id > $1
		ORDER BY id
		LIMIT $2`, f.inventoryCursor, f.Batch)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var published int
	for rows.Next() {
		var id, version int64
		var eventID, variantID, sku, operation, source, correlation string
		var occurredAt time.Time
		if err := rows.Scan(&id, &eventID, &variantID, &sku, &operation, &source, &version, &correlation, &occurredAt); err != nil {
			return published, err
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
		f.inventoryCursor = id
		published++
	}
	return published, rows.Err()
}

func (f *ChangeFeed) publishOrders(ctx context.Context) (int, error) {
	rows, err := f.pool.Query(ctx, `
		SELECT id::text, status, updated_at
		FROM orders
		WHERE (updated_at, id) > ($1, $2::uuid)
		ORDER BY updated_at, id
		LIMIT $3`, f.orderCursorAt, f.orderCursorID, f.Batch)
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
		f.hub.PublishChange(Change{
			Entity: "orders", Domains: []string{"orders", "sync"}, OrderID: id,
			Operation: status, At: updatedAt.UTC().Format(time.RFC3339Nano),
		})
		f.orderCursorAt = updatedAt
		f.orderCursorID = id
		published++
	}
	return published, rows.Err()
}
