-- +goose Up
-- Strengthen the unreleased session fence without rewriting migration 00124.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_fence_connection() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE keys text[];
BEGIN
    IF TG_TABLE_NAME='shopify_connections' THEN
        keys := ARRAY['shop_id','channel_id','shop_domain','shop_gid','api_version','uninstalled_at'];
    ELSIF TG_TABLE_NAME='woocommerce_connections' THEN
        keys := ARRAY['shop_id','channel_id','store_origin','site_url','home_url','connection_status'];
    ELSE
        keys := ARRAY['shop_id','channel_id','seller_id','country','status','access_token_ciphertext','refresh_token_ciphertext'];
    END IF;
    IF NEW.generation <> OLD.generation OR EXISTS (
        SELECT 1 FROM unnest(keys) k WHERE to_jsonb(NEW)->k IS DISTINCT FROM to_jsonb(OLD)->k
    ) THEN
        NEW.generation := OLD.generation+1;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
-- A pre-fix uninstall/reconnect can already have cleared the uninstall marker.
-- Invalidate every previously captured Shopify epoch once at this upgrade.
UPDATE shopify_connections SET generation=generation+1;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS(SELECT 1 FROM onboarding_scopes WHERE platform='shopify') THEN
        RAISE EXCEPTION 'Shopify onboarding history exists; use a forward migration';
    END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_fence_connection() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE keys text[];
BEGIN
    IF TG_TABLE_NAME='shopify_connections' THEN
        keys := ARRAY['shop_id','channel_id','shop_domain','shop_gid','api_version'];
    ELSIF TG_TABLE_NAME='woocommerce_connections' THEN
        keys := ARRAY['shop_id','channel_id','store_origin','site_url','home_url','connection_status'];
    ELSE
        keys := ARRAY['shop_id','channel_id','seller_id','country','status','access_token_ciphertext','refresh_token_ciphertext'];
    END IF;
    IF NEW.generation <> OLD.generation OR EXISTS (
        SELECT 1 FROM unnest(keys) k WHERE to_jsonb(NEW)->k IS DISTINCT FROM to_jsonb(OLD)->k
    ) THEN
        NEW.generation := OLD.generation+1;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
