-- Keep the requested POS transition on the durable plan. The actual quota row is
-- switched to pending only in the transaction that starts remote execution.
-- +goose Up
ALTER TABLE allocation_plans
    ADD COLUMN pos_expected_revision bigint NOT NULL DEFAULT 1 CHECK (pos_expected_revision > 0),
    ADD COLUMN pos_target_mode varchar(16) NOT NULL DEFAULT 'shared' CHECK (pos_target_mode IN ('shared','dedicated')),
    ADD COLUMN pos_target_quota bigint NOT NULL DEFAULT 0 CHECK (pos_target_quota >= 0),
    ADD COLUMN pos_target_explicit boolean NOT NULL DEFAULT false,
    ADD COLUMN pos_actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT;

UPDATE allocation_plans p SET pos_expected_revision=p.pos_revision,
    pos_target_mode=q.desired_mode,pos_target_quota=q.desired_quota
FROM variant_pos_allocations q WHERE q.variant_id=p.variant_id;

ALTER TABLE allocation_plans
    ADD CONSTRAINT allocation_plans_shared_target_has_no_quota
        CHECK (pos_target_mode <> 'shared' OR pos_target_quota = 0);

COMMENT ON COLUMN allocation_plans.pos_expected_revision IS
    'POS allocation revision read by preview; StartAllocation must match it before applying the saved target.';
COMMENT ON COLUMN allocation_plans.pos_target_mode IS
    'POS mode requested by this plan; the live quota row changes only when the plan starts.';
COMMENT ON COLUMN allocation_plans.pos_target_quota IS
    'POS quota requested by this plan, separate from the verified active POS grant.';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM allocation_plans
               WHERE pos_expected_revision <> pos_revision OR pos_target_mode <> 'shared' OR
                     pos_target_quota <> 0 OR pos_target_explicit OR pos_actor_user_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot remove POS transition targets after allocation plans have used them';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE allocation_plans DROP CONSTRAINT allocation_plans_shared_target_has_no_quota,
    DROP COLUMN pos_actor_user_id, DROP COLUMN pos_target_explicit, DROP COLUMN pos_target_quota, DROP COLUMN pos_target_mode,
    DROP COLUMN pos_expected_revision;
