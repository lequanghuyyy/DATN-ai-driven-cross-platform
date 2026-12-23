package publicationworkflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ebay"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publications"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/woocommerce"
)

type workflowLease struct{ id string }

type workflowRow struct {
	id, productID, actorID string
	productVersion         int64
	state                  string
}

type channelRow struct {
	id, code, state                string
	configuration                  ChannelSelection
	draftRequestID, draftJobID     string
	publishRequestID, publishJobID string
	attemptCount                   int
}

type variantRow struct {
	id, sku, planID, allocationState string
	onHand, reserved, safety, ats    int64
	coreVersion, allocationRevision  int64
	generation                       int
}

// Run resumes durable publication workflows after restarts. Each iteration claims one short
// lease, persists one or more state transitions, and releases the lease before waiting again.
func (s *Service) Run(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "publication workflow advancement failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// RunOnce advances at most one workflow. It is exported to keep worker behavior observable in
// integration tests and to allow a controlled single-step operator run.
func (s *Service) RunOnce(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	lease, err := s.claim(ctx)
	if err != nil || lease.id == "" {
		return err
	}
	defer func() {
		_, _ = s.pool.Exec(context.Background(), `UPDATE channel_publication_workflows SET lease_until=NULL,updated_at=clock_timestamp()
			WHERE id=$1::uuid`, lease.id)
	}()
	workCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return s.advance(workCtx, lease.id)
}

func (s *Service) claim(ctx context.Context) (workflowLease, error) {
	var lease workflowLease
	err := s.pool.QueryRow(ctx, `UPDATE channel_publication_workflows SET lease_until=clock_timestamp()+interval '60 seconds',
		attempts=attempts+1,started_at=COALESCE(started_at,clock_timestamp()),updated_at=clock_timestamp()
		WHERE id=(SELECT id FROM channel_publication_workflows
			WHERE state IN ('queued','preparing','publishing','allocating') AND (lease_until IS NULL OR lease_until<clock_timestamp())
			ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id::text`).Scan(&lease.id)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflowLease{}, nil
	}
	return lease, err
}

func (s *Service) advance(ctx context.Context, workflowID string) error {
	workflow, err := s.loadWorkflow(ctx, workflowID)
	if err != nil {
		return err
	}
	if workflow.state == "queued" {
		if err := s.setWorkflowState(ctx, workflowID, "preparing", ""); err != nil {
			return err
		}
	}
	version, err := s.productVersion(ctx, workflow.productID)
	if err != nil {
		return err
	}
	if version != workflow.productVersion {
		return s.blockStaleWorkflow(ctx, workflowID, workflow.productVersion, version)
	}
	channels, err := s.loadWorkerChannels(ctx, workflowID)
	if err != nil {
		return err
	}
	actorCtx := auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: workflow.actorID, Role: auth.RoleAdmin}})
	draftPending := false
	for _, channel := range channels {
		if channel.state != "queued" && channel.state != "preparing" {
			continue
		}
		_, pending, err := s.advanceDraft(actorCtx, workflow, channel)
		if err != nil {
			return err
		}
		draftPending = draftPending || pending
	}
	if draftPending {
		return nil
	}
	channels, err = s.loadWorkerChannels(ctx, workflowID)
	if err != nil {
		return err
	}
	draftStillRunning := false
	for _, channel := range channels {
		if channel.state == "queued" || channel.state == "preparing" {
			draftStillRunning = true
		}
	}
	if draftStillRunning {
		return nil
	}
	if err := s.setWorkflowState(ctx, workflowID, "publishing", ""); err != nil {
		return err
	}
	publishPending := false
	for _, channel := range channels {
		if channel.state != "prepared" && channel.state != "publishing" {
			continue
		}
		_, pending, err := s.advancePublish(actorCtx, workflow, channel)
		if err != nil {
			return err
		}
		publishPending = publishPending || pending
	}
	if publishPending {
		return nil
	}
	channels, err = s.loadWorkerChannels(ctx, workflowID)
	if err != nil {
		return err
	}
	for _, channel := range channels {
		if channel.state == "prepared" || channel.state == "publishing" || channel.state == "queued" || channel.state == "preparing" {
			return nil
		}
	}
	if workflow.state != "allocating" {
		if err := s.setWorkflowState(ctx, workflowID, "allocating", ""); err != nil {
			return err
		}
	}
	if s.allocation == nil || s.runner == nil {
		return s.failWorkflow(ctx, workflowID, "ALLOCATION_UNAVAILABLE", "Allocation orchestration is not available.", true)
	}
	return s.advanceAllocations(ctx, workflow, channels)
}

