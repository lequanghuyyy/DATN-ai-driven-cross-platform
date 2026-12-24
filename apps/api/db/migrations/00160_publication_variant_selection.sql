-- +goose Up
-- Absence keeps the existing full-catalogue behaviour. A selection applies
-- to the entire life of the channel product, including retries and resyncs.
CREATE TABLE publication_variant_selections (
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    variant_ids uuid[] NOT NULL CHECK (cardinality(variant_ids) BETWEEN 1 AND 100),
    actor_user_id uuid NOT NULL REFERENCES users(id),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (product_id,channel_id)
);

-- +goose StatementBegin
CREATE FUNCTION publication_selected(ch uuid, prod uuid, variant uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT NOT EXISTS (SELECT FROM publication_variant_selections s
     WHERE s.product_id=prod AND s.channel_id=ch AND NOT (variant=ANY(s.variant_ids)))
$$;
-- +goose StatementEnd

-- Use the same first-publication decision in the product editor and under
-- the POS lock. Legacy H&M simulators have no claim on the online budget.
-- +goose StatementBegin
CREATE FUNCTION can_reserve_before_publication(candidate uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM variant_publication_stock WHERE variant_id=candidate AND default_shared)
    AND NOT EXISTS(SELECT FROM channel_listings l JOIN channels c ON c.id=l.channel_id
        WHERE l.variant_id=candidate AND (l.listed OR l.allocation_state<>'excluded' OR l.reported_quantity>0)
        AND NOT (c.environment='simulated' AND c.code IN ('hm-demo-a','hm-demo-b')
            AND legacy_hm_first_publication(candidate,NULL)))
    AND NOT EXISTS(SELECT FROM allocation_plans WHERE variant_id=candidate AND status IN ('applying','blocked','paused'))
    AND NOT EXISTS(SELECT FROM variant_allocation_state WHERE variant_id=candidate AND held_online>0)
$$;
-- +goose StatementEnd

-- Keep the original gate for every unscoped product. A scoped product must
-- have authority for every selected SKU and cannot hide a competing mapping.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_product_write_allowed(channel uuid, product uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN NOT EXISTS(SELECT FROM publication_variant_selections WHERE channel_id=channel AND product_id=product)
 THEN (SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM onboarding_channel_controls WHERE channel_id=channel) THEN true
 ELSE EXISTS(SELECT 1 FROM product_variants WHERE product_id=product)
   AND NOT EXISTS(SELECT 1 FROM product_variants v WHERE v.product_id=product
                  AND NOT onboarding_variant_write_allowed(channel,v.id)) END)
 ELSE EXISTS(
    SELECT FROM publication_variant_selections s
    WHERE s.channel_id=channel AND s.product_id=product
      AND cardinality(s.variant_ids)=(SELECT count(*) FROM product_variants v
          WHERE v.product_id=product AND v.id=ANY(s.variant_ids) AND onboarding_variant_write_allowed(channel,v.id))
      AND NOT EXISTS(SELECT FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
          WHERE l.channel_id=channel AND v.product_id=product AND NOT (v.id=ANY(s.variant_ids)))
 ) END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM publication_variant_selections) THEN
    RAISE EXCEPTION 'Cannot discard channel SKU selections. Use a forward migration.';
 END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_product_write_allowed(channel uuid, product uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM onboarding_channel_controls WHERE channel_id=channel) THEN true
 ELSE EXISTS(SELECT 1 FROM product_variants WHERE product_id=product)
   AND NOT EXISTS(SELECT 1 FROM product_variants v WHERE v.product_id=product
                  AND NOT onboarding_variant_write_allowed(channel,v.id)) END
$$;
-- +goose StatementEnd
DROP FUNCTION can_reserve_before_publication(uuid);
DROP FUNCTION publication_selected(uuid,uuid,uuid);
DROP TABLE publication_variant_selections;
