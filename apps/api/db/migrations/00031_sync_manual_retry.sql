-- Manual retries are delivery requests against an existing outbox event. Keep each request
-- and each adapter attempt so a successful later delivery never erases the earlier failure.
-- +goose Up
ALTER TABLE sync_events
    ADD COLUMN retry_attempts integer NOT NULL DEFAULT 0 CHECK (retry_attempts >= 0),
    ADD COLUMN manual_retry_request_id uuid;

ALTER TABLE sync_jobs
    ADD COLUMN retry_attempts integer NOT NULL DEFAULT 0 CHECK (retry_attempts >= 0);

CREATE TABLE sync_manual_retry_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id uuid NOT NULL REFERENCES sync_events(event_id) ON DELETE RESTRICT,
    idempotency_key varchar(128) NOT NULL,
    requested_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    reason text NOT NULL CHECK (length(trim(reason)) BETWEEN 1 AND 500),
    correlation_id varchar(128) NOT NULL,
    previous_state varchar(16) NOT NULL CHECK (previous_state IN ('failed','dead')),
    previous_attempts integer NOT NULL DEFAULT 0 CHECK (previous_attempts >= 0),
    previous_error text,
    status varchar(16) NOT NULL CHECK (status IN ('queued','running','recovered','failed','dead')),
    result text,
    requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    CONSTRAINT sync_manual_retry_idempotency_unique UNIQUE (event_id, idempotency_key),
    CONSTRAINT sync_manual_retry_finish_check CHECK ((status IN ('recovered','failed','dead')) = (finished_at IS NOT NULL))
);
CREATE INDEX sync_manual_retry_event_recent ON sync_manual_retry_requests(event_id, requested_at DESC);
ALTER TABLE sync_events ADD CONSTRAINT sync_events_manual_retry_request_fk
    FOREIGN KEY (manual_retry_request_id) REFERENCES sync_manual_retry_requests(id) ON DELETE RESTRICT;

CREATE TABLE sync_job_attempts (
    id bigserial PRIMARY KEY,
    job_id uuid NOT NULL REFERENCES sync_jobs(id) ON DELETE RESTRICT,
    attempt_no integer NOT NULL CHECK (attempt_no > 0),
    manual_retry_request_id uuid REFERENCES sync_manual_retry_requests(id) ON DELETE RESTRICT,
    status varchar(16) NOT NULL CHECK (status IN ('running','succeeded','failed','dead','superseded')),
    error text,
    correlation_id varchar(128),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    CONSTRAINT sync_job_attempt_no_unique UNIQUE (job_id, attempt_no),
    CONSTRAINT sync_job_attempt_finish_check CHECK ((status = 'running') = (finished_at IS NULL))
);
CREATE INDEX sync_job_attempts_recent ON sync_job_attempts(job_id, attempt_no DESC);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM sync_manual_retry_requests) OR EXISTS (SELECT 1 FROM sync_job_attempts) THEN
        RAISE EXCEPTION 'Cannot remove sync retry audit history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE sync_job_attempts;
ALTER TABLE sync_events DROP CONSTRAINT sync_events_manual_retry_request_fk;
DROP TABLE sync_manual_retry_requests;
ALTER TABLE sync_events DROP COLUMN manual_retry_request_id, DROP COLUMN retry_attempts;
ALTER TABLE sync_jobs DROP COLUMN retry_attempts;
