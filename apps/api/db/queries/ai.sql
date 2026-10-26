-- name: ReportDemandHistory :many
-- Observed daily demand per variant. This is NOT a forecast and is never returned as one:
-- it is the core's own record of what moved, which is the only thing this database can state
-- as fact. The forecast comes from the provider; the history is what the provider is asked
-- about, and publishing it lets a reader see exactly what the model was shown.
SELECT pv.id::text AS variant_id,
       pv.sku,
       pv.product_id::text AS product_id,
       pv.size AS size,
       COALESCE(p.category, '') AS category,
       (SELECT COALESCE(sum(b.on_hand), 0) FROM inventory_balances b WHERE b.variant_id = pv.id)::bigint AS on_hand,
       (SELECT COALESCE(sum(b.reserved), 0) FROM inventory_balances b WHERE b.variant_id = pv.id)::bigint AS reserved,
       (SELECT COALESCE(sum(b.safety_buffer), 0) FROM inventory_balances b WHERE b.variant_id = pv.id)::bigint AS safety_buffer,
       (SELECT COALESCE(sum(oi.quantity), 0) FROM order_items oi
         WHERE oi.variant_id = pv.id AND oi.created_at >= sqlc.arg(since)::timestamptz)::bigint AS units_sold,
       (SELECT count(*) FROM order_items oi
         WHERE oi.variant_id = pv.id AND oi.created_at >= sqlc.arg(since)::timestamptz
           AND oi.line_total_minor > 0)::bigint AS priced_lines
FROM product_variants pv
LEFT JOIN products p ON p.id = pv.product_id
WHERE pv.is_active
  AND (sqlc.narg(category_filter)::text IS NULL OR COALESCE(p.category, '') = sqlc.narg(category_filter)::text)
ORDER BY units_sold DESC, pv.sku
LIMIT sqlc.arg(row_limit)::int;

-- name: ReportDailyUnits :many
-- Units sold per variant per UTC day, for the providers that learn from the daily series. Cancelled
-- orders are not demand; returned ones are (the model forecasts gross demand). Days with no sales
-- are simply absent: the provider fills zeros itself, so a quiet SKU costs no rows.
SELECT oi.variant_id::text AS variant_id,
       (o.placed_at AT TIME ZONE 'UTC')::date AS day,
       sum(oi.quantity)::bigint AS units,
       count(DISTINCT oi.order_id)::bigint AS orders,
       (sum(oi.line_total_minor) / NULLIF(sum(oi.quantity), 0))::bigint AS unit_price_minor
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
WHERE o.placed_at >= sqlc.arg(since)::timestamptz
  AND o.placed_at < sqlc.arg(until)::timestamptz
  AND o.status <> 'cancelled'
GROUP BY oi.variant_id, (o.placed_at AT TIME ZONE 'UTC')::date
ORDER BY oi.variant_id, day;

-- name: InsertAIForecastRun :one
-- One statement writes the run and its accepted items, so a run never exists without the forecasts it
-- reports (or the reverse). `items` is a JSON array of the forecasts that passed the guard, so a later
-- backtest can compare them with what sold.
WITH run AS (
    INSERT INTO ai_forecast_runs (feature, provider, model, model_version, status, error_code, horizon_days, as_of,
                                  history_days, requested_series, accepted, rejected, omitted, fallback_from,
                                  simulated_training_data, duration_ms, rejected_detail)
    VALUES (sqlc.arg(feature), sqlc.arg(provider), sqlc.arg(model), sqlc.arg(model_version), sqlc.arg(status), sqlc.narg(error_code),
            sqlc.arg(horizon_days), sqlc.arg(as_of)::date, sqlc.arg(history_days), sqlc.arg(requested_series), sqlc.arg(accepted),
            sqlc.arg(rejected), sqlc.arg(omitted), sqlc.narg(fallback_from), sqlc.arg(simulated_training_data), sqlc.arg(duration_ms),
            sqlc.arg(rejected_detail)::jsonb)
    RETURNING id
), items AS (
    INSERT INTO ai_forecast_items (run_id, variant_id, sku, method, horizon_days, expected_units, lower_units, upper_units, q95_units)
    SELECT run.id, x.variant_id, x.sku, x.method, sqlc.arg(horizon_days)::int, x.expected_units, x.lower_units, x.upper_units, x.q95_units
    FROM run, jsonb_to_recordset(sqlc.arg(items)::jsonb)
         AS x(variant_id uuid, sku text, method text, expected_units double precision, lower_units double precision,
              upper_units double precision, q95_units double precision)
    RETURNING 1
)
SELECT run.id::text AS id FROM run;

-- name: SyncHealthChannels :many
-- The channels the monitor looks at. Read-only.
SELECT id::text AS id, code, name, type, environment
FROM channels
ORDER BY code;

-- name: SyncHealthAttempts :many
-- Finished delivery attempts of one channel in (since, until]. latency_ms is the job's end-to-end latency and
-- is only meaningful for a succeeded attempt.
SELECT a.attempt_no, a.status, a.finished_at, j.latency_ms
FROM sync_job_attempts a
JOIN sync_jobs j ON j.id = a.job_id
WHERE j.channel_id = sqlc.arg(channel_id)::uuid
  AND a.finished_at IS NOT NULL
  AND a.finished_at > sqlc.arg(since)::timestamptz
  AND a.finished_at <= sqlc.arg(until)::timestamptz
ORDER BY a.finished_at, a.id;

-- name: SyncHealthJobs :many
-- Jobs of one channel that existed at some point in (since, until]: for queue depth and age.
SELECT queued_at, started_at, finished_at
FROM sync_jobs
WHERE channel_id = sqlc.arg(channel_id)::uuid
  AND queued_at <= sqlc.arg(until)::timestamptz
  AND (finished_at IS NULL OR finished_at > sqlc.arg(since)::timestamptz);

-- name: SyncHealthReconciliation :many
-- Reconciliation checks of one channel finished in (since, until]: for the mismatch rate.
SELECT status, finished_at
FROM reconciliation_attempts
WHERE channel_id = sqlc.arg(channel_id)::uuid
  AND finished_at IS NOT NULL
  AND finished_at > sqlc.arg(since)::timestamptz
  AND finished_at <= sqlc.arg(until)::timestamptz;

