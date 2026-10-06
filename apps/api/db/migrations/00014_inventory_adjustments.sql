-- +goose Up
-- A durable audit row for manual stock adjustments. The row is written in the same
-- transaction as the balance update, so the UI never reads a movement that rolled back.
CREATE TABLE inventory_adjustments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    request_key varchar(128) NOT NULL CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    delta integer NOT NULL CHECK (delta <> 0),
    on_hand_before bigint NOT NULL CHECK (on_hand_before >= 0),
    on_hand_after bigint NOT NULL CHECK (on_hand_after >= 0),
    reserved bigint NOT NULL CHECK (reserved >= 0),
    safety_buffer bigint NOT NULL CHECK (safety_buffer >= 0),
    available_to_sell bigint NOT NULL CHECK (available_to_sell >= 0),
    reason text NOT NULL CHECK (length(btrim(reason)) > 0 AND length(reason) <= 500),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (variant_id, request_key)
);

CREATE INDEX inventory_adjustments_variant_recent
    ON inventory_adjustments (variant_id, created_at DESC, id DESC);

-- +goose Down
-- Never silently discard the only durable manual-adjustment history.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_adjustments) THEN
        RAISE EXCEPTION 'Cannot drop inventory adjustment history while rows exist';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX inventory_adjustments_variant_recent;
DROP TABLE inventory_adjustments;
