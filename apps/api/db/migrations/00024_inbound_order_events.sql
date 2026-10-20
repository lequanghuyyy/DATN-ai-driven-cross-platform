-- +goose Up
-- Inbound marketplace events are a separate ledger from sync_events. sync_events records
-- outbound inventory changes; this table records the source event and its processing result.
ALTER TABLE channels
    ADD CONSTRAINT channels_id_shop_unique UNIQUE (id, shop_id);

ALTER TABLE orders
    ADD COLUMN shop_id uuid,
    ADD COLUMN channel_id uuid;

ALTER TABLE orders
    ADD CONSTRAINT orders_shop_fk FOREIGN KEY (shop_id)
        REFERENCES shops(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    ADD CONSTRAINT orders_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    ADD CONSTRAINT orders_source_identity_consistent CHECK (
        (shop_id IS NULL AND channel_id IS NULL)
        OR (shop_id IS NOT NULL AND channel_id IS NOT NULL)
    );

DROP INDEX orders_external_id_unique;
CREATE UNIQUE INDEX orders_external_identity_unique
    ON orders(shop_id, channel_id, external_id)
    WHERE shop_id IS NOT NULL AND channel_id IS NOT NULL AND external_id IS NOT NULL;
CREATE UNIQUE INDEX orders_legacy_external_id_unique
    ON orders(external_id)
    WHERE shop_id IS NULL AND channel_id IS NULL AND external_id IS NOT NULL;

CREATE TABLE inbound_order_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    external_order_id varchar(128) NOT NULL CHECK (length(btrim(external_order_id)) > 0),
    external_event_id varchar(128) NOT NULL CHECK (length(btrim(external_event_id)) > 0),
    event_type varchar(16) NOT NULL CHECK (event_type IN ('created','cancelled')),
    external_status varchar(64) NOT NULL CHECK (length(btrim(external_status)) > 0),
    event_timestamp timestamptz NOT NULL,
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    payload_fingerprint char(64) NOT NULL CHECK (payload_fingerprint ~ '^[0-9a-f]{64}$'),
    status varchar(16) NOT NULL DEFAULT 'received'
        CHECK (status IN ('received','processed','quarantined','rejected','conflict')),
    internal_order_id uuid REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    missing_listings jsonb NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(missing_listings) = 'array'),
    rejection_reason text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    processed_at timestamptz,
    CONSTRAINT inbound_event_shop_channel_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT inbound_event_processed_stamp CHECK (
        (status = 'processed') = (processed_at IS NOT NULL)
    ),
    CONSTRAINT inbound_event_reason_for_non_processed CHECK (
        status IN ('processed','received') OR rejection_reason IS NOT NULL
    ),
    CONSTRAINT inbound_event_external_identity_unique
        UNIQUE (shop_id, channel_id, external_event_id)
);

CREATE INDEX inbound_order_events_order_identity
    ON inbound_order_events(shop_id, channel_id, external_order_id, created_at);
CREATE INDEX inbound_order_events_status
    ON inbound_order_events(status, created_at);
CREATE INDEX inbound_order_events_internal_order
    ON inbound_order_events(internal_order_id)
    WHERE internal_order_id IS NOT NULL;

-- +goose Down
DROP TABLE inbound_order_events;
DROP INDEX orders_legacy_external_id_unique;
DROP INDEX orders_external_identity_unique;
CREATE UNIQUE INDEX orders_external_id_unique ON orders(external_id) WHERE external_id IS NOT NULL;
ALTER TABLE orders
    DROP CONSTRAINT orders_source_identity_consistent,
    DROP CONSTRAINT orders_channel_shop_fk,
    DROP CONSTRAINT orders_shop_fk,
    DROP COLUMN channel_id,
    DROP COLUMN shop_id;
ALTER TABLE channels DROP CONSTRAINT channels_id_shop_unique;
