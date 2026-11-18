-- Keep listing participation and allocation planning independent from physical inventory
-- versions. Existing listed rows are backfilled as participants. New publication changes do
-- not join a listing to allocation: that membership is committed by an allocation plan.
-- +goose Up
ALTER TABLE channel_listings
    ADD COLUMN allocation_state varchar(24) NOT NULL DEFAULT 'excluded',
    ADD COLUMN target_allocation_revision bigint NOT NULL DEFAULT 0,
    ADD COLUMN pushed_allocation_revision bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT channel_listings_allocation_state_check
        CHECK (allocation_state IN ('excluded','joining','participating','leaving')),
    ADD CONSTRAINT channel_listings_target_allocation_revision_check
        CHECK (target_allocation_revision >= 0),
    ADD CONSTRAINT channel_listings_pushed_allocation_revision_check
        CHECK (pushed_allocation_revision >= 0);

UPDATE channel_listings
SET allocation_state = CASE WHEN listed THEN 'participating' ELSE 'excluded' END;

CREATE TABLE variant_allocation_state (
    variant_id uuid PRIMARY KEY REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    current_revision bigint NOT NULL DEFAULT 0 CHECK (current_revision >= 0),
    next_revision bigint NOT NULL DEFAULT 1 CHECK (next_revision > current_revision),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE allocation_plans (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    core_version bigint NOT NULL CHECK (core_version >= 0),
    base_allocation_revision bigint NOT NULL CHECK (base_allocation_revision >= 0),
    allocation_revision bigint NOT NULL CHECK (allocation_revision > base_allocation_revision),
    available_to_sell bigint NOT NULL CHECK (available_to_sell >= 0),
    policy_type varchar(16) NOT NULL CHECK (policy_type IN ('equal','weighted')),
    policy_weights jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(policy_weights) = 'object'),
    status varchar(16) NOT NULL DEFAULT 'projected'
        CHECK (status IN ('projected','applying','completed','superseded','failed','blocked')),
    can_execute boolean NOT NULL,
    issues jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(issues) = 'array'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (variant_id, allocation_revision)
);

CREATE INDEX allocation_plans_variant_history
    ON allocation_plans(variant_id, allocation_revision DESC);

CREATE TABLE allocation_plan_items (
    plan_id uuid NOT NULL REFERENCES allocation_plans(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    listing_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    channel_code varchar(32) NOT NULL CHECK (channel_code ~ '^[a-z0-9][a-z0-9_-]{0,31}$'),
    external_sku varchar(128) NOT NULL,
    current_allocation_state varchar(24) NOT NULL
        CHECK (current_allocation_state IN ('excluded','joining','participating','leaving')),
    planned_state varchar(16) NOT NULL CHECK (planned_state IN ('continuing','joining','leaving','excluded')),
    currently_participating boolean NOT NULL,
    will_participate boolean NOT NULL,
    platform_product_exists boolean NOT NULL,
    published boolean NOT NULL,
    publication_state varchar(24) NOT NULL,
    inventory_tracking_ready boolean NOT NULL,
    inventory_write_enabled boolean NOT NULL,
    mapping_verified boolean NOT NULL,
    ready_to_sell boolean NOT NULL,
    current_target_quantity bigint CHECK (current_target_quantity IS NULL OR current_target_quantity >= 0),
    current_target_allocation_revision bigint NOT NULL DEFAULT 0 CHECK (current_target_allocation_revision >= 0),
    reported_quantity bigint CHECK (reported_quantity IS NULL OR reported_quantity >= 0),
    reported_at timestamptz,
    proposed_quantity bigint NOT NULL CHECK (proposed_quantity >= 0),
    delta bigint,
    delta_basis varchar(16) NOT NULL CHECK (delta_basis IN ('target','reported','unknown')),
    can_execute boolean NOT NULL,
    issues jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(issues) = 'array'),
    PRIMARY KEY (plan_id, listing_id)
);

CREATE INDEX allocation_plan_items_listing_history
    ON allocation_plan_items(listing_id, plan_id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM allocation_plans) THEN
        RAISE EXCEPTION 'Cannot downgrade allocation plans while allocation history exists';
    END IF;
END $$;
-- +goose StatementEnd

DROP TABLE allocation_plan_items;
DROP TABLE allocation_plans;
DROP TABLE variant_allocation_state;
ALTER TABLE channel_listings
    DROP CONSTRAINT channel_listings_pushed_allocation_revision_check,
    DROP CONSTRAINT channel_listings_target_allocation_revision_check,
    DROP CONSTRAINT channel_listings_allocation_state_check,
    DROP COLUMN pushed_allocation_revision,
    DROP COLUMN target_allocation_revision,
    DROP COLUMN allocation_state;
