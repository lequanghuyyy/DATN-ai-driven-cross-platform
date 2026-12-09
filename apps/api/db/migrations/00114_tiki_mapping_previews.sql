-- +goose Up
ALTER TABLE tiki_connections ADD COLUMN generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0);

-- Reconnect is an explicit fence, even when the seller and credentials have not changed.
-- +goose StatementBegin
CREATE FUNCTION tiki_fence_connection() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.generation <> OLD.generation OR
       ROW(NEW.status,NEW.credential_fingerprint,NEW.seller_id)
       IS DISTINCT FROM ROW(OLD.status,OLD.credential_fingerprint,OLD.seller_id) THEN
        NEW.generation := OLD.generation + 1;
        NEW.products_read_verified_at := NULL;
        INSERT INTO tiki_mapping_issues(channel_id,remote_product_id,tiki_sku,seller_sku,core_variant_id,reason,recovery)
        SELECT l.channel_id,COALESCE(l.external_product_id,l.id::text),COALESCE(m.tiki_sku,''),l.external_sku,l.variant_id::text,
            'verification_lost','Connection generation changed. Reconnect if needed, then run a fresh preview and confirm.'
        FROM channel_listings l LEFT JOIN tiki_listing_metadata m ON m.listing_id=l.id
        WHERE l.channel_id=OLD.channel_id
        ON CONFLICT(channel_id,remote_product_id) DO UPDATE SET reason=excluded.reason,recovery=excluded.recovery,
            last_seen_at=clock_timestamp(),resolved_at=NULL;
        UPDATE channel_listings SET external_verified_at=NULL,listed=false,
            pushed_on_hand=NULL,reported_on_hand=NULL,pushed_quantity=NULL,reported_quantity=NULL,
            target_quantity=NULL,target_at=NULL,updated_at=clock_timestamp()
        WHERE channel_id=OLD.channel_id;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER tiki_connection_generation BEFORE UPDATE ON tiki_connections
    FOR EACH ROW EXECUTE FUNCTION tiki_fence_connection();

CREATE TABLE tiki_mapping_previews (
    fingerprint text PRIMARY KEY CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    channel_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    generation bigint NOT NULL,
    credential_fingerprint text NOT NULL,
    state_hash text NOT NULL,
    remote_hash text NOT NULL,
    snapshot_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > snapshot_at),
    report jsonb NOT NULL,
    result jsonb,
    confirmed_at timestamptz,
    FOREIGN KEY (channel_id,shop_id) REFERENCES tiki_connections(channel_id,shop_id) ON DELETE RESTRICT,
    CHECK ((confirmed_at IS NULL) = (result IS NULL))
);
CREATE INDEX tiki_mapping_previews_channel ON tiki_mapping_previews(channel_id,snapshot_at DESC);

CREATE TABLE tiki_mapping_issues (
    channel_id uuid NOT NULL REFERENCES tiki_connections(channel_id) ON DELETE RESTRICT,
    remote_product_id text NOT NULL,
    tiki_sku text NOT NULL,
    seller_sku text NOT NULL,
    core_variant_id text NOT NULL DEFAULT '',
    reason text NOT NULL,
    recovery text NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    resolved_at timestamptz,
    PRIMARY KEY (channel_id,remote_product_id)
);
CREATE INDEX tiki_mapping_issues_open ON tiki_mapping_issues(channel_id,last_seen_at DESC,remote_product_id DESC) WHERE resolved_at IS NULL;
ALTER TABLE tiki_audit DROP CONSTRAINT tiki_audit_action_check;
ALTER TABLE tiki_audit ADD CONSTRAINT tiki_audit_action_check CHECK
    (action IN ('connect','verify','verify_failed','disconnect','mapping_import','mapping_preview'));
ALTER TABLE tiki_audit ADD COLUMN details jsonb NOT NULL DEFAULT '{}'::jsonb;
-- Earlier verification had no generation fence; require fresh identity evidence once.
UPDATE tiki_connections SET generation=generation+1;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM tiki_mapping_previews) OR EXISTS (SELECT 1 FROM tiki_mapping_issues) THEN
        RAISE EXCEPTION 'Cannot downgrade after Tiki mapping evidence has been recorded';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE tiki_audit DROP CONSTRAINT tiki_audit_action_check;
ALTER TABLE tiki_audit ADD CONSTRAINT tiki_audit_action_check CHECK
    (action IN ('connect','verify','verify_failed','disconnect','mapping_import'));
ALTER TABLE tiki_audit DROP COLUMN details;
DROP TABLE tiki_mapping_issues;
DROP TABLE tiki_mapping_previews;
DROP TRIGGER tiki_connection_generation ON tiki_connections;
DROP FUNCTION tiki_fence_connection();
ALTER TABLE tiki_connections DROP COLUMN generation;
