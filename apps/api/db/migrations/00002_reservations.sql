-- +goose Up
-- Incremental migration: existing catalog and balances are preserved.
-- order_id is a caller correlation UUID until the order module is introduced.
CREATE TABLE reservations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES inventory_balances(variant_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    order_id uuid NOT NULL CHECK (order_id <> '00000000-0000-0000-0000-000000000000'::uuid),
    quantity integer NOT NULL CHECK (quantity > 0),
    status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','CONFIRMED','RELEASED','CANCELLED','EXPIRED')),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    confirmed_at timestamptz,
    CONSTRAINT reservation_deadline CHECK (expires_at > created_at),
    CONSTRAINT reservation_confirmation CHECK (
        (status = 'CONFIRMED' AND confirmed_at IS NOT NULL AND confirmed_at < expires_at)
        OR (status <> 'CONFIRMED' AND confirmed_at IS NULL)
    ),
    CONSTRAINT reservation_updated_after_creation CHECK (updated_at >= created_at)
);
CREATE INDEX reservations_active_variant ON reservations(variant_id) WHERE status = 'ACTIVE';
CREATE INDEX reservations_active_expiry ON reservations(expires_at, id) WHERE status = 'ACTIVE';
CREATE INDEX reservations_order ON reservations(order_id);

-- Single-shop, operation-scoped replay protection. No automatic key expiry yet.
-- An in-progress row exists ONLY inside its transaction; service commits it with a result.
CREATE TABLE inventory_commands (
    operation text NOT NULL CHECK (operation IN ('reserve','sell')),
    request_key varchar(128) NOT NULL CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    fingerprint varchar(64) NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    http_status smallint NOT NULL DEFAULT 0 CHECK (http_status IN (0,200,410)),
    response jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(response) = 'object'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (operation, request_key)
);

-- +goose Down
-- Refuse downgrade while active holds exist; dropping them would orphan reserved stock.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM reservations WHERE status = 'ACTIVE') THEN
        RAISE EXCEPTION 'Cannot remove reservations with active holds; restore a verified backup or finish the lifecycle first';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE inventory_commands;
DROP TABLE reservations;
