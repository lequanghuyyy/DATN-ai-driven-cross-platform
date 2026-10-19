-- +goose Up
-- External variant identifiers are channel-scoped identities. Refuse an upgrade that has
-- ambiguous legacy rows instead of silently choosing one mapping during order processing.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM channel_listings
        WHERE external_variant_id IS NOT NULL
        GROUP BY channel_id, external_variant_id
        HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'duplicate channel listing external_variant_id values must be resolved before migration 00025';
    END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX channel_listings_channel_external_variant_unique
    ON channel_listings(channel_id, external_variant_id)
    WHERE external_variant_id IS NOT NULL;

ALTER TABLE inbound_order_events
    ADD COLUMN reason_code varchar(64)
        CHECK (reason_code IS NULL OR reason_code IN (
            'mapping_missing',
            'channel_unavailable',
            'channel_ownership',
            'cancellation_before_creation',
            'cancellation_state_conflict',
            'external_order_conflict',
            'cancellation_replay'
        ));

-- +goose Down
ALTER TABLE inbound_order_events DROP COLUMN reason_code;
DROP INDEX channel_listings_channel_external_variant_unique;
