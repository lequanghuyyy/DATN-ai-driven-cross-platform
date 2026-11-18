-- Shopify lifecycle actions are explicit, durable, and independent of stock delivery.
-- +goose Up
ALTER TABLE channel_product_publications
    ADD COLUMN remote_publication_id text,
    ADD CONSTRAINT channel_product_publications_shopify_publication_gid_check CHECK (
        remote_publication_id IS NULL OR remote_publication_id ~ '^gid://shopify/Publication/[1-9][0-9]*$'
    );

ALTER TABLE channel_publication_requests
    ADD COLUMN selected_publication_id text,
    ADD COLUMN confirmed_at timestamptz,
    DROP CONSTRAINT channel_publication_requests_operation_check,
    ADD CONSTRAINT channel_publication_requests_operation_check CHECK (
        operation IN ('draft','publish','unpublish','catalog_sync','price_sync','inventory_sync','inventory_activate','retry')
    ),
    ADD CONSTRAINT channel_publication_requests_selected_publication_gid_check CHECK (
        selected_publication_id IS NULL OR selected_publication_id ~ '^gid://shopify/Publication/[1-9][0-9]*$'
    ),
    ADD CONSTRAINT channel_publication_requests_confirmation_check CHECK (
        (operation IN ('publish','unpublish','inventory_activate') AND confirmed_at IS NOT NULL)
        OR (operation NOT IN ('publish','unpublish','inventory_activate') AND confirmed_at IS NULL)
    );

ALTER TABLE channel_publication_attempts
    DROP CONSTRAINT channel_publication_attempts_operation_check,
    ADD CONSTRAINT channel_publication_attempts_operation_check CHECK (
        operation IN ('draft','publish','unpublish','catalog_sync','price_sync','inventory_sync','inventory_activate','retry')
    );

ALTER TABLE channel_publication_evidence
    DROP CONSTRAINT channel_publication_evidence_evidence_type_check,
    ADD CONSTRAINT channel_publication_evidence_evidence_type_check CHECK (
        evidence_type IN ('preflight','remote_readback','mapping','catalog_sync','inventory_sync','inventory_activation','refusal')
    );

-- +goose Down
-- Retain the audit log; only downgrade an unused lifecycle extension.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channel_publication_requests WHERE operation='inventory_activate'
        OR selected_publication_id IS NOT NULL OR confirmed_at IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot downgrade while Shopify lifecycle requests exist';
    END IF;
    IF EXISTS (SELECT 1 FROM channel_product_publications WHERE remote_publication_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot downgrade while Shopify publication mappings exist';
    END IF;
    IF EXISTS (SELECT 1 FROM channel_publication_evidence WHERE evidence_type='inventory_activation') THEN
        RAISE EXCEPTION 'Cannot downgrade while Shopify inventory activation evidence exists';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE channel_publication_evidence
    DROP CONSTRAINT channel_publication_evidence_evidence_type_check,
    ADD CONSTRAINT channel_publication_evidence_evidence_type_check CHECK (
        evidence_type IN ('preflight','remote_readback','mapping','catalog_sync','inventory_sync','refusal')
    );
ALTER TABLE channel_publication_attempts
    DROP CONSTRAINT channel_publication_attempts_operation_check,
    ADD CONSTRAINT channel_publication_attempts_operation_check CHECK (
        operation IN ('draft','publish','unpublish','catalog_sync','price_sync','inventory_sync','retry')
    );
ALTER TABLE channel_publication_requests
    DROP CONSTRAINT channel_publication_requests_confirmation_check,
    DROP CONSTRAINT channel_publication_requests_selected_publication_gid_check,
    DROP CONSTRAINT channel_publication_requests_operation_check,
    ADD CONSTRAINT channel_publication_requests_operation_check CHECK (
        operation IN ('draft','publish','unpublish','catalog_sync','price_sync','inventory_sync','retry')
    ),
    DROP COLUMN confirmed_at,
    DROP COLUMN selected_publication_id;
ALTER TABLE channel_product_publications
    DROP CONSTRAINT channel_product_publications_shopify_publication_gid_check,
    DROP COLUMN remote_publication_id;
