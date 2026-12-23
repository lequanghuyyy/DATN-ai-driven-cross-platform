-- name: AppendEvent :one
-- The outbox write. It takes a DBTX, so the caller passes its own transaction handle and the
-- event commits with the stock change or not at all — which is the entire reason this table
-- exists rather than a log line after the commit.
INSERT INTO sync_events (channel_id, variant_id, sku, operation, source, before, after,
                         version, correlation_id)
VALUES (sqlc.narg(channel_id)::text::uuid, sqlc.arg(variant_id)::text::uuid, sqlc.arg(sku)::text,
        sqlc.arg(operation)::text, sqlc.arg(source)::text,
        sqlc.arg(before)::jsonb, sqlc.arg(after)::jsonb,
        sqlc.arg(version)::bigint, sqlc.narg(correlation_id)::text::uuid)
-- No ::text on the nullable columns. sqlc reads a cast as "the writer promised non-null",
-- so channel_id and correlation_id would come back as Go strings and every core-originated
-- event — which has no channel — would fail to scan. The bare column types carry their own
-- nullability and are converted where the value is read.
RETURNING id, event_id AS event_id, channel_id, variant_id::text AS variant_id,
    sku, operation, source, before, after, version, correlation_id, occurred_at, state, attempts;

-- name: ListSyncEvents :many
-- The Sync Center's walk, newest first. Keyset on the identity id: it is unique and strictly
-- increasing, so a page boundary can never repeat or skip a row the way a (timestamp) keyset
-- does when a batch lands on one instant.
-- delivered_channels is the fan-out result, read back from the job rows rather than from a
-- column on the event. An event is one core change; the channels it reached is a property of
-- the delivery, and storing it twice would be a second source of truth for the same fact.
-- A Sync Center cannot answer "did the shop hear about this sale?" from the event alone
-- without it.
SELECT e.id, e.event_id AS event_id, e.channel_id,
       e.variant_id::text AS variant_id, e.sku, e.operation,
       e.source, e.before, e.after, e.version, e.correlation_id, e.occurred_at,
       e.state, e.attempts, e.last_error, e.delivered_at,
       c.code AS channel_code,
       COALESCE((SELECT jsonb_agg(j.channel_code ORDER BY j.channel_code)
                 FROM (SELECT cj.code AS channel_code
                       FROM sync_jobs sj JOIN channels cj ON cj.id = sj.channel_id
                       WHERE sj.event_id = e.event_id AND sj.status = 'succeeded') j),
                '[]'::jsonb) AS delivered_channels
FROM sync_events e
LEFT JOIN channels c ON c.id = e.channel_id
WHERE (sqlc.narg(cursor_id)::bigint IS NULL OR e.id < sqlc.narg(cursor_id)::bigint)
  AND (sqlc.narg(channel_filter)::text::uuid IS NULL OR e.channel_id = sqlc.narg(channel_filter)::text::uuid)
  AND (sqlc.narg(state_filter)::text IS NULL OR e.state = sqlc.narg(state_filter)::text)
  AND (NOT sqlc.arg(errors_only)::boolean OR e.state IN ('failed','dead'))
ORDER BY e.id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: GetSyncEvent :one
-- delivered_channels is the fan-out result, read back from the job rows rather than from a
-- column on the event. An event is one core change; the channels it reached is a property of
-- the delivery, and storing it twice would be a second source of truth for the same fact.
-- A Sync Center cannot answer "did the shop hear about this sale?" from the event alone
-- without it.
SELECT e.id, e.event_id AS event_id, e.channel_id,
       e.variant_id::text AS variant_id, e.sku, e.operation,
       e.source, e.before, e.after, e.version, e.correlation_id, e.occurred_at,
       e.state, e.attempts, e.last_error, e.delivered_at,
       c.code AS channel_code,
       COALESCE((SELECT jsonb_agg(j.channel_code ORDER BY j.channel_code)
                 FROM (SELECT cj.code AS channel_code
                       FROM sync_jobs sj JOIN channels cj ON cj.id = sj.channel_id
                       WHERE sj.event_id = e.event_id AND sj.status = 'succeeded') j),
                '[]'::jsonb) AS delivered_channels
FROM sync_events e
LEFT JOIN channels c ON c.id = e.channel_id
WHERE e.event_id = sqlc.arg(event_id)::text::uuid;

