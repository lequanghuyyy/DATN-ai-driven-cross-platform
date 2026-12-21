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
        SET selected = EXCLUDED.selected,
            -- New clients omit the legacy coefficient. Keep an explicit override for other forecast sources.
            params = CASE WHEN EXCLUDED.feature = 'stock_mode' AND ai_feature_settings.params ? 'coefficient'
                     THEN jsonb_build_object('coefficient', ai_feature_settings.params->'coefficient') || EXCLUDED.params
                     ELSE EXCLUDED.params END,
            updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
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
-- pos_planning_remaining is what the allocation engine keeps for the POS when it plans (posquota.PlanningRemaining):
-- the quota a pending change will activate, else what a dedicated POS has not sold yet. held_online is stock the
-- seller withdrew from the channels and the engine keeps off them.
SELECT pv.id::text AS variant_id,
       pv.sku,
       COALESCE(sum(b.on_hand), 0)::bigint AS on_hand,
       COALESCE(sum(b.reserved), 0)::bigint AS reserved,
       COALESCE(sum(b.safety_buffer), 0)::bigint AS safety_buffer,
       COALESCE(pa.mode, 'shared')::text AS pos_mode,
       COALESCE(pa.active_quota, 0)::bigint AS pos_quota,
       (CASE WHEN pa.transition_state = 'pending' THEN CASE WHEN pa.desired_mode = 'dedicated' THEN pa.desired_quota ELSE 0 END
             WHEN pa.mode = 'dedicated' THEN pa.remaining_quota
             ELSE 0 END)::bigint AS pos_planning_remaining,
       COALESCE(vas.held_online, 0)::bigint AS held_online,
       COALESCE(vas.stock_mode, 'split')::text AS stock_mode
FROM product_variants pv
LEFT JOIN inventory_balances b ON b.variant_id = pv.id
LEFT JOIN variant_pos_allocations pa ON pa.variant_id = pv.id
LEFT JOIN variant_allocation_state vas ON vas.variant_id = pv.id
WHERE pv.id = sqlc.arg(variant_id)::uuid
GROUP BY pv.id, pv.sku, pa.mode, pa.active_quota, pa.transition_state, pa.desired_mode, pa.desired_quota, pa.remaining_quota,
         vas.held_online, vas.stock_mode;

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

-- name: VariantSKUTransferListings :many
-- The online listings that share one variant's stock, with each listing's current Core target quantity (its quota).
-- quota is -1 when neither is known; the caller must not guess it. in_sync is true when that target was computed
-- against the stock and the allocation revision as they are now: only then can the inventory preview adjust it.
SELECT l.id::text AS listing_id, c.code AS channel_code, c.status AS channel_status,
       COALESCE(l.target_quantity, -1)::bigint AS quota,
       (l.target_quantity IS NOT NULL AND l.listed AND l.allocation_state='participating'
        AND c.status='connected'
        AND (NOT EXISTS (SELECT FROM hm_catalog_items h WHERE h.variant_id=l.variant_id)
             OR (l.external_verified_at IS NOT NULL AND l.target_version IS NOT NULL
                 AND l.reported_quantity IS NOT NULL AND l.reported_at IS NOT NULL
                 AND l.pushed_quantity IS NOT NULL AND l.pushed_version IS NOT NULL
                 AND l.pushed_version=l.target_version))
        AND (l.reported_quantity IS NULL OR l.reported_quantity=l.target_quantity)
        AND (l.pushed_quantity IS NULL OR l.pushed_quantity=l.target_quantity)
        AND COALESCE(l.target_version, 0) = COALESCE(b.version, 0)
        AND COALESCE(l.target_allocation_revision, 0) = COALESCE(vas.current_revision, 0))::boolean AS in_sync
FROM channel_listings l
JOIN channels c ON c.id = l.channel_id
LEFT JOIN inventory_balances b ON b.variant_id = l.variant_id
LEFT JOIN variant_allocation_state vas ON vas.variant_id = l.variant_id
WHERE l.variant_id = sqlc.arg(variant_id)::uuid
  AND l.allocation_state IN ('participating', 'joining')
ORDER BY l.id;

-- name: VariantChannelPeriodUnits :many
-- Units sold of one variant per channel per 24-hour period that starts at 08:00 Asia/Ho_Chi_Minh. The period is
-- labelled by the calendar day it starts on. Cancelled orders are not demand.
SELECT o.channel_code,
       (((o.placed_at AT TIME ZONE 'Asia/Ho_Chi_Minh') - interval '8 hours')::date) AS period,
       sum(oi.quantity)::bigint AS units
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
WHERE oi.variant_id = sqlc.arg(variant_id)::uuid
  AND o.placed_at >= sqlc.arg(since)::timestamptz
  AND o.placed_at < sqlc.arg(until)::timestamptz
  AND o.status <> 'cancelled'
