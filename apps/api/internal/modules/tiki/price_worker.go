package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

// PriceWorker consumes immutable shared price intents. A sending intent is only reconciled,
// never resent after a crash or ambiguous response.
type PriceWorker struct {
	Repo   *Repository
	Client *Client
}

func (w *PriceWorker) Run(ctx context.Context) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			step, cancel := context.WithTimeout(ctx, 70*time.Second)
			if _, err := w.Step(step); err != nil && step.Err() == nil {
				slog.Error("Tiki price worker step failed", "error_code", "TIKI_PRICE_STORAGE_FAILED")
			}
			cancel()
		}
	}
}

func (w *PriceWorker) Step(ctx context.Context) (bool, error) {
	if w == nil || w.Repo == nil || w.Client == nil || !w.Repo.cfg.Enabled || !w.Repo.cfg.WriteEnabled || !w.Repo.cfg.PriceWriteEnabled {
		return false, nil
	}
	conn, err := w.Repo.pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var id, channel, variant, amount, state, frozenProduct, frozenSKU, frozenTikiSKU, frozenSeller string
	var revision, generation int64
	err = conn.QueryRow(ctx, `SELECT j.id::text,j.channel_id::text,j.variant_id::text,a.desired_amount::text,j.state,j.revision,j.connection_generation,j.remote_product_id,j.seller_sku,j.remote_sku,j.seller_id
		FROM channel_price_sync_jobs j JOIN channel_variant_price_audit a ON a.id=j.audit_id JOIN channels c ON c.id=j.channel_id
		WHERE c.code='tiki' AND (j.state='queued' OR j.state='sending' AND j.updated_at<clock_timestamp()-interval '2 minutes')
		ORDER BY j.created_at,j.id LIMIT 1`).Scan(&id, &channel, &variant, &amount, &state, &revision, &generation, &frozenProduct, &frozenSKU, &frozenTikiSKU, &frozenSeller)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ctx = writegate.Bind(ctx, w.Repo.pool, writegate.Target{ChannelID: channel, VariantID: variant})
	if err := writegate.CheckContext(ctx); err != nil {
		if !writegate.IsBlocked(err) {
			return true, err
		}
		_, saveErr := conn.Exec(ctx, `UPDATE channel_price_sync_jobs SET state=CASE WHEN state='queued' THEN 'failed' ELSE 'unknown' END,safe_error_code='ONBOARDING_WRITE_BLOCKED',updated_at=clock_timestamp() WHERE id=$1::uuid`, id)
		return true, errors.Join(err, saveErr)
	}
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,117))`, id).Scan(&locked); err != nil || !locked {
		return false, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,117))`, id); err != nil {
			_ = conn.Conn().Close(cleanup)
		}
	}()
	// Re-read after acquiring the lock: another worker may have completed this job.
	var claimed string
	err = conn.QueryRow(ctx, `UPDATE channel_price_sync_jobs SET state='sending',attempt_count=attempt_count+1,updated_at=clock_timestamp()
		WHERE id=$1::uuid AND state=$2 RETURNING id::text`, id, state).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	amount = canonicalPrice(amount)
	finalState, code, remote, observed := "failed", "TIKI_PRICE_PRECONDITION_FAILED", frozenProduct, ""
	err = w.Repo.withToken(ctx, channel, w.Client, func(tx pgx.Tx, token, _ string) error {
		var currentRevision, currentGeneration, mappings int64
		sku, tikiSKU := frozenSKU, frozenTikiSKU
		if frozenSeller != w.Repo.cfg.ExpectedSellerID {
			return ErrIdentity
		}
		if _, err := tx.Exec(ctx, `SELECT id FROM product_variants WHERE id=$1::uuid FOR UPDATE`, variant); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT p.revision,t.generation FROM channel_variant_prices p
			JOIN tiki_connections t ON t.channel_id=p.channel_id WHERE p.channel_id=$1::uuid AND p.variant_id=$2::uuid FOR UPDATE OF p`, channel, variant).Scan(&currentRevision, &currentGeneration); err != nil {
			return err
		}
		if (currentRevision != revision || currentGeneration != generation) && state != "sending" {
			finalState, code = "superseded", "TIKI_PRICE_INTENT_STALE"
			return nil
		}
		if state != "sending" {
			err := tx.QueryRow(ctx, `SELECT l.external_product_id,l.external_sku,m.tiki_sku,(SELECT count(*) FROM channel_listings x WHERE x.channel_id=l.channel_id AND x.variant_id=l.variant_id)
			FROM channel_listings l JOIN tiki_listing_metadata m ON m.listing_id=l.id JOIN product_variants v ON v.id=l.variant_id
			JOIN products p ON p.id=v.product_id WHERE l.channel_id=$1::uuid AND l.variant_id=$2::uuid AND l.external_verified_at IS NOT NULL
			AND listing_identity_verified(l.id) AND m.seller_sku=l.external_sku AND v.is_active AND p.is_active AND p.currency='VND'
			AND NOT EXISTS (SELECT 1 FROM tiki_mapping_issues i WHERE i.channel_id=l.channel_id AND i.remote_product_id=l.external_product_id AND i.resolved_at IS NULL)
			FOR SHARE OF l,m,v,p`, channel, variant).Scan(&remote, &sku, &tikiSKU, &mappings)
			if err != nil {
				return err
			}
			if mappings != 1 || remote != frozenProduct || sku != frozenSKU || tikiSKU != frozenTikiSKU {
				return ErrConflict
			}
		}
		before, err := w.Client.product(ctx, token, remote, w.Repo.cfg.ExpectedSellerID)
		if err != nil {
			return err
		}
		if before.OriginalSKU != sku || before.SKU != tikiSKU {
			return ErrIdentity
		}
		observed, err = w.Client.deliverPrice(ctx, token, before, amount, state == "sending")
		if err != nil {
			finalState, code = "unknown", "TIKI_PRICE_OUTCOME_UNKNOWN"
			return nil
		}
		finalState, code = "verified", ""
		return nil
	})
	if err != nil && state == "sending" {
		finalState, code = "unknown", "TIKI_PRICE_OUTCOME_UNKNOWN"
	}
	// Job and projection finish atomically; the revision guard prevents old completions
	// from acknowledging a newer override. No Core price or stock field is updated.
	finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, finishErr := w.Repo.pool.Begin(finishCtx)
	if finishErr != nil {
		return true, finishErr
	}
	defer tx.Rollback(context.Background())
	_, finishErr = tx.Exec(finishCtx, `UPDATE channel_price_sync_jobs SET state=$2,safe_error_code=NULLIF($3,''),remote_product_id=NULLIF($4,''),observed_amount=NULLIF($5,'')::numeric,updated_at=clock_timestamp() WHERE id=$1::uuid`, id, finalState, code, remote, observed)
	if finishErr != nil {
		return true, finishErr
	}
	_, finishErr = tx.Exec(finishCtx, `UPDATE channel_variant_prices SET sync_state=CASE WHEN $4='verified' THEN 'verified' ELSE 'blocked' END,last_error_code=NULLIF($5,''),
		last_verified_amount=CASE WHEN $4='verified' THEN $6::numeric ELSE last_verified_amount END,
		last_verified_at=CASE WHEN $4='verified' THEN clock_timestamp() ELSE last_verified_at END,
		updated_at=clock_timestamp() WHERE channel_id=$1::uuid AND variant_id=$2::uuid AND revision=$3`, channel, variant, revision, finalState, code, amount)
	if finishErr != nil {
		return true, finishErr
	}
	return true, tx.Commit(finishCtx)
}

func canonicalPrice(value string) string {
	r, ok := new(big.Rat).SetString(value)
	if !ok || !r.IsInt() {
		return ""
	}
	return r.Num().String()
}

func (c *Client) deliverPrice(ctx context.Context, token string, before Product, amount string, reconcileOnly bool) (string, error) {
	if !wholeVNDPrice.MatchString(amount) || !numericID.MatchString(string(before.ProductID)) {
		return "", ErrInvalid
	}
	if canonicalPrice(before.Price.String()) == amount {
		return amount, nil
	}
	if reconcileOnly {
		return canonicalPrice(before.Price.String()), ErrConflict
	}
	// The v2.1 contract allows a price-only body. Never include quantity, warehouse or active.
	body, _ := json.Marshal(struct {
		ProductID RemoteID    `json:"product_id"`
		Price     json.Number `json:"price"`
	}{before.ProductID, json.Number(amount)})
	var result struct {
		State string `json:"state"`
	}
	writeErr := c.request(ctx, http.MethodPut, "/integration/v2.1/products/updateSku", token, body, &result)
	after, readErr := c.product(ctx, token, string(before.ProductID), c.cfg.ExpectedSellerID)
	if readErr != nil || after.OriginalSKU != before.OriginalSKU || after.SKU != before.SKU {
		return "", ErrIdentity
	}
	observed := canonicalPrice(after.Price.String())
	if observed == amount {
		return observed, nil
	}
	if writeErr != nil {
		return observed, writeErr
	}
	return observed, ErrConflict
}
