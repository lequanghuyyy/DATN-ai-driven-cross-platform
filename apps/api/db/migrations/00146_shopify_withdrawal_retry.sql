-- +goose Up
-- A rejected final unpublish leaves a listed SKU with verified zero inventory.
-- Allow a confirmed retry on that destination only. The caller still checks the
-- frozen SKU grant, channel identity, explicit permissions and cutover fences.
ALTER FUNCTION managed_publication_cycle(uuid) RENAME TO managed_publication_cycle_v145;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION managed_publication_cycle(listing uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT managed_publication_cycle_v145(listing) OR EXISTS (
    SELECT 1 FROM channel_listings l
    JOIN product_variants v ON v.id=l.variant_id
    JOIN channels c ON c.id=l.channel_id AND c.code='shopify'
    JOIN onboarding_legacy_write_grants g ON g.listing_id=l.id
    JOIN channel_product_publications p ON p.channel_id=l.channel_id AND p.product_id=v.product_id
    JOIN LATERAL (
        SELECT operation, state, selected_publication_id, created_at, last_error_code
        FROM channel_publication_requests
        WHERE channel_id=l.channel_id AND product_id=v.product_id
          AND operation IN ('publish','unpublish') AND confirmed_at IS NOT NULL AND state<>'preflight_failed'
        ORDER BY created_at DESC LIMIT 1
    ) r ON true
    WHERE l.id=listing AND l.external_verified_at IS NOT NULL
      AND l.listed AND l.allocation_state='excluded'
      AND l.target_quantity=0 AND l.pushed_quantity=0 AND l.reported_quantity=0 AND l.reported_at IS NOT NULL
      AND p.publication_state='published' AND p.remote_product_id=l.external_product_id
      AND r.operation='unpublish' AND r.state='blocked' AND r.last_error_code='API_REJECTED'
      AND r.created_at>=g.created_at AND r.selected_publication_id=p.remote_publication_id
      AND r.selected_publication_id=current_setting('octoflow.withdrawal_publication',true)
      AND EXISTS (
          SELECT 1 FROM allocation_execution_steps step JOIN allocation_plans plan ON plan.id=step.plan_id
          WHERE step.listing_id=l.id AND plan.status='completed' AND plan.core_version=l.target_version
            AND plan.allocation_revision=l.target_allocation_revision AND step.final_verified_at IS NOT NULL
            AND step.final_observed_quantity=0
      )
 )
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION managed_publication_cycle(uuid);
ALTER FUNCTION managed_publication_cycle_v145(uuid) RENAME TO managed_publication_cycle;