GROUP BY o.channel_code, (((o.placed_at AT TIME ZONE 'Asia/Ho_Chi_Minh') - interval '8 hours')::date)
ORDER BY o.channel_code, period;

-- name: VariantFirstOrderAt :one
-- When this variant first sold on a participating channel. NULL for a product nobody has bought: there is no history, which is not the same
-- as a history of zeros.
SELECT min(o.placed_at)::timestamptz AS first_order_at
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
WHERE oi.variant_id = sqlc.arg(variant_id)::uuid
  AND o.channel_code = ANY(sqlc.arg(channel_codes)::text[])
  AND o.status <> 'cancelled';

-- name: VariantUnitsSince :one
-- Units of one variant sold since a moment (the period start). Used to refuse advice built on a stale start.
SELECT COALESCE(sum(oi.quantity), 0)::bigint AS units
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
WHERE oi.variant_id = sqlc.arg(variant_id)::uuid
  AND o.placed_at >= sqlc.arg(since)::timestamptz
  AND o.status <> 'cancelled';

-- name: InsertSKUForecast :one
-- One published forecast per variant and period. A second insert for the same key changes nothing and returns no row;
-- the caller then reads the existing one, so a re-run never replaces a forecast somebody already acted on.
INSERT INTO ai_sku_forecasts (variant_id, period_start, period_end, strategy, status, method, expected, p10, p50, p90,
                              periods_usable, low_confidence, listing_ids, channel_codes, shadow, catch_up)
VALUES (sqlc.arg(variant_id)::uuid, sqlc.arg(period_start)::timestamptz, sqlc.arg(period_start)::timestamptz + interval '24 hours',
        sqlc.arg(strategy), sqlc.arg(status), sqlc.narg(method)::text, sqlc.narg(expected)::double precision,
        sqlc.narg(p10)::double precision, sqlc.narg(p50)::double precision, sqlc.narg(p90)::double precision,
        sqlc.arg(periods_usable)::int, sqlc.arg(low_confidence), sqlc.arg(listing_ids)::text[], sqlc.arg(channel_codes)::text[],
        sqlc.arg(shadow)::jsonb, sqlc.arg(catch_up))
ON CONFLICT (variant_id, period_start) DO NOTHING
RETURNING id::text AS id;

-- name: GetSKUForecastByPeriod :one
SELECT id::text AS id, variant_id::text AS variant_id, period_start, period_end, strategy, status, COALESCE(method, '')::text AS method,
       expected, p10, p50, p90, periods_usable, low_confidence, listing_ids, channel_codes, shadow, catch_up,
       actual_provisional, actual_units, labeled_at, created_at
FROM ai_sku_forecasts
WHERE variant_id = sqlc.arg(variant_id)::uuid AND period_start = sqlc.arg(period_start)::timestamptz;

-- name: GetSKUForecast :one
SELECT id::text AS id, variant_id::text AS variant_id, period_start, period_end, strategy, status, COALESCE(method, '')::text AS method,
       expected, p10, p50, p90, periods_usable, low_confidence, listing_ids, channel_codes, shadow, catch_up,
       actual_provisional, actual_units, labeled_at, created_at
FROM ai_sku_forecasts
WHERE id = sqlc.arg(id)::uuid;

-- name: ListSKUForecasts :many
SELECT f.id::text AS id, f.variant_id::text AS variant_id, v.sku, f.period_start, f.period_end, f.status, COALESCE(f.method, '')::text AS method,
       f.expected, f.p10, f.p50, f.p90, f.periods_usable, f.low_confidence, f.catch_up, f.actual_provisional, f.actual_units, f.labeled_at,
       f.shadow
FROM ai_sku_forecasts f
JOIN product_variants v ON v.id = f.variant_id
WHERE (sqlc.narg(variant_id)::uuid IS NULL OR f.variant_id = sqlc.narg(variant_id)::uuid)
  AND (sqlc.narg(period_start)::timestamptz IS NULL OR f.period_start = sqlc.narg(period_start)::timestamptz)
ORDER BY f.period_start DESC, v.sku
LIMIT sqlc.arg(row_limit)::int OFFSET sqlc.arg(row_offset)::int;

