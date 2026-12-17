-- +goose Up
-- A product revision may go live and be withdrawn repeatedly. Keep the global
-- request key for replay and serialize only in-flight Shopify transitions.
DROP INDEX channel_publication_requests_operation_version_unique;
CREATE UNIQUE INDEX channel_publication_requests_operation_version_unique
    ON channel_publication_requests(channel_id, product_id, operation, product_version)
    WHERE operation NOT IN ('retry','catalog_sync') AND state <> 'preflight_failed'
      AND (operation NOT IN ('publish','unpublish') OR selected_publication_id IS NULL);
CREATE UNIQUE INDEX shopify_active_publication_transition
    ON channel_publication_requests(channel_id, product_id)
    WHERE selected_publication_id IS NOT NULL AND operation IN ('publish','unpublish')
      AND state IN ('queued','publishing','sync_pending');

ALTER TABLE woocommerce_product_sync_jobs
    DROP CONSTRAINT woocommerce_product_sync_jobs_operation_check,
    ADD CONSTRAINT woocommerce_product_sync_jobs_operation_check
        CHECK (operation IN ('sync','draft','publish','unpublish','inventory_activate'));

-- Only an existing frozen, exact legacy grant can follow a managed withdrawal.
-- Never grant a first publication from a draft or override an explicit permission,
-- an identity check, an account change or a cutover fence.
-- +goose StatementBegin
CREATE FUNCTION managed_publication_cycle(listing uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS (
    SELECT 1 FROM channel_listings l
    JOIN product_variants v ON v.id=l.variant_id
    JOIN channels c ON c.id=l.channel_id
    JOIN onboarding_legacy_write_grants g ON g.listing_id=l.id
    WHERE l.id=listing AND l.external_verified_at IS NOT NULL
      AND ((l.allocation_state='excluded' AND (NOT l.listed OR l.target_quantity=0))
           OR (l.listed AND l.allocation_state='joining'))
      AND (
        (c.code='shopify' AND EXISTS (
            SELECT 1 FROM channel_publication_requests r
            JOIN channel_product_publications p ON p.channel_id=r.channel_id AND p.product_id=r.product_id
            WHERE r.channel_id=l.channel_id AND r.product_id=v.product_id AND p.remote_product_id=l.external_product_id
              AND r.operation='unpublish' AND r.confirmed_at IS NOT NULL AND r.created_at>=g.created_at
              AND r.selected_publication_id=p.remote_publication_id
              AND ((l.listed AND r.state IN ('publishing','sync_pending','queued'))
                OR (r.state='unpublished' AND r.verified_at IS NOT NULL AND r.remote_product_id=l.external_product_id
                    AND (p.publication_state='unpublished' OR (l.listed AND l.allocation_state='joining'))))))
        OR (c.code='woocommerce' AND EXISTS (
            SELECT 1 FROM woocommerce_product_sync_jobs j
            JOIN woocommerce_product_publications p ON p.channel_id=j.channel_id AND p.product_id=j.product_id
            WHERE j.channel_id=l.channel_id AND j.product_id=v.product_id AND p.remote_product_id::text=l.external_product_id
              AND j.operation='unpublish' AND j.actor_user_id IS NOT NULL AND j.created_at>=g.created_at
              AND ((l.listed AND j.state IN ('processing','pending','retrying'))
                OR (j.state='succeeded' AND j.verified_at IS NOT NULL AND j.remote_product_id::text=l.external_product_id
                    AND (p.publication_state='draft' OR (l.listed AND l.allocation_state='joining'))))))
      )
 )
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_variant_write_authority(channel uuid, variant uuid) RETURNS boolean
LANGUAGE plpgsql STABLE AS $$
DECLARE control onboarding_channel_controls; permission onboarding_write_permissions;
BEGIN
 SELECT * INTO control FROM onboarding_channel_controls WHERE channel_id=channel;
 IF NOT FOUND THEN RETURN true; END IF;
 IF NOT EXISTS(SELECT 1 FROM channels c WHERE c.id=channel AND c.shop_id=control.shop_id
    AND c.environment=control.environment AND c.status='connected')
    OR onboarding_current_generation(channel)<control.connection_generation
    OR onboarding_current_account(channel) IS DISTINCT FROM control.account_key THEN RETURN false; END IF;
 SELECT * INTO permission FROM onboarding_write_permissions WHERE channel_id=channel AND variant_id=variant;
 IF FOUND THEN
    RETURN permission.state='ACTIVE' AND permission.connection_generation<=onboarding_current_generation(channel)
      AND permission.identity_approved_at IS NOT NULL AND permission.activation_approval_id IS NOT NULL;
 END IF;
 RETURN EXISTS(SELECT 1 FROM onboarding_legacy_write_grants g JOIN channel_listings l ON l.id=g.listing_id
    WHERE g.channel_id=channel AND g.variant_id=variant AND l.channel_id=channel AND l.variant_id=variant
    AND COALESCE(l.external_product_id,'')=g.external_product_id
    AND COALESCE(l.external_variant_id,'')=g.external_variant_id AND l.external_sku=g.external_sku
    AND ((l.listed AND l.allocation_state IN ('participating','leaving')) OR managed_publication_cycle(l.id)));
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_variant_write_authority(channel uuid, variant uuid) RETURNS boolean
LANGUAGE plpgsql STABLE AS $$
DECLARE control onboarding_channel_controls; permission onboarding_write_permissions;
BEGIN
 SELECT * INTO control FROM onboarding_channel_controls WHERE channel_id=channel;
 IF NOT FOUND THEN RETURN true; END IF;
 IF NOT EXISTS(SELECT 1 FROM channels c WHERE c.id=channel AND c.shop_id=control.shop_id
    AND c.environment=control.environment AND c.status='connected')
    OR onboarding_current_generation(channel)<control.connection_generation
    OR onboarding_current_account(channel) IS DISTINCT FROM control.account_key THEN RETURN false; END IF;
 SELECT * INTO permission FROM onboarding_write_permissions WHERE channel_id=channel AND variant_id=variant;
 IF FOUND THEN
    RETURN permission.state='ACTIVE' AND permission.connection_generation<=onboarding_current_generation(channel)
      AND permission.identity_approved_at IS NOT NULL AND permission.activation_approval_id IS NOT NULL;
 END IF;
 RETURN EXISTS(SELECT 1 FROM onboarding_legacy_write_grants g JOIN channel_listings l ON l.id=g.listing_id
    WHERE g.channel_id=channel AND g.variant_id=variant AND l.channel_id=channel AND l.variant_id=variant
    AND COALESCE(l.external_product_id,'')=g.external_product_id
    AND COALESCE(l.external_variant_id,'')=g.external_variant_id AND l.external_sku=g.external_sku
    AND l.listed AND l.allocation_state IN ('participating','leaving'));
END $$;
-- +goose StatementEnd
DROP FUNCTION managed_publication_cycle(uuid);
-- Refuse a rollback that would require deleting completed cycles or hide jobs.
ALTER TABLE woocommerce_product_sync_jobs
    DROP CONSTRAINT woocommerce_product_sync_jobs_operation_check,
    ADD CONSTRAINT woocommerce_product_sync_jobs_operation_check
        CHECK (operation IN ('sync','draft','publish','inventory_activate'));
DROP INDEX shopify_active_publication_transition;
DROP INDEX channel_publication_requests_operation_version_unique;
CREATE UNIQUE INDEX channel_publication_requests_operation_version_unique
    ON channel_publication_requests(channel_id, product_id, operation, product_version)
    WHERE operation NOT IN ('retry','catalog_sync') AND state <> 'preflight_failed';
