-- +goose Up
ALTER TABLE onboarding_order_captures
    ADD COLUMN cycle bigint NOT NULL DEFAULT 1 CHECK(cycle>0),
    ADD COLUMN cycle_low_sequence bigint NOT NULL DEFAULT 0,
    ADD COLUMN target_sequence bigint NOT NULL DEFAULT 0,
    ADD COLUMN read_sequence bigint NOT NULL DEFAULT 0,
    ADD COLUMN read_started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ADD CONSTRAINT order_capture_account_unique UNIQUE(id,account_id);
-- Old boolean-only attestations cannot prove a fresh read. Start a new cycle.
UPDATE onboarding_order_captures SET cycle_low_sequence=low_sequence,target_sequence=low_sequence,
 read_sequence=low_sequence,revision=revision+1,cursor_value='',pages_complete=false,
 latest_refetched=false,high_sequence=NULL,caught_up_to=NULL,safe_reason='READBACK_REQUIRED';
CREATE TABLE onboarding_order_capture_reads (
    capture_id uuid NOT NULL,
    account_id uuid NOT NULL,
    cycle bigint NOT NULL CHECK(cycle>0),
    registry_id uuid NOT NULL,
    observation_id uuid NOT NULL,
    read_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(capture_id,cycle,registry_id),
    FOREIGN KEY(capture_id,account_id) REFERENCES onboarding_order_captures(id,account_id),
    FOREIGN KEY(registry_id,account_id) REFERENCES external_order_registry(id,account_id),
    FOREIGN KEY(observation_id,registry_id) REFERENCES external_order_observations(id,registry_id)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS(SELECT 1 FROM onboarding_order_captures) THEN
        RAISE EXCEPTION 'Capture/readback history exists; use a forward migration';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE onboarding_order_capture_reads;
ALTER TABLE onboarding_order_captures DROP CONSTRAINT order_capture_account_unique,
 DROP COLUMN cycle,DROP COLUMN cycle_low_sequence,DROP COLUMN target_sequence,
 DROP COLUMN read_sequence,DROP COLUMN read_started_at;
