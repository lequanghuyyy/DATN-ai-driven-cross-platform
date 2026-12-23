-- name: GetOnboardingSessionDocument :one
SELECT jsonb_build_object('id',s.id::text,'shop_id',s.shop_id::text,'created_by',s.created_by::text,
  'run_actor_id',s.run_actor_id::text,'status',s.status,'phase',s.phase,'revision',s.revision::text,
  'scan_mode',s.scan_mode,'orders_from',s.orders_from,'orders_to',s.orders_to,'created_at',s.created_at,'updated_at',s.updated_at,
  'expires_at',s.expires_at,'safe_error_code',s.safe_error_code,
  'scopes',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id::text,'channel_id',c.channel_id::text,
    'platform',c.platform,'environment',c.environment,'connection_generation',c.connection_generation::text,
    'identity_hash',c.identity_hash,'status',j.status,'processed_count',j.processed_count::text,'page_count',j.page_count::text,
    'attempt_count',j.attempt_count,'retry_count',j.retry_count,'heartbeat_at',j.heartbeat_at,
    'lease_until',j.lease_until,'safe_error_code',j.safe_error_code) ORDER BY c.channel_id)
    FROM onboarding_scopes c JOIN onboarding_jobs j ON j.scope_id=c.id WHERE c.session_id=s.id),'[]'::jsonb),
  'events',COALESCE((SELECT jsonb_agg(e ORDER BY e.created_at,e.id) FROM (SELECT id::text,actor_id::text,scope_id::text,action,session_revision::text,
    safe_error_code,created_at FROM onboarding_session_events WHERE session_id=s.id ORDER BY id DESC LIMIT 100) e),'[]'::jsonb))::jsonb AS document
FROM onboarding_sessions s WHERE s.id=sqlc.arg(session_id)::uuid AND s.shop_id=sqlc.arg(shop_id)::uuid;

-- name: ListOnboardingSessionIDs :many
SELECT id::text FROM onboarding_sessions
WHERE shop_id=sqlc.arg(shop_id)::uuid
  AND NOT EXISTS (SELECT 1 FROM onboarding_session_events e WHERE e.session_id=onboarding_sessions.id AND e.action='HISTORY_REMOVED')
  AND (sqlc.arg(after_id)::text='' OR id::text>sqlc.arg(after_id)::text)
ORDER BY id LIMIT sqlc.arg(page_limit)::integer;

-- name: ListOnboardingDueJobIDs :many
SELECT j.id::text AS id,j.session_id::text AS session_id FROM onboarding_jobs j JOIN onboarding_sessions s ON s.id=j.session_id
WHERE s.status IN ('CREATED','SCANNING') AND
  ((j.status='QUEUED' AND j.available_at<=clock_timestamp()) OR (j.status='RUNNING' AND j.lease_until<=clock_timestamp()))
ORDER BY j.available_at,j.id LIMIT 32;
