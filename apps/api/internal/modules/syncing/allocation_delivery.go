package syncing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// A channel that stays down is read again every few seconds. One failed attempt a minute is enough for the
// monitor, which scores minutes, and keeps the log small during a long outage.
const allocationReadFailureGap = time.Minute

type allocationLogDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// recordAllocationDelivery writes one attempt of an allocation step into the delivery log (sync_jobs and
// sync_job_attempts). Listings that follow an allocation plan are written by the orchestrator, not by the
// dispatcher, so without this the Sync Center and the delivery monitor see no traffic for them.
//
// Latency runs from the Core change the plan answers. A plan started by a person or by the morning advice
// answers no Core change, so it is measured from the moment the plan started and carries no event.
//
// A failed attempt leaves the job "superseded", not "failed": the plan owns the retry, and a "failed" job
// would offer the seller a second retry of the same write. The attempt itself is still recorded as failed.
func recordAllocationDelivery(ctx context.Context, db allocationLogDB, planID, channelID, stepID string, cause error, gap time.Duration) error {
	status, attempt, message := "succeeded", "succeeded", ""
	if cause != nil {
		status, attempt, message = "superseded", "failed", truncate(cause.Error(), 500)
	}
	_, err := db.Exec(ctx, `WITH plan AS (
		SELECT id,plan_kind,variant_id,core_version,COALESCE(started_at,created_at) AS started_at FROM allocation_plans WHERE id=$1::uuid
	), event AS (
		SELECT e.event_id,e.occurred_at FROM sync_events e JOIN plan p ON p.variant_id=e.variant_id AND p.core_version=e.version
		WHERE p.plan_kind IN ('core_sync','core_reallocation') AND e.target_listing_id IS NULL AND e.membership_revision IS NULL
		ORDER BY e.id DESC LIMIT 1
	), known AS (
		SELECT j.id FROM sync_jobs j WHERE j.id=$3::uuid
			OR (j.channel_id=$2::uuid AND j.event_id=(SELECT event_id FROM event))
		ORDER BY (j.id=$3::uuid) DESC LIMIT 1
	), job AS (
		INSERT INTO sync_jobs(id,channel_id,event_id,kind,status,attempts,last_error,latency_ms,queued_at,started_at,finished_at)
		SELECT COALESCE((SELECT id FROM known),$3::uuid),$2::uuid,(SELECT event_id FROM event),'push_event',$4::text,1,NULLIF($6::text,''),
			CASE WHEN $4::text='succeeded' THEN GREATEST(0,EXTRACT(EPOCH FROM clock_timestamp()-COALESCE((SELECT occurred_at FROM event),p.started_at))*1000)::bigint END,
			COALESCE((SELECT occurred_at FROM event),p.started_at),clock_timestamp(),clock_timestamp()
		FROM plan p
		WHERE $7::bigint=0 OR NOT EXISTS (SELECT 1 FROM sync_job_attempts a WHERE a.job_id=(SELECT id FROM known)
			AND a.finished_at>clock_timestamp()-$7::bigint*interval '1 second')
		ON CONFLICT (id) DO UPDATE SET status=EXCLUDED.status,attempts=sync_jobs.attempts+1,last_error=EXCLUDED.last_error,
			latency_ms=EXCLUDED.latency_ms,lease_until=NULL,finished_at=EXCLUDED.finished_at
		RETURNING id,attempts
	)
	INSERT INTO sync_job_attempts(job_id,attempt_no,status,error,started_at,finished_at)
	SELECT job.id,job.attempts,$5::text,NULLIF($6::text,''),
		COALESCE((SELECT LEAST(s.updated_at,clock_timestamp()) FROM allocation_execution_steps s WHERE s.id=$3::uuid),clock_timestamp()),clock_timestamp()
	FROM job`, planID, channelID, stepID, status, attempt, message, int64(gap/time.Second))
	return err
}
