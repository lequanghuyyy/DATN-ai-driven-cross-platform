-- +goose Up
-- A third kind of suggestion: filling in the missing fields (category, descriptions, attributes) of a product the
-- seller has already started typing, as opposed to drafting a whole product from a note.
ALTER TABLE ai_llm_requests DROP CONSTRAINT ai_llm_requests_kind_check;
ALTER TABLE ai_llm_requests ADD CONSTRAINT ai_llm_requests_kind_check CHECK (kind IN ('product', 'variants', 'content', 'test'));

-- +goose Down
DELETE FROM ai_llm_requests WHERE kind = 'content';
ALTER TABLE ai_llm_requests DROP CONSTRAINT ai_llm_requests_kind_check;
ALTER TABLE ai_llm_requests ADD CONSTRAINT ai_llm_requests_kind_check CHECK (kind IN ('product', 'variants', 'test'));