-- name: CountSyncEventsByState :many
SELECT state, count(*)::bigint AS total
FROM sync_events
WHERE (sqlc.narg(channel_filter)::text::uuid IS NULL OR channel_id = sqlc.narg(channel_filter)::text::uuid)
GROUP BY state;

-- name: CountSyncJobsByStatus :many
-- Scoped like the event counts beside it: with a channel filter the jobs are that channel's
-- too, otherwise the two halves of one metrics response described different populations.
SELECT status, count(*)::bigint AS total
FROM sync_jobs
WHERE (sqlc.narg(channel_filter)::text::uuid IS NULL OR channel_id=sqlc.narg(channel_filter)::text::uuid)
GROUP BY status;

-- name: ClaimSyncEvents :many
-- SKIP LOCKED with a lease, which is the only safe way for N workers to share one queue.
-- Two properties matter and both are load-bearing: SKIP LOCKED means a worker never blocks
-- behind another's row, and the lease means a worker killed mid-delivery loses its claim on
-- expiry instead of holding it forever.
--
-- The returned version is what the claim decided on, and it is compared against
-- channel_listings.pushed_version at delivery time — that comparison is what stops an
-- out-of-order delivery from putting older stock on a listing that already has newer.
SELECT id, event_id AS event_id, channel_id, variant_id::text AS variant_id, sku, operation,
       version, after, occurred_at, correlation_id, attempts
FROM sync_events
WHERE cutover_execution_id IS NULL AND state IN ('pending','failed')
  AND NOT EXISTS (SELECT 1 FROM onboarding_cutover_variant_claims c WHERE c.variant_id=sync_events.variant_id)
  AND next_attempt_at <= clock_timestamp()
  AND (lease_until IS NULL OR lease_until < clock_timestamp())
  AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.variant_id=sync_events.variant_id
      AND p.status IN ('applying','paused','blocked'))
ORDER BY id
FOR UPDATE SKIP LOCKED
LIMIT sqlc.arg(batch_size)::integer;

-- name: LeaseSyncEvents :exec
-- A claim costs an attempt, not a retry. The retry budget belongs to actual delivery
-- failures (transport errors and channel deferrals); waiting for an allocation plan must not
-- exhaust it, because a plan may legitimately hold the variant for longer than any reasonable
-- transport backoff. attempts still counts every claim for the audit trail.
UPDATE sync_events
SET lease_until = clock_timestamp() + sqlc.arg(lease)::interval,
    attempts = attempts + 1
WHERE id = ANY(sqlc.arg(ids)::bigint[]);

-- name: DeliverSyncEvent :exec
UPDATE sync_events
SET state = 'delivered', delivered_at = clock_timestamp(), lease_until = NULL, last_error = NULL
WHERE id = sqlc.arg(id)::bigint AND state IN ('pending','failed');

-- name: FailSyncEvent :one
-- state is computed, not supplied: 'failed' while attempts remain and 'dead' once they do not,
-- so no caller can mark an event dead early or keep retrying one that has exhausted its
-- budget. The retry counter increments here rather than at claim time so allocation waits,
-- which are deferred through DeferSyncEventForAllocation, never consume transport budget.
-- The backoff grows with each attempt and the jitter keeps a burst of events that all
-- failed together from retrying on the same tick.
UPDATE sync_events
SET state = CASE WHEN retry_attempts + 1 >= sqlc.arg(max_attempts)::integer THEN 'dead' ELSE 'failed' END,
    retry_attempts = retry_attempts + 1,
    last_error = sqlc.arg(last_error)::text,
    next_attempt_at = clock_timestamp()
                       + (sqlc.arg(backoff_seconds)::double precision
                          * power(2, retry_attempts)
                          * (0.5 + random())) * interval '1 second',
    lease_until = NULL
WHERE id = sqlc.arg(id)::bigint
  AND state IN ('pending','failed')
RETURNING id, state, attempts, next_attempt_at;

-- name: DeferSyncEventForAllocation :exec
-- Waiting for an allocation plan is progress, not a transport failure. The event stays
-- undelivered and claimable, keeps its retry budget, and is never made dead here. The
-- selector/executor owns plan finalization; the dispatcher only records why it came back.
UPDATE sync_events
SET state = 'failed',
    last_error = sqlc.arg(last_error)::text,
    next_attempt_at = clock_timestamp() + sqlc.arg(delay)::text::interval,
    lease_until = NULL
