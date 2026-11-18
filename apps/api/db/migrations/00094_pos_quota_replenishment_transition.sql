-- An explicit Admin plan may replenish a consumed dedicated quota to its desired amount.
-- Such a transition can differ only in remaining_quota while mode and active_quota stay put.
-- +goose Up
ALTER TABLE variant_pos_allocations DROP CONSTRAINT variant_pos_pending_has_target_change;
ALTER TABLE variant_pos_allocations ADD CONSTRAINT variant_pos_pending_has_target_change
    CHECK (transition_state <> 'pending' OR mode <> desired_mode OR active_quota <> desired_quota OR remaining_quota <> desired_quota);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM variant_pos_allocations
               WHERE transition_state='pending' AND mode=desired_mode AND active_quota=desired_quota
                 AND remaining_quota<>desired_quota) THEN
        RAISE EXCEPTION 'Cannot remove the explicit POS quota replenishment transition rule while it is in use';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE variant_pos_allocations DROP CONSTRAINT variant_pos_pending_has_target_change;
ALTER TABLE variant_pos_allocations ADD CONSTRAINT variant_pos_pending_has_target_change
    CHECK (transition_state <> 'pending' OR mode <> desired_mode OR active_quota <> desired_quota);
