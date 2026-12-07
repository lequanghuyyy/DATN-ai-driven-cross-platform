package lazada

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func (r *Repository) markAccessRejected(ctx context.Context, channel, rejectedToken string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var seller string
	var encrypted []byte
	err = tx.QueryRow(ctx, `SELECT seller_id,access_token_ciphertext FROM lazada_connections WHERE channel_id=$1::uuid AND status='connected' FOR UPDATE`, channel).Scan(&seller, &encrypted)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	current, err := open(r.key, "access:"+seller, encrypted)
	if err != nil {
		return err
	}
	// A late failure from an old request must not invalidate a newly authorized connection.
	if current != rejectedToken {
		return nil
	}
	if _, err = tx.Exec(ctx, `UPDATE lazada_connections SET status='reauthorization_required',last_error_code='ACCESS_TOKEN_REJECTED',last_verified_at=NULL,capabilities='{}'::jsonb,updated_at=clock_timestamp() WHERE channel_id=$1::uuid`, channel); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE channels SET status='error',last_error='Lazada cần kết nối lại: token không hợp lệ',updated_at=clock_timestamp() WHERE id=$1::uuid`, channel); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h Handler) rejectInvalidAccess(ctx context.Context, w http.ResponseWriter, channel, token string, cause error) bool {
	var apiErr *APIError
	if !errors.As(cause, &apiErr) || apiErr.Code != "IllegalAccessToken" && apiErr.Code != "InvalidAccessToken" {
		return false
	}
	if err := h.Repo.markAccessRejected(ctx, channel, token); err != nil {
		h.fail(w, http.StatusServiceUnavailable, "AUTH_STATE_SAVE_FAILED")
	} else {
		h.fail(w, http.StatusConflict, "REAUTHORIZATION_REQUIRED")
	}
	return true
}
