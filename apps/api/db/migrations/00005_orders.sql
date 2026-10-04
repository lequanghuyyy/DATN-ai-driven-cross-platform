-- +goose Up
-- Orders close the sale loop: POS creates an order, every line is held then sold inside
-- one transaction, so on_hand drops exactly once per unit.
--
-- reservations.order_id deliberately gets NO foreign key here. The runtime contract
-- documents it as a correlation UUID, and an FK would both strand existing reservations
-- and create a lock cycle between orders and balances (see the plan, D1).
CREATE TABLE orders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    reference varchar(64) NOT NULL CHECK (reference ~ '^[A-Za-z0-9._:-]{1,64}$'),
    external_id text,
    channel_code varchar(32) NOT NULL DEFAULT 'pos'
        CHECK (channel_code ~ '^[a-z0-9][a-z0-9_-]{0,31}$'),
    status text NOT NULL DEFAULT 'placed'
        CHECK (status IN ('placed','confirmed','packed','shipped','delivered','cancelled')),
    payment_status text NOT NULL DEFAULT 'pending'
        CHECK (payment_status IN ('pending','paid','refunded','failed')),
    fulfillment_status text NOT NULL DEFAULT 'pending'
        CHECK (fulfillment_status IN ('pending','picking','shipped','delivered','returned')),
    customer_name text,
    customer_phone text,
    currency char(3) NOT NULL DEFAULT 'VND' CHECK (currency ~ '^[A-Z]{3}$'),
    -- item_count is UNITS, not lines: three pairs of shoes is 3 whether the cart listed one
    -- line of three or three lines of one. It is recomputed from the items at write time, so
    -- the default only has to describe a not-yet-written order.
    item_count integer NOT NULL DEFAULT 0 CHECK (item_count >= 0),
    total_minor bigint NOT NULL DEFAULT 0 CHECK (total_minor >= 0),
    placed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT orders_reference_unique UNIQUE (reference),
    CONSTRAINT orders_updated_after_placement CHECK (updated_at >= placed_at)
);
CREATE UNIQUE INDEX orders_external_id_unique ON orders(external_id) WHERE external_id IS NOT NULL;

CREATE TABLE order_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- The hold that paid for this line. No FK: a reservation may outlive its order row,
    -- and the cycle that a FK would create is the deadlock risk the plan calls R4.
    reservation_id uuid NOT NULL,
    -- Snapshot on purpose. Renaming a SKU or repricing a variant later must not rewrite
    -- sales history.
    sku varchar(64) NOT NULL,
    name text NOT NULL,
    quantity integer NOT NULL CHECK (quantity > 0),
    unit_price_minor bigint NOT NULL CHECK (unit_price_minor >= 0),
    -- Generated, so no writer can drift the arithmetic. unit_price_minor::bigint * quantity
    -- cannot overflow: 2^31-1 squared is under 2^62.
    line_total_minor bigint GENERATED ALWAYS AS (unit_price_minor * quantity) STORED,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT order_items_line_unique UNIQUE (order_id, variant_id),
    CONSTRAINT order_items_reservation_unique UNIQUE (reservation_id)
);

-- Keyset pagination orders: total (placed_at DESC, id DESC) plus the two filter axes.
CREATE INDEX orders_listing_order ON orders(placed_at DESC, id DESC);
CREATE INDEX orders_status_listing ON orders(status, placed_at DESC, id DESC);
CREATE INDEX orders_channel_listing ON orders(channel_code, placed_at DESC, id DESC);
CREATE INDEX order_items_order ON order_items(order_id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_items) THEN
        RAISE EXCEPTION 'Cannot drop order support while order items exist; sales history would be lost';
    END IF;
    IF EXISTS (SELECT 1 FROM orders) THEN
        RAISE EXCEPTION 'Cannot drop order support while orders exist; sales history would be lost';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE order_items;
DROP TABLE orders;