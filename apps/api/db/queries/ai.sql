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
                                  simulated_training_data, duration_ms, rejected_detail, requested_option)
    VALUES (sqlc.arg(feature), sqlc.arg(provider), sqlc.arg(model), sqlc.arg(model_version), sqlc.arg(status), sqlc.narg(error_code),
            sqlc.arg(horizon_days), sqlc.arg(as_of)::date, sqlc.arg(history_days), sqlc.arg(requested_series), sqlc.arg(accepted),
            sqlc.arg(rejected), sqlc.arg(omitted), sqlc.narg(fallback_from), sqlc.arg(simulated_training_data), sqlc.arg(duration_ms),
            sqlc.arg(rejected_detail)::jsonb, sqlc.arg(requested_option))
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


-- name: ListAIFeatureSettings :many
-- The saved method of each feature. A feature with no row uses its default (the Go catalogue decides).
SELECT feature, selected, params, COALESCE(updated_by::text, '')::text AS updated_by, updated_at
FROM ai_feature_settings
ORDER BY feature;

-- name: UpsertAIFeatureSetting :one
-- Saves the choice and appends the history row in one statement, so a change never exists without its
-- record. `previous` is the saved option, or the default when nothing was saved yet.
WITH prev AS (
    SELECT s0.selected FROM ai_feature_settings s0 WHERE s0.feature = sqlc.arg(feature_key)
), saved AS (
    INSERT INTO ai_feature_settings (feature, selected, params, updated_by, updated_at)
    VALUES (sqlc.arg(feature_key), sqlc.arg(selected), sqlc.arg(params)::jsonb, sqlc.narg(actor)::uuid, clock_timestamp())
    ON CONFLICT (feature) DO UPDATE
        SET selected = EXCLUDED.selected, params = EXCLUDED.params, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
    RETURNING feature, selected, params, updated_by, updated_at
), event AS (
    INSERT INTO ai_feature_setting_events (feature, previous, selected, params, changed_by)
    SELECT saved.feature, COALESCE((SELECT selected FROM prev), sqlc.arg(default_option)::text), saved.selected, saved.params, saved.updated_by
    FROM saved
    RETURNING 1
)
SELECT saved.feature, saved.selected, saved.params, COALESCE(saved.updated_by::text, '')::text AS updated_by, saved.updated_at
FROM saved;

-- name: ListAIFeatureEvents :many
SELECT e.id, e.feature, e.previous, e.selected, e.params, COALESCE(e.changed_by::text, '')::text AS changed_by, e.changed_at,
       COALESCE(u.email, '') AS changed_by_email
FROM ai_feature_setting_events e
LEFT JOIN users u ON u.id = e.changed_by
WHERE (sqlc.narg(feature_filter)::text IS NULL OR e.feature = sqlc.narg(feature_filter)::text)
ORDER BY e.changed_at DESC, e.id DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: VariantAllocationInputs :one
-- What the allocation proposal needs to know about one variant: stock and the POS share. Read-only.
SELECT pv.id::text AS variant_id,
       pv.sku,
       COALESCE(sum(b.on_hand), 0)::bigint AS on_hand,
       COALESCE(sum(b.reserved), 0)::bigint AS reserved,
       COALESCE(sum(b.safety_buffer), 0)::bigint AS safety_buffer,
       COALESCE(pa.mode, 'shared')::text AS pos_mode,
       COALESCE(pa.active_quota, 0)::bigint AS pos_quota
FROM product_variants pv
LEFT JOIN inventory_balances b ON b.variant_id = pv.id
LEFT JOIN variant_pos_allocations pa ON pa.variant_id = pv.id
WHERE pv.id = sqlc.arg(variant_id)::uuid
GROUP BY pv.id, pv.sku, pa.mode, pa.active_quota;

-- name: VariantParticipatingListings :many
-- The online listings that currently share this variant's stock. Only these can be given a quota.
SELECT l.id::text AS listing_id, c.code AS channel_code, c.status AS channel_status
FROM channel_listings l
JOIN channels c ON c.id = l.channel_id
WHERE l.variant_id = sqlc.arg(variant_id)::uuid
  AND l.allocation_state IN ('participating', 'joining')
ORDER BY c.code;

-- name: VariantChannelDailyUnits :many
-- Units sold of one variant per sales channel per UTC day. Cancelled orders are not demand.
SELECT o.channel_code,
       (o.placed_at AT TIME ZONE 'UTC')::date AS day,
       sum(oi.quantity)::bigint AS units
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
WHERE oi.variant_id = sqlc.arg(variant_id)::uuid
  AND o.placed_at >= sqlc.arg(since)::timestamptz
  AND o.placed_at < sqlc.arg(until)::timestamptz
  AND o.status <> 'cancelled'
GROUP BY o.channel_code, (o.placed_at AT TIME ZONE 'UTC')::date
ORDER BY o.channel_code, day;

-- name: InsertAIAllocationProposal :one
INSERT INTO ai_allocation_proposals (variant_id, strategy, requested_strategy, available_to_sell, weights, detail, created_by)
VALUES (sqlc.arg(variant_id)::uuid, sqlc.arg(strategy), sqlc.arg(requested_strategy), sqlc.arg(available_to_sell),
        sqlc.arg(weights)::jsonb, sqlc.arg(detail)::jsonb, sqlc.narg(actor)::uuid)
RETURNING id::text AS id, created_at;

-- name: ChannelSyncProfile :many
-- Measured delivery behaviour per channel over (since, until]: how many attempts finished, how many failed, and
-- the end-to-end latency of the succeeded ones. latency_ms is written by the dispatcher only for a job that
-- succeeded, so it describes delivered updates, never lost ones. Channels with no attempts are absent.
SELECT c.code AS channel_code,
       count(*)::bigint AS attempts,
       (count(*) FILTER (WHERE a.status IN ('failed', 'dead')))::bigint AS failed,
       (count(*) FILTER (WHERE a.status = 'succeeded'))::bigint AS succeeded,
       (count(j.latency_ms) FILTER (WHERE a.status = 'succeeded'))::bigint AS latency_samples,
       COALESCE((percentile_cont(0.5) WITHIN GROUP (ORDER BY j.latency_ms) FILTER (WHERE a.status = 'succeeded' AND j.latency_ms IS NOT NULL)), 0)::double precision AS latency_p50_ms,
       COALESCE((percentile_cont(0.95) WITHIN GROUP (ORDER BY j.latency_ms) FILTER (WHERE a.status = 'succeeded' AND j.latency_ms IS NOT NULL)), 0)::double precision AS latency_p95_ms
FROM sync_job_attempts a
JOIN sync_jobs j ON j.id = a.job_id
JOIN channels c ON c.id = j.channel_id
WHERE a.finished_at IS NOT NULL
  AND a.finished_at > sqlc.arg(since)::timestamptz
  AND a.finished_at <= sqlc.arg(until)::timestamptz
GROUP BY c.code
ORDER BY c.code;

-- name: LatestVariantForecast :one
-- The newest accepted forecast of one variant, from the audit trail. Used to size an allocation proposal
-- without asking the model again.
SELECT i.expected_units, i.q95_units, i.horizon_days, i.method, r.created_at
FROM ai_forecast_items i
JOIN ai_forecast_runs r ON r.id = i.run_id
WHERE i.variant_id = sqlc.arg(variant_id)::uuid
  AND r.status = 'ok'
  AND r.created_at >= sqlc.arg(not_before)::timestamptz
ORDER BY r.created_at DESC
LIMIT 1;
