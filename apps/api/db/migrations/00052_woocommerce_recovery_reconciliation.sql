-- +goose Up
-- Bounded recovery state, admin retry audit, poller lease, and independent remote revisions.
ALTER TABLE woocommerce_webhook_receipts
    ADD COLUMN automatic_attempt_count integer NOT NULL DEFAULT 0 CHECK (automatic_attempt_count >= 0),
    ADD COLUMN manual_retry_count integer NOT NULL DEFAULT 0 CHECK (manual_retry_count >= 0),
    ADD COLUMN retry_after_seconds integer NOT NULL DEFAULT 0 CHECK (retry_after_seconds >= 0);
UPDATE woocommerce_webhook_receipts SET automatic_attempt_count=attempt_count;

ALTER TABLE woocommerce_order_poll_receipts
    ADD COLUMN automatic_attempt_count integer NOT NULL DEFAULT 0 CHECK (automatic_attempt_count >= 0),
    ADD COLUMN manual_retry_count integer NOT NULL DEFAULT 0 CHECK (manual_retry_count >= 0),
    ADD COLUMN retry_after_seconds integer NOT NULL DEFAULT 0 CHECK (retry_after_seconds >= 0);
UPDATE woocommerce_order_poll_receipts SET automatic_attempt_count=attempt_count;

ALTER TABLE woocommerce_order_poll_cursors
    ADD COLUMN poll_lease_token uuid,
    ADD COLUMN poll_lease_until timestamptz,
    ADD CONSTRAINT woocommerce_poll_lease_pair CHECK ((poll_lease_token IS NULL) = (poll_lease_until IS NULL));

ALTER TABLE channel_listings
    ADD COLUMN woocommerce_remote_revision bigint,
    ADD COLUMN woocommerce_remote_observed_at timestamptz,
    ADD CONSTRAINT channel_listings_woocommerce_revision_identity_check
        CHECK (woocommerce_remote_revision IS NULL OR external_variant_id LIKE 'wc:%');

CREATE TABLE woocommerce_order_retry_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    external_order_id varchar(128) NOT NULL CHECK (external_order_id ~ '^[1-9][0-9]*$'),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    retried_webhook boolean NOT NULL DEFAULT false,
    retried_poll boolean NOT NULL DEFAULT false,
    requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (retried_webhook OR retried_poll)
);
CREATE INDEX woocommerce_order_retry_audit_history
    ON woocommerce_order_retry_audit(channel_id, external_order_id, requested_at DESC);

ALTER TABLE reconciliation_attempts
    ADD COLUMN remote_revision_before bigint,
    ADD COLUMN remote_revision_after bigint;
ALTER TABLE reconciliation_attempts DROP CONSTRAINT reconciliation_attempts_status_check;
ALTER TABLE reconciliation_attempts ADD CONSTRAINT reconciliation_attempts_status_check
    CHECK (status IN (
        'in_sync','channel_drift','behind_core','unverified','stale_snapshot','delivery_failed','repairing','recovered',
        'invalid_mapping','channel_unavailable','deferred','remote_missing','mapping_conflict','pending_order_ingestion',
        'remote_decrease_unaccounted','stale_version','connection_unavailable','unauthorized','webhook_disabled','retry_exhausted'
    ));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM woocommerce_order_retry_audit) THEN
        RAISE EXCEPTION 'Cannot remove WooCommerce manual retry audit history';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX woocommerce_order_retry_audit_history;
DROP TABLE woocommerce_order_retry_audit;
ALTER TABLE reconciliation_attempts DROP COLUMN remote_revision_after, DROP COLUMN remote_revision_before;
ALTER TABLE reconciliation_attempts DROP CONSTRAINT reconciliation_attempts_status_check;
ALTER TABLE reconciliation_attempts ADD CONSTRAINT reconciliation_attempts_status_check
    CHECK (status IN ('in_sync','channel_drift','behind_core','unverified','stale_snapshot','delivery_failed','repairing','recovered','invalid_mapping','channel_unavailable','deferred'));
ALTER TABLE channel_listings DROP CONSTRAINT channel_listings_woocommerce_revision_identity_check,
    DROP COLUMN woocommerce_remote_observed_at, DROP COLUMN woocommerce_remote_revision;
ALTER TABLE woocommerce_order_poll_cursors DROP CONSTRAINT woocommerce_poll_lease_pair,
    DROP COLUMN poll_lease_until, DROP COLUMN poll_lease_token;
ALTER TABLE woocommerce_order_poll_receipts DROP COLUMN retry_after_seconds, DROP COLUMN manual_retry_count, DROP COLUMN automatic_attempt_count;
ALTER TABLE woocommerce_webhook_receipts DROP COLUMN retry_after_seconds, DROP COLUMN manual_retry_count, DROP COLUMN automatic_attempt_count;
