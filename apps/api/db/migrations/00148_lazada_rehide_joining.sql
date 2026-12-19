-- +goose Up
-- Allow another confirmed hide while a verified reactivation is still joining allocation.
-- The outer write gate still checks the seller, frozen SKU grant and permissions.
ALTER FUNCTION managed_publication_cycle(uuid) RENAME TO managed_publication_cycle_v147;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION managed_publication_cycle(listing uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT managed_publication_cycle_v147(listing) OR EXISTS (
    SELECT 1 FROM channel_listings l
    JOIN channels c ON c.id=l.channel_id AND c.code='lazada'
    JOIN product_variants v ON v.id=l.variant_id
    JOIN onboarding_legacy_write_grants g ON g.listing_id=l.id
    JOIN lazada_product_publications p ON p.channel_id=l.channel_id AND p.product_id=v.product_id
    JOIN lazada_product_publish_jobs j ON j.id=p.latest_job_id AND j.channel_id=l.channel_id AND j.product_id=v.product_id
    WHERE l.id=listing AND l.listed AND l.allocation_state='joining' AND l.external_verified_at IS NOT NULL
      AND p.mapping_state='mapped' AND p.state='live' AND p.remote_item_id=l.external_product_id
      AND j.remote_item_id=p.remote_item_id AND j.operation='deactivate' AND j.actor_user_id IS NOT NULL
      AND (j.state IN ('queued','creating') OR
           (j.state='blocked' AND current_setting('octoflow.lazada_visibility',true)='deactivate:'||p.remote_item_id))
      AND EXISTS (SELECT 1 FROM lazada_product_publish_jobs prev
         WHERE prev.channel_id=j.channel_id AND prev.product_id=j.product_id AND prev.remote_item_id=j.remote_item_id
           AND prev.operation='reactivate' AND prev.state='live' AND prev.actor_user_id IS NOT NULL
           AND prev.created_at>=g.created_at AND prev.verified_at<=j.created_at)
 )
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION managed_publication_cycle(uuid);
ALTER FUNCTION managed_publication_cycle_v147(uuid) RENAME TO managed_publication_cycle;
