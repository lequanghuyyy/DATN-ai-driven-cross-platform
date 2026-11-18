-- +goose Up
ALTER TABLE variant_allocation_state ADD COLUMN held_online bigint NOT NULL DEFAULT 0 CHECK (held_online >= 0);
ALTER TABLE allocation_plans ADD COLUMN held_online bigint NOT NULL DEFAULT 0 CHECK (held_online >= 0);
ALTER TABLE simulated_channel_inventory ADD COLUMN allocation_revision bigint NOT NULL DEFAULT 0 CHECK (allocation_revision >= 0);

-- +goose Down
ALTER TABLE simulated_channel_inventory DROP COLUMN allocation_revision;
ALTER TABLE allocation_plans DROP COLUMN held_online;
ALTER TABLE variant_allocation_state DROP COLUMN held_online;
