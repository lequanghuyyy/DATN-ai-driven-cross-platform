-- Tracking details are optional when handing an order to Shopify.
-- +goose Up
ALTER TABLE shopify_fulfillment_records
    ALTER COLUMN tracking_company DROP NOT NULL,
    ALTER COLUMN tracking_number DROP NOT NULL;

ALTER TABLE shopify_fulfillment_records
    DROP CONSTRAINT shopify_fulfillment_records_tracking_company_check,
    DROP CONSTRAINT shopify_fulfillment_records_tracking_number_check,
    ADD CONSTRAINT shopify_fulfillment_tracking_company_check
        CHECK (tracking_company IS NULL OR length(btrim(tracking_company)) BETWEEN 1 AND 128),
    ADD CONSTRAINT shopify_fulfillment_tracking_number_check
        CHECK (tracking_number IS NULL OR length(btrim(tracking_number)) BETWEEN 1 AND 128);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM shopify_fulfillment_records WHERE tracking_company IS NULL OR tracking_number IS NULL) THEN
        RAISE EXCEPTION 'Cannot restore required Shopify tracking details while optional-tracking records exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE shopify_fulfillment_records
    DROP CONSTRAINT shopify_fulfillment_tracking_company_check,
    DROP CONSTRAINT shopify_fulfillment_tracking_number_check,
    ALTER COLUMN tracking_company SET NOT NULL,
    ALTER COLUMN tracking_number SET NOT NULL,
    ADD CONSTRAINT shopify_fulfillment_records_tracking_company_check
        CHECK (length(btrim(tracking_company)) BETWEEN 1 AND 128),
    ADD CONSTRAINT shopify_fulfillment_records_tracking_number_check
        CHECK (length(btrim(tracking_number)) BETWEEN 1 AND 128);
