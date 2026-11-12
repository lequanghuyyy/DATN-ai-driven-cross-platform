-- POS quota is an independent allocation of Core ATS. It is not a reservation and
-- marketplace targets remain recorded separately from their remote observations.
-- +goose Up
CREATE TABLE variant_pos_allocations (
    variant_id uuid PRIMARY KEY REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    mode varchar(16) NOT NULL DEFAULT 'shared' CHECK (mode IN ('shared','dedicated')),
    desired_mode varchar(16) NOT NULL DEFAULT 'shared' CHECK (desired_mode IN ('shared','dedicated')),
    desired_quota bigint NOT NULL DEFAULT 0 CHECK (desired_quota >= 0),
    active_quota bigint NOT NULL DEFAULT 0 CHECK (active_quota >= 0),
    remaining_quota bigint NOT NULL DEFAULT 0 CHECK (remaining_quota >= 0),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    transition_state varchar(16) NOT NULL DEFAULT 'stable' CHECK (transition_state IN ('stable','pending')),
    requested_at timestamptz,
    activated_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT variant_pos_remaining_within_active CHECK (remaining_quota <= active_quota),
    CONSTRAINT variant_pos_shared_has_no_quota CHECK (mode <> 'shared' OR (active_quota = 0 AND remaining_quota = 0)),
    CONSTRAINT variant_pos_shared_request_has_no_quota CHECK (desired_mode <> 'shared' OR desired_quota = 0),
    CONSTRAINT variant_pos_pending_has_target_change CHECK (
        transition_state <> 'pending' OR mode <> desired_mode OR active_quota <> desired_quota
    ),
    CONSTRAINT variant_pos_pending_has_request_time CHECK (transition_state <> 'pending' OR requested_at IS NOT NULL),
    CONSTRAINT variant_pos_stable_matches_desired CHECK (
        transition_state = 'pending' OR
        (mode = desired_mode AND
            ((mode = 'shared' AND desired_quota = 0 AND active_quota = 0 AND remaining_quota = 0) OR
             (mode = 'dedicated' AND active_quota = desired_quota)))
    ),
    CONSTRAINT variant_pos_updated_after_creation CHECK (updated_at >= created_at)
);

-- Existing variants retain their current POS behavior. The trigger covers variants created
-- after this migration without requiring every catalog writer to know about quota state.
INSERT INTO variant_pos_allocations (variant_id)
SELECT id FROM product_variants;

-- +goose StatementBegin
CREATE FUNCTION ensure_variant_pos_allocation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO variant_pos_allocations (variant_id) VALUES (NEW.id) ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER product_variants_pos_allocation
AFTER INSERT ON product_variants
FOR EACH ROW EXECUTE FUNCTION ensure_variant_pos_allocation();

CREATE TABLE variant_pos_allocation_events (
    id bigserial PRIMARY KEY,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    revision bigint NOT NULL CHECK (revision > 0),
    event_type varchar(16) NOT NULL CHECK (event_type IN ('requested','activated','consumed','restored','reconciled')),
    mode varchar(16) NOT NULL CHECK (mode IN ('shared','dedicated')),
    desired_mode varchar(16) NOT NULL CHECK (desired_mode IN ('shared','dedicated')),
    desired_quota bigint NOT NULL CHECK (desired_quota >= 0),
    active_quota bigint NOT NULL CHECK (active_quota >= 0),
    remaining_quota bigint NOT NULL CHECK (remaining_quota >= 0 AND remaining_quota <= active_quota),
    quantity bigint NOT NULL DEFAULT 0 CHECK (quantity >= 0),
    correlation_id text,
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX variant_pos_allocation_events_history
    ON variant_pos_allocation_events(variant_id, id);
CREATE INDEX variant_pos_allocation_events_correlation
    ON variant_pos_allocation_events(variant_id, correlation_id)
    WHERE correlation_id IS NOT NULL;

-- Preserve existing allocation history while making the POS budget used by each plan
-- explicit. Existing plans were based on the full Core ATS and therefore have zero POS quota.
ALTER TABLE allocation_plans
    ADD COLUMN pos_revision bigint NOT NULL DEFAULT 1 CHECK (pos_revision > 0),
    ADD COLUMN pos_remaining bigint NOT NULL DEFAULT 0 CHECK (pos_remaining >= 0),
    ADD COLUMN online_budget bigint NOT NULL DEFAULT 0 CHECK (online_budget >= 0);

UPDATE allocation_plans SET online_budget = available_to_sell;

ALTER TABLE allocation_plans
    ADD CONSTRAINT allocation_plans_pos_budget_check
        CHECK (online_budget = GREATEST(0, available_to_sell - pos_remaining));

COMMENT ON COLUMN allocation_plans.pos_remaining IS
    'POS remaining quota assumed by this plan; during a pending transition this is the desired post-transition amount.';
COMMENT ON COLUMN allocation_plans.online_budget IS
    'Core ATS available to online listings under this plan, independent of remote observed quantities.';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM variant_pos_allocation_events) OR
       EXISTS (SELECT 1 FROM variant_pos_allocations
               WHERE mode <> 'shared' OR desired_mode <> 'shared' OR desired_quota <> 0 OR
                     active_quota <> 0 OR remaining_quota <> 0 OR revision <> 1 OR transition_state <> 'stable') OR
       EXISTS (SELECT 1 FROM allocation_plans
               WHERE pos_revision <> 1 OR pos_remaining <> 0 OR online_budget <> available_to_sell) THEN
        RAISE EXCEPTION 'Cannot remove POS allocation state or plan snapshots after they have been used';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE allocation_plans DROP CONSTRAINT allocation_plans_pos_budget_check,
    DROP COLUMN online_budget, DROP COLUMN pos_remaining, DROP COLUMN pos_revision;
DROP INDEX variant_pos_allocation_events_history;
DROP INDEX variant_pos_allocation_events_correlation;
DROP TABLE variant_pos_allocation_events;
DROP TRIGGER product_variants_pos_allocation ON product_variants;
DROP FUNCTION ensure_variant_pos_allocation();
DROP TABLE variant_pos_allocations;
