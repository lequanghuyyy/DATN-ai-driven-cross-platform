COPY (
WITH attempts AS (
  SELECT CASE WHEN c.code IN ('hm-demo-a','hm-demo-b') THEN c.code ELSE 'local-other' END AS environment,
         a.status, a.finished_at, CASE WHEN a.status='succeeded' THEN j.latency_ms END AS ms
  FROM sync_job_attempts a JOIN sync_jobs j ON j.id=a.job_id JOIN channels c ON c.id=j.channel_id
  WHERE a.finished_at IS NOT NULL AND a.finished_at < '2026-12-24 00:00:00+07'
)
SELECT environment, 'push_only' AS scope, 'unavailable' AS source_direction,
       min(finished_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS first_day,
       max(finished_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS last_day,
       count(*) AS attempts, count(ms) AS samples,
       count(*) FILTER (WHERE status IN ('failed','dead')) AS failed,
       round(avg((status IN ('failed','dead'))::int),6) AS failure_rate,
       count(*) FILTER (WHERE status='succeeded' AND ms IS NULL) AS missing_success_ms,
       percentile_cont(.5) WITHIN GROUP (ORDER BY ms) AS p50_ms,
       percentile_cont(.95) WITHIN GROUP (ORDER BY ms) AS p95_ms,
       percentile_cont(.99) WITHIN GROUP (ORDER BY ms) AS p99_ms
FROM attempts GROUP BY environment ORDER BY environment
) TO STDOUT WITH CSV HEADER;
