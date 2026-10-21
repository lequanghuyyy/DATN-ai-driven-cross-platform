-- +goose Up
-- Polling and event delivery publish one allocated target per listing. The global ATS remains
-- an Inventory Core fact; these columns are channel publication facts and must not be summed
-- back into physical stock.
ALTER TABLE channel_listings
    ADD COLUMN target_quantity bigint,
    ADD COLUMN target_version bigint NOT NULL DEFAULT 0,
    ADD COLUMN target_at timestamptz,
    ADD CONSTRAINT channel_listings_target_quantity_nonnegative
        CHECK (target_quantity IS NULL OR target_quantity >= 0),
    ADD CONSTRAINT channel_listings_target_version_nonnegative
        CHECK (target_version >= 0),
    ADD CONSTRAINT channel_listings_target_is_complete
        CHECK ((target_quantity IS NULL) = (target_at IS NULL)),
    ADD CONSTRAINT channel_listings_target_requires_listed
        CHECK (listed OR target_quantity IS NULL);

CREATE TABLE inventory_poll_attempts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id uuid NOT NULL REFERENCES channel_listings(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    snapshot_version bigint NOT NULL CHECK (snapshot_version > 0),
    target_quantity bigint NOT NULL CHECK (target_quantity >= 0),
    pushed_quantity bigint CHECK (pushed_quantity IS NULL OR pushed_quantity >= 0),
    reported_quantity bigint CHECK (reported_quantity IS NULL OR reported_quantity >= 0),
    status varchar(16) NOT NULL CHECK (status IN ('running','succeeded','failed','skipped')),
    error text,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    latency_ms bigint CHECK (latency_ms IS NULL OR latency_ms >= 0),
    CONSTRAINT inventory_poll_attempts_terminal_shape CHECK (
        (status = 'running' AND finished_at IS NULL AND error IS NULL)
        OR
        (status <> 'running' AND finished_at IS NOT NULL)
    ),
    CONSTRAINT inventory_poll_attempts_error_shape CHECK (
        (status = 'failed' AND error IS NOT NULL)
        OR
        (status <> 'failed')
    ),
    CONSTRAINT inventory_poll_attempts_success_shape CHECK (
        status <> 'succeeded'
        OR (pushed_quantity IS NOT NULL AND reported_quantity IS NOT NULL AND error IS NULL)
    )
);

CREATE INDEX inventory_poll_attempts_recent ON inventory_poll_attempts(started_at DESC, id DESC);
CREATE INDEX inventory_poll_attempts_listing_recent ON inventory_poll_attempts(listing_id, id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_poll_attempts) THEN
        RAISE EXCEPTION 'Cannot remove polling audit while attempts exist';
    END IF;
    IF EXISTS (SELECT 1 FROM channel_listings WHERE target_quantity IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot remove channel targets while publication state exists';
    END IF;
END $$;
-- +goose StatementEnd

DROP TABLE inventory_poll_attempts;
ALTER TABLE channel_listings
    DROP CONSTRAINT channel_listings_target_requires_listed,
    DROP CONSTRAINT channel_listings_target_is_complete,
    DROP CONSTRAINT channel_listings_target_version_nonnegative,
    DROP CONSTRAINT channel_listings_target_quantity_nonnegative,
    DROP COLUMN target_at,
    DROP COLUMN target_version,
    DROP COLUMN target_quantity;