func (s *Service) advanceDraft(ctx context.Context, workflow workflowRow, channel channelRow) (bool, bool, error) {
	key := connectorRequestKey(workflow.id, channel.id, "draft", channel.attemptCount+1)
	if channel.draftRequestID == "" && channel.draftJobID == "" {
		// A verified existing listing needs no draft write. In particular a
		// WooCommerce draft write must never be used to prepare a live listing.
		if channel.code == "shopify" || channel.code == "woocommerce" {
			query := `SELECT EXISTS(SELECT 1 FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid
                AND product_version=$3 AND remote_product_id IS NOT NULL AND catalog_sync_state='verified'
                AND mapping_state IN ('mapped','verified') AND publication_state IN ('draft','published','unpublished'))`
			if channel.code == "woocommerce" {
				query = `SELECT EXISTS(SELECT 1 FROM woocommerce_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid
                    AND product_version=$3 AND remote_product_id IS NOT NULL AND catalog_sync_state='verified'
                    AND mapping_state='mapped' AND publication_state IN ('draft','published'))`
			}
			var verified bool
			if err := s.pool.QueryRow(ctx, query, channel.id, workflow.productID, workflow.productVersion).Scan(&verified); err != nil {
				return false, false, err
			}
			if verified {
				return s.markPrepared(ctx, workflow, channel, "existing")
			}
		}
		requestID, jobID, err := s.queueConnector(ctx, workflow, channel, "draft", key)
		if err != nil {
			return true, false, s.failChannel(ctx, workflow.id, channel.id, "DRAFT_QUEUE_FAILED", err)
		}
		if _, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state='preparing',
			draft_request_id=NULLIF($3,'')::uuid,draft_job_id=NULLIF($4,''),started_at=COALESCE(started_at,clock_timestamp()),updated_at=clock_timestamp()
			WHERE workflow_id=$1::uuid AND channel_id=$2::uuid`, workflow.id, channel.id, requestID, jobID); err != nil {
			return false, false, err
		}
		_ = s.event(ctx, workflow.id, channel.id, "draft_queued", "Channel draft was queued.", map[string]any{"request_id": requestID, "job_id": jobID})
		return true, true, nil
	}
	state, code, err := s.connectorState(ctx, channel, channel.draftRequestID, channel.draftJobID)
	if err != nil {
		return false, true, nil // read outage is unverified; leave the durable child untouched.
	}
	switch state {
	case "verified", "published", "succeeded":
		return s.markPrepared(ctx, workflow, channel, state)
	case "failed", "sync_failed", "conflict", "blocked", "superseded", "preflight_failed":
		if err := s.failChannelCode(ctx, workflow.id, channel.id, "DRAFT_"+code, "Draft could not be verified."); err != nil {
			return false, false, err
		}
		return true, false, nil
	default:
		return false, true, nil
	}
}

func (s *Service) markPrepared(ctx context.Context, workflow workflowRow, channel channelRow, state string) (bool, bool, error) {
	_, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state='prepared',prepared_at=COALESCE(prepared_at,clock_timestamp()),
			last_error_code=NULL,last_error_message=NULL,updated_at=clock_timestamp() WHERE workflow_id=$1::uuid AND channel_id=$2::uuid`, workflow.id, channel.id)
	if err == nil {
		_ = s.event(ctx, workflow.id, channel.id, "draft_verified", "Channel draft and mapping were verified.", map[string]any{"connector_state": state})
	}
	return true, false, err
}

