-- +goose Up
ALTER TABLE lazada_product_publish_jobs DROP CONSTRAINT lazada_product_publish_jobs_operation_check,
 ADD CONSTRAINT lazada_product_publish_jobs_operation_check CHECK (operation IN ('create','update','reconcile','deactivate','reactivate'));

-- The outer authority function still checks the frozen account, SKU and explicit permissions.
ALTER FUNCTION managed_publication_cycle(uuid) RENAME TO managed_publication_cycle_v146;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION managed_publication_cycle(listing uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT managed_publication_cycle_v146(listing) OR EXISTS (
    SELECT 1 FROM channel_listings l
    JOIN product_variants v ON v.id=l.variant_id
    JOIN channels c ON c.id=l.channel_id AND c.code='lazada'
    JOIN onboarding_legacy_write_grants g ON g.listing_id=l.id
    JOIN lazada_product_publications p ON p.channel_id=l.channel_id AND p.product_id=v.product_id
    JOIN lazada_product_publish_jobs j ON j.id=p.latest_job_id AND j.channel_id=l.channel_id AND j.product_id=v.product_id
    WHERE l.id=listing AND l.external_verified_at IS NOT NULL AND p.mapping_state='mapped'
      AND p.remote_item_id=l.external_product_id AND j.remote_item_id=p.remote_item_id
      AND j.actor_user_id IS NOT NULL AND j.created_at>=g.created_at
      AND (
        (l.listed AND l.allocation_state='excluded' AND l.target_quantity=0 AND p.state='live'
          AND j.operation='deactivate' AND (j.state IN ('queued','creating') OR
            (j.state='blocked' AND current_setting('octoflow.lazada_visibility',true)='deactivate:'||p.remote_item_id)))
        OR (NOT l.listed AND l.allocation_state='excluded' AND p.state='inactive'
          AND ((j.operation='reactivate' AND j.state IN ('queued','creating'))
            OR (current_setting('octoflow.lazada_visibility',true)='reactivate:'||p.remote_item_id AND
              ((j.operation='deactivate' AND j.state='inactive' AND j.verified_at IS NOT NULL)
               OR (j.operation='reactivate' AND j.state='blocked')))))
        OR (((l.listed AND l.allocation_state='joining') OR (NOT l.listed AND l.allocation_state='excluded')) AND p.state='live'
            AND j.operation='reactivate' AND j.state='live' AND j.verified_at IS NOT NULL)
      )
 )
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION managed_publication_cycle(uuid);
ALTER FUNCTION managed_publication_cycle_v146(uuid) RENAME TO managed_publication_cycle;
ALTER TABLE lazada_product_publish_jobs DROP CONSTRAINT lazada_product_publish_jobs_operation_check,
 ADD CONSTRAINT lazada_product_publish_jobs_operation_check CHECK (operation IN ('create','update','reconcile'));
