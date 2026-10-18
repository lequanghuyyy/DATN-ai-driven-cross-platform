-- +goose Up
-- One currency, enforced where it can actually corrupt a number.
--
-- The report layer sums orders.total_minor into a single figure. That arithmetic is only
-- meaningful if every row it adds shares a currency: adding 450000 VND to 450000 USD produces
-- 900000 of nothing. The schema has always allowed any ISO-4217 code (currency ~ '^[A-Z]{3}$'),
-- so the guard lived only in the order service, which is one code path away from the report.
--
-- This constraint is added to orders and shops — the tables whose currency reaches a sum.
-- It is deliberately NOT added to products: a foreign-currency product is a real, modelled
-- state that the cart refuses to mix (orders.ErrValidation, TestMixedCurrencyLinesAreRejected),
-- and pinning products to VND would delete that rule by making it unreachable rather than
-- keeping it enforced. A product's currency never enters a report total; the order's does.
--
-- Preflight before writing this: SELECT currency, count(*) FROM orders GROUP BY currency and
-- the same for shops. On the deployment this shipped against, every row was already VND. If a
-- non-VND row had existed, the ALTER below would have failed on validation, which is the point
-- — no row is silently converted, and no historical price is rewritten.
--
-- ALTER ... ADD CONSTRAINT validates existing rows, so a database that does hold a non-VND
-- order or shop refuses this migration loudly instead of relabelling it. That refusal is the
-- guard; there is no data rewrite to get wrong.

ALTER TABLE orders
    ADD CONSTRAINT orders_currency_vnd_check CHECK (currency = 'VND');

ALTER TABLE shops
    ADD CONSTRAINT shops_currency_vnd_check CHECK (currency = 'VND');

-- +goose Down
-- Dropping the constraint widens the schema back to any ISO code. It destroys no data: the
-- rows still hold whatever currency they held, and no value is converted on the way out.
ALTER TABLE shops
    DROP CONSTRAINT IF EXISTS shops_currency_vnd_check;

ALTER TABLE orders
    DROP CONSTRAINT IF EXISTS orders_currency_vnd_check;