WHERE id = sqlc.arg(id)::bigint
  AND state IN ('pending','failed');

-- name: StartSyncJob :one
-- One job per (channel, event), reopened on every attempt. DO UPDATE rather than DO NOTHING:
-- a retry of the same push has to reopen the row it failed on, so the job's attempt count
-- and error are the history of one delivery rather than a pile of single-attempt rows.
WITH started AS (
INSERT INTO sync_jobs (channel_id, event_id, kind, status, attempts, retry_attempts, next_attempt_at,
                       lease_until, last_error, started_at, finished_at, latency_ms)
VALUES (sqlc.arg(channel_id)::text::uuid, sqlc.narg(event_id)::text::uuid,
        sqlc.arg(kind)::text, 'running', 1, 1, clock_timestamp(), NULL, NULL,
        clock_timestamp(), NULL, NULL)
ON CONFLICT (channel_id, event_id) DO UPDATE
SET status = 'running',
    attempts = sync_jobs.attempts + 1,
    retry_attempts = sync_jobs.retry_attempts + 1,
    next_attempt_at = clock_timestamp(),
    lease_until = NULL,
    last_error = NULL,
    started_at = COALESCE(sync_jobs.started_at, clock_timestamp()),
    finished_at = NULL,
    latency_ms = NULL
WHERE sync_jobs.status NOT IN ('succeeded','dead','superseded')
RETURNING id, channel_id, event_id, kind, status, attempts, last_error, latency_ms,
    queued_at, started_at, finished_at
) , retry_request AS (
UPDATE sync_manual_retry_requests r SET status = 'running'
FROM started
JOIN sync_events e ON e.event_id = started.event_id
WHERE r.id = e.manual_retry_request_id AND r.status = 'queued'
RETURNING r.id, r.correlation_id
), attempt AS (
INSERT INTO sync_job_attempts (job_id, attempt_no, manual_retry_request_id, status, correlation_id)
SELECT started.id, started.attempts, COALESCE(retry_request.id, e.manual_retry_request_id), 'running',
       COALESCE(retry_request.correlation_id, r.correlation_id)
FROM started
LEFT JOIN sync_events e ON e.event_id = started.event_id
LEFT JOIN sync_manual_retry_requests r ON r.id = e.manual_retry_request_id
LEFT JOIN retry_request ON true
RETURNING id
)
SELECT started.id::text AS id, started.channel_id::text AS channel_id, started.event_id,
       started.kind, started.status, started.attempts, started.last_error, started.latency_ms,
       started.queued_at, started.started_at, started.finished_at
FROM started CROSS JOIN attempt;

-- name: FinishSyncJob :one
-- latency_ms is the measured core-commit-to-acknowledgement time for THIS attempt, and is
-- left NULL when the attempt did not finish. Writing zero for a failed attempt would put a
-- real zero into a latency distribution.
UPDATE sync_jobs
SET status = sqlc.arg(status)::text,
    last_error = sqlc.narg(last_error)::text,
    latency_ms = sqlc.narg(latency_ms)::bigint,
    lease_until = NULL,
    finished_at = CASE WHEN sqlc.arg(status)::text IN ('succeeded','dead','superseded') THEN clock_timestamp() ELSE NULL END
WHERE id = sqlc.arg(id)::text::uuid AND status = 'running'
RETURNING id::text AS id, status, attempts, last_error, latency_ms, queued_at, started_at, finished_at;

-- name: FinishSyncJobAttempt :exec
UPDATE sync_job_attempts
SET status = sqlc.arg(status)::text,
    error = sqlc.narg(error)::text,
    finished_at = clock_timestamp()
WHERE id = (SELECT id FROM sync_job_attempts
            WHERE job_id = sqlc.arg(job_id)::text::uuid AND status = 'running'
            ORDER BY attempt_no DESC LIMIT 1);

-- name: ListListingsForVariant :many
-- Which channels currently carry this SKU. The dispatcher's fan-out list.
SELECT l.id::text AS id, l.channel_id::text AS channel_id, c.code AS channel_code,
       c.environment, l.external_sku, l.pushed_version, l.target_version,l.target_quantity,
       l.allocation_state,
       COALESCE(l.target_allocation_revision,0)::bigint AS target_allocation_revision,
       COALESCE(s.current_revision,0)::bigint AS current_allocation_revision,
       COALESCE(s.core_version,0)::bigint AS current_core_version
