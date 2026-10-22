-- +goose Up
-- A publication snapshot may be intentionally skipped when the listing has a newer target.
-- Keep that outcome distinct from an adapter acknowledgement.
ALTER TABLE sync_jobs
    DROP CONSTRAINT sync_jobs_status_check,
    ADD CONSTRAINT sync_jobs_status_check
        CHECK (status IN ('queued','running','succeeded','failed','dead','superseded'));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM sync_jobs WHERE status = 'superseded') THEN
        RAISE EXCEPTION 'Cannot remove superseded job history; delivery outcome would be lost';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE sync_jobs
    DROP CONSTRAINT sync_jobs_status_check,
    ADD CONSTRAINT sync_jobs_status_check
        CHECK (status IN ('queued','running','succeeded','failed','dead'));
