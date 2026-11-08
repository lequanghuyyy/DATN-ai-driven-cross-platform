-- Track the Core snapshot represented by the approved allocation independently from both
-- the inventory balance version and the listing allocation revision.
-- +goose Up
ALTER TABLE variant_allocation_state
    ADD COLUMN core_version bigint NOT NULL DEFAULT 0 CHECK (core_version >= 0);

ALTER TABLE allocation_plans
    ADD COLUMN plan_kind varchar(20) NOT NULL DEFAULT 'reallocation'
        CHECK (plan_kind IN ('reallocation','core_sync','core_reallocation')),
    DROP CONSTRAINT allocation_plans_allocation_revision_check,
    ADD CONSTRAINT allocation_plans_revision_kind_check CHECK (
        (plan_kind='reallocation' AND allocation_revision > base_allocation_revision) OR
        (plan_kind IN ('core_sync','core_reallocation') AND allocation_revision >= base_allocation_revision)
    );

ALTER TABLE allocation_plans
    DROP CONSTRAINT allocation_plans_variant_id_allocation_revision_key;
CREATE UNIQUE INDEX allocation_plans_variant_snapshot_revision
    ON allocation_plans(variant_id,core_version,allocation_revision);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM allocation_plans WHERE plan_kind IN ('core_sync','core_reallocation')) THEN
        RAISE EXCEPTION 'Cannot downgrade while Core allocation sync history exists';
    END IF;
    IF EXISTS (SELECT 1 FROM allocation_plans GROUP BY variant_id,allocation_revision HAVING count(*)>1) THEN
        RAISE EXCEPTION 'Cannot downgrade while allocation revisions repeat across Core snapshots';
    END IF;
END $$;
-- +goose StatementEnd

DROP INDEX allocation_plans_variant_snapshot_revision;
ALTER TABLE allocation_plans
    DROP CONSTRAINT allocation_plans_revision_kind_check,
    ADD CONSTRAINT allocation_plans_allocation_revision_check CHECK (allocation_revision > base_allocation_revision),
    DROP COLUMN plan_kind;
ALTER TABLE allocation_plans
    ADD CONSTRAINT allocation_plans_variant_id_allocation_revision_key UNIQUE (variant_id,allocation_revision);
ALTER TABLE variant_allocation_state DROP COLUMN core_version;