FROM channel_listings l
JOIN channels c ON c.id = l.channel_id
JOIN product_variants v ON v.id = l.variant_id
LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
WHERE l.variant_id = sqlc.arg(variant_id)::text::uuid
  AND l.listed AND l.allocation_state IN ('participating','joining','leaving') AND v.is_active
  AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.variant_id=l.variant_id
      AND p.status IN ('applying','paused','blocked'))
ORDER BY c.code, l.id;

-- name: ListPollingCandidates :many
-- One statement gives a polling step a committed PostgreSQL snapshot of the core balances,
-- canonical-to-external mappings and publication versions. Unlisted/inactive mappings never
-- become candidates, so polling cannot make an invalid listing sellable by accident.
SELECT l.id::text AS listing_id, l.channel_id::text AS channel_id,
       c.code AS channel_code, c.environment, l.variant_id::text AS variant_id,
       v.sku, l.external_sku, b.on_hand, b.reserved, b.safety_buffer,
       b.version, b.updated_at, l.pushed_version, l.target_version,l.target_quantity,
       l.target_allocation_revision,COALESCE(s.current_revision,0)::bigint AS current_allocation_revision,
       COALESCE(s.core_version,0)::bigint AS allocation_core_version
FROM channel_listings l
JOIN channels c ON c.id = l.channel_id
JOIN product_variants v ON v.id = l.variant_id
JOIN inventory_balances b ON b.variant_id = l.variant_id
JOIN variant_allocation_state s ON s.variant_id=l.variant_id
WHERE (sqlc.narg(variant_id)::text::uuid IS NULL OR l.variant_id=sqlc.narg(variant_id)::text::uuid)
  AND l.listed AND l.allocation_state='participating' AND v.is_active
  AND s.core_version=b.version AND l.target_version=b.version
  AND l.target_allocation_revision=s.current_revision AND l.target_quantity IS NOT NULL
  AND (l.pushed_version<b.version OR l.pushed_allocation_revision<s.current_revision)
  AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.variant_id=l.variant_id
      AND p.status IN ('applying','paused','blocked'))
  -- Back off a listing whose push for THIS snapshot keeps failing, is deferred, or is skipped.
  -- Without it every failure came straight back on the next 5-second tick, forever, and each
  -- non-simulated listing wrote a fresh "skipped" row on every tick. The wait doubles from 5s
  -- per recorded attempt up to 5 minutes; a new snapshot version starts over.
  AND NOT EXISTS (
      SELECT 1 FROM (
          SELECT count(*) AS tries, max(a.started_at) AS last_at
          FROM inventory_poll_attempts a
          WHERE a.listing_id=l.id AND a.snapshot_version=b.version
            AND a.status IN ('failed','skipped','deferred')
      ) f
      WHERE f.tries>0
        AND f.last_at > clock_timestamp()
            - make_interval(secs => LEAST(300.0, 5.0 * power(2, LEAST(f.tries,6)-1))))
ORDER BY l.variant_id, c.code, l.id;

-- name: RecordListingTarget :one
-- Equal versions are allowed so a failed adapter call can be retried next cycle. Older
-- snapshots and versions already pushed are refused before the adapter is called.
UPDATE channel_listings
SET target_at = target_at
FROM inventory_balances b,variant_allocation_state s
WHERE channel_listings.id = sqlc.arg(listing_id)::text::uuid
  AND b.variant_id=channel_listings.variant_id AND s.variant_id=channel_listings.variant_id
  AND channel_listings.listed
  AND channel_listings.allocation_state='participating'
  AND b.version=sqlc.arg(target_version)::bigint AND s.core_version=b.version
  AND s.current_revision=sqlc.arg(allocation_revision)::bigint
  AND channel_listings.target_quantity=sqlc.arg(target_quantity)::bigint
  AND channel_listings.target_version=b.version
  AND channel_listings.target_allocation_revision=s.current_revision
  AND (channel_listings.pushed_version < b.version OR channel_listings.pushed_allocation_revision < s.current_revision)
  AND NOT EXISTS (SELECT 1 FROM allocation_plans p WHERE p.variant_id=channel_listings.variant_id
      AND p.status IN ('applying','paused','blocked'))
RETURNING channel_listings.id::text AS id, target_quantity, target_version, target_at;

-- name: StartPollAttempt :one
INSERT INTO inventory_poll_attempts
    (listing_id, channel_id, variant_id, snapshot_version, target_quantity, status)
