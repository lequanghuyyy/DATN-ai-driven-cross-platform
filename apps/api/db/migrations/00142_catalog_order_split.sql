-- +goose Up
ALTER TABLE onboarding_sessions ADD COLUMN scan_mode text NOT NULL DEFAULT 'CATALOG_AND_ORDERS'
 CHECK(scan_mode IN ('CATALOG_ONLY','CATALOG_AND_ORDERS'));
ALTER TABLE onboarding_sessions ALTER COLUMN orders_from DROP NOT NULL, ALTER COLUMN orders_to DROP NOT NULL;
ALTER TABLE onboarding_sessions ADD CONSTRAINT onboarding_scan_window CHECK(
 (scan_mode='CATALOG_ONLY' AND orders_from IS NULL AND orders_to IS NULL) OR
 (scan_mode='CATALOG_AND_ORDERS' AND orders_from IS NOT NULL AND orders_to IS NOT NULL AND orders_to>orders_from));

-- Read-only preview pages, isolated from order intake, history import and takeover.
CREATE TABLE onboarding_order_checks (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 root_id uuid NOT NULL,
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 snapshot_id uuid NOT NULL REFERENCES onboarding_variant_snapshots(id),
 idempotency_key text NOT NULL,
 fingerprint text NOT NULL,
 request jsonb NOT NULL,
 scope jsonb NOT NULL,
 lease_token uuid NOT NULL,
 lease_until timestamptz NOT NULL,
 result jsonb,
 next_cursor text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(session_id,actor_id,idempotency_key)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM onboarding_order_checks) OR EXISTS(SELECT 1 FROM onboarding_sessions WHERE scan_mode='CATALOG_ONLY') THEN
  RAISE EXCEPTION 'Split flow evidence exists; use a forward migration';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE onboarding_order_checks;
ALTER TABLE onboarding_sessions DROP CONSTRAINT onboarding_scan_window,
 ALTER COLUMN orders_from SET NOT NULL, ALTER COLUMN orders_to SET NOT NULL, DROP COLUMN scan_mode;
