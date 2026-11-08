-- Persist the execution phase and each externally visible action for allocation plans.
-- +goose Up
ALTER TABLE allocation_plans
    DROP CONSTRAINT allocation_plans_status_check,
    ADD CONSTRAINT allocation_plans_status_check
        CHECK (status IN ('projected','applying','completed','superseded','failed','blocked','paused')),
    ADD COLUMN execution_phase varchar(32) NOT NULL DEFAULT 'queued'
        CHECK (execution_phase IN ('queued','checking_conditions','decreasing','verifying_decreases',
            'increasing','verifying_increases','final_verification','completed','paused_data_changed','blocked')),
    ADD COLUMN started_at timestamptz,
    ADD COLUMN finished_at timestamptz,
    ADD COLUMN last_error text;

ALTER TABLE allocation_plan_items
    ADD COLUMN preflight_observed_quantity bigint CHECK (preflight_observed_quantity IS NULL OR preflight_observed_quantity >= 0),
    ADD COLUMN preflight_observed_at timestamptz;

CREATE UNIQUE INDEX allocation_plans_one_open_per_variant
    ON allocation_plans(variant_id)
    WHERE status IN ('applying','paused','blocked');

CREATE TABLE allocation_execution_steps (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id uuid NOT NULL REFERENCES allocation_plans(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    listing_id uuid NOT NULL REFERENCES channel_listings(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    direction varchar(16) NOT NULL CHECK (direction IN ('decrease','increase','unchanged')),
    status varchar(24) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending','in_progress','awaiting_verification','verified','blocked','superseded')),
    before_quantity bigint NOT NULL CHECK (before_quantity >= 0),
    target_quantity bigint NOT NULL CHECK (target_quantity >= 0),
    observed_quantity bigint CHECK (observed_quantity IS NULL OR observed_quantity >= 0),
    final_observed_quantity bigint CHECK (final_observed_quantity IS NULL OR final_observed_quantity >= 0),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    lease_token uuid,
    lease_until timestamptz,
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_error text,
    final_verification_error text,
    evidence jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(evidence) = 'object'),
    started_at timestamptz,
    verified_at timestamptz,
    final_verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (plan_id, listing_id),
    CONSTRAINT allocation_execution_step_verified_stamp CHECK ((status = 'verified') = (verified_at IS NOT NULL))
);

CREATE INDEX allocation_execution_steps_work
    ON allocation_execution_steps(next_attempt_at, created_at)
    WHERE status IN ('pending','in_progress','awaiting_verification');

CREATE INDEX allocation_execution_steps_plan_order
    ON allocation_execution_steps(plan_id, direction, created_at, listing_id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM allocation_plans WHERE status IN ('applying','paused','blocked')) THEN
        RAISE EXCEPTION 'Cannot downgrade while an allocation plan is applying or requires operator attention';
    END IF;
    IF EXISTS (SELECT 1 FROM allocation_execution_steps WHERE status <> 'superseded') THEN
        RAISE EXCEPTION 'Cannot downgrade while allocation execution evidence exists';
    END IF;
END $$;
-- +goose StatementEnd

DROP TABLE allocation_execution_steps;
DROP INDEX allocation_plans_one_open_per_variant;
ALTER TABLE allocation_plans
    DROP COLUMN last_error,
    DROP COLUMN finished_at,
    DROP COLUMN started_at,
    DROP COLUMN execution_phase,
    DROP CONSTRAINT allocation_plans_status_check,
    ADD CONSTRAINT allocation_plans_status_check
        CHECK (status IN ('projected','applying','completed','superseded','failed','blocked'));
ALTER TABLE allocation_plan_items
    DROP COLUMN preflight_observed_at,
    DROP COLUMN preflight_observed_quantity;
