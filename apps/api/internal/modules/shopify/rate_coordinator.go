package shopify

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

const shopifyGraphQLRequestDeferredReason = "Shopify request queued behind another request for this app and store"

// GraphQLRatePermit holds a session advisory lock for one bounded API request. It does not
// hold a PostgreSQL transaction. A non-blocking lock attempt and durable throttle state make
// admission shared by every API process using the same database.
type GraphQLRatePermit interface {
	Complete(context.Context, RateLimitObservation, int, string, time.Duration, string, int) error
	Close()
}

type GraphQLRateCoordinator interface {
	Acquire(context.Context, string, string, string, string) (GraphQLRatePermit, error)
}

type PostgresRateCoordinator struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewPostgresRateCoordinator(pool *pgxpool.Pool) *PostgresRateCoordinator {
	if pool == nil {
		return nil
	}
	return &PostgresRateCoordinator{pool: pool, now: time.Now}
}

func (c *PostgresRateCoordinator) Acquire(ctx context.Context, shopDomain, appID, operationName, operationHash string) (GraphQLRatePermit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil || c.pool == nil || shopDomain == "" || appID == "" {
		return nil, errors.New("Shopify GraphQL rate coordinator is unavailable")
	}
	conn, err := c.pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	var acquired bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext($1), hashtext($2))`, shopDomain, appID).Scan(&acquired); err != nil {
		conn.Release()
		return nil, err
	}
	if !acquired {
		conn.Release()
		delay := 100*time.Millisecond + time.Duration(time.Now().UnixNano()%100_000_000)
		c.recordDeferred(ctx, shopDomain, operationName, operationHash, delay)
		return nil, &syncing.DeferredError{Reason: shopifyGraphQLRequestDeferredReason, RetryAfter: delay}
	}
	permit := &postgresRatePermit{conn: conn, coordinator: c, shop: shopDomain, appID: appID,
		operationName: operationName, operationHash: operationHash, acquiredAt: c.now()}
	if err := permit.admit(ctx); err != nil {
		permit.Close()
		return nil, err
	}
	return permit, nil
}

type postgresRatePermit struct {
	conn                                      *pgxpool.Conn
	coordinator                               *PostgresRateCoordinator
	shop, appID, operationName, operationHash string
	acquiredAt                                time.Time
	closed                                    bool
}

func (p *postgresRatePermit) admit(ctx context.Context) error {
	var max, available, restore pgtype.Float8
	var observedAt, throttleUntil pgtype.Timestamptz
	err := p.conn.QueryRow(ctx, `SELECT maximum_available,currently_available,restore_rate,observed_at,throttle_until
		FROM shopify_graphql_rate_state WHERE shop_domain=$1 AND app_id=$2`, p.shop, p.appID).
		Scan(&max, &available, &restore, &observedAt, &throttleUntil)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && throttleUntil.Valid && throttleUntil.Time.After(p.coordinator.now()) {
		delay := throttleUntil.Time.Sub(p.coordinator.now())
		p.coordinator.recordDeferred(ctx, p.shop, p.operationName, p.operationHash, delay)
		return &syncing.DeferredError{Reason: "Shopify app/store throttle window is active", RetryAfter: delay}
	}
	var estimated pgtype.Float8
	if err := p.conn.QueryRow(ctx, `SELECT requested_cost FROM shopify_graphql_query_costs
		WHERE shop_domain=$1 AND app_id=$2 AND operation_hash=$3`, p.shop, p.appID, p.operationHash).Scan(&estimated); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	// The first call for a static operation is a serialized measurement probe. Its actual
	// requested cost comes from Shopify's response, so the connector never invents a plan rate
	// or query cost. Subsequent calls use that learned requested cost for admission.
	if err == nil && estimated.Valid && max.Valid && available.Valid && restore.Valid && observedAt.Valid {
		now := p.coordinator.now()
		projected := math.Min(max.Float64, math.Max(0, available.Float64+now.Sub(observedAt.Time).Seconds()*restore.Float64))
		cost := estimated.Float64
		margin := math.Min(math.Max(1, math.Ceil(cost*0.1)), math.Max(0, max.Float64-cost))
		need := cost + margin
		if projected < need {
			if restore.Float64 <= 0 {
				return &ClientError{Code: "RATE_LIMITED", Retryable: true}
			}
			delay := time.Duration(math.Ceil((need - projected) / restore.Float64 * float64(time.Second)))
			if delay < 100*time.Millisecond {
				delay = 100 * time.Millisecond
			}
			p.coordinator.recordDeferred(ctx, p.shop, p.operationName, p.operationHash, delay)
			return &syncing.DeferredError{Reason: "Shopify GraphQL cost budget is below the learned request cost", RetryAfter: delay}
		}
		// Reserve the learned requested cost while the cross-process advisory lock is held.
		// A response observation replaces this prediction with Shopify's reported bucket state.
		if _, err := p.conn.Exec(ctx, `UPDATE shopify_graphql_rate_state
			SET currently_available=$3, observed_at=$4, updated_at=$4
			WHERE shop_domain=$1 AND app_id=$2`, p.shop, p.appID, math.Max(0, projected-cost), now); err != nil {
			return err
		}
	}
	return nil
}

func (p *postgresRatePermit) Complete(ctx context.Context, observation RateLimitObservation, httpStatus int, retryAfter string, latency time.Duration, outcome string, retryCount int) error {
	if p == nil || p.closed {
		return nil
	}
	defer p.Close()
	var max, available, restore any
	var requested, actual any
	if observation.MaximumAvailable != nil {
		max = *observation.MaximumAvailable
	}
	if observation.CurrentlyAvailable != nil {
		available = *observation.CurrentlyAvailable
	}
	if observation.RestoreRate != nil {
		restore = *observation.RestoreRate
	}
	if observation.RequestedQueryCost != nil {
		requested = *observation.RequestedQueryCost
	}
	if observation.ActualQueryCost != nil {
		actual = *observation.ActualQueryCost
	}
	if observation.Source == "runtime" {
		if _, err := p.conn.Exec(ctx, `INSERT INTO shopify_graphql_rate_state
			(shop_domain,app_id,maximum_available,currently_available,restore_rate,observed_at,updated_at)
			VALUES($1,$2,$3,$4,$5,clock_timestamp(),clock_timestamp())
			ON CONFLICT(shop_domain,app_id) DO UPDATE SET
			maximum_available=COALESCE(EXCLUDED.maximum_available,shopify_graphql_rate_state.maximum_available),
			currently_available=COALESCE(EXCLUDED.currently_available,shopify_graphql_rate_state.currently_available),
			restore_rate=COALESCE(EXCLUDED.restore_rate,shopify_graphql_rate_state.restore_rate),
			observed_at=CASE WHEN EXCLUDED.currently_available IS NOT NULL THEN clock_timestamp() ELSE shopify_graphql_rate_state.observed_at END,
			updated_at=clock_timestamp()`, p.shop, p.appID, max, available, restore); err != nil {
			return err
		}
	}
	if requested != nil {
		if _, err := p.conn.Exec(ctx, `INSERT INTO shopify_graphql_query_costs
			(shop_domain,app_id,operation_hash,requested_cost,actual_cost)
			VALUES($1,$2,$3,$4,$5)
			ON CONFLICT(shop_domain,app_id,operation_hash) DO UPDATE SET requested_cost=EXCLUDED.requested_cost,
			actual_cost=EXCLUDED.actual_cost,observed_at=clock_timestamp()`, p.shop, p.appID, p.operationHash, requested, actual); err != nil {
			return err
		}
	}
	if retryAfter != "" {
		delay := retryAfterDuration(retryAfter, p.coordinator.now(), time.Second)
		if _, err := p.conn.Exec(ctx, `INSERT INTO shopify_graphql_rate_state(shop_domain,app_id,throttle_until)
			VALUES($1,$2,clock_timestamp()+$3::interval)
			ON CONFLICT(shop_domain,app_id) DO UPDATE SET throttle_until=GREATEST(shopify_graphql_rate_state.throttle_until,EXCLUDED.throttle_until),updated_at=clock_timestamp()`,
			p.shop, p.appID, delay.String()); err != nil {
			return err
		}
	}
	_, err := p.conn.Exec(ctx, `INSERT INTO shopify_graphql_call_metrics
		(shop_domain,operation_name,operation_hash,http_status,outcome,retry_count,requested_cost,actual_cost,maximum_available,currently_available,restore_rate,retry_after_ms,api_latency_ms)
		VALUES($1,$2,$3,NULLIF($4,0),$5,$6,$7,$8,$9,$10,$11,$12,$13)`, p.shop, p.operationName, p.operationHash,
		httpStatus, outcome, retryCount, requested, actual, max, available, restore, int64(maxDuration(0, retryAfterDuration(retryAfter, p.coordinator.now(), 0)).Milliseconds()), int64(maxDuration(0, latency).Milliseconds()))
	return err
}

func (p *postgresRatePermit) Close() {
	if p == nil || p.closed {
		return
	}
	p.closed = true
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _ = p.conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtext($1), hashtext($2))`, p.shop, p.appID)
	p.conn.Release()
}

func (c *PostgresRateCoordinator) recordDeferred(ctx context.Context, shop, operationName, operationHash string, delay time.Duration) {
	if c == nil || c.pool == nil {
		return
	}
	_, _ = c.pool.Exec(ctx, `INSERT INTO shopify_graphql_call_metrics(shop_domain,operation_name,operation_hash,outcome,retry_after_ms)
		VALUES($1,$2,$3,'deferred',$4)`, shop, operationName, operationHash, int64(maxDuration(0, delay).Milliseconds()))
}

func retryAfterDuration(raw string, now time.Time, fallback time.Duration) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
		if parsed > maxRetryAfter {
			return maxRetryAfter
		}
		return parsed
	}
	if seconds, err := time.ParseDuration(raw + "s"); err == nil && seconds > 0 {
		if seconds > maxRetryAfter {
			return maxRetryAfter
		}
		return seconds
	}
	if at, err := http.ParseTime(raw); err == nil && at.After(now) {
		d := at.Sub(now)
		if d > maxRetryAfter {
			return maxRetryAfter
		}
		return d
	}
	return fallback
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

var _ GraphQLRateCoordinator = (*PostgresRateCoordinator)(nil)