func (s *Service) advancePublish(ctx context.Context, workflow workflowRow, channel channelRow) (bool, bool, error) {
	if channel.state == "prepared" && channel.publishRequestID == "" && channel.publishJobID == "" {
		version, err := s.productVersion(ctx, workflow.productID)
		if err != nil {
			return false, false, err
		}
		if version != workflow.productVersion {
			return false, false, s.blockStaleWorkflow(ctx, workflow.id, workflow.productVersion, version)
		}
		key := connectorRequestKey(workflow.id, channel.id, "publish", channel.attemptCount+1)
		requestID, jobID, err := s.queueConnector(ctx, workflow, channel, "publish", key)
		if err != nil {
			return true, false, s.failChannel(ctx, workflow.id, channel.id, "PUBLISH_QUEUE_FAILED", err)
		}
		if _, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state='publishing',
			publish_request_id=NULLIF($3,'')::uuid,publish_job_id=NULLIF($4,''),updated_at=clock_timestamp()
			WHERE workflow_id=$1::uuid AND channel_id=$2::uuid`, workflow.id, channel.id, requestID, jobID); err != nil {
			return false, false, err
		}
		_ = s.event(ctx, workflow.id, channel.id, "publish_queued", "Zero-stock publication was queued.", map[string]any{"request_id": requestID, "job_id": jobID})
		return true, true, nil
	}
	state, code, err := s.connectorState(ctx, channel, channel.publishRequestID, channel.publishJobID)
	if err != nil {
		return false, true, nil
	}
	switch state {
	case "published", "verified", "succeeded":
		_, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state='published',published_at=COALESCE(published_at,clock_timestamp()),
			last_error_code=NULL,last_error_message=NULL,updated_at=clock_timestamp() WHERE workflow_id=$1::uuid AND channel_id=$2::uuid`, workflow.id, channel.id)
		if err == nil {
			_ = s.event(ctx, workflow.id, channel.id, "publish_verified", "Zero-stock channel publication was independently verified.", map[string]any{"connector_state": state})
		}
		return true, false, err
	case "failed", "sync_failed", "conflict", "blocked", "superseded", "preflight_failed":
		if err := s.failChannelCode(ctx, workflow.id, channel.id, "PUBLISH_"+code, "Publication could not be verified."); err != nil {
			return false, false, err
		}
		return true, false, nil
	default:
		return false, true, nil
	}
}

func (s *Service) queueConnector(ctx context.Context, workflow workflowRow, channel channelRow, operation, key string) (string, string, error) {
	if err := s.ensureVersion(ctx, workflow); err != nil {
		return "", "", err
	}
	switch channel.code {
	case "tiki":
		// A forged/resumed workflow cannot bypass the same closed mutation boundary.
		return "", "", ErrBlocked
	case "shopify":
		if s.shopify == nil {
			return "", "", ErrUnavailable
		}
		op := publications.OperationDraft
		input := publications.ActionInput{ChannelID: channel.id, Operation: op, ExpectedProductVersion: workflow.productVersion}
		if operation == "publish" {
			op = publications.OperationPublish
			input.Operation, input.Confirm, input.PublicationID = op, true, channel.configuration.PublicationID
		}
		result, err := s.shopify.Create(ctx, workflow.productID, key, input)
		if err != nil {
			return "", "", err
		}
		return result.ID, result.ShopifyJobID, nil
	case "ebay":
		if s.ebay == nil || channel.configuration.EbaySpec == nil {
			return "", "", ErrUnavailable
		}
		op := ebay.EbayProductDraft
		if operation == "publish" {
			op = ebay.EbayProductPublish
		}
		job, err := s.ebay.Queue(ctx, channel.id, workflow.productID, key, ebay.EbayProductActionInput{
			Operation: op, ExpectedProductVersion: workflow.productVersion, Confirm: true, Spec: *channel.configuration.EbaySpec,
		})
		if err != nil {
			return "", "", err
		}
		return "", job.ID, nil
	case "woocommerce":
		if s.woo == nil {
			return "", "", ErrUnavailable
		}
		op := woocommerce.WooProductDraft
		if operation == "publish" {
			op = woocommerce.WooProductPublish
		}
		job, err := s.woo.Queue(ctx, workflow.productID, key, woocommerce.WooProductActionInput{
			Operation: op, ExpectedProductVersion: workflow.productVersion, Confirm: true,
		})
		if err != nil {
			return "", "", err
		}
		return "", job.ID, nil
	default:
		return "", "", ErrInvalid
	}
}

