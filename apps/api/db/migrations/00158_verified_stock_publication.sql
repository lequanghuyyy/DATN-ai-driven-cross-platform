-- +goose Up
-- No backfill. A legacy job, a new draft and a catalogue scan must never opt a
-- variant into external inventory writes. Only a verified publish can do that.
CREATE TABLE verified_stock_publications (
    variant_id uuid PRIMARY KEY REFERENCES product_variants(id) ON DELETE CASCADE,
    first_channel_id uuid NOT NULL,
    core_version bigint NOT NULL,
    published_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- The two pre-isolation virtual shops have no claim on a real online budget.
-- Ignore their allocation history only for the first external publication.
-- +goose StatementBegin
CREATE FUNCTION legacy_hm_first_publication(candidate uuid, joining_channel uuid)
RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT NOT EXISTS (SELECT FROM hm_demo_scope)
    AND NOT EXISTS (SELECT FROM verified_stock_publications WHERE variant_id=candidate)
    AND EXISTS (SELECT FROM channel_listings l JOIN channels c ON c.id=l.channel_id
      JOIN product_variants v ON v.id=l.variant_id
      WHERE l.variant_id=candidate AND v.sku LIKE 'HM-%' AND l.listed
        AND c.environment='simulated' AND c.code IN ('hm-demo-a','hm-demo-b'))
    AND NOT EXISTS (SELECT FROM channel_listings l JOIN channels c ON c.id=l.channel_id
      WHERE l.variant_id=candidate AND (l.listed OR l.allocation_state<>'excluded' OR l.pushed_version>0)
        AND NOT (c.environment='simulated' AND c.code IN ('hm-demo-a','hm-demo-b'))
        AND NOT (l.channel_id IS NOT DISTINCT FROM joining_channel AND l.listed AND l.allocation_state='joining'))
    AND NOT EXISTS (SELECT FROM sync_events e WHERE e.variant_id=candidate AND e.operation IN ('listed','delisted'))
    AND NOT EXISTS (SELECT FROM allocation_plans WHERE variant_id=candidate AND status IN ('applying','paused','blocked'))
$$;
-- +goose StatementEnd

ALTER VIEW variant_publication_stock RENAME TO base_variant_publication_stock;
CREATE VIEW variant_publication_stock AS
SELECT variant_id, core_version, pos_revision,
       default_shared OR legacy_hm_first_publication(variant_id,NULL) AS default_shared,
       stock_mode, available_online FROM base_variant_publication_stock;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS(SELECT FROM verified_stock_publications) THEN
        RAISE EXCEPTION 'Verified stock publications exist. Use a forward migration.';
    END IF;
END $$;
-- +goose StatementEnd
DROP VIEW variant_publication_stock;
ALTER VIEW base_variant_publication_stock RENAME TO variant_publication_stock;
DROP FUNCTION legacy_hm_first_publication(uuid,uuid);
DROP TABLE verified_stock_publications;
