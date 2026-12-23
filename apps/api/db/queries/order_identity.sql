-- name: LockExternalOrderIdentity :exec
-- Exact shared lock format used by inbound.sql; generation/credential is not identity.
SELECT pg_advisory_xact_lock(hashtextextended(jsonb_build_array(
    sqlc.arg(shop_id)::text,sqlc.arg(channel_id)::text,sqlc.arg(external_order_id)::text
)::text,0));

-- name: GetExternalOrderEvidence :one
SELECT r.id::text AS registry_id,COALESCE(r.core_order_id::text,'')::text AS core_order_id,
 r.disposition,COALESCE(r.safe_reason,'') AS safe_reason,o.payload,o.source_at,o.received_at
FROM external_order_registry r
JOIN external_order_accounts a ON a.id=r.account_id
LEFT JOIN external_order_observations o ON o.id=r.latest_observation_id
WHERE r.id=sqlc.arg(registry_id)::uuid AND a.shop_id=sqlc.arg(shop_id)::uuid;