func (s *Service) connectorState(ctx context.Context, channel channelRow, requestID, jobID string) (state, errorCode string, err error) {
	switch channel.code {
	case "shopify":
		if requestID == "" {
			return "", "", ErrNotFound
		}
		err = s.pool.QueryRow(ctx, `SELECT state,COALESCE(last_error_code,'') FROM channel_publication_requests WHERE id=$1::uuid`, requestID).
			Scan(&state, &errorCode)
	case "ebay":
		err = s.pool.QueryRow(ctx, `SELECT state,COALESCE(safe_error_code,'') FROM ebay_product_sync_jobs WHERE id=$1::uuid`, jobID).
			Scan(&state, &errorCode)
	case "woocommerce":
		err = s.pool.QueryRow(ctx, `SELECT state,COALESCE(safe_error_code,'') FROM woocommerce_product_sync_jobs WHERE id=$1::uuid`, jobID).
			Scan(&state, &errorCode)
	default:
		err = ErrInvalid
	}
	return
}

func (s *Service) advanceAllocations(ctx context.Context, workflow workflowRow, channels []channelRow) error {
	variants, err := s.loadWorkerVariants(ctx, workflow.id)
	if err != nil {
		return err
	}
	publishedChannels := make(map[string]bool, len(channels))
	failedChannels := false
	for _, channel := range channels {
		if channel.state == "published" || channel.state == "allocating" || channel.state == "verified" {
			publishedChannels[channel.id] = true
		}
		if channel.state == "failed" || channel.state == "blocked" {
			failedChannels = true
		}
	}
	anyBlocked, anyFailure := false, failedChannels
	for _, variant := range variants {
		if variant.allocationState == "verified" || variant.allocationState == "failed" || variant.allocationState == "blocked" {
			continue
		}
		state, err := s.advanceVariantAllocation(ctx, workflow, variant, publishedChannels)
		if err != nil {
			return err
		}
		switch state {
		case "verified":
		case "blocked":
			anyBlocked = true
		case "failed":
			anyFailure = true
		default:
			return nil
		}
	}
	// Re-read after one or more steps; a plan may have completed or become blocked in this pass.
	variants, err = s.loadWorkerVariants(ctx, workflow.id)
	if err != nil {
		return err
	}
	allDone := true
	for _, variant := range variants {
		if variant.allocationState != "verified" && variant.allocationState != "failed" && variant.allocationState != "blocked" {
			allDone = false
		}
		anyBlocked = anyBlocked || variant.allocationState == "blocked"
		anyFailure = anyFailure || variant.allocationState == "failed"
	}
	if !allDone {
		return nil
	}
	if err := s.excludeUnselectedJoiningListings(ctx, workflow.id); err != nil {
		return err
	}
	if anyBlocked {
		return s.finishWorkflow(ctx, workflow.id, "blocked", "ALLOCATION_BLOCKED")
	}
	if anyFailure {
		state := "partial_failure"
		if len(publishedChannels) == 0 {
			state = "failed"
		}
		return s.finishWorkflow(ctx, workflow.id, state, "CHANNEL_OR_ALLOCATION_FAILED")
	}
	for _, channel := range channels {
		if channel.state == "published" || channel.state == "allocating" {
			if _, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state='verified',verified_at=COALESCE(verified_at,clock_timestamp()),
				finished_at=COALESCE(finished_at,clock_timestamp()),updated_at=clock_timestamp() WHERE workflow_id=$1::uuid AND channel_id=$2::uuid`, workflow.id, channel.id); err != nil {
				return err
			}
		}
	}
	return s.finishWorkflow(ctx, workflow.id, "completed", "")
}

func (s *Service) excludeUnselectedJoiningListings(ctx context.Context, workflowID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE channel_listings l SET allocation_state='excluded',target_quantity=NULL,
		target_version=0,target_allocation_revision=0,target_at=NULL,updated_at=clock_timestamp()
		FROM channel_publication_workflow_channels c,products p,product_variants v
		WHERE c.workflow_id=$1::uuid AND c.state IN ('published','allocating','verified')
		AND l.channel_id=c.channel_id AND p.id=(SELECT product_id FROM channel_publication_workflows WHERE id=$1::uuid)
		AND v.id=l.variant_id AND v.product_id=p.id
		AND l.allocation_state='joining'
		AND NOT EXISTS(SELECT 1 FROM channel_publication_workflow_variants selected
			WHERE selected.workflow_id=$1::uuid AND selected.variant_id=v.id)`, workflowID)
	return err
}

func (s *Service) advanceVariantAllocation(ctx context.Context, workflow workflowRow, variant variantRow, publishedChannels map[string]bool) (string, error) {
	if variant.planID == "" {
		version, err := s.productVersion(ctx, workflow.productID)
		if err != nil {
			return "", err
		}
		var liveCore, liveRevision int64
		err = s.pool.QueryRow(ctx, `SELECT b.version,COALESCE(v.current_revision,0) FROM inventory_balances b
			LEFT JOIN variant_allocation_state v ON v.variant_id=b.variant_id WHERE b.variant_id=$1::uuid`, variant.id).Scan(&liveCore, &liveRevision)
		if err != nil {
			return "", err
		}
		if version != workflow.productVersion || liveCore != variant.coreVersion || liveRevision != variant.allocationRevision {
			_, _ = s.pool.Exec(ctx, `UPDATE channel_publication_workflow_variants SET allocation_state='blocked',last_error_code='STALE_ALLOCATION_SNAPSHOT',
				last_error_message='Core inventory or allocation revision changed after confirmation.',updated_at=clock_timestamp()
				WHERE workflow_id=$1::uuid AND variant_id=$2::uuid`, workflow.id, variant.id)
			_ = s.event(ctx, workflow.id, "", "allocation_blocked", "A confirmed allocation snapshot became stale.", map[string]any{
				"variant_id": variant.id, "expected_core_version": variant.coreVersion, "actual_core_version": liveCore,
				"expected_allocation_revision": variant.allocationRevision, "actual_allocation_revision": liveRevision,
			})
			return "blocked", nil
		}
		listingIDs, err := s.participatingListingIDs(ctx, variant.id, publishedChannels)
		if err != nil {
			return "", err
		}
		if len(publishedChannels) == 0 {
			return "failed", s.setVariantState(ctx, workflow.id, variant.id, "failed", "NO_PUBLISHED_CHANNEL")
		}
		if len(listingIDs) == 0 {
			return "blocked", s.setVariantState(ctx, workflow.id, variant.id, "blocked", "PUBLISHED_LISTING_MISSING")
		}
		var planID string
		var planStatus string
		var canExecute bool
		err = s.pool.QueryRow(ctx, `SELECT id::text,status,can_execute FROM allocation_plans
			WHERE publication_workflow_id=$1::uuid AND variant_id=$2::uuid AND publication_workflow_generation=$3`,
			workflow.id, variant.id, variant.generation).Scan(&planID, &planStatus, &canExecute)
		if errors.Is(err, pgx.ErrNoRows) {
			// Resolve the effective policy, including any policy applied since a prior
			// generation. Never reapply stale weights on a channel retry.
			plan, err := s.allocation.PreviewAllocation(ctx, syncing.AllocationPreviewRequest{VariantID: variant.id,
				ListingIDs: listingIDs, WorkflowID: workflow.id, WorkflowGeneration: variant.generation})
			if err != nil {
				return "", err
			}
			planID, planStatus, canExecute = plan.ID, plan.Status, plan.CanExecute
			if plan.CoreVersion != variant.coreVersion || plan.BaseAllocationRevision != variant.allocationRevision {
				canExecute = false
			}
		} else if err != nil {
			return "", err
		}
		// Also validate a plan recovered after a worker restart. Failed channels may
		// be absent, but a successful channel must have a real participating target.
		var matches bool
		channelIDs := make([]string, 0, len(publishedChannels))
		for id := range publishedChannels {
			channelIDs = append(channelIDs, id)
		}
		err = s.pool.QueryRow(ctx, `SELECT p.core_version=w.core_version AND p.base_allocation_revision=w.allocation_revision
            AND (w.confirmed_policy_type IS NULL OR w.allocation_generation>1 OR (
                p.policy_type=w.confirmed_policy_type AND p.policy_weights=w.policy_weights
                AND p.online_budget-p.held_online=w.confirmed_online AND p.pos_revision=w.confirmed_pos_revision
                AND NOT EXISTS (
                    SELECT FROM allocation_plan_items i WHERE i.plan_id=p.id AND i.will_participate
                    AND NOT EXISTS (SELECT FROM jsonb_array_elements(w.preview_items) expected
                        WHERE expected->>'channel_id'=i.channel_id::text
                        AND (expected->>'proposed_target')::bigint=i.proposed_quantity))))
            AND NOT EXISTS (SELECT FROM unnest($2::uuid[]) c(id) WHERE NOT EXISTS (
                SELECT FROM allocation_plan_items i WHERE i.plan_id=p.id AND i.channel_id=c.id AND i.will_participate))
            FROM allocation_plans p JOIN channel_publication_workflow_variants w
            ON w.workflow_id=p.publication_workflow_id AND w.variant_id=p.variant_id WHERE p.id=$1::uuid`,
			planID, channelIDs).Scan(&matches)
		if err != nil {
			return "", err
		}
		canExecute = canExecute && matches
		if _, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_variants SET allocation_plan_id=$3::uuid,
			allocation_state=CASE WHEN $4 THEN 'projected' ELSE 'blocked' END,
			last_error_code=CASE WHEN $4 THEN NULL ELSE 'ALLOCATION_PLAN_NOT_EXECUTABLE' END,
			last_error_message=CASE WHEN $4 THEN NULL ELSE 'Allocation plan failed its readiness or version checks.' END,
			updated_at=clock_timestamp() WHERE workflow_id=$1::uuid AND variant_id=$2::uuid`, workflow.id, variant.id, planID, canExecute); err != nil {
			return "", err
		}
		_ = s.event(ctx, workflow.id, "", "allocation_plan_created", "A tagged allocation plan was created for the confirmed workflow.", map[string]any{
			"variant_id": variant.id, "plan_id": planID, "generation": variant.generation, "status": planStatus, "can_execute": canExecute,
		})
		if !canExecute {
			return "blocked", nil
		}
	} else {
		var planStatus string
		var canExecute bool
		if err := s.pool.QueryRow(ctx, `SELECT status,can_execute FROM allocation_plans WHERE id=$1::uuid`, variant.planID).Scan(&planStatus, &canExecute); err != nil {
			return "", err
		}
		if planStatus == "projected" {
			if !canExecute {
				return "blocked", s.setVariantState(ctx, workflow.id, variant.id, "blocked", "ALLOCATION_PLAN_NOT_EXECUTABLE")
			}
			if _, err := s.runner.StartAllocation(ctx, variant.planID); err != nil {
				if errors.Is(err, syncing.ErrAllocationPlanBlocked) || errors.Is(err, syncing.ErrAllocationPlanConflict) {
					return "blocked", s.setVariantState(ctx, workflow.id, variant.id, "blocked", "ALLOCATION_START_BLOCKED")
				}
				return "", err
			}
			if err := s.setVariantState(ctx, workflow.id, variant.id, "applying", ""); err != nil {
				return "", err
			}
			_ = s.event(ctx, workflow.id, "", "allocation_started", "Allocation execution started after zero-stock publication verification.", map[string]any{"variant_id": variant.id, "plan_id": variant.planID})
			return "applying", nil
		}
		execution, err := s.runner.GetAllocationExecution(ctx, variant.planID)
		if err != nil {
			return "", err
		}
		switch execution.Status {
		case "completed":
			if err := s.setVariantState(ctx, workflow.id, variant.id, "verified", ""); err != nil {
				return "", err
			}
			_ = s.event(ctx, workflow.id, "", "allocation_verified", "All selected and continuing listing targets were verified.", map[string]any{
				"variant_id": variant.id, "plan_id": variant.planID, "core_version": execution.CoreVersion,
				"allocation_revision": execution.AllocationRevision, "steps": execution.Steps,
			})
			return "verified", nil
		case "paused", "blocked":
			code := "ALLOCATION_" + strings.ToUpper(execution.Status)
			if err := s.setVariantState(ctx, workflow.id, variant.id, "blocked", code); err != nil {
				return "", err
			}
			_ = s.event(ctx, workflow.id, "", "allocation_blocked", "Allocation stopped after remote state changed or a safety check failed; review the plan before creating a new one.", map[string]any{"variant_id": variant.id, "plan_id": variant.planID, "execution": execution})
			return "blocked", nil
		case "failed", "superseded":
			code := "ALLOCATION_" + strings.ToUpper(execution.Status)
			if err := s.setVariantState(ctx, workflow.id, variant.id, "failed", code); err != nil {
				return "", err
			}
			_ = s.event(ctx, workflow.id, "", "allocation_failed", "Allocation execution did not complete safely.", map[string]any{"variant_id": variant.id, "plan_id": variant.planID, "execution": execution})
			return "failed", nil
		default:
			return "applying", nil
		}
	}
	return "projected", nil
}

func (s *Service) participatingListingIDs(ctx context.Context, variantID string, published map[string]bool) ([]string, error) {
	channelIDs := make([]string, 0, len(published))
	for id := range published {
		channelIDs = append(channelIDs, id)
	}
	rows, err := s.pool.Query(ctx, `SELECT l.id::text FROM channel_listings l
		WHERE l.variant_id=$1::uuid AND l.listed AND (
			l.allocation_state='participating' OR (l.allocation_state='joining' AND l.channel_id=ANY($2::uuid[])))
		ORDER BY l.id`, variantID, channelIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Service) loadWorkflow(ctx context.Context, id string) (workflowRow, error) {
	var item workflowRow
	err := s.pool.QueryRow(ctx, `SELECT id::text,product_id::text,actor_user_id::text,product_version,state
		FROM channel_publication_workflows WHERE id=$1::uuid`, id).Scan(&item.id, &item.productID, &item.actorID, &item.productVersion, &item.state)
	return item, err
}

func (s *Service) loadWorkerChannels(ctx context.Context, workflowID string) ([]channelRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT channel_id::text,channel_code,state,configuration,
		COALESCE(draft_request_id::text,''),COALESCE(draft_job_id,''),COALESCE(publish_request_id::text,''),COALESCE(publish_job_id,''),attempt_count
		FROM channel_publication_workflow_channels WHERE workflow_id=$1::uuid ORDER BY position`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]channelRow, 0)
	for rows.Next() {
		var item channelRow
		var configuration []byte
		if err := rows.Scan(&item.id, &item.code, &item.state, &configuration, &item.draftRequestID, &item.draftJobID,
			&item.publishRequestID, &item.publishJobID, &item.attemptCount); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(configuration, &item.configuration); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Service) loadWorkerVariants(ctx context.Context, workflowID string) ([]variantRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT variant_id::text,sku,on_hand,reserved,safety_buffer,available_to_sell,core_version,allocation_revision,
		COALESCE(allocation_plan_id::text,''),allocation_state,allocation_generation
		FROM channel_publication_workflow_variants WHERE workflow_id=$1::uuid ORDER BY sku,variant_id`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]variantRow, 0)
	for rows.Next() {
		var item variantRow
		if err := rows.Scan(&item.id, &item.sku, &item.onHand, &item.reserved, &item.safety, &item.ats, &item.coreVersion,
			&item.allocationRevision, &item.planID, &item.allocationState, &item.generation); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Service) ensureVersion(ctx context.Context, workflow workflowRow) error {
	version, err := s.productVersion(ctx, workflow.productID)
	if err != nil {
		return err
	}
	if version != workflow.productVersion {
		return fmt.Errorf("%w: expected product version %d, got %d", ErrStaleProductVersion, workflow.productVersion, version)
	}
	return nil
}

func (s *Service) setWorkflowState(ctx context.Context, id, state, errorCode string) error {
	_, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflows SET state=$2,last_error_code=NULLIF($3,''),updated_at=clock_timestamp()
		WHERE id=$1::uuid`, id, state, errorCode)
	return err
}

