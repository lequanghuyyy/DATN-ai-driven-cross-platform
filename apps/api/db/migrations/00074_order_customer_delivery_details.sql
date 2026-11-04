-- +goose Up
-- Add operational customer and delivery details for real order fulfillment.
ALTER TABLE orders
    ADD COLUMN IF NOT EXISTS customer_email text,
    ADD COLUMN IF NOT EXISTS recipient_name text,
    ADD COLUMN IF NOT EXISTS recipient_phone text,
    ADD COLUMN IF NOT EXISTS delivery_address text,
    ADD COLUMN IF NOT EXISTS delivery_note text,
    ADD COLUMN IF NOT EXISTS delivery_method text;

-- +goose Down
ALTER TABLE orders
    DROP COLUMN IF EXISTS delivery_method,
    DROP COLUMN IF EXISTS delivery_note,
    DROP COLUMN IF EXISTS delivery_address,
    DROP COLUMN IF EXISTS recipient_phone,
    DROP COLUMN IF EXISTS recipient_name,
    DROP COLUMN IF EXISTS customer_email;