-- name: ListSKUForecastsForVariant :many
-- Every stored 24-hour forecast of one variant whose period opens in [since, until], oldest first.
SELECT f.id::text AS id, f.variant_id::text AS variant_id, f.period_start, f.period_end, f.status, COALESCE(f.method, '')::text AS method,
       f.expected, f.p10, f.p50, f.p90, f.periods_usable, f.low_confidence, f.catch_up, f.actual_provisional, f.actual_units, f.labeled_at,
       f.shadow
FROM ai_sku_forecasts f
WHERE f.variant_id = sqlc.arg(variant_id)::uuid
  AND f.period_start >= sqlc.arg(since)::timestamptz
  AND f.period_start <= sqlc.arg(until)::timestamptz
ORDER BY f.period_start;

-- name: SKUForecastCandidates :many
-- A forecast can exist without a transfer. Keep unlisted catalogue variants
-- and single-channel listings visible, and never count joining listings as eligible.
SELECT l.variant_id::text AS variant_id
FROM channel_listings l
WHERE l.allocation_state IN ('participating', 'joining')
UNION
SELECT h.variant_id::text AS variant_id FROM hm_catalog_items h
JOIN product_variants v ON v.id=h.variant_id AND v.is_active
JOIN products p ON p.id=v.product_id AND p.is_active
ORDER BY variant_id;

-- name: SKUForecastsToLabel :many
-- Forecasts whose period ended: provisional until 48 hours after the period start + 24h... frozen exactly once.
SELECT id::text AS id, variant_id::text AS variant_id, period_start, period_end, channel_codes, (period_end + interval '24 hours' <= sqlc.arg(now)::timestamptz)::boolean AS freeze
FROM ai_sku_forecasts
WHERE labeled_at IS NULL AND period_end <= sqlc.arg(now)::timestamptz
ORDER BY period_start
LIMIT sqlc.arg(row_limit)::int;

-- name: SKUUnitsInPeriod :one
SELECT COALESCE(sum(oi.quantity), 0)::bigint AS units
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
WHERE oi.variant_id = sqlc.arg(variant_id)::uuid
  AND o.channel_code = ANY(sqlc.arg(channel_codes)::text[])
  AND o.placed_at >= sqlc.arg(period_start)::timestamptz
  AND o.placed_at < sqlc.arg(period_end)::timestamptz
  AND o.status <> 'cancelled';

-- name: SetSKUForecastProvisional :exec
UPDATE ai_sku_forecasts SET actual_provisional = sqlc.arg(units)::bigint WHERE id = sqlc.arg(id)::uuid AND labeled_at IS NULL;

-- name: FreezeSKUForecastLabel :exec
UPDATE ai_sku_forecasts SET actual_units = sqlc.arg(units)::bigint, actual_provisional = sqlc.arg(units)::bigint, labeled_at = clock_timestamp()
WHERE id = sqlc.arg(id)::uuid AND labeled_at IS NULL;

-- name: InsertSKUTransferDecision :exec
INSERT INTO ai_sku_transfer_decisions (proposal_id, forecast_id, variant_id, period_start, action, reason, source_listing_id, dest_listing_id, units, reference_only)
VALUES (sqlc.arg(proposal_id)::uuid, sqlc.narg(forecast_id)::uuid, sqlc.arg(variant_id)::uuid, sqlc.arg(period_start)::timestamptz, sqlc.arg(action),
        sqlc.narg(reason)::text, sqlc.narg(source_listing_id)::uuid, sqlc.narg(dest_listing_id)::uuid, sqlc.arg(units)::bigint, sqlc.arg(reference_only));

-- name: GetSKUTransferDecision :one
SELECT d.proposal_id::text AS proposal_id, COALESCE(d.forecast_id::text, '')::text AS forecast_id, d.variant_id::text AS variant_id, d.period_start,
       d.action, COALESCE(d.reason, '')::text AS reason, COALESCE(d.source_listing_id::text, '')::text AS source_listing_id,
       COALESCE(d.dest_listing_id::text, '')::text AS dest_listing_id, d.units, d.reference_only, d.status,
       COALESCE(d.plan_id::text, '')::text AS plan_id, COALESCE(p.status, '')::text AS plan_status,
       d.rejected_at, COALESCE(d.rejected_by::text, '')::text AS rejected_by, COALESCE(d.reject_reason, '')::text AS reject_reason,
       d.created_at, pr.detail AS detail
FROM ai_sku_transfer_decisions d
JOIN ai_allocation_proposals pr ON pr.id = d.proposal_id
LEFT JOIN allocation_plans p ON p.id = d.plan_id
WHERE d.proposal_id = sqlc.arg(proposal_id)::uuid;