func (s *Service) setVariantState(ctx context.Context, workflowID, variantID, state, errorCode string) error {
	_, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_variants SET allocation_state=$3,
		last_error_code=NULLIF($4,''),last_error_message=NULLIF($4,''),updated_at=clock_timestamp()
		WHERE workflow_id=$1::uuid AND variant_id=$2::uuid`, workflowID, variantID, state, errorCode)
	return err
}

func (s *Service) failChannel(ctx context.Context, workflowID, channelID, code string, cause error) error {
	if cause != nil {
		code = code + "_" + safeErrorCode(cause)
	}
	return s.failChannelCode(ctx, workflowID, channelID, code, "Channel operation could not be queued.")
}

func (s *Service) failChannelCode(ctx context.Context, workflowID, channelID, code, message string) error {
	code = truncateErrorCode(code)
	_, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state='failed',last_error_code=$3,last_error_message=$4,
		finished_at=clock_timestamp(),updated_at=clock_timestamp() WHERE workflow_id=$1::uuid AND channel_id=$2::uuid`, workflowID, channelID, code, message)
	if err == nil {
		_ = s.event(ctx, workflowID, channelID, "channel_failed", message, map[string]any{"error_code": code})
	}
	return err
}

func (s *Service) blockStaleWorkflow(ctx context.Context, workflowID string, expected, actual int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflow_channels SET state='blocked',last_error_code='STALE_PRODUCT_VERSION',
		last_error_message='Product changed after this workflow was confirmed.',finished_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE workflow_id=$1::uuid AND state IN ('queued','preparing','prepared','publishing')`, workflowID)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE channel_publication_workflows SET state='blocked',last_error_code='STALE_PRODUCT_VERSION',
		finished_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, workflowID)
	if err == nil {
		_ = s.event(ctx, workflowID, "", "workflow_blocked", "The Core product version changed after confirmation; no further connector writes will be queued.",
			map[string]any{"expected_product_version": expected, "actual_product_version": actual})
	}
	return err
}

func (s *Service) failWorkflow(ctx context.Context, workflowID, code, message string, blocked bool) error {
	state := "failed"
	if blocked {
		state = "blocked"
	}
	return s.finishWorkflowWithMessage(ctx, workflowID, state, code, message)
}

func (s *Service) finishWorkflow(ctx context.Context, workflowID, state, code string) error {
	return s.finishWorkflowWithMessage(ctx, workflowID, state, code, "")
}

func (s *Service) finishWorkflowWithMessage(ctx context.Context, workflowID, state, code, message string) error {
	_, err := s.pool.Exec(ctx, `UPDATE channel_publication_workflows SET state=$2,last_error_code=NULLIF($3,''),
		finished_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, workflowID, state, code)
	if err == nil {
		_ = s.event(ctx, workflowID, "", "workflow_"+state, message, map[string]any{"error_code": code})
	}
	return err
}

func (s *Service) event(ctx context.Context, workflowID, channelID, eventType, message string, evidence any) error {
	raw, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO channel_publication_workflow_events(workflow_id,channel_id,event_type,message,evidence)
		VALUES($1::uuid,NULLIF($2,'')::uuid,$3,$4,$5::jsonb)`, workflowID, channelID, eventType, message, string(raw))
	return err
}

func connectorRequestKey(workflowID, channelID, operation string, attempt int) string {
	key := fmt.Sprintf("%s:%s:%s:%d", workflowID, channelID, operation, attempt)
	if len(key) > 128 {
		return key[:128]
	}
	return key
}

func safeErrorCode(err error) string {
	if errors.Is(err, ErrStaleProductVersion) {
		return "STALE_PRODUCT_VERSION"
	}
	return "REJECTED"
}

func truncateErrorCode(value string) string {
	value = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(value), " ", "_"))
	if value == "" {
		return "WORKFLOW_FAILED"
	}
	if len(value) > 48 {
		return value[:48]
	}
	return value
}
