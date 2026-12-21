-- +goose Up
-- Only a verified publish can claim this default. Drafts can exist before publication.
-- In the membership transaction the just-verified listing is already joining.
-- +goose StatementBegin
CREATE FUNCTION first_publication_shared(candidate uuid, joining_channel uuid)
RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT NOT EXISTS (
        SELECT FROM variant_allocation_state s WHERE s.variant_id=candidate
        AND (s.current_revision<>0 OR s.membership_revision<>0
             OR s.stock_mode<>'split')
    ) AND NOT EXISTS (
        SELECT FROM allocation_plans p WHERE p.variant_id=candidate AND p.status IN ('applying','completed')
    ) AND NOT EXISTS (
        SELECT FROM channel_listings l WHERE l.variant_id=candidate AND (
            l.target_version>0 OR l.pushed_version>0 OR COALESCE(l.target_allocation_revision,0)>0 OR COALESCE(l.pushed_allocation_revision,0)>0
            OR COALESCE(l.target_quantity,0)>0 OR COALESCE(l.pushed_quantity,0)>0
            OR ((l.listed OR l.allocation_state<>'excluded')
                AND NOT (l.channel_id IS NOT DISTINCT FROM joining_channel AND l.listed AND l.allocation_state='joining')))
    ) AND NOT EXISTS (
        SELECT FROM sync_events e WHERE e.variant_id=candidate AND e.operation IN ('listed','delisted')
    )
$$;
-- +goose StatementEnd

-- Read model for both product detail and publication preview. Mirrors
-- posquota.State.PlanningRemaining, then caps the online hold at the remaining ATS.
CREATE VIEW variant_publication_stock AS
SELECT b.variant_id, b.version AS core_version, q.revision AS pos_revision,
       first_publication_shared(b.variant_id,NULL) AS default_shared,
       COALESCE(s.stock_mode,'split') AS stock_mode,
       GREATEST(0, GREATEST(0,b.on_hand-b.reserved-b.safety_buffer -
          CASE WHEN q.transition_state='pending' THEN q.desired_quota ELSE q.remaining_quota END)
          - COALESCE(s.held_online,0))::bigint AS available_online
FROM inventory_balances b
JOIN variant_pos_allocations q ON q.variant_id=b.variant_id
LEFT JOIN variant_allocation_state s ON s.variant_id=b.variant_id;

ALTER TABLE channel_publication_workflow_variants
    ADD COLUMN confirmed_policy_type text CHECK (confirmed_policy_type IN ('equal','weighted','shared')),
    ADD COLUMN confirmed_online bigint CHECK (confirmed_online >= 0),
    ADD COLUMN confirmed_pos_revision bigint CHECK (confirmed_pos_revision > 0);

-- +goose Down
ALTER TABLE channel_publication_workflow_variants
    DROP COLUMN confirmed_policy_type, DROP COLUMN confirmed_online, DROP COLUMN confirmed_pos_revision;
DROP VIEW variant_publication_stock;
DROP FUNCTION first_publication_shared(uuid,uuid);