-- name: ListSKUTransferDecisions :many
SELECT d.proposal_id::text AS proposal_id, d.variant_id::text AS variant_id, v.sku, d.period_start, d.action, COALESCE(d.reason, '')::text AS reason,
       d.units, d.reference_only, d.status, COALESCE(d.plan_id::text, '')::text AS plan_id, COALESCE(p.status, '')::text AS plan_status, d.created_at
FROM ai_sku_transfer_decisions d
JOIN product_variants v ON v.id = d.variant_id
LEFT JOIN allocation_plans p ON p.id = d.plan_id
WHERE (sqlc.narg(variant_id)::uuid IS NULL OR d.variant_id = sqlc.narg(variant_id)::uuid)
ORDER BY d.created_at DESC
LIMIT sqlc.arg(row_limit)::int OFFSET sqlc.arg(row_offset)::int;

-- name: RejectSKUTransferDecision :one
-- Allowed only before execution has started: a decision whose plan is applying or completed cannot be rejected.
UPDATE ai_sku_transfer_decisions d
SET status = 'rejected', rejected_by = sqlc.narg(actor)::uuid, rejected_at = clock_timestamp(), reject_reason = sqlc.narg(reason)::text
WHERE d.proposal_id = sqlc.arg(proposal_id)::uuid
  AND d.action = 'transfer' AND d.status IN ('proposed', 'previewed')
  AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.id = d.plan_id AND p.status IN ('applying', 'completed'))
RETURNING d.proposal_id::text AS proposal_id;

-- name: MarkSKUTransferPreviewed :one
UPDATE ai_sku_transfer_decisions d SET status = 'previewed', plan_id = sqlc.arg(plan_id)::uuid
WHERE d.proposal_id = sqlc.arg(proposal_id)::uuid AND d.action = 'transfer' AND d.status IN ('proposed', 'previewed')
RETURNING d.proposal_id::text AS proposal_id;

-- name: SKUTransferUsedInPeriod :one
-- True when a transfer for this variant and period has already started executing or finished.
SELECT EXISTS (
  SELECT 1 FROM ai_sku_transfer_decisions d JOIN allocation_plans p ON p.id = d.plan_id
  WHERE d.variant_id = sqlc.arg(variant_id)::uuid AND d.period_start = sqlc.arg(period_start)::timestamptz
    AND d.action = 'transfer' AND d.status <> 'rejected' AND p.status IN ('applying', 'completed')
)::boolean AS used;

-- name: InsertSKUModeDecision :one
-- One stock-mode recommendation per variant and period (AI-01). A second insert for the same key changes nothing and
-- returns no row, so a re-run never replaces advice somebody already read.
INSERT INTO ai_sku_mode_decisions (variant_id, period_start, forecast_id, strategy, mode_at_decision, recommended_mode, reason, detail)
VALUES (sqlc.arg(variant_id)::uuid, sqlc.arg(period_start)::timestamptz, sqlc.narg(forecast_id)::uuid, sqlc.arg(strategy),
        sqlc.arg(mode_at_decision), sqlc.arg(recommended_mode), sqlc.arg(reason), sqlc.arg(detail)::jsonb)
ON CONFLICT (variant_id, period_start) DO NOTHING
RETURNING id::text AS id;

-- name: RecomputeSKUModeDecision :exec
-- "Tính lại" replaces advice that nobody has applied yet. Advice already turned into a plan is history and stays.
UPDATE ai_sku_mode_decisions
SET forecast_id = sqlc.narg(forecast_id)::uuid, strategy = sqlc.arg(strategy), mode_at_decision = sqlc.arg(mode_at_decision),
    recommended_mode = sqlc.arg(recommended_mode), reason = sqlc.arg(reason), detail = sqlc.arg(detail)::jsonb,
    attempts = 0, last_error = NULL, updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::uuid AND period_start = sqlc.arg(period_start)::timestamptz AND status = 'suggested';

-- name: PreviousSKUModeRecommendation :one
-- What the rule said the last time it ran for this variant, within a week. The rule leans towards its own previous
-- answer when the two costs are equal, so a SKU does not flip back and forth.
SELECT recommended_mode
FROM ai_sku_mode_decisions
WHERE variant_id = sqlc.arg(variant_id)::uuid
  AND period_start < sqlc.arg(period_start)::timestamptz
  AND period_start >= sqlc.arg(period_start)::timestamptz - interval '7 days'
  AND reason = 'cost_rule'
