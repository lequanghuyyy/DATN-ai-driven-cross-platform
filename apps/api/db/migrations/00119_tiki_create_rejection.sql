-- +goose Up
-- A definite API refusal did not create a request. Preserve its send timestamp and evidence,
-- but permit a corrected, explicitly submitted create. Ambiguous outcomes remain fenced.
DROP INDEX tiki_one_create_per_product;
CREATE UNIQUE INDEX tiki_one_create_per_product ON tiki_publication_deliveries(channel_id,product_id)
    WHERE payload->>'operation'='draft'
      AND (sent_at IS NOT NULL OR state NOT IN ('failed','superseded'))
      AND NOT (state='failed' AND COALESCE(payload->>'create_outcome','')='rejected');

-- +goose Down
DROP INDEX tiki_one_create_per_product;
CREATE UNIQUE INDEX tiki_one_create_per_product ON tiki_publication_deliveries(channel_id,product_id)
    WHERE payload->>'operation'='draft' AND (sent_at IS NOT NULL OR state NOT IN ('failed','superseded'));
