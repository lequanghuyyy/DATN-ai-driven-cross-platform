-- +goose Up
-- Give inventory_balances room to hold stock counts that fit in an int64, as every other
-- layer of this system already assumes.
--
-- The defect, confirmed against PostgreSQL 18.3 rather than reasoned about:
--
--   UPDATE inventory_balances SET on_hand = 2147482647;   -- one short of the int32 ceiling
--   UPDATE inventory_balances SET on_hand = on_hand + 2000;
--   ERROR:  integer out of range (SQLSTATE 22003)
--
-- on_hand/reserved/safety_buffer are `integer` (int32, max 2^31-1 = 2,147,483,647). Every
-- other numeric layer in this repository is int64 and none of them know about that ceiling:
--
--   * the OpenAPI contract declares all four balance fields integer/int64 in 7 schemas;
--   * every Go type is int64 (inventory.Balance, products.Totals);
--   * every read query already casts to bigint before summing — products.sql:7 sums on_hand
--     across a product's variants as sum(...)::bigint.
--
-- So the column was the only thing holding int32, and every query above it was already
-- written for the wider type. The mismatch is invisible until the number gets large, which
-- for a shop is somewhere between "a national chain" and "never".
--
-- Worse, this is a one-way trap for the ADJUST path specifically. inventory_balances has no
-- floor beyond on_hand >= 0, so a stocktake can legally push on_hand to the int32 ceiling.
-- Once a variant sits there, `on_hand = on_hand + delta` with any positive delta raises
-- SQLSTATE 22003, which no layer catches — the handler's fallback arm answers 503
-- INVENTORY_UNAVAILABLE, "Storage unavailable; retry only with the same idempotency key".
-- Retrying never works. The operator is told to retry something that cannot succeed, for as
-- long as they keep retrying. A cancellation cannot reach the ceiling on its own (a cancel
-- returns exactly the units the sale removed), but it can hit a ceiling an ADJUST created, and
-- then the cancel rolls back whole: real stock stays off the shelf with the order frozen
-- mid-lifecycle.
--
-- The alternative — capping on_hand at 2^31-1 and refusing larger receipts — would keep the
-- column narrow and turn the overflow into a clean 409. That was rejected because it makes
-- 2.1 billion a permanent product of the design rather than a limitation of the column type,
-- and because a database that cannot count past the int32 ceiling cannot hold the stocktake of
-- a business large enough to need this API. The column widens instead.
--
-- Why this needs a migration and not a Go guard: there is no Go guard that can be complete.
-- The overflowing value is read by SQL that no application code mediates — pg_dump returns it,
-- a later migration reads it, a report reads it. Only the column's type bounds it.
--
-- Scope note: reservations.quantity and order_items.quantity stay `integer`. They are bounded
-- by Go (CreateRequest.normalized refuses a cart summing past 1<<31-1, orders/model.go:148) and
-- by CHECK (quantity > 0). Widening them is a different question from widening a cumulative
-- balance that grows without limit — one is a per-line input, the other is the accumulation of
-- every line ever sold and returned. Only the balance accumulates.
--
-- ALTER TABLE ... TYPE takes an ACCESS EXCLUSIVE lock and rewrites the table.
-- inventory_balances is one row per SKU-variant, and a shop has thousands of those, not
-- millions, so the rewrite is short. It is the same lock the table already takes on every
-- write, so this introduces no new class of contention — only a longer hold of an existing one.
ALTER TABLE inventory_balances
    ALTER COLUMN on_hand TYPE bigint,
    ALTER COLUMN reserved TYPE bigint,
    ALTER COLUMN safety_buffer TYPE bigint;

-- The budget CHECK compares reserved + safety_buffer against on_hand. Both sides were cast to
-- bigint by hand (00001) because integer + integer overflows to a NEGATIVE number at the int32
-- boundary, and a negative budget is a silently-wrong answer rather than an error. With all
-- three columns bigint now, that arithmetic cannot overflow at any value this schema admits, so
-- the casts are dead weight that hides which types are actually in play. Dropped so the
-- constraint states the invariant in the types it now genuinely holds.
--
-- The `on_hand >= 0` CHECK (inventory_balances_on_hand_check) is deliberately NOT touched: it
-- is a real invariant and a real floor, not a workaround for a narrow type. It stays as it is.
ALTER TABLE inventory_balances DROP CONSTRAINT inventory_balances_budget;

ALTER TABLE inventory_balances ADD CONSTRAINT inventory_balances_budget
    CHECK (reserved + safety_buffer <= on_hand);

-- +goose Down
-- Widening a column and narrowing it back is not a round trip: a value above 2^31-1 cannot be
-- stored in an integer, and the cast aborts the statement rather than clamping.
--
-- Refuse rather than destroy. A stock balance is the one number a shop cannot reconstruct by
-- hand, and silently truncating one to fit a narrower column would be a data-loss bug wearing
-- the costume of a successful rollback. Same reasoning as 00008 and 00012.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_balances
               WHERE on_hand > 2147483647 OR reserved > 2147483647 OR safety_buffer > 2147483647) THEN
        RAISE EXCEPTION 'Cannot narrow inventory_balances back to integer: a balance above 2147483647 exists; the number exists nowhere else';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE inventory_balances DROP CONSTRAINT inventory_balances_budget;
ALTER TABLE inventory_balances ADD CONSTRAINT inventory_balances_budget
    CHECK (reserved::bigint + safety_buffer::bigint <= on_hand::bigint);
ALTER TABLE inventory_balances
    ALTER COLUMN on_hand TYPE integer,
    ALTER COLUMN reserved TYPE integer,
    ALTER COLUMN safety_buffer TYPE integer;
