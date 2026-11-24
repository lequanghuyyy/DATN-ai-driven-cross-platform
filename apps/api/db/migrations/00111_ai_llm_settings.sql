-- +goose Up
-- The language-model connection used to draft product and variant suggestions (a "Gợi ý bằng AI" button on the
-- product forms). One row only: an administrator chooses the provider, endpoint, model and API key in Settings.
-- The key is stored encrypted (AES-GCM, key from the server environment) and is never sent back to a browser;
-- only its last characters are kept in clear so the screen can show which key is saved.
-- A suggestion is text for a human to review and edit. Nothing here creates a product or touches stock.
CREATE TABLE ai_llm_settings (
    id smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled boolean NOT NULL DEFAULT false,
    provider varchar(24) NOT NULL DEFAULT 'openai_compatible' CHECK (provider IN ('openai_compatible', 'anthropic')),
    base_url varchar(300) NOT NULL DEFAULT '',
    model varchar(120) NOT NULL DEFAULT '',
    api_key_ciphertext bytea,
    api_key_hint varchar(8) NOT NULL DEFAULT '',
    updated_by uuid REFERENCES users(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- What was asked of the model and how it went. The seller's note is a few hundred characters at most, so its
-- length is kept rather than its text; the answer is not kept at all (the seller either uses it or not).
CREATE TABLE ai_llm_requests (
    id bigserial PRIMARY KEY,
    kind varchar(24) NOT NULL CHECK (kind IN ('product', 'variants', 'test')),
    requested_by uuid REFERENCES users(id) ON DELETE SET NULL,
    provider varchar(24) NOT NULL,
    model varchar(120) NOT NULL,
    status varchar(16) NOT NULL CHECK (status IN ('ok', 'rejected', 'failed')),
    error_code varchar(40) NOT NULL DEFAULT '',
    input_chars integer NOT NULL CHECK (input_chars >= 0),
    latency_ms integer NOT NULL CHECK (latency_ms >= 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ai_llm_requests_created ON ai_llm_requests(created_at DESC);

-- +goose Down
DROP TABLE ai_llm_requests;
DROP TABLE ai_llm_settings;