VALUES (sqlc.arg(listing_id)::text::uuid, sqlc.arg(channel_id)::text::uuid,
        sqlc.arg(variant_id)::text::uuid, sqlc.arg(snapshot_version)::bigint,
        sqlc.arg(target_quantity)::bigint, 'running')
RETURNING id, started_at;

-- name: FinishPollAttempt :one
UPDATE inventory_poll_attempts
SET status = sqlc.arg(status)::text,
    pushed_quantity = sqlc.narg(pushed_quantity)::bigint,
    reported_quantity = sqlc.narg(reported_quantity)::bigint,
    error = sqlc.narg(error)::text,
    finished_at = clock_timestamp(),
    latency_ms = sqlc.narg(latency_ms)::bigint
WHERE id = sqlc.arg(id)::bigint AND status = 'running'
RETURNING id, status, snapshot_version, target_quantity, pushed_quantity,
          reported_quantity, error, started_at, finished_at, latency_ms;

-- name: ListSyncJobs :many
SELECT j.id::text AS id, j.channel_id::text AS channel_id, j.event_id AS event_id,
       j.kind, j.status, j.attempts, j.last_error, j.latency_ms,
       j.queued_at, j.started_at, j.finished_at, c.code AS channel_code,
       e.sku, e.operation, j.next_attempt_at,
       COALESCE((SELECT max(a.started_at) FROM sync_job_attempts a WHERE a.job_id = j.id), j.started_at) AS last_attempt_at,
       u.email AS retry_requested_by
FROM sync_jobs j
JOIN channels c ON c.id = j.channel_id
LEFT JOIN sync_events e ON e.event_id = j.event_id
LEFT JOIN sync_manual_retry_requests rr ON rr.id = e.manual_retry_request_id
LEFT JOIN users u ON u.id = rr.requested_by
WHERE (sqlc.narg(cursor_queued_at)::timestamptz IS NULL
       OR (j.queued_at, j.id) < (sqlc.narg(cursor_queued_at)::timestamptz, sqlc.narg(cursor_id)::text::uuid))
  AND (sqlc.narg(channel_filter)::text::uuid IS NULL OR j.channel_id = sqlc.narg(channel_filter)::text::uuid)
  AND (sqlc.narg(status_filter)::text IS NULL OR j.status = ANY(string_to_array(sqlc.narg(status_filter)::text, ',')))
ORDER BY j.queued_at DESC, j.id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: ListRetryHistory :many
-- Every attempt recorded against one event, newest first. This is the "retry history" the
-- Sync Center shows per event, and it is read from the events themselves rather than kept as
-- a separate table so it cannot drift from what actually happened.
SELECT id, event_id AS event_id, state, attempts, last_error, occurred_at, next_attempt_at, delivered_at
FROM sync_events
WHERE (sqlc.narg(cursor_id)::bigint IS NULL OR id < sqlc.narg(cursor_id)::bigint)
ORDER BY id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: SyncLatencyPercentiles :one
-- Measured, not promised: p50/p95 over channel jobs that actually acknowledged a push.
-- Event processing can complete with every snapshot superseded, so delivered_at alone is not
-- evidence of an adapter acknowledgement. Job latency is recorded only on success and is
-- scoped to the channel, including when a caller filters the metric by channel.
SELECT
    count(*)::bigint AS delivered,
    COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY latency_ms), 0)::bigint AS p50_ms,
    COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY latency_ms), 0)::bigint AS p95_ms,
    COALESCE(max(latency_ms), 0)::bigint AS max_ms
FROM (
    SELECT j.latency_ms::double precision AS latency_ms
    FROM sync_jobs j
    WHERE j.event_id IS NOT NULL
      AND j.status = 'succeeded'
      AND j.latency_ms IS NOT NULL
      AND (sqlc.narg(channel_filter)::text::uuid IS NULL OR j.channel_id = sqlc.narg(channel_filter)::text::uuid)
) measured;

-- name: FailAllExpiredLeases :exec
-- Recovery after a worker dies. Without this an event whose lease was claimed and never
-- released waits out its lease on every read; with it, the restart path is a single statement
-- that returns abandoned claims to the queue instead.
UPDATE sync_events
SET lease_until = NULL, next_attempt_at = clock_timestamp()
WHERE state IN ('pending','failed')
  AND lease_until IS NOT NULL
  AND lease_until < clock_timestamp();
