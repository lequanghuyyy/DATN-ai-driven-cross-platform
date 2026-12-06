package publications

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

func latestTikiCreateRetry(ctx context.Context, q queryer, product, channel string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT request_id::text FROM tiki_publication_deliveries
 WHERE product_id=$1::uuid AND channel_id=$2::uuid AND payload->>'operation'='draft'
 AND (state='failed' OR state='unknown' AND COALESCE(track_id,'')='')
 AND COALESCE(remote_product_id,'')='' AND superseded_by_request_id IS NULL
 ORDER BY created_at DESC,request_id DESC LIMIT 1`, product, channel).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func tikiRetryEligible(ctx context.Context, q queryer, product, channel, previous string) (bool, error) {
	var eligible bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tiki_publication_deliveries WHERE request_id=$1::uuid
 AND product_id=$2::uuid AND channel_id=$3::uuid AND payload->>'operation'='draft'
 AND (state='failed' OR state='unknown' AND COALESCE(track_id,'')='')
 AND COALESCE(remote_product_id,'')='' AND superseded_by_request_id IS NULL)`, previous, product, channel).Scan(&eligible)
	return eligible, err
}

func supersedeTikiCreate(ctx context.Context, tx pgx.Tx, product, channel, previous, next, actor string) error {
	result, err := tx.Exec(ctx, `UPDATE tiki_publication_deliveries SET state='superseded',superseded_by_request_id=$4::uuid,updated_at=clock_timestamp()
 WHERE request_id=$1::uuid AND product_id=$2::uuid AND channel_id=$3::uuid AND superseded_by_request_id IS NULL
 AND payload->>'operation'='draft' AND (state='failed' OR state='unknown' AND COALESCE(track_id,'')='') AND COALESCE(remote_product_id,'')=''`, previous, product, channel, next)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrNotRetryable
	}
	if _, err = tx.Exec(ctx, `UPDATE channel_publication_requests SET state='superseded',attempt_count=attempt_count+1,
 response=response||jsonb_build_object('superseded_by_request_id',$2::text,'manual_retry_confirmed',true),updated_at=clock_timestamp()
 WHERE id=$1::uuid`, previous, next); err != nil {
		return err
	}
	var attempt string
	if err = tx.QueryRow(ctx, `INSERT INTO channel_publication_attempts(request_id,channel_id,product_id,product_version,operation,attempt_number,state,safe_error_code,correlation_id,actor_user_id,started_at,finished_at)
 SELECT id,channel_id,product_id,product_version,operation,attempt_count,'superseded',last_error_code,correlation_id,$2::uuid,clock_timestamp(),clock_timestamp()
 FROM channel_publication_requests WHERE id=$1::uuid RETURNING id::text`, previous, actor).Scan(&attempt); err != nil {
		return err
	}
	evidence, _ := json.Marshal(map[string]any{"source": "admin_confirmed_retry", "previous_request_id": previous, "next_request_id": next, "previous_outcome_reclassified": false})
	_, err = tx.Exec(ctx, `INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence) VALUES($1::uuid,'preflight',$2::jsonb)`, attempt, evidence)
	return err
}
