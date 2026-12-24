package publicationworkflows

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ebay"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publications"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
)

type AllocationPreviewer interface {
	PreviewAllocation(context.Context, syncing.AllocationPreviewRequest) (syncing.AllocationPlanPreview, error)
}

type AllocationExecutor interface {
	StartAllocation(context.Context, string) (syncing.AllocationExecution, error)
	GetAllocationExecution(context.Context, string) (syncing.AllocationExecution, error)
}

// Service owns the durable workflow record and delegates all remote publication and stock
// writes to the existing channel workers and allocation orchestrator.
type Service struct {
	pool                *pgxpool.Pool
	policy              *syncing.QuotaPolicy
	shopify             *publications.Service
	ebay                *ebay.EbayProductLifecycle
	woo                 *woocommerce.WooProductLifecycle
	allocation          AllocationPreviewer
	runner              AllocationExecutor
	inventoryCapability syncing.InventoryWriteCapability
}

func (s *Service) WithInventoryWriteCapability(capability syncing.InventoryWriteCapability) *Service {
	if s != nil {
		s.inventoryCapability = capability
	}
	return s
}

func NewService(pool *pgxpool.Pool, policy *syncing.QuotaPolicy, shopify *publications.Service,
	ebayLifecycle *ebay.EbayProductLifecycle, wooLifecycle *woocommerce.WooProductLifecycle,
	allocation AllocationPreviewer, runner AllocationExecutor) *Service {
	return &Service{pool: pool, policy: policy, shopify: shopify, ebay: ebayLifecycle, woo: wooLifecycle,
		allocation: allocation, runner: runner}
}

