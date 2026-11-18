-- Membership changes affect allocation without changing inventory_balances.version.
-- Give those durable outbox signals their own per-variant revision and applied watermark.
-- The revision is incremented while holding the variant_allocation_state row lock, so its
-- order follows transaction serialization rather than sync_events identity allocation.
-- +goose Up
ALTER TABLE variant_allocation_state
    ADD COLUMN membership_revision bigint NOT NULL DEFAULT 0 CHECK (membership_revision >= 0),
    ADD COLUMN membership_applied_revision bigint NOT NULL DEFAULT 0 CHECK (membership_applied_revision >= 0),
    ADD CONSTRAINT variant_allocation_membership_watermark_check
        CHECK (membership_applied_revision <= membership_revision);

ALTER TABLE allocation_plans
    ADD COLUMN membership_revision bigint NOT NULL DEFAULT 0 CHECK (membership_revision >= 0);

ALTER TABLE sync_events
    ADD COLUMN membership_revision bigint CHECK (membership_revision IS NULL OR membership_revision > 0);

CREATE UNIQUE INDEX sync_events_variant_membership_revision
    ON sync_events(variant_id, membership_revision)
    WHERE membership_revision IS NOT NULL;

CREATE UNIQUE INDEX sync_events_membership_idempotency
    ON sync_events(channel_id, variant_id, operation, correlation_id)
    WHERE membership_revision IS NOT NULL AND correlation_id IS NOT NULL;

-- Preserve already-pending joining/leaving work during rollout. One event per variant is
-- sufficient because the planner coalesces all listing membership for that variant.
WITH pending AS (
    SELECT DISTINCT ON (l.variant_id)
        l.variant_id,
        l.channel_id,
        v.sku,
        CASE WHEN l.allocation_state='leaving' THEN 'delisted' ELSE 'listed' END AS operation
    FROM channel_listings l
    JOIN product_variants v ON v.id=l.variant_id
    WHERE l.listed AND l.allocation_state IN ('joining','leaving')
    ORDER BY l.variant_id, l.updated_at DESC, l.id
)
INSERT INTO variant_allocation_state(variant_id, membership_revision, membership_applied_revision)
SELECT variant_id, 1, 0 FROM pending
ON CONFLICT (variant_id) DO UPDATE
SET membership_revision=GREATEST(variant_allocation_state.membership_revision,1);

WITH pending AS (
    SELECT DISTINCT ON (l.variant_id)
        l.variant_id,
        l.channel_id,
        v.sku,
        CASE WHEN l.allocation_state='leaving' THEN 'delisted' ELSE 'listed' END AS operation,
        b.version,
        jsonb_build_object('on_hand',b.on_hand,'reserved',b.reserved,'safety_buffer',b.safety_buffer,
            'available_to_sell',b.on_hand-b.reserved-b.safety_buffer) AS snapshot
    FROM channel_listings l
    JOIN product_variants v ON v.id=l.variant_id
    JOIN inventory_balances b ON b.variant_id=l.variant_id
    WHERE l.listed AND l.allocation_state IN ('joining','leaving')
    ORDER BY l.variant_id, l.updated_at DESC, l.id
)
INSERT INTO sync_events(channel_id,variant_id,sku,operation,source,before,after,version,membership_revision)
SELECT pending.channel_id,pending.variant_id,pending.sku,pending.operation,'channel',pending.snapshot,pending.snapshot,
       pending.version,1
FROM pending
ON CONFLICT DO NOTHING;

-- +goose Down
DROP INDEX sync_events_membership_idempotency;
DROP INDEX sync_events_variant_membership_revision;
ALTER TABLE sync_events DROP COLUMN membership_revision;
ALTER TABLE allocation_plans DROP COLUMN membership_revision;
ALTER TABLE variant_allocation_state
    DROP CONSTRAINT variant_allocation_membership_watermark_check,
    DROP COLUMN membership_applied_revision,
    DROP COLUMN membership_revision;
