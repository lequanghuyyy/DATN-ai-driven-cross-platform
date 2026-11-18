-- +goose Up
-- Every forecast call is recorded: which provider answered, what the guard let through, and what it
-- refused. The AI module only ever reads stock; these tables are the only thing it writes, and they
-- never reference inventory_balances.
CREATE TABLE ai_forecast_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    feature varchar(32) NOT NULL CHECK (feature ~ '^[a-z_]{1,32}$'),
    provider varchar(64) NOT NULL DEFAULT '',
    model varchar(128) NOT NULL DEFAULT '',
    model_version varchar(128) NOT NULL DEFAULT '',
    status varchar(16) NOT NULL CHECK (status IN ('ok','failed')),
    error_code varchar(64),
    horizon_days integer NOT NULL CHECK (horizon_days BETWEEN 1 AND 90),
    as_of date NOT NULL,
    history_days integer NOT NULL CHECK (history_days >= 0),
    requested_series integer NOT NULL CHECK (requested_series >= 0),
    accepted integer NOT NULL CHECK (accepted >= 0),
    rejected integer NOT NULL CHECK (rejected >= 0),
    omitted integer NOT NULL CHECK (omitted >= 0),
    -- Set when the primary provider failed and a fallback answered; names the primary.
    fallback_from varchar(64),
    simulated_training_data boolean NOT NULL DEFAULT false,
    duration_ms integer NOT NULL CHECK (duration_ms >= 0),
    rejected_detail jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(rejected_detail) = 'array'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ai_forecast_runs_created ON ai_forecast_runs(created_at DESC);

CREATE TABLE ai_forecast_items (
    run_id uuid NOT NULL REFERENCES ai_forecast_runs(id) ON DELETE CASCADE,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT,
    sku varchar(64) NOT NULL,
    method varchar(32) NOT NULL,
    horizon_days integer NOT NULL CHECK (horizon_days BETWEEN 1 AND 90),
    expected_units double precision NOT NULL CHECK (expected_units >= 0),
    lower_units double precision NOT NULL CHECK (lower_units >= 0),
    upper_units double precision NOT NULL CHECK (upper_units >= 0),
    q95_units double precision NOT NULL CHECK (q95_units >= 0),
    PRIMARY KEY (run_id, variant_id),
    CHECK (lower_units <= expected_units AND expected_units <= upper_units AND upper_units <= q95_units)
);
CREATE INDEX ai_forecast_items_variant ON ai_forecast_items(variant_id);

-- +goose Down
DROP TABLE ai_forecast_items;
DROP TABLE ai_forecast_runs;