func (s *Service) Create(ctx context.Context, productID, requestKey string, input CreateInput) (Detail, error) {
	if s == nil || s.pool == nil {
		return Detail{}, ErrUnavailable
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.Role != auth.RoleAdmin || !validProductID(principal.User.ID) {
		return Detail{}, ErrActorRequired
	}
	productID = strings.ToLower(strings.TrimSpace(productID))
	requestKey = strings.TrimSpace(requestKey)
	if !validProductID(productID) || !requestKeyPattern.MatchString(requestKey) || !input.Confirm {
		return Detail{}, ErrInvalid
	}
	input = canonicalCreateInput(input)
	fingerprint, err := workflowFingerprint(productID, input)
	if err != nil {
		return Detail{}, err
	}
	// A replay returns the durable result even when the product or channel readiness
	// has changed since the original request. The transaction below repeats this
	// check to cover a concurrent first request.
	var existingID, existingFingerprint string
	err = s.pool.QueryRow(ctx, `SELECT id::text,fingerprint FROM channel_publication_workflows WHERE request_key=$1`, requestKey).
		Scan(&existingID, &existingFingerprint)
	if err == nil {
		if existingFingerprint != fingerprint {
			return Detail{}, ErrIdempotencyConflict
		}
		return s.Get(ctx, productID, existingID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, err
	}
	projection, err := s.Preview(ctx, productID, PreviewInput{ExpectedProductVersion: input.ExpectedProductVersion,
		VariantIDs: input.VariantIDs, Channels: input.Channels})
	if err != nil {
		return Detail{}, err
	}
	if input.AllocationSnapshot != "" && input.AllocationSnapshot != projection.AllocationSnapshot {
		return Detail{}, ErrConflict
	}
	if !projection.CanStart {
		return Detail{}, ErrBlocked
	}
	selectionJSON, err := json.Marshal(input)
	if err != nil {
		return Detail{}, err
	}
	previewJSON, err := json.Marshal(projection)
	if err != nil {
		return Detail{}, err
	}
	blockersJSON, err := json.Marshal(projection.Blockers)
	if err != nil {
		return Detail{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Detail{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	err = tx.QueryRow(ctx, `SELECT id::text,fingerprint FROM channel_publication_workflows WHERE request_key=$1`, requestKey).
		Scan(&existingID, &existingFingerprint)
	if err == nil {
		if existingFingerprint != fingerprint {
			return Detail{}, ErrIdempotencyConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return Detail{}, err
		}
		return s.Get(ctx, productID, existingID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, err
	}
	var actualVersion int64
	if err := tx.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid FOR UPDATE`, productID).Scan(&actualVersion); errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	} else if err != nil {
		return Detail{}, err
	}
	if actualVersion != input.ExpectedProductVersion {
		return Detail{}, ErrStaleProductVersion
	}
	var activeWorkflow bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_publication_workflows
		WHERE product_id=$1::uuid AND state IN ('queued','preparing','publishing','allocating'))`, productID).Scan(&activeWorkflow); err != nil {
		return Detail{}, err
	}
	if activeWorkflow {
		return Detail{}, ErrConflict
	}
	var workflowID string
	err = tx.QueryRow(ctx, `INSERT INTO channel_publication_workflows(product_id,product_version,request_key,fingerprint,
		actor_user_id,selected_variant_ids,selection,preview,blockers)
		VALUES($1::uuid,$2,$3,$4,$5::uuid,$6::jsonb,$7::jsonb,$8::jsonb,$9::jsonb) RETURNING id::text`,
		productID, input.ExpectedProductVersion, requestKey, fingerprint, principal.User.ID,
		jsonArray(input.VariantIDs), string(selectionJSON), string(previewJSON), string(blockersJSON)).Scan(&workflowID)
	if err != nil {
		return Detail{}, err
	}
	channels := append([]ChannelPreview(nil), projection.Channels...)
	sort.Slice(channels, func(i, j int) bool {
		if channels[i].ChannelCode != channels[j].ChannelCode {
			return channels[i].ChannelCode < channels[j].ChannelCode
		}
		return channels[i].ChannelID < channels[j].ChannelID
	})
	selections := make(map[string]ChannelSelection, len(input.Channels))
	for _, item := range input.Channels {
		selections[item.ChannelID] = item
	}
	for index, channel := range channels {
		if err := saveSelection(ctx, tx, productID, channel.ChannelID, input.VariantIDs, principal.ID); err != nil {
			return Detail{}, err
		}
		configJSON, err := json.Marshal(selections[channel.ChannelID])
		if err != nil {
			return Detail{}, err
		}
		initialState := "queued"
		if channel.PublicationState == "published" && channel.AlreadyListed && channel.MappingState == "verified" {
			initialState = "published"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_workflow_channels
			(workflow_id,channel_id,channel_code,position,configuration,state,
			 published_at)
			VALUES($1::uuid,$2::uuid,$3,$4,$5::jsonb,$6::varchar,CASE WHEN $6::varchar='published' THEN clock_timestamp() END)`,
			workflowID, channel.ChannelID, channel.ChannelCode, index+1, string(configJSON), initialState); err != nil {
			return Detail{}, err
		}
	}
	allocations := make(map[string]VariantAllocation, len(projection.Allocations))
	for _, item := range projection.Allocations {
		allocations[item.VariantID] = item
	}
	variants := make(map[string]VariantPreview, len(projection.Variants))
	for _, item := range projection.Variants {
		if item.Selected {
			variants[item.VariantID] = item
		}
	}
	for _, variantID := range input.VariantIDs {
		variant, ok := variants[variantID]
		allocation, hasAllocation := allocations[variantID]
		if !ok || !hasAllocation {
			return Detail{}, ErrConflict
		}
		weightsJSON, err := json.Marshal(allocation.Weights)
		if err != nil {
			return Detail{}, err
		}
		itemsJSON, err := json.Marshal(allocation.Items)
		if err != nil {
			return Detail{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_workflow_variants
			(workflow_id,variant_id,sku,on_hand,reserved,safety_buffer,available_to_sell,core_version,allocation_revision,
			 policy_weights,preview_items,confirmed_policy_type,confirmed_online,confirmed_pos_revision)
			VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11::jsonb,$12,$13,$14)`,
			workflowID, variant.VariantID, variant.SKU, variant.OnHand, variant.Reserved, variant.SafetyBuffer,
			variant.AvailableToSell, variant.CoreVersion, variant.AllocationRevision, string(weightsJSON), string(itemsJSON), allocation.PolicyType, allocation.AvailableOnline, allocation.POSRevision); err != nil {
			return Detail{}, err
		}
	}
	if err := addWorkflowEvent(ctx, tx, workflowID, "workflow_created", "Multi-channel publication workflow confirmed.", map[string]any{
		"product_version": input.ExpectedProductVersion, "variant_ids": input.VariantIDs,
		"channel_ids": channelIDs(channels), "preview": projection,
	}); err != nil {
		return Detail{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, productID, workflowID)
}

func (s *Service) List(ctx context.Context, productID string, limit int) (List, error) {
	if s == nil || s.pool == nil {
		return List{}, ErrUnavailable
	}
	productID = strings.ToLower(strings.TrimSpace(productID))
	if !validProductID(productID) {
		return List{}, ErrInvalid
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text FROM channel_publication_workflows
		WHERE product_id=$1::uuid ORDER BY created_at DESC,id DESC LIMIT $2`, productID, limit)
	if err != nil {
		return List{}, err
	}
	ids := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return List{}, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return List{}, err
	}
	rows.Close()
	result := List{Items: make([]Summary, 0, len(ids))}
	for _, id := range ids {
		detail, err := s.Get(ctx, productID, id)
		if err != nil {
			return List{}, err
		}
		result.Items = append(result.Items, Summary{ID: detail.ID, ProductID: detail.ProductID,
			ProductVersion: detail.ProductVersion, State: detail.State, Channels: detail.Channels,
			CreatedAt: detail.CreatedAt, UpdatedAt: detail.UpdatedAt})
	}
	return result, nil
}

func (s *Service) Get(ctx context.Context, productID, workflowID string) (Detail, error) {
	if s == nil || s.pool == nil {
		return Detail{}, ErrUnavailable
	}
	productID, workflowID = strings.ToLower(strings.TrimSpace(productID)), strings.ToLower(strings.TrimSpace(workflowID))
	if !validProductID(productID) || !validProductID(workflowID) {
		return Detail{}, ErrInvalid
	}
	var detail Detail
	var variantsJSON, blockersJSON []byte
	var started, finished, created, updated pgtypeTime
	err := s.pool.QueryRow(ctx, `SELECT id::text,product_id::text,product_version,state,selected_variant_ids,blockers,attempts,
		COALESCE(last_error_code,''),started_at,finished_at,created_at,updated_at
		FROM channel_publication_workflows WHERE id=$1::uuid AND product_id=$2::uuid`, workflowID, productID).
		Scan(&detail.ID, &detail.ProductID, &detail.ProductVersion, &detail.State, &variantsJSON, &blockersJSON,
			&detail.Attempts, &detail.LastErrorCode, &started, &finished, &created, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	if err := json.Unmarshal(variantsJSON, &detail.SelectedVariantIDs); err != nil {
		return Detail{}, err
	}
	if err := json.Unmarshal(blockersJSON, &detail.Blockers); err != nil {
		return Detail{}, err
	}
	detail.StartedAt, detail.FinishedAt = started.String(), finished.String()
	detail.CreatedAt, detail.UpdatedAt = created.String(), updated.String()
	detail.Variants, err = s.loadVariantStates(ctx, workflowID)
	if err != nil {
		return Detail{}, err
	}
	detail.Channels, err = s.loadChannelStates(ctx, workflowID)
	if err != nil {
		return Detail{}, err
	}
	detail.Events, err = s.loadEvents(ctx, workflowID)
	if err != nil {
		return Detail{}, err
	}
	for _, channel := range detail.Channels {
		if channel.State == "failed" || channel.State == "blocked" {
			detail.CanRetry = true
		}
	}
	return detail, nil
}

func (s *Service) Retry(ctx context.Context, productID, workflowID, channelID, requestKey string, input RetryInput) (Detail, error) {
	if s == nil || s.pool == nil {
		return Detail{}, ErrUnavailable
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.Role != auth.RoleAdmin || !validProductID(principal.User.ID) {
		return Detail{}, ErrActorRequired
	}
	productID, workflowID, channelID = strings.ToLower(strings.TrimSpace(productID)), strings.ToLower(strings.TrimSpace(workflowID)), strings.ToLower(strings.TrimSpace(channelID))
	requestKey = strings.TrimSpace(requestKey)
	if !validProductID(productID) || !validProductID(workflowID) || !validProductID(channelID) || !input.Confirm || !requestKeyPattern.MatchString(requestKey) {
		return Detail{}, ErrInvalid
	}
	fingerprint := hashText(workflowID + ":" + channelID + ":retry")
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Detail{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var previousWorkflow, previousChannel, previousFingerprint string
	err = tx.QueryRow(ctx, `SELECT workflow_id::text,channel_id::text,fingerprint FROM channel_publication_workflow_retries WHERE request_key=$1`, requestKey).
		Scan(&previousWorkflow, &previousChannel, &previousFingerprint)
	if err == nil {
		if previousWorkflow != workflowID || previousChannel != channelID || previousFingerprint != fingerprint {
			return Detail{}, ErrIdempotencyConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return Detail{}, err
		}
		return s.Get(ctx, productID, workflowID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, err
	}
	var parentState string
	err = tx.QueryRow(ctx, `SELECT state FROM channel_publication_workflows WHERE id=$1::uuid AND product_id=$2::uuid FOR UPDATE`, workflowID, productID).Scan(&parentState)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	if parentState != "partial_failure" && parentState != "failed" {
		return Detail{}, ErrNotRetryable
	}
	var childState, channelCode, draftRequestID, draftJobID string
	err = tx.QueryRow(ctx, `SELECT state,channel_code,COALESCE(draft_request_id::text,''),COALESCE(draft_job_id,'')
		FROM channel_publication_workflow_channels WHERE workflow_id=$1::uuid AND channel_id=$2::uuid FOR UPDATE`, workflowID, channelID).
		Scan(&childState, &channelCode, &draftRequestID, &draftJobID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	if childState != "failed" && childState != "blocked" {
		return Detail{}, ErrNotRetryable
	}
	resetState := "queued"
	draftState := ""
	draftQuery, draftID := "", ""
	switch channelCode {
	case "shopify":
		draftQuery, draftID = `SELECT state FROM channel_publication_requests WHERE id=$1::uuid`, draftRequestID
	case "ebay":
		draftQuery, draftID = `SELECT state FROM ebay_product_sync_jobs WHERE id=$1::uuid`, draftJobID
	case "woocommerce":
		draftQuery, draftID = `SELECT state FROM woocommerce_product_sync_jobs WHERE id=$1::uuid`, draftJobID
	}
	if draftID != "" {
		err := tx.QueryRow(ctx, draftQuery, draftID).Scan(&draftState)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Detail{}, err
		}
	}
	draftVerified := draftState == "verified" || draftState == "published" || draftState == "succeeded"
	if draftVerified {
		resetState = "prepared"
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state=$3,attempt_count=attempt_count+1,
		draft_request_id=CASE WHEN $4 THEN draft_request_id ELSE NULL END,draft_job_id=CASE WHEN $4 THEN draft_job_id ELSE NULL END,
		publish_request_id=NULL,publish_job_id=NULL,last_error_code=NULL,last_error_message=NULL,finished_at=NULL,updated_at=clock_timestamp()
		WHERE workflow_id=$1::uuid AND channel_id=$2::uuid`, workflowID, channelID, resetState, draftVerified); err != nil {
		return Detail{}, err
	}
	// The previous generation may have completed and advanced the allocation
	// revision. Rebase every selected SKU on the current Core snapshot before
	// planning for the retried channel; never reuse the old plan's baseline.
	tag, err := tx.Exec(ctx, `UPDATE channel_publication_workflow_variants v SET allocation_generation=allocation_generation+1,
		allocation_plan_id=NULL,allocation_state='pending',on_hand=b.on_hand,reserved=b.reserved,
		safety_buffer=b.safety_buffer,available_to_sell=b.on_hand-b.reserved-b.safety_buffer,
		core_version=b.version,allocation_revision=COALESCE((SELECT current_revision FROM variant_allocation_state
			WHERE variant_id=v.variant_id),0),last_error_code=NULL,last_error_message=NULL,updated_at=clock_timestamp()
		FROM inventory_balances b WHERE v.workflow_id=$1::uuid AND b.variant_id=v.variant_id`, workflowID)
	if err != nil {
		return Detail{}, err
	}
	var variantCount int64
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM channel_publication_workflow_variants WHERE workflow_id=$1::uuid`, workflowID).Scan(&variantCount); err != nil {
		return Detail{}, err
	}
	if tag.RowsAffected() != variantCount {
		return Detail{}, ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE channel_publication_workflows SET state='publishing',finished_at=NULL,last_error_code=NULL,
		lease_until=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, workflowID); err != nil {
		return Detail{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO channel_publication_workflow_retries(request_key,workflow_id,channel_id,fingerprint)
		VALUES($1,$2::uuid,$3::uuid,$4)`, requestKey, workflowID, channelID, fingerprint); err != nil {
		return Detail{}, err
	}
	if err := addWorkflowEvent(ctx, tx, workflowID, "channel_retry_requested", "A failed channel was queued for retry.", map[string]any{"channel_id": channelID, "next_state": resetState}); err != nil {
		return Detail{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, productID, workflowID)
}

func (s *Service) loadChannelStates(ctx context.Context, workflowID string) ([]ChannelState, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.channel_id::text,c.channel_code,COALESCE(ch.name,''),c.position,c.state,c.configuration,
		COALESCE(c.draft_request_id::text,''),COALESCE(c.draft_job_id,''),COALESCE(c.publish_request_id::text,''),COALESCE(c.publish_job_id,''),
		c.attempt_count,COALESCE(c.last_error_code,''),COALESCE(c.last_error_message,''),c.started_at,c.prepared_at,c.published_at,c.verified_at,c.finished_at
		FROM channel_publication_workflow_channels c JOIN channels ch ON ch.id=c.channel_id
		WHERE c.workflow_id=$1::uuid ORDER BY c.position`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ChannelState, 0)
	for rows.Next() {
		var item ChannelState
		var config []byte
		var started, prepared, published, verified, finished pgtypeTime
		if err := rows.Scan(&item.ChannelID, &item.ChannelCode, &item.ChannelName, &item.Position, &item.State, &config,
			&item.DraftRequestID, &item.DraftJobID, &item.PublishRequestID, &item.PublishJobID, &item.AttemptCount,
			&item.LastErrorCode, &item.LastError, &started, &prepared, &published, &verified, &finished); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(config, &item.Configuration); err != nil {
			return nil, err
		}
		item.StartedAt, item.PreparedAt, item.PublishedAt = started.String(), prepared.String(), published.String()
		item.VerifiedAt, item.FinishedAt = verified.String(), finished.String()
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Service) loadVariantStates(ctx context.Context, workflowID string) ([]VariantState, error) {
	rows, err := s.pool.Query(ctx, `SELECT variant_id::text,sku,on_hand,reserved,safety_buffer,available_to_sell,core_version,
		allocation_revision,COALESCE((SELECT p.policy_weights FROM allocation_plans p WHERE p.id=w.allocation_plan_id),w.policy_weights),COALESCE(allocation_plan_id::text,''),allocation_state,COALESCE(last_error_code,''),COALESCE(last_error_message,''),
		COALESCE((SELECT p.policy_type FROM allocation_plans p WHERE p.id=w.allocation_plan_id),w.confirmed_policy_type,
			(SELECT s.stock_mode FROM variant_allocation_state s WHERE s.variant_id=w.variant_id),'')
		FROM channel_publication_workflow_variants w WHERE workflow_id=$1::uuid ORDER BY sku,variant_id`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]VariantState, 0)
	for rows.Next() {
		var item VariantState
		var weights []byte
		// Prefer the execution plan, then the confirmation, then the current mode for legacy rows.
		var planOrMode string
		if err := rows.Scan(&item.VariantID, &item.SKU, &item.OnHand, &item.Reserved, &item.SafetyBuffer,
			&item.AvailableToSell, &item.CoreVersion, &item.AllocationRevision, &weights, &item.AllocationPlanID,
			&item.AllocationState, &item.LastErrorCode, &item.LastError, &planOrMode); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(weights, &item.Weights); err != nil {
			return nil, err
		}
		item.PolicyType = "equal"
		if len(item.Weights) > 0 {
			item.PolicyType = "weighted"
		}
		// Shared stock keeps its weights for the day it is split again, so the weights alone cannot name the policy.
		if planOrMode == "shared" {
			item.PolicyType = "shared"
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Service) loadEvents(ctx context.Context, workflowID string) ([]Event, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,COALESCE(channel_id::text,''),COALESCE(variant_id::text,''),event_type,message,evidence,created_at
		FROM channel_publication_workflow_events WHERE workflow_id=$1::uuid ORDER BY id`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Event, 0)
	for rows.Next() {
		var item Event
		var evidence []byte
		var created time.Time
		if err := rows.Scan(&item.ID, &item.ChannelID, &item.VariantID, &item.Type, &item.Message, &evidence, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(evidence, &item.Evidence); err != nil {
			return nil, err
		}
		item.CreatedAt = created.UTC().Format(time.RFC3339Nano)
		result = append(result, item)
	}
	return result, rows.Err()
}

type pgtypeTime struct {
	Time  time.Time
	Valid bool
}

func (t *pgtypeTime) Scan(src any) error {
	var value pgtype.Timestamptz
	if err := value.Scan(src); err != nil {
		return err
	}
	t.Time, t.Valid = value.Time, value.Valid
	return nil
}

func (t pgtypeTime) String() string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}

func addWorkflowEvent(ctx context.Context, tx pgx.Tx, workflowID, eventType, message string, evidence any) error {
	raw, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO channel_publication_workflow_events(workflow_id,event_type,message,evidence)
		VALUES($1::uuid,$2,$3,$4::jsonb)`, workflowID, eventType, message, string(raw))
	return err
}

func canonicalCreateInput(input CreateInput) CreateInput {
	input = CreateInput{AllocationSnapshot: input.AllocationSnapshot, ExpectedProductVersion: input.ExpectedProductVersion, VariantIDs: append([]string{}, input.VariantIDs...),
		Channels: append([]ChannelSelection{}, input.Channels...), Confirm: input.Confirm}
	for i := range input.VariantIDs {
		input.VariantIDs[i] = strings.ToLower(strings.TrimSpace(input.VariantIDs[i]))
	}
	for i := range input.Channels {
		input.Channels[i].ChannelID = strings.ToLower(strings.TrimSpace(input.Channels[i].ChannelID))
		input.Channels[i].PublicationID = strings.TrimSpace(input.Channels[i].PublicationID)
	}
	sort.Strings(input.VariantIDs)
	sort.Slice(input.Channels, func(i, j int) bool { return input.Channels[i].ChannelID < input.Channels[j].ChannelID })
	return input
}

func workflowFingerprint(productID string, input CreateInput) (string, error) {
	raw, err := json.Marshal(struct {
		ProductID string      `json:"product_id"`
		Input     CreateInput `json:"input"`
	}{productID, input})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func hashText(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func jsonArray(values []string) string {
	raw, _ := json.Marshal(values)
	return string(raw)
}

func channelIDs(channels []ChannelPreview) []string {
	result := make([]string, 0, len(channels))
	for _, channel := range channels {
		result = append(result, channel.ChannelID)
	}
	return result
}

func (s *Service) productVersion(ctx context.Context, productID string) (int64, error) {
	var version int64
	err := s.pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, productID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return version, err
}

func workflowError(code string) error {
	if code == "" {
		return fmt.Errorf("%w: CONNECTOR_FAILED", ErrConflict)
	}
	return fmt.Errorf("%w: %s", ErrConflict, code)
}
