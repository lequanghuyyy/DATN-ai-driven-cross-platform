-- Durable, idempotent eBay shipping fulfillment requests and verified remote results.
-- +goose Up
CREATE TABLE ebay_fulfillment_records (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    external_order_id varchar(128) NOT NULL CHECK (length(btrim(external_order_id)) BETWEEN 1 AND 128),
    core_order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    idempotency_key varchar(128) NOT NULL CHECK (idempotency_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    request_sha256 char(64) NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    shipping_carrier_code varchar(32) NOT NULL CHECK (shipping_carrier_code ~ '^[A-Z0-9_-]{2,32}$'),
    tracking_number varchar(128) NOT NULL CHECK (length(btrim(tracking_number)) BETWEEN 1 AND 128),
    line_items jsonb NOT NULL CHECK (jsonb_typeof(line_items)='array'),
    shipped_date timestamptz NOT NULL,
    state varchar(16) NOT NULL CHECK (state IN ('processing','succeeded','failed','blocked','conflict')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    safe_error_code varchar(48),
    remote_fulfillment_id varchar(128),
    remote_shipped_date timestamptz,
    lease_until timestamptz,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id,idempotency_key),
    CONSTRAINT ebay_fulfillment_lease_check CHECK ((state='processing')=(lease_until IS NOT NULL)),
    CONSTRAINT ebay_fulfillment_verified_check CHECK ((state='succeeded')=(verified_at IS NOT NULL))
);
CREATE UNIQUE INDEX ebay_fulfillment_remote_identity
    ON ebay_fulfillment_records(channel_id,external_order_id,remote_fulfillment_id)
    WHERE remote_fulfillment_id IS NOT NULL;
CREATE INDEX ebay_fulfillment_channel_history ON ebay_fulfillment_records(channel_id,external_order_id,updated_at DESC);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ebay_fulfillment_records) THEN
        RAISE EXCEPTION 'Cannot remove verified or attempted eBay fulfillment history';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX ebay_fulfillment_channel_history;
DROP INDEX ebay_fulfillment_remote_identity;
DROP TABLE ebay_fulfillment_records;
