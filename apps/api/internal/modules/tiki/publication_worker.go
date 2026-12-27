package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type PublicationWorker struct {
	Repo   *Repository
	Client *Client
}

func (w *PublicationWorker) Run(ctx context.Context) error {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			step, cancel := context.WithTimeout(ctx, 90*time.Second)
			if _, err := w.Step(step); err != nil && step.Err() == nil {
				slog.Error("Tiki publication step failed", "error_code", "TIKI_PUBLICATION_STORAGE_FAILED")
			}
			cancel()
		}
	}
}

func (w *PublicationWorker) Step(ctx context.Context) (bool, error) {
	if w == nil || w.Repo == nil || w.Client == nil || !w.Repo.cfg.Enabled || !w.Repo.cfg.WriteEnabled || !w.Repo.cfg.ProductWriteEnabled {
		return false, nil
	}
	conn, err := w.Repo.pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var id, channel, product, state, track, credentials string
	var generation int64
	var created time.Time
	var raw []byte
	err = conn.QueryRow(ctx, `SELECT request_id::text,channel_id::text,product_id::text,state,COALESCE(track_id,''),generation,credential_fingerprint,payload,created_at
 FROM tiki_publication_deliveries WHERE next_poll_at<=clock_timestamp() AND
 (state IN ('queued','tracking') OR state='sending' AND updated_at<clock_timestamp()-interval '2 minutes'
 OR state='unknown' AND (track_id IS NOT NULL OR payload->>'operation'<>'draft'))
 ORDER BY next_poll_at,created_at LIMIT 1`).Scan(&id, &channel, &product, &state, &track, &generation, &credentials, &raw, &created)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ctx = writegate.Bind(ctx, w.Repo.pool, writegate.Target{ChannelID: channel, ProductID: product})
	var bindErr error
	ctx, bindErr = writegate.BindDraft(ctx, id)
	if bindErr != nil {
		return true, bindErr
	}
	if e := listingidentity.CatalogRewriteAllowed(ctx, w.Repo.pool, channel, product); e != nil {
		if !errors.Is(e, listingidentity.ErrUnverified) {
			return true, e
		}
		_, saveErr := conn.Exec(ctx, `UPDATE tiki_publication_deliveries SET state=CASE WHEN state='queued' THEN 'failed' ELSE 'unknown' END,safe_error_code='IMPORTED_ALIAS_CATALOG_REWRITE_BLOCKED',next_poll_at=clock_timestamp()+interval '1 hour',updated_at=clock_timestamp() WHERE request_id=$1::uuid`, id)
		return true, errors.Join(e, saveErr)
	}
	if err := writegate.CheckContext(ctx); err != nil {
		if !writegate.IsBlocked(err) {
			return true, err
		}
		_, saveErr := conn.Exec(ctx, `UPDATE tiki_publication_deliveries SET state=CASE WHEN state='queued' THEN 'failed' ELSE 'unknown' END,safe_error_code='ONBOARDING_WRITE_BLOCKED',next_poll_at=clock_timestamp()+interval '1 hour',updated_at=clock_timestamp() WHERE request_id=$1::uuid`, id)
		return true, errors.Join(err, saveErr)
	}
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,118))`, "tiki-publication:"+id).Scan(&locked); err != nil || !locked {
		return false, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,118))`, "tiki-publication:"+id); err != nil {
			_ = conn.Conn().Close(cleanup)
		}
	}()
	var current string
	if err = conn.QueryRow(ctx, `SELECT state FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, id).Scan(&current); err != nil {
		return false, err
	}
	if current != state {
		return false, nil
	}
	var payload DeliveryPayload
	if json.Unmarshal(raw, &payload) != nil {
		return true, ErrInvalid
	}
	final, code, remote, trackingState := "failed", "TIKI_PUBLICATION_PRECONDITION", "", ""
	trackingReason := ""
	if payload.Operation == "draft" && track != "" && time.Since(created) >= 30*24*time.Hour {
		return true, w.finishPublication(ctx, id, "unknown", "TIKI_TRACKING_EXPIRED", "", track, "", payload.Operation, "")
	}
	if payload.Operation == "draft" && payload.CreateOutcome == "rejected" && payload.CreateResponse != nil && payload.CreateResponse.rejected() {
		return true, w.finishPublication(ctx, id, "failed", payload.CreateResponse.ErrorCode, "", track, "", payload.Operation, "")
	}
	if state == "sending" && payload.Operation == "draft" && track == "" {
		return true, w.finishPublication(ctx, id, "unknown", "TIKI_CREATE_OUTCOME_UNKNOWN", "", track, "", "", "")
	}
	sent := state == "sending" || state == "tracking" || state == "unknown"
	err = w.Repo.withToken(ctx, channel, w.Client, func(tx pgx.Tx, token, _ string) error {
		var liveGeneration, version int64
		if err := tx.QueryRow(ctx, `SELECT generation FROM tiki_connections WHERE channel_id=$1::uuid`, channel).Scan(&liveGeneration); err != nil {
			return err
		}
		if liveGeneration != generation || credentials != CredentialFingerprint(w.Repo.cfg) {
			final, code = "superseded", "TIKI_CONNECTION_GENERATION_CHANGED"
			return nil
		}
		if err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid FOR UPDATE`, product).Scan(&version); err != nil {
			return err
		}
		if state == "queued" && version != payload.ProductVersion {
			final, code = "superseded", "TIKI_PRODUCT_VERSION_CHANGED"
			return nil
		}
		if len(payload.Core.Variants) == 0 || len(payload.Core.Variants) > maxPublicationVariants || payload.Spec == nil || len(payload.Spec.WarehouseIDs) != 1 {
			return ErrInvalid
		}
		if payload.Operation != "draft" {
			if payload.AutoPublish && !w.Repo.cfg.InventoryWriteEnabled {
				code = "TIKI_INVENTORY_WRITE_DISABLED"
				return nil
			}
			if payload.Operation != "publish" && payload.Operation != "unpublish" {
				return ErrInvalid
			}
			identities := payload.RemoteVariants
			if len(identities) == 0 && len(payload.Core.Variants) == 1 {
				identities = []PublicationRemoteVariant{{ProductID: payload.RemoteProductID, SKU: payload.RemoteSKU, OriginalSKU: payload.Core.Variants[0].SKU}}
			}
			ordered, err := publicationRemoteVariants(payload.Core.Variants, identities)
			if err != nil {
				return err
			}
			before := make([]Product, 0, len(ordered))
			for _, identity := range ordered {
				p, err := w.Client.product(ctx, token, identity.ProductID, w.Repo.cfg.ExpectedSellerID)
				if err != nil {
					return err
				}
				if p.OriginalSKU != identity.OriginalSKU || p.SKU != identity.SKU {
					return ErrIdentity
				}
				quantity, _, err := sellerStock(p, payload.Spec.WarehouseIDs[0])
				if err != nil || quantity != 0 {
					return ErrConflict
				}
				var eligible bool
				if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN tiki_listing_metadata m ON m.listing_id=l.id
    JOIN product_variants v ON v.id=l.variant_id WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND v.sku=$3
    AND l.external_product_id=$4 AND l.external_verified_at IS NOT NULL AND l.allocation_state='excluded'
    AND m.scope_generation=$5 AND m.scope_verified_at IS NOT NULL AND m.warehouse_id=$6 AND m.tiki_sku=$7
					AND NOT EXISTS(SELECT 1 FROM tiki_inventory_write_intents i WHERE i.listing_id=l.id AND i.state IN ('sending','unknown')))`, channel, product, p.OriginalSKU, identity.ProductID, generation, payload.Spec.WarehouseIDs[0], p.SKU).Scan(&eligible); err != nil || !eligible {
					return ErrConflict
				}
				before = append(before, p)
			}
			remote = ordered[0].ProductID
			if state == "queued" {
				if _, err = conn.Exec(ctx, `UPDATE tiki_publication_deliveries SET state='sending',sent_at=clock_timestamp(),updated_at=clock_timestamp() WHERE request_id=$1::uuid`, id); err != nil {
					return err
				}
				sent = true
			}
			active := 1
			if payload.Operation == "unpublish" {
				active = 0
			}
			for _, p := range before {
				after, err := w.Client.setActive(ctx, token, p, active, state != "queued")
				if err != nil {
					final, code = "unknown", "TIKI_ACTIVE_OUTCOME_UNKNOWN"
					return nil
				}
				quantity, _, err := sellerStock(after, payload.Spec.WarehouseIDs[0])
				if err != nil || quantity != 0 {
					final, code = "unknown", "TIKI_ACTIVE_STOCK_CHANGED"
					return nil
				}
			}
			for _, identity := range ordered {
				joining := active == 1 && w.Repo.cfg.InventoryWriteEnabled
				var variantID, sku string
				err = tx.QueryRow(ctx, `UPDATE channel_listings l SET allocation_state=CASE WHEN $5 THEN 'joining' ELSE allocation_state END,listed=$3::boolean,reported_quantity=CASE WHEN $3::boolean THEN 0 ELSE NULL END,reported_at=clock_timestamp(),
 pushed_quantity=CASE WHEN $3::boolean THEN pushed_quantity ELSE NULL END,pushed_on_hand=CASE WHEN $3::boolean THEN pushed_on_hand ELSE NULL END,
 reported_on_hand=CASE WHEN $3::boolean THEN reported_on_hand ELSE NULL END,target_quantity=CASE WHEN $3::boolean THEN target_quantity ELSE NULL END,updated_at=clock_timestamp()
    FROM product_variants v WHERE l.variant_id=v.id AND l.channel_id=$1::uuid AND v.product_id=$2::uuid AND l.external_product_id=$4
    RETURNING l.variant_id::text,v.sku`, channel, product, active == 1, identity.ProductID, joining).Scan(&variantID, &sku)
				if err == nil && joining {
					err = outbox.RecordMembershipChange(ctx, tx, outbox.MembershipChange{Published: true, ChannelID: channel, VariantID: variantID, SKU: sku, Operation: outbox.OpListed, Source: outbox.SourceChannel, CorrelationID: id})
				}
				if err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `UPDATE tiki_listing_metadata SET active=$3,observed_at=clock_timestamp() WHERE channel_id=$1::uuid AND remote_product_id=$2`, channel, identity.ProductID, active); err != nil {
					return err
				}
			}
			final, code = "verified", ""
			return nil
		}
		if state == "queued" {
			payload, err = w.Repo.prepareCoreImages(ctx, tx, product, payload)
			if err != nil {
				code = safeProductError(err)
				return err
			}
			body, err := w.Client.validateCreate(ctx, token, &payload)
			if err != nil {
				code = safeProductError(err)
				return err
			}
			// Commit the send fence before the external mutation. No transaction rollback may erase it.
			if _, err = conn.Exec(ctx, `UPDATE tiki_publication_deliveries SET state='sending',sent_at=clock_timestamp(),payload=jsonb_set(payload,'{documents_status}',to_jsonb($2::text)),updated_at=clock_timestamp() WHERE request_id=$1::uuid`, id, payload.DocumentsStatus); err != nil {
				return err
			}
			sent = true
			var ack struct {
				TrackID string `json:"track_id"`
				State   string `json:"state"`
			}
			info := createResponseInfo{}
			err = w.Client.requestWithResponse(ctx, http.MethodPost, "/integration/v2.1/requests", token, body, &ack, &info)
			outcome := "accepted"
			if info.rejected() {
				outcome = "rejected"
			} else if err != nil || !trackIDPattern.MatchString(ack.TrackID) {
				outcome = "unknown"
			}
			metadata, _ := json.Marshal(map[string]any{"create_response": info, "create_outcome": outcome})
			if outcome == "accepted" {
				track = ack.TrackID
			}
			if _, saveErr := conn.Exec(ctx, `UPDATE tiki_publication_deliveries SET payload=payload||$2::jsonb,track_id=COALESCE(NULLIF($3,''),track_id),state=CASE WHEN $3<>'' THEN 'tracking' ELSE state END,updated_at=clock_timestamp() WHERE request_id=$1::uuid`, id, metadata, track); saveErr != nil {
				return saveErr
			}
			if outcome == "rejected" {
				final, code = "failed", info.ErrorCode
				return nil
			}
			if outcome == "unknown" {
				final, code = "unknown", "TIKI_CREATE_OUTCOME_UNKNOWN"
				return nil
			}
			final, code, trackingState = "tracking", "", ack.State
			return nil
		}
		tracked, err := w.Client.trackProduct(ctx, token, track)
		if err != nil {
			final, code = "tracking", "TIKI_TRACKING_READ_FAILED"
			return nil
		}
		trackingState = tracked.State
		trackingReason = trackingReasonText(tracked.Reason)
		switch tracked.State {
		case "rejected", "deleted":
			final, code = "failed", "TIKI_REQUEST_"+strings.ToUpper(tracked.State)
			return nil
		case "approved":
			if tracked.RequestID == "" {
				return ErrInvalid
			}
			var request struct {
				RequestID RemoteID `json:"request_id"`
				State     string   `json:"state"`
				Kind      string   `json:"kind"`
				Products  []struct {
					ProductID   RemoteID `json:"product_id"`
					SKU         string   `json:"sku"`
					OriginalSKU string   `json:"original_sku"`
				} `json:"products"`
			}
			if err = w.Client.get(ctx, "/integration/v2/requests/"+string(tracked.RequestID), token, nil, &request); err != nil {
				final, code = "tracking", "TIKI_IDENTITY_READ_PENDING"
				return nil
			}
			if request.RequestID != tracked.RequestID || request.State != "approved" || request.Kind != "create_product" {
				return ErrConflict
			}
			identities := make([]PublicationRemoteVariant, 0, len(request.Products))
			for _, created := range request.Products {
				identities = append(identities, PublicationRemoteVariant{ProductID: string(created.ProductID), SKU: created.SKU, OriginalSKU: created.OriginalSKU})
			}
			ordered, err := publicationRemoteVariants(payload.Core.Variants, identities)
			if err != nil {
				return err
			}
			verified := make([]Product, 0, len(ordered))
			for index, identity := range ordered {
				p, err := w.Client.product(ctx, token, identity.ProductID, w.Repo.cfg.ExpectedSellerID)
				if err != nil {
					final, code = "tracking", "TIKI_IDENTITY_READ_PENDING"
					return nil
				}
				if p.OriginalSKU != identity.OriginalSKU || p.SKU != identity.SKU || p.Active == nil || *p.Active != 0 {
					return ErrConflict
				}
				quantity, _, err := sellerStock(p, payload.Spec.WarehouseIDs[0])
				if err != nil || quantity != 0 || canonicalPrice(p.Price.String()) != payload.Core.Variants[index].Price {
					return ErrConflict
				}
				verified = append(verified, p)
			}
			if err = writegate.BeginVerification(ctx, tx); err != nil {
				return err
			}
			for _, p := range verified {
				if err = w.Repo.attachCreatedProduct(ctx, tx, channel, product, p, payload.Spec.WarehouseIDs[0], generation); err != nil {
					return err
				}
			}
			if err = writegate.FinishVerification(ctx, tx); err != nil {
				return err
			}
			payload.RemoteVariants = ordered
			metadata, _ := json.Marshal(map[string]any{"remote_variants": ordered})
			if _, err = tx.Exec(ctx, `UPDATE tiki_publication_deliveries SET payload=payload||$2::jsonb WHERE request_id=$1::uuid`, id, metadata); err != nil {
				return err
			}
			remote = ordered[0].ProductID
			final, code = "verified", ""
			return nil
		default:
			final, code = "tracking", ""
			return nil
		}
	})
	if err != nil && sent {
		final, code = "unknown", "TIKI_PUBLICATION_REVIEW_REQUIRED"
	}
	finishErr := w.finishPublication(ctx, id, final, code, remote, track, trackingState, payload.Operation, trackingReason)
	var storageErr *pgconn.PgError
	if errors.As(err, &storageErr) {
		return true, errors.Join(err, finishErr)
	}
	return true, finishErr
}

func safeProductError(err error) string {
	code := err.Error()
	if strings.HasPrefix(code, "TIKI_") && len(code) <= 48 && !strings.ContainsAny(code, " :/\n\r") {
		return code
	}
	return "TIKI_PUBLICATION_VALIDATION_FAILED"
}

func (r *Repository) attachCreatedProduct(ctx context.Context, tx pgx.Tx, channel, product string, p Product, warehouse string, generation int64) error {
	var variant, listing string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE product_id=$1::uuid AND sku=$2 AND is_active FOR SHARE`, product, p.OriginalSKU).Scan(&variant); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,quantity_basis,external_verified_at)
  VALUES($1::uuid,$2::uuid,$3,$4,$4,false,'ats',clock_timestamp())
  ON CONFLICT(channel_id,variant_id) DO UPDATE SET external_verified_at=clock_timestamp()
  WHERE channel_listings.external_product_id=excluded.external_product_id AND channel_listings.external_sku=excluded.external_sku RETURNING id::text`, channel, variant, p.OriginalSKU, string(p.ProductID)).Scan(&listing); err != nil {
		return err
	}
	var inv inventoryObservation
	if json.Unmarshal(p.Inventory, &inv) != nil {
		return ErrInvalid
	}
	tag, err := tx.Exec(ctx, `INSERT INTO tiki_listing_metadata(listing_id,channel_id,remote_product_id,tiki_sku,seller_sku,active,inventory_type,remote_inventory,warehouse_id,scope_generation,scope_verified_at,stock_baseline,stock_baseline_at)
 VALUES($1::uuid,$2::uuid,$3,$4,$5,0,$6,$7,$8,$9,clock_timestamp(),0,clock_timestamp()) ON CONFLICT(listing_id) DO UPDATE SET
 active=0,remote_inventory=excluded.remote_inventory,warehouse_id=excluded.warehouse_id,scope_generation=excluded.scope_generation,scope_verified_at=clock_timestamp(),stock_baseline=0,stock_baseline_at=clock_timestamp(),observed_at=clock_timestamp()
 WHERE tiki_listing_metadata.remote_product_id=excluded.remote_product_id AND tiki_listing_metadata.tiki_sku=excluded.tiki_sku`, listing, channel, string(p.ProductID), p.SKU, p.OriginalSKU, inv.InventoryType, p.Inventory, warehouse, generation)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return err
}

func (w *PublicationWorker) finishPublication(ctx context.Context, id, final, code, remote, track, trackingState, operation, trackingReason string) error {
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := w.Repo.pool.Begin(finish)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	requestState, publicationState, catalogState := "blocked", "blocked", "blocked"
	switch final {
	case "tracking":
		requestState, publicationState, catalogState = "sync_pending", "publishing", "syncing"
	case "verified":
		requestState, publicationState, catalogState = "verified", "draft", "verified"
		if operation == "publish" {
			publicationState = "published"
		}
		if operation == "unpublish" {
			publicationState = "unpublished"
		}
	case "failed":
		requestState, publicationState, catalogState = "sync_failed", "sync_failed", "sync_failed"
	case "superseded":
		requestState, publicationState, catalogState = "superseded", "blocked", "blocked"
	}
	if final == "failed" || final == "superseded" {
		var sent, rejected bool
		if err := tx.QueryRow(finish, `SELECT sent_at IS NOT NULL,COALESCE(payload->>'create_outcome','')='rejected' FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, id).Scan(&sent, &rejected); err != nil {
			return err
		}
		if !sent || rejected {
			requestState, publicationState, catalogState = "preflight_failed", "preflight_failed", "not_synced"
		}
	}
	if _, err = tx.Exec(finish, `UPDATE tiki_publication_deliveries SET state=$2,safe_error_code=NULLIF($3,''),remote_product_id=COALESCE(NULLIF($4,''),remote_product_id),track_id=COALESCE(NULLIF($5,''),track_id),payload=payload||jsonb_build_object('tracking_reason',$6::text),next_poll_at=clock_timestamp()+interval '30 seconds',updated_at=clock_timestamp() WHERE request_id=$1::uuid`, id, final, code, remote, track, trackingReason); err != nil {
		return err
	}
	var documentsStatus, createOutcome string
	var createResponse, remoteVariants json.RawMessage
	if err = tx.QueryRow(finish, `SELECT COALESCE(payload->>'documents_status',''),COALESCE(payload->>'create_outcome',''),COALESCE(payload->'create_response','{}'::jsonb),COALESCE(payload->'remote_variants','[]'::jsonb) FROM tiki_publication_deliveries WHERE request_id=$1::uuid`, id).Scan(&documentsStatus, &createOutcome, &createResponse, &remoteVariants); err != nil {
		return err
	}
	evidence, _ := json.Marshal(map[string]any{"source": "tiki_live", "track_id": track, "tracking_state": trackingState, "tracking_reason": trackingReason, "delivery_state": final, "remote_product_id": remote, "remote_variants": remoteVariants, "safe_error_code": code, "documents_status": documentsStatus, "create_outcome": createOutcome, "create_response": createResponse})
	if _, err = tx.Exec(finish, `UPDATE channel_publication_requests SET state=$2::varchar(24),last_error_code=NULLIF($3,''),remote_product_id=COALESCE(NULLIF($4,''),remote_product_id),response=$5::jsonb,attempt_count=attempt_count+1,updated_at=clock_timestamp(),
 finished_at=CASE WHEN $2::varchar(24)='sync_pending' THEN NULL ELSE clock_timestamp() END,verified_at=CASE WHEN $2::varchar(24)='verified' THEN clock_timestamp() ELSE NULL END WHERE id=$1::uuid`, id, requestState, code, remote, evidence); err != nil {
		return err
	}
	if _, err = tx.Exec(finish, `UPDATE channel_product_publications p SET publication_state=CASE WHEN r.operation IN ('publish','unpublish') AND $2<>'verified' THEN p.publication_state ELSE $3 END,
 catalog_sync_state=CASE WHEN r.operation IN ('draft','retry') THEN $4 ELSE p.catalog_sync_state END,mapping_state=CASE WHEN $2='verified' THEN 'mapped' ELSE p.mapping_state END,
 remote_product_id=COALESCE(NULLIF($5,''),p.remote_product_id),last_error_code=NULLIF($6,''),updated_at=clock_timestamp()
 FROM channel_publication_requests r WHERE r.id=$1::uuid AND p.channel_id=r.channel_id AND p.product_id=r.product_id`, id, requestState, publicationState, catalogState, remote, code); err != nil {
		return err
	}
	var attempt string
	if err = tx.QueryRow(finish, `INSERT INTO channel_publication_attempts(request_id,channel_id,product_id,product_version,operation,attempt_number,state,safe_error_code,correlation_id,actor_user_id,started_at,finished_at)
 SELECT id,channel_id,product_id,product_version,operation,attempt_count,$2,NULLIF($3,''),correlation_id,actor_user_id,clock_timestamp(),clock_timestamp() FROM channel_publication_requests WHERE id=$1::uuid RETURNING id::text`, id, requestState, code).Scan(&attempt); err != nil {
		return err
	}
	if _, err = tx.Exec(finish, `INSERT INTO channel_publication_evidence(attempt_id,evidence_type,evidence) VALUES($1::uuid,'remote_readback',$2::jsonb)`, attempt, evidence); err != nil {
		return err
	}
	// The seller opted in at create time. Queue a separate, confirmed activation
	// in the same transaction as approval. A restart cannot lose the next step,
	// and the activation worker rechecks identity, version, warehouse and zero stock.
	if final == "verified" && operation == "draft" {
		_, err = tx.Exec(finish, `WITH approved AS (
   SELECT r.*,d.generation,d.credential_fingerprint,d.payload
   FROM channel_publication_requests r JOIN tiki_publication_deliveries d ON d.request_id=r.id
   WHERE r.id=$1::uuid AND d.payload->>'auto_publish'='true'
  ), activation AS (
   INSERT INTO channel_publication_requests(channel_id,product_id,product_version,operation,state,actor_user_id,request_key,fingerprint,confirmed_at,started_at)
   SELECT channel_id,product_id,product_version,'publish','queued',actor_user_id,'tiki-auto-'||id::text,fingerprint,created_at,clock_timestamp()
   FROM approved RETURNING id,channel_id,product_id
  )
  INSERT INTO tiki_publication_deliveries(request_id,channel_id,product_id,generation,credential_fingerprint,payload)
  SELECT a.id,a.channel_id,a.product_id,d.generation,d.credential_fingerprint,
    d.payload || jsonb_build_object('operation','publish','remote_product_id',d.remote_product_id)
  FROM activation a CROSS JOIN approved d`, id)
		if err != nil {
			return err
		}
	}
	return tx.Commit(finish)
}
