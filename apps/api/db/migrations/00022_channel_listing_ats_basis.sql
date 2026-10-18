-- +goose Up
-- Record the quantity a channel is told on the ATS basis, without reinterpreting history.
--
-- The bug this fixes is semantic, not arithmetic. A marketplace holds what a buyer can buy,
-- which is the variant's available-to-sell (on_hand - reserved - safety_buffer), NOT its
-- gross on_hand. The push path wrote on_hand into pushed_on_hand and the simulated channel
-- echoed that same on_hand back, so a shop with a hold or a buffer was telling every channel
-- it had more sellable stock than it did. The two numbers were equal only while reserved and
-- safety_buffer were both zero, which is why it survived a demo and would have oversold a
-- real shop.
--
-- The fix is additive by contract. pushed_on_hand and reported_on_hand are NOT dropped,
-- renamed or reinterpreted: they keep the meaning they always had (a gross on_hand quantity),
-- and every row written before this migration is labelled quantity_basis = 'legacy' so no
-- reader can mistake an old on_hand number for a new ATS one. New writes carry
-- quantity_basis = 'ats' with the available-to-sell figure alongside it, and pushed_on_hand is
-- dual-written with the same push's gross on_hand so a legacy reader keeps seeing a number.
--
-- legacy_on_hand freezes the pre-migration pushed quantity so the legacy basis stays
-- reconstructable even after pushed_on_hand starts moving under the dual write. It is a copy,
-- not a rename: nothing reads it as the current value.

ALTER TABLE channel_listings
    ADD COLUMN pushed_quantity   bigint,
    ADD COLUMN reported_quantity bigint,
    -- 'legacy' means the quantities on this row were recorded on the gross on_hand basis and
    -- must be compared as such. 'ats' means they are available-to-sell. The column is NOT
    -- NULL-defaulted to 'ats': a migration that silently re-labels existing on_hand numbers
    -- as ATS is exactly the reinterpretation this change exists to avoid.
    ADD COLUMN quantity_basis    varchar(16) NOT NULL DEFAULT 'legacy',
    -- A frozen copy of the historical gross push, for readers that must still explain what an
    -- old row meant. NULL for rows that had never been pushed.
    ADD COLUMN legacy_on_hand    bigint;

-- Freeze the historical gross basis before anything can overwrite pushed_on_hand.
UPDATE channel_listings
SET legacy_on_hand = pushed_on_hand
WHERE pushed_on_hand IS NOT NULL;

ALTER TABLE channel_listings
    ADD CONSTRAINT channel_listings_quantity_basis_check
        CHECK (quantity_basis IN ('legacy', 'ats')),
    ADD CONSTRAINT channel_listings_pushed_quantity_nonneg
        CHECK (pushed_quantity IS NULL OR pushed_quantity >= 0),
    ADD CONSTRAINT channel_listings_reported_quantity_nonneg
        CHECK (reported_quantity IS NULL OR reported_quantity >= 0),
    -- An unlisted row has nothing to compare against, so an ATS quantity on one is a
    -- contradiction rather than a partially-filled record — the same rule pushed_on_hand and
    -- reported_on_hand already carry.
    ADD CONSTRAINT channel_listings_quantities_require_listed
        CHECK (listed OR (pushed_quantity IS NULL AND reported_quantity IS NULL));

-- +goose Down
-- +goose StatementBegin
-- Refuse to drop the ATS columns while any row actually uses them: dropping would destroy the
-- only record of what a channel was told on the sellable basis, and silently relabelling those
-- numbers as legacy gross on_hand is the one thing this migration must not permit.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM channel_listings
        WHERE quantity_basis = 'ats'
           OR pushed_quantity IS NOT NULL
           OR reported_quantity IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'Cannot downgrade migration 00022 while ATS-basis listing quantities exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE channel_listings
    DROP CONSTRAINT IF EXISTS channel_listings_quantities_require_listed,
    DROP CONSTRAINT IF EXISTS channel_listings_reported_quantity_nonneg,
    DROP CONSTRAINT IF EXISTS channel_listings_pushed_quantity_nonneg,
    DROP CONSTRAINT IF EXISTS channel_listings_quantity_basis_check,
    DROP COLUMN IF EXISTS legacy_on_hand,
    DROP COLUMN IF EXISTS quantity_basis,
    DROP COLUMN IF EXISTS reported_quantity,
    DROP COLUMN IF EXISTS pushed_quantity;
