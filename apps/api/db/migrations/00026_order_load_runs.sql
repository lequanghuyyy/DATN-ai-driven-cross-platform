-- +goose Up
-- Load runs are an audit ledger for the development-only order workload worker. The payloads are
-- canonical simulator input, not credentials or marketplace responses.
CREATE TABLE order_load_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    mode varchar(16) NOT NULL CHECK (mode IN ('normal','burst')),
    seed bigint NOT NULL,
    generator_version varchar(32) NOT NULL,
    config jsonb NOT NULL CHECK (jsonb_typeof(config) = 'object'),
    config_hash char(64) NOT NULL CHECK (config_hash ~ '^[0-9a-f]{64}$'),
    input_hash char(64) NOT NULL CHECK (input_hash ~ '^[0-9a-f]{64}$'),
    status varchar(16) NOT NULL CHECK (status IN ('pending','running','stopping','completed','failed','cancelled')),
    planned_events integer NOT NULL CHECK (planned_events >= 0),
    sent_events integer NOT NULL DEFAULT 0 CHECK (sent_events >= 0),
    processed_events integer NOT NULL DEFAULT 0 CHECK (processed_events >= 0),
    quarantined_events integer NOT NULL DEFAULT 0 CHECK (quarantined_events >= 0),
    failed_events integer NOT NULL DEFAULT 0 CHECK (failed_events >= 0),
    cancelled_events integer NOT NULL DEFAULT 0 CHECK (cancelled_events >= 0),
    error_message text,
    simulator_only boolean NOT NULL DEFAULT true CHECK (simulator_only),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    completed_at timestamptz,
    CONSTRAINT order_load_runs_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT
);

CREATE INDEX order_load_runs_created_at ON order_load_runs(created_at DESC);
CREATE INDEX order_load_runs_status ON order_load_runs(status, created_at DESC);

CREATE TABLE order_load_events (
    run_id uuid NOT NULL REFERENCES order_load_runs(id) ON DELETE CASCADE,
    sequence integer NOT NULL CHECK (sequence >= 0),
    event_id varchar(128) NOT NULL,
    external_order_id varchar(128) NOT NULL,
    scheduled_offset_ms bigint NOT NULL CHECK (scheduled_offset_ms >= 0),
    event_timestamp timestamptz NOT NULL,
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    processing_status varchar(16) NOT NULL DEFAULT 'pending'
        CHECK (processing_status IN ('pending','processed','quarantined','failed','cancelled')),
    sent_at timestamptz,
    received_at timestamptz,
    http_status smallint,
    latency_ms bigint CHECK (latency_ms IS NULL OR latency_ms >= 0),
    event_record_id uuid,
    order_id uuid,
    error_code varchar(128),
    PRIMARY KEY (run_id, sequence),
    UNIQUE (run_id, event_id)
);

CREATE INDEX order_load_events_run_status ON order_load_events(run_id, processing_status, sequence);

-- +goose Down
DROP TABLE order_load_events;
DROP TABLE order_load_runs;
