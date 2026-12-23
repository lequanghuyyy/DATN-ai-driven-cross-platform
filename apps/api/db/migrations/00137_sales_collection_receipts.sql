-- +goose Up
CREATE TABLE sales_collection_receipts (
 evidence_digest text PRIMARY KEY CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),
 actor_id uuid NOT NULL REFERENCES users(id),
 shop_id uuid NOT NULL REFERENCES shops(id),
 channel_id uuid NOT NULL REFERENCES channels(id),
 mapping_key uuid NOT NULL REFERENCES sales_mapping_versions(id),
 order_read_digest text NOT NULL,
 inventory_read_digest text NOT NULL,
 receipt jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER sales_collection_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON sales_collection_receipts FOR EACH STATEMENT EXECUTE FUNCTION sales_append_only();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM sales_collection_receipts) THEN RAISE EXCEPTION 'Collection receipts exist; use forward migration'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE sales_collection_receipts;
