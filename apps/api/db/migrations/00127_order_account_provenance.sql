-- +goose Up
-- Account identity is recorded at Core INSERT, never inferred for older orders.
CREATE TABLE order_account_evidence (
    core_order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE RESTRICT,
    shop_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    external_order_id text NOT NULL,
    platform text NOT NULL,
    environment text NOT NULL,
    account_key text NOT NULL,
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    origin text NOT NULL DEFAULT 'CORE_CREATION' CHECK(origin='CORE_CREATION'),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY(channel_id,shop_id) REFERENCES channels(id,shop_id)
);
-- +goose StatementBegin
CREATE FUNCTION record_order_account_at_creation() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE p text; env text; channel_state text; account text; gen bigint;
BEGIN
    IF NEW.shop_id IS NULL OR NEW.channel_id IS NULL OR NEW.external_id IS NULL THEN RETURN NEW; END IF;
    SELECT code,environment,status INTO p,env,channel_state FROM channels
    WHERE id=NEW.channel_id AND shop_id=NEW.shop_id;
    IF channel_state NOT IN ('connected','syncing') THEN RETURN NEW; END IF;
    -- An unavailable source leaves no proof. It must not be guessed later.
    BEGIN
        CASE p
        WHEN 'shopify' THEN SELECT shop_gid,generation INTO account,gen FROM shopify_connections
            WHERE channel_id=NEW.channel_id AND shop_id=NEW.shop_id AND uninstalled_at IS NULL FOR SHARE NOWAIT;
        WHEN 'woocommerce' THEN SELECT store_origin,generation INTO account,gen FROM woocommerce_connections
            WHERE channel_id=NEW.channel_id AND shop_id=NEW.shop_id AND connection_status='connected' FOR SHARE NOWAIT;
        WHEN 'lazada' THEN SELECT seller_id||'|'||country,generation INTO account,gen FROM lazada_connections
            WHERE channel_id=NEW.channel_id AND shop_id=NEW.shop_id AND status='connected' FOR SHARE NOWAIT;
        WHEN 'tiki' THEN SELECT seller_id,generation INTO account,gen FROM tiki_connections
            WHERE channel_id=NEW.channel_id AND shop_id=NEW.shop_id AND status='connected' FOR SHARE NOWAIT;
        ELSE RETURN NEW;
        END CASE;
    EXCEPTION WHEN lock_not_available THEN RETURN NEW;
    END;
    IF account IS NOT NULL AND gen IS NOT NULL THEN
        INSERT INTO order_account_evidence(core_order_id,shop_id,channel_id,external_order_id,platform,environment,account_key,connection_generation)
        VALUES(NEW.id,NEW.shop_id,NEW.channel_id,NEW.external_id,p,env,account,gen);
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER order_account_creation AFTER INSERT ON orders FOR EACH ROW EXECUTE FUNCTION record_order_account_at_creation();
-- +goose StatementBegin
CREATE FUNCTION immutable_order_account_evidence() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Order account creation evidence is immutable'; END $$;
-- +goose StatementEnd
CREATE TRIGGER order_account_evidence_immutable BEFORE UPDATE OR DELETE ON order_account_evidence
FOR EACH ROW EXECUTE FUNCTION immutable_order_account_evidence();

CREATE TABLE external_order_core_link_reviews (
    registry_id uuid NOT NULL REFERENCES external_order_registry(id),
    prior_core_order_id uuid NOT NULL REFERENCES orders(id),
    reason text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(registry_id,prior_core_order_id)
);
-- Existing v1.0.0 links were made without creation-time evidence. Preserve their
-- lineage for review and disarm them; do not alter Core orders or obligations.
INSERT INTO external_order_core_link_reviews(registry_id,prior_core_order_id,reason)
SELECT id,core_order_id,'CORE_ACCOUNT_UNVERIFIED' FROM external_order_registry WHERE core_order_id IS NOT NULL;
UPDATE external_order_registry SET core_order_id=NULL,disposition='RECONCILE',safe_reason='CORE_ACCOUNT_UNVERIFIED'
WHERE core_order_id IS NOT NULL;

ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_reason_code_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_reason_code_check CHECK(reason_code IS NULL OR reason_code IN (
 'mapping_missing','channel_unavailable','channel_ownership','cancellation_before_creation','cancellation_state_conflict','external_order_conflict','cancellation_replay','order_update_before_creation','order_progress_conflict',
 'LINES_UNVERIFIED','MIXED_SCOPE_ORDER','UNADOPTED_SCOPE','STALE_OBSERVATION','DELIVERY_CONFLICT','AMBIGUOUS_REVISION','UNRESOLVED_CONFLICT','LINE_REVISION_CONFLICT','CORE_ACCOUNT_UNVERIFIED','CORE_ACCOUNT_MISMATCH'
));

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS(SELECT 1 FROM order_account_evidence) OR EXISTS(SELECT 1 FROM external_order_core_link_reviews) THEN
        RAISE EXCEPTION 'Account provenance or review history exists; use a forward migration';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER order_account_creation ON orders;
DROP FUNCTION record_order_account_at_creation();
DROP TABLE external_order_core_link_reviews,order_account_evidence;
DROP FUNCTION immutable_order_account_evidence();
ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_reason_code_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_reason_code_check CHECK(reason_code IS NULL OR reason_code IN (
 'mapping_missing','channel_unavailable','channel_ownership','cancellation_before_creation','cancellation_state_conflict','external_order_conflict','cancellation_replay','order_update_before_creation','order_progress_conflict',
 'LINES_UNVERIFIED','MIXED_SCOPE_ORDER','UNADOPTED_SCOPE','STALE_OBSERVATION','DELIVERY_CONFLICT','AMBIGUOUS_REVISION','UNRESOLVED_CONFLICT','LINE_REVISION_CONFLICT'
));