ORDER BY period_start DESC
LIMIT 1;

-- name: ListSKUModeDecisions :many
-- The recommendations of one period with the variant's mode as it is NOW and, when a plan was created, how far the
-- plan got. Variants with something to do come first: a recommendation that differs from the current mode, or a split
-- variant whose parts should be divided again today (detail.resplit).
SELECT d.id::text AS id, d.variant_id::text AS variant_id, v.sku, p.name AS product_name, v.color, v.size,
       d.period_start, d.strategy, d.mode_at_decision, d.recommended_mode, d.reason, d.detail, d.status,
       COALESCE(d.applied_by, '')::text AS applied_by, d.applied_at, COALESCE(d.plan_id::text, '')::text AS plan_id,
       COALESCE(pl.status, '')::text AS plan_status, d.attempts, COALESCE(d.last_error, '')::text AS last_error,
       COALESCE(vas.stock_mode, 'split')::text AS current_mode, d.created_at, d.updated_at
FROM ai_sku_mode_decisions d
JOIN product_variants v ON v.id = d.variant_id
JOIN products p ON p.id = v.product_id
LEFT JOIN variant_allocation_state vas ON vas.variant_id = d.variant_id
LEFT JOIN allocation_plans pl ON pl.id = d.plan_id
WHERE d.period_start = sqlc.arg(period_start)::timestamptz
  AND (sqlc.narg(variant_id)::uuid IS NULL OR d.variant_id = sqlc.narg(variant_id)::uuid)
ORDER BY (d.recommended_mode <> COALESCE(vas.stock_mode, 'split')
         OR (d.recommended_mode = 'split' AND COALESCE(vas.stock_mode, 'split') = 'split' AND d.detail @> '{"resplit": true}'::jsonb
             AND COALESCE(pl.status, '') <> 'completed')) DESC, v.sku
LIMIT sqlc.arg(row_limit)::int OFFSET sqlc.arg(row_offset)::int;

-- name: MarkSKUModeDecisionSubmitted :one
-- The recommendation became an allocation plan. Allowed again after a plan that did not complete, so a failed attempt
-- can be retried; never while a plan for it is still running.
UPDATE ai_sku_mode_decisions d
SET status = 'submitted', plan_id = sqlc.arg(plan_id)::uuid, applied_by = sqlc.arg(applied_by), applied_user = sqlc.narg(actor)::uuid,
    applied_at = clock_timestamp(), attempts = d.attempts + 1, last_error = NULL, updated_at = clock_timestamp()
WHERE d.variant_id = sqlc.arg(variant_id)::uuid AND d.period_start = sqlc.arg(period_start)::timestamptz
  AND NOT EXISTS (SELECT 1 FROM allocation_plans pl WHERE pl.id = d.plan_id AND pl.status = 'applying')
RETURNING d.id::text AS id;

-- name: NoteSKUModeDecisionFailure :exec
-- A rejected stale review must never mark a newer decision or a running plan as failed.
UPDATE ai_sku_mode_decisions
SET attempts = attempts + 1, last_error = sqlc.arg(last_error), updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::uuid AND period_start = sqlc.arg(period_start)::timestamptz
  AND updated_at = sqlc.arg(reviewed_at)::timestamptz;

-- name: SKUModeDecisionsToApply :many
-- Pending mode changes and split quota updates with no running or completed plan.
-- Only the morning worker can select all pending decisions. Seller requests provide the IDs.
SELECT d.variant_id::text AS variant_id
FROM ai_sku_mode_decisions d
LEFT JOIN variant_allocation_state vas ON vas.variant_id = d.variant_id
LEFT JOIN allocation_plans pl ON pl.id = d.plan_id
WHERE d.period_start = sqlc.arg(period_start)::timestamptz
  AND d.reason = 'cost_rule'
  AND (d.recommended_mode <> COALESCE(vas.stock_mode, 'split')
       OR (d.recommended_mode = 'split' AND COALESCE(vas.stock_mode, 'split') = 'split' AND d.detail @> '{"resplit": true}'::jsonb))
  AND COALESCE(pl.status, '') NOT IN ('applying', 'completed')
  AND d.attempts < sqlc.arg(max_attempts)::int
ORDER BY d.variant_id
LIMIT sqlc.arg(row_limit)::int;

-- name: LatestSKUModePeriod :one
-- The newest period that has any stock-mode recommendation; NULL when none was ever computed.
SELECT max(period_start)::timestamptz AS period_start FROM ai_sku_mode_decisions;
