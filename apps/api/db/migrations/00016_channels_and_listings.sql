-- +goose Up
-- The shop model and its selling channels.
--
-- orders.channel_code was a free-text column: it recorded WHICH key string arrived on the
-- request and nothing else. Nothing in the database could say what that key meant, whether it
-- was a real marketplace or the group's own till, how many listings it carried, or whether the
-- stock the channel shows still matches the core. That is the whole of "đồng bộ đa kênh", and
-- it needs rows, not a string.
--
-- One shop, per the agreed base scope. The schema does not forbid a second; nothing in the
-- unique constraints below would stop it, and pretending otherwise would be a constraint
-- written for a demo rather than for the deployment.

CREATE TABLE shops (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    currency char(3) NOT NULL DEFAULT 'VND' CHECK (currency ~ '^[A-Z]{3}$'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE channels (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_id uuid NOT NULL REFERENCES shops(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    code varchar(32) NOT NULL CHECK (code ~ '^[a-z0-9][a-z0-9_-]{0,31}$'),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    -- type is what the channel IS; environment is what it is CONNECTED TO. They are separate
    -- because the honest distinction the reports keep having to make — a simulator is not a
    -- platform sandbox — is a property of the endpoint, not of the role the endpoint plays.
    -- A row reading type='marketplace', environment='simulated' is the machine-checkable
    -- version of that sentence, and it is what keeps the two apart in a screenshot.
    type varchar(16) NOT NULL CHECK (type IN ('pos','marketplace','website','simulator')),
    environment varchar(16) NOT NULL CHECK (environment IN ('sandbox','production','simulated')),
    status varchar(16) NOT NULL DEFAULT 'disconnected'
        CHECK (status IN ('connected','disconnected','syncing','error')),
    -- Credentials are NOT stored here. The sandbox tokens this project is waiting on are
    -- secrets, and a table that invites a token column is a table that eventually gets one.
    last_sync_at timestamptz,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT channels_updated_after_creation CHECK (updated_at >= created_at),
    CONSTRAINT channels_shop_code_unique UNIQUE (shop_id, code),
    -- An error with no explanation, or a success that still carries an error, are both states
    -- an operator cannot act on. Either the channel is fine or it says why it is not.
    CONSTRAINT channels_error_has_message CHECK ((status = 'error') = (last_error IS NOT NULL))
);

CREATE TABLE channel_listings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- The channel's own identifier. Never derived from the canonical SKU: a platform assigns
    -- it, and "the external id is our SKU with a prefix" is an assumption that silently breaks
    -- the first time a seller's catalogue disagrees with the shop's.
    external_sku varchar(128) NOT NULL CHECK (length(btrim(external_sku)) > 0),
    external_product_id text,
    external_variant_id text,
    listed boolean NOT NULL DEFAULT false,
    -- pushed_version is the inventory_balances.version this listing was last successfully sent.
    -- It only ever moves forward: a push that computed from a stale read and lands late must
    -- NOT overwrite a newer push, and the only way to know that is to compare versions rather
    -- than timestamps.
    pushed_version bigint NOT NULL DEFAULT 0 CHECK (pushed_version >= 0),
    pushed_on_hand bigint,
    pushed_at timestamptz,
    -- What the CHANNEL last reported back, which is a different fact from what we sent it.
    -- Drift is the gap between these two and the core, and it cannot be computed without the
    -- channel's own answer recorded.
    reported_on_hand bigint,
    reported_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT channel_listings_channel_variant_unique UNIQUE (channel_id, variant_id),
    -- A channel cannot list two of its SKUs against one core variant, and the reverse.
    CONSTRAINT channel_listings_channel_external_sku_unique UNIQUE (channel_id, external_sku),
    -- An unlisted row has nothing to compare against, so claiming a pushed quantity for one is
    -- a contradiction rather than a partially-filled record.
    CONSTRAINT channel_listings_pushed_requires_listed CHECK (listed OR pushed_on_hand IS NULL),
    CONSTRAINT channel_listings_reported_requires_listed CHECK (listed OR reported_on_hand IS NULL)
);

CREATE INDEX channels_shop_order ON channels(shop_id, code);
CREATE INDEX channel_listings_channel_external ON channel_listings(channel_id, external_sku);
CREATE INDEX channel_listings_variant ON channel_listings(variant_id);
-- The drift scan walks every listing whose reported quantity no longer matches the core.
CREATE INDEX channel_listings_listed ON channel_listings(channel_id) WHERE listed;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channel_listings) THEN
        RAISE EXCEPTION 'Cannot drop channel listings while mappings exist; the shop would lose which SKU it sells where';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE channel_listings;
DROP TABLE channels;
DROP TABLE shops;
