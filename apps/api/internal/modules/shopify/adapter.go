package shopify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type ShopifyAdapter struct {
	config config.ShopifyConfig
	client *APIClient
	repo   *Repository
}

func NewAdapter(cfg config.ShopifyConfig, pool *pgxpool.Pool) *ShopifyAdapter {
	return NewAdapterWithClient(cfg, NewAPIClientWithCoordinator(cfg, NewPostgresRateCoordinator(pool)), NewRepository(pool))
}

func NewAdapterWithClient(cfg config.ShopifyConfig, client *APIClient, repo *Repository) *ShopifyAdapter {
	return &ShopifyAdapter{config: cfg, client: client, repo: repo}
}

func (a *ShopifyAdapter) Client() *APIClient { return a.client }

func (a *ShopifyAdapter) Connect(ctx context.Context) error {
	if a == nil || !a.config.Enabled || a.client == nil || a.repo == nil {
		return ErrShopifyNotConnected
	}
	return a.verifyAndRegister(ctx, true)
}

func (a *ShopifyAdapter) Verify(ctx context.Context) error {
	if a == nil || !a.config.Enabled || a.client == nil || a.repo == nil {
		return ErrShopifyNotConnected
	}
	if _, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain); err != nil {
		return err
	}
	return a.verifyAndRegister(ctx, false)
}

func (a *ShopifyAdapter) verifyAndRegister(ctx context.Context, allowRegister bool) error {
	info, err := a.client.Shop(ctx)
	if err != nil {
		a.recordFailure(ctx, err)
		return err
	}
	if !strings.EqualFold(info.MyshopifyDomain, a.config.ShopDomain) {
		err := &ClientError{Code: "API_REJECTED"}
		a.recordFailure(ctx, err)
		return err
	}
	if info.Plan.PartnerDevelopment == nil || !*info.Plan.PartnerDevelopment {
		err := &ClientError{Code: "SHOP_NOT_DEVELOPMENT_STORE"}
		a.recordFailure(ctx, err)
		return err
	}
	if err := a.client.requireScopes(ctx, "read_products", "read_inventory"); err != nil {
		a.recordFailure(ctx, err)
		return err
	}
	if a.config.CanWriteInventory() {
		if err := a.client.requireScopes(ctx, "write_inventory"); err != nil {
			a.recordFailure(ctx, err)
			return err
		}
	}
	if a.config.ProductWriteEnabled {
		if err := a.client.requireScopes(ctx, "write_products"); err != nil {
			a.recordFailure(ctx, err)
			return err
		}
	}
	webhookStatus, webhookErr := a.ensureWebhooks(ctx)
	if webhookErr != nil {
		webhookStatus = "error"
	}
	if !allowRegister {
		if _, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain); err != nil {
			a.recordFailure(ctx, err)
			return err
		}
	}
	if _, err := a.repo.Register(ctx, info, a.config, webhookStatus); err != nil {
		a.recordFailure(ctx, err)
		return err
	}
	if err := a.repo.MarkVerified(ctx, a.config.ShopDomain); err != nil {
		return err
	}
	if webhookErr != nil {
		return webhookErr
	}
	return nil
}

func (a *ShopifyAdapter) ensureWebhooks(ctx context.Context) (string, error) {
	if a.config.WebhookPublicURL == "" {
		return "unconfigured", nil
	}
	// Order, product and inventory events are received durably and then reconciled
	// against bounded read-backs. External catalog/inventory edits never write Core.
	needed := map[string]bool{"ORDERS_CREATE": false, "ORDERS_CANCELLED": false,
		"ORDERS_UPDATED": false, "APP_UNINSTALLED": false,
		"PRODUCTS_CREATE": false, "PRODUCTS_UPDATE": false, "PRODUCTS_DELETE": false,
		"INVENTORY_LEVELS_UPDATE": false, "INVENTORY_ITEMS_UPDATE": false}
	existing, err := a.listWebhookSubscriptions(ctx)
	if err != nil {
		var apiErr *ClientError
		if errors.As(err, &apiErr) && apiErr.Code == "MISSING_SCOPE" {
			return "scope_missing", nil
		}
		return "error", err
	}
	for _, sub := range existing {
		if _, supported := needed[sub.Topic]; supported && sub.URI == a.config.WebhookPublicURL {
			needed[sub.Topic] = true
		}
	}
	missing := false
	for _, found := range needed {
		missing = missing || !found
	}
	if !missing {
		return "configured", nil
	}
	if err := a.client.requireScopes(ctx, "read_orders", "read_products", "read_inventory"); err != nil {
		return "scope_missing", nil
	}
	pcdRequired := false
	for topic, found := range needed {
		if found {
			continue
		}
		var result struct {
			WebhookSubscriptionCreate struct {
				Subscription *struct {
					ID string `json:"id"`
				} `json:"webhookSubscription"`
				UserErrors []webhookUserError `json:"userErrors"`
			} `json:"webhookSubscriptionCreate"`
		}
		const mutation = `mutation OctoFlowWebhookSubscription($topic: WebhookSubscriptionTopic!, $webhookSubscription: WebhookSubscriptionInput!) {
  webhookSubscriptionCreate(topic: $topic, webhookSubscription: $webhookSubscription) {
    webhookSubscription { id }
    userErrors { field message }
  }
}`
		variables := map[string]any{"topic": topic, "webhookSubscription": map[string]any{"uri": a.config.WebhookPublicURL, "format": "JSON"}}
		if err := a.client.mutation(ctx, mutation, variables, false, &result); err != nil {
			// An acknowledgement can be lost after Shopify created the subscription. Read back
			// before reporting failure so the next verify does not create a duplicate.
			current, readErr := a.listWebhookSubscriptions(ctx)
			if readErr == nil && webhookFound(current, topic, a.config.WebhookPublicURL) {
				continue
			}
			return "error", err
		}
		if len(result.WebhookSubscriptionCreate.UserErrors) > 0 || result.WebhookSubscriptionCreate.Subscription == nil {
			current, readErr := a.listWebhookSubscriptions(ctx)
			if readErr == nil && webhookFound(current, topic, a.config.WebhookPublicURL) {
				continue
			}
			if webhookRequiresProtectedCustomerData(result.WebhookSubscriptionCreate.UserErrors) {
				// Shopify blocks order topics until the app is approved for protected
				// customer data. This is not a scope problem and must stay distinct so
				// the operator sees the real next step instead of a generic API error.
				// Keep trying the remaining topics so product and inventory webhooks
				// are still created while order topics wait for approval.
				pcdRequired = true
				continue
			}
			return "error", &ClientError{Code: "API_REJECTED"}
		}
	}
	if pcdRequired {
		return "pcd_required", nil
	}
	current, err := a.listWebhookSubscriptions(ctx)
	if err != nil {
		return "error", err
	}
	for topic := range needed {
		if !webhookFound(current, topic, a.config.WebhookPublicURL) {
			return "error", &ClientError{Code: "API_REJECTED"}
		}
	}
	return "configured", nil
}

type webhookSubscription struct {
	Topic string `json:"topic"`
	URI   string `json:"uri"`
}

type webhookUserError struct {
	Message string `json:"message"`
}

func webhookRequiresProtectedCustomerData(errors []webhookUserError) bool {
	for _, item := range errors {
		if strings.Contains(strings.ToLower(item.Message), "protected customer data") {
			return true
		}
	}
	return false
}

const webhookSubscriptionsQuery = `query OctoFlowWebhookSubscriptions($first: Int!, $after: String) {
  webhookSubscriptions(first: $first, after: $after) {
    pageInfo { hasNextPage endCursor }
    nodes { topic uri }
  }
}`

func (a *ShopifyAdapter) listWebhookSubscriptions(ctx context.Context) ([]webhookSubscription, error) {
	out := make([]webhookSubscription, 0)
	cursor := ""
	for {
		var result struct {
			WebhookSubscriptions struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []webhookSubscription `json:"nodes"`
			} `json:"webhookSubscriptions"`
		}
		variables := map[string]any{"first": 100, "after": nil}
		if cursor != "" {
			variables["after"] = cursor
		}
		if err := a.client.query(ctx, webhookSubscriptionsQuery, variables, &result); err != nil {
			return nil, err
		}
		out = append(out, result.WebhookSubscriptions.Nodes...)
		if !result.WebhookSubscriptions.PageInfo.HasNextPage {
			return out, nil
		}
		cursor = result.WebhookSubscriptions.PageInfo.EndCursor
		if cursor == "" {
			return nil, &ClientError{Code: "API_REJECTED"}
		}
	}
}

func webhookFound(subscriptions []webhookSubscription, topic, uri string) bool {
	for _, sub := range subscriptions {
		if sub.Topic == topic && sub.URI == uri {
			return true
		}
	}
	return false
}

func (a *ShopifyAdapter) PublicationVisibility(ctx context.Context, channelID, productID, publicationID string) (string, bool, error) {
	if !productGIDPattern.MatchString(productID) || !publicationGIDPattern.MatchString(publicationID) {
		return "", false, &ClientError{Code: "API_REJECTED"}
	}
	if _, err := a.Channel(ctx, channelID); err != nil {
		return "", false, err
	}
	state, err := a.client.readPublishableState(ctx, productID, publicationID)
	return state.Status, state.PublishedOnPublication, err
}

func (a *ShopifyAdapter) ProductVariants(ctx context.Context, after string, limit int) (ProductVariantPage, error) {
	connection, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain)
	if err != nil {
		return ProductVariantPage{}, err
	}
	if _, err := a.Channel(ctx, connection.ChannelID); err != nil {
		return ProductVariantPage{}, err
	}
	return a.client.ListProductVariants(ctx, after, limit)
}

func (a *ShopifyAdapter) ImportMappings(ctx context.Context) (MappingImportResult, error) {
	if a == nil || !a.config.Enabled || a.client == nil || a.repo == nil || a.config.LocationGID == "" {
		return MappingImportResult{}, &ClientError{Code: "API_REJECTED"}
	}
	connection, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain)
	if err != nil {
		return MappingImportResult{}, err
	}
	if _, err := a.Channel(ctx, connection.ChannelID); err != nil {
		return MappingImportResult{}, err
	}
	shop, err := a.client.Shop(ctx)
	if err != nil {
		a.recordFailure(ctx, err)
		return MappingImportResult{}, err
	}
	if !strings.EqualFold(shop.MyshopifyDomain, connection.Domain) || shop.ID != connection.ShopGID {
		err = ErrShopMappingConflict
		a.recordFailure(ctx, err)
		return MappingImportResult{}, err
	}
	if shop.Plan.PartnerDevelopment == nil || !*shop.Plan.PartnerDevelopment {
		err = &ClientError{Code: "SHOP_NOT_DEVELOPMENT_STORE"}
		a.recordFailure(ctx, err)
		return MappingImportResult{}, err
	}
	if err := a.client.requireScopes(ctx, "read_products", "read_inventory", "read_locations"); err != nil {
		a.recordFailure(ctx, err)
		return MappingImportResult{}, err
	}
	if _, err := a.client.InventoryLocation(ctx, a.config.LocationGID); err != nil {
		a.recordFailure(ctx, err)
		return MappingImportResult{}, err
	}
	variants, err := a.client.AllProductVariants(ctx)
	if err != nil {
		a.recordFailure(ctx, err)
		return MappingImportResult{}, err
	}
	result, err := ImportMappings(ctx, a.repo.pool, connection.ChannelID, connection.Domain, shop.ID, a.config.LocationGID, variants)
	if err != nil {
		a.recordFailure(ctx, err)
		return MappingImportResult{}, err
	}
	return result, nil
}

func (a *ShopifyAdapter) Channel(ctx context.Context, channelID string) (string, error) {
	if a == nil || !a.config.Enabled || a.repo == nil || a.client == nil {
		return "", syncing.ErrUnavailable
	}
	connection, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain)
	if err != nil {
		return "", &syncing.RefusedError{Channel: "shopify", Reason: "Shopify store is not verified"}
	}
	if connection.ChannelID != channelID {
		return "", &syncing.RefusedError{Channel: "shopify", Reason: "Shopify channel does not match the verified store"}
	}
	var status, environment string
	if err := a.repo.pool.QueryRow(ctx, `SELECT status,environment FROM channels WHERE id=$1::uuid AND code='shopify'`, channelID).
		Scan(&status, &environment); err != nil {
		return "", err
	}
	if environment != "sandbox" {
		return "", &syncing.RefusedError{Channel: "shopify", Reason: "Shopify channel is not connected to its Dev Store"}
	}
	if status != "connected" {
		// A failed inventory or product request can mark a valid connection as errored.
		// Recover by verifying the shop identity and scopes instead of waiting for an
		// operator to open the channel page and press the connection check.
		if status != "error" {
			return "", &syncing.RefusedError{Channel: "shopify", Reason: "Shopify channel is not connected to its Dev Store"}
		}
		if err := a.Verify(ctx); err != nil {
			return "", err
		}
	}
	if _, _, err := a.client.getToken(ctx); err != nil {
		a.recordFailure(ctx, err)
		return "", err
	}
	return "shopify", nil
}

func (a *ShopifyAdapter) Push(ctx context.Context, req syncing.PushRequest) (syncing.PushResult, error) {
	if a != nil && a.repo != nil {
		ctx = writegate.Bind(ctx, a.repo.pool, writegate.Target{ChannelID: req.ChannelID, ListingID: req.ListingID, VariantID: req.VariantID})
	}
	if _, err := a.Channel(ctx, req.ChannelID); err != nil {
		return blockedEvidenceResult("CHANNEL_UNAVAILABLE"), err
	}
	if !a.config.CanWriteInventory() {
		return blockedEvidenceResult("WRITE_DISABLED"), &syncing.RefusedError{Channel: "shopify", Reason: "Shopify inventory writes are disabled"}
	}
	record, err := a.repo.Listing(ctx, req.ListingID)
	if err != nil {
		return blockedEvidenceResult("MAPPING_UNAVAILABLE"), &syncing.RefusedError{Channel: "shopify", Reason: "Shopify listing mapping is unavailable"}
	}
	if record.ChannelID != req.ChannelID || record.ChannelCode != "shopify" || record.Environment != "sandbox" ||
		record.CoreSKU != req.SKU ||
		(req.VariantID != "" && req.VariantID != record.VariantID) ||
		record.ChannelStatus != "connected" || !record.ListingActive || !record.VariantActive || record.ProductStatus != "active" ||
		record.QuantityBasis != "ats" || record.ShopDomain != a.config.ShopDomain || record.ExternalSKU != req.ExternalSKU ||
		record.ExternalVariantID == "" || record.InventoryItemGID == "" ||
		!record.InventoryTrackedOK || !record.InventoryTracked || record.LocationGID != a.config.LocationGID {
		return blockedEvidenceResult("MAPPING_INVALID"), &syncing.RefusedError{Channel: "shopify", Reason: "Shopify listing identifiers, tracking, or configured location do not match the verified mapping"}
	}
	if req.Quantity < 0 || req.Version < 1 {
		return blockedEvidenceResult("TARGET_INVALID"), &syncing.RefusedError{Channel: "shopify", Reason: "Shopify target quantity is invalid"}
	}
	guardTx, err := a.repo.LockInventoryWrite(ctx, req.ChannelID, req.ListingID)
	if err != nil {
		return evidenceResult("UNVERIFIED", "ORDER_STATE_UNAVAILABLE"), err
	}
	defer func() { _ = guardTx.Rollback(context.Background()) }()
	core, targetVersion, pushed, ats, targetQuantity, targetRevision, currentRevision, allocationCoreVersion, err := a.repo.CoreSnapshot(ctx, req.ListingID)
	if err != nil {
		return evidenceResult("UNVERIFIED", "CORE_SNAPSHOT_UNAVAILABLE"), err
	}
	if core < 1 || targetVersion < 0 || pushed < 0 || req.Version < core || req.Version < targetVersion || req.Version < pushed {
		return evidenceResult("SUPERSEDED", "VERSION_SUPERSEDED"), &syncing.SupersededError{Channel: "shopify", Reason: "a newer Core inventory version already exists"}
	}
	if req.Version != core || targetVersion != core || targetQuantity < 0 || req.Quantity != targetQuantity || req.Quantity > ats ||
		targetRevision != req.AllocationRevision || currentRevision != req.AllocationRevision || allocationCoreVersion != req.Version {
		return blockedEvidenceResult("ALLOCATION_INVALID"), &syncing.RefusedError{Channel: "shopify", Reason: "Shopify target is not a current Core allocation"}
	}
	before, err := a.readStockRecordPhase(ctx, record, "preflight")
	if err != nil {
		a.recordFailure(ctx, err)
		var deferred *syncing.DeferredError
		if errors.As(err, &deferred) {
			return evidenceResult("DEFERRED", "RATE_LIMITED"), err
		}
		return evidenceResult("UNVERIFIED", "REMOTE_READ_FAILED"), err
	}
	if before.Quantity < 0 {
		return blockedEvidenceResult("REMOTE_QUANTITY_INVALID"), &syncing.RefusedError{Channel: "shopify", Reason: "Shopify returned a negative available quantity"}
	}
	if req.Repair && before.Quantity != req.ExpectedRemoteRevision {
		return failedReadbackResult(before, "MISMATCH", "Shopify quantity changed after reconciliation read-back"),
			&syncing.RefusedError{Channel: "shopify", Reason: "Shopify compare-and-swap conflict; reconciliation must read the new quantity"}
	}
	if req.Quantity > before.Quantity {
		// A Shopify Draft Order does not reserve stock by default. A draft with
		// reserveInventoryUntil reduces available and raises reserved; it is not a
		// Core sale, so never treat committed/fulfillment state as accounting proof.
		if before.QuantityStates["reserved"] > 0 {
			return failedReadbackResultWithCode(before, "DEFERRED", "REMOTE_RESERVED", "Shopify holds inventory for this variant"),
				&syncing.DeferredError{Reason: "Shopify reserved inventory for this variant; upward write deferred", RetryAfter: 15 * time.Second}
		}
		pending, err := a.repo.pendingInventoryGuard(ctx, guardTx, req.ChannelID, record.VariantID, a.client.OrderByID)
		if err != nil {
			return evidenceResult("UNVERIFIED", "ORDER_STATE_UNAVAILABLE"), err
		}
		if pending.Blocked {
			result := evidenceResult("DEFERRED", "ORDER_EVENT_PENDING")
			result.BlockingOrderReference = pending.Reference
			if pending.Unknown {
				result.EvidenceErrorCode = "ORDER_SCOPE_UNKNOWN"
			}
			return result, &syncing.DeferredError{Reason: "Shopify inventory increase deferred until the pending order is fully imported into Core", RetryAfter: 15 * time.Second}
		}
	}
	if before.Quantity == req.Quantity {
		if err := a.verifyCurrentMappingAndVersion(ctx, record, req); err != nil {
			return syncing.PushResult{EvidenceAvailable: true, VerificationStatus: "SUPERSEDED", RemoteBefore: before.Quantity,
				RemoteBeforeKnown: true, RemoteAfterKnown: true, Reported: before.Quantity,
				RemoteStatesBefore: before.QuantityStates, RemoteStatesAfter: before.QuantityStates}, err
		}
		return verifiedPushResult(before, before, false, "", "Shopify independent read-back already matches the Core allocation"), nil
	}
	if req.Quantity > before.Quantity {
		// An increase is safe only from a previously verified baseline. Shopify order webhooks
		// and the remote-decrease check cover orders that arrive after that baseline; without
		// both, a first write could make an already-ordered unit sellable again.
		if !record.LastReportedAt.Valid || !record.LastReportedQuantity.Valid {
			return failedReadbackResultWithCode(before, "BLOCKED", "BASELINE_REQUIRED", "a verified Shopify quantity baseline is required before an upward inventory write"),
				&syncing.RefusedError{Channel: "shopify", Reason: "Shopify upward inventory write is blocked until a verified remote quantity baseline exists"}
		}
		if a.config.WebhookPublicURL == "" || record.WebhookStatus != "configured" {
			code := "ORDER_WEBHOOKS_REQUIRED"
			reason := "verified Shopify order webhooks are required before an upward inventory write"
			if record.WebhookStatus == "pcd_required" {
				code = "ORDER_WEBHOOKS_PCD_REQUIRED"
				reason = "Shopify has not approved the app for protected customer data, so order webhooks cannot be created"
			}
			return failedReadbackResultWithCode(before, "BLOCKED", code, reason),
				&syncing.RefusedError{Channel: "shopify", Reason: reason}
		}
		if err := a.client.requireScopes(ctx, "read_orders"); err != nil {
			return failedReadbackResultWithCode(before, "BLOCKED", "READ_ORDERS_SCOPE_REQUIRED", "read_orders scope is required for upward inventory safety"),
				&syncing.RefusedError{Channel: "shopify", Reason: "Shopify upward inventory write is blocked because read_orders is unavailable"}
		}
	}
	if record.LastReportedQuantity.Valid && before.Quantity < record.LastReportedQuantity.Int64 && req.Quantity > before.Quantity {
		accounted, accountErr := a.repo.DecreaseAccountedByInbound(ctx, record, record.LastReportedQuantity.Int64-before.Quantity)
		if accountErr != nil {
			return failedReadbackResultWithCode(before, "UNVERIFIED", "ORDER_ACCOUNTING_UNAVAILABLE", "Shopify order accounting could not be checked"), accountErr
		}
		if !accounted {
			return failedReadbackResultWithCode(before, "DEFERRED", "UNPROCESSED_ORDER", "Shopify available quantity decreased without a matching processed order"),
				&syncing.DeferredError{Reason: "Shopify available quantity decreased without a matching processed Core order; inventory write deferred", RetryAfter: 15 * time.Second}
		}
	}
	if err := a.client.requireScopes(ctx, "write_inventory"); err != nil {
		a.recordFailure(ctx, err)
		return blockedEvidenceResult("WRITE_INVENTORY_SCOPE_REQUIRED"), &syncing.RefusedError{Channel: "shopify", Reason: err.Error()}
	}
	idempotencyScope := req.EventID
	if idempotencyScope == "" {
		idempotencyScope = req.JobID
	}
	if idempotencyScope == "" {
		idempotencyScope = req.CorrelationID
	}
	key := stableIdempotencyKey("octoflow-shopify", req.ChannelID, req.ListingID,
		fmt.Sprint(req.Version), fmt.Sprint(req.Quantity), fmt.Sprint(req.Repair), idempotencyScope)
	reference := "octoflow://sync/" + req.ListingID + "/" + fmt.Sprint(req.Version)
	mutationErr := a.setQuantity(ctx, record, req.Quantity, before.Quantity, key, reference)
	if mutationErr != nil {
		var deferred *syncing.DeferredError
		if errors.As(mutationErr, &deferred) {
			return failedReadbackResultWithCode(before, "DEFERRED", "RATE_LIMITED", "Shopify throttled the inventory mutation before it could be applied"), mutationErr
		}
		var clientErr *ClientError
		if errors.As(mutationErr, &clientErr) && clientErr.Code == "CAS_CONFLICT" {
			observed, readErr := a.readStockRecordPhase(ctx, record, "readback")
			a.recordFailure(ctx, mutationErr)
			if readErr == nil {
				return failedReadbackWithAfter(before, observed, "MISMATCH", key, false, "Shopify compare-and-swap conflict"), &syncing.RefusedError{Channel: "shopify", Reason: "Shopify compare-and-swap conflict; remote quantity changed before the write"}
			}
			return failedReadbackResult(before, "UNVERIFIED", "Shopify compare-and-swap conflict could not be read back"),
				&syncing.RefusedError{Channel: "shopify", Reason: "Shopify compare-and-swap conflict could not be independently read back"}
		}
		readAfter, readErr := a.readStockRecordPhase(ctx, record, "readback")
		if readErr == nil && readAfter.Quantity == req.Quantity {
			if err := a.verifyCurrentMappingAndVersion(ctx, record, req); err != nil {
				return failedReadbackWithAfter(before, readAfter, "SUPERSEDED", key, false, "Core or mapping changed during Shopify write"), err
			}
			return verifiedPushResult(before, readAfter, false, key, "Shopify write confirmed by independent read-back after an uncertain response"), nil
		}
		if readErr == nil && readAfter.Quantity != before.Quantity {
			a.recordFailure(ctx, mutationErr)
			return failedReadbackWithAfter(before, readAfter, "MISMATCH", key, false, "Shopify quantity changed before retry"),
				&syncing.RefusedError{Channel: "shopify", Reason: "Shopify compare-and-swap conflict; remote quantity changed before retry"}
		}
		if readErr != nil {
			return failedReadbackResult(before, "UNVERIFIED", "Shopify write outcome and read-back are unavailable"), errors.Join(mutationErr, readErr)
		}
		// The remote value still matches the original CAS operand. Retry the same logical
		// mutation with the same idempotency key; never invent a new key after uncertainty.
		if retryErr := a.setQuantity(ctx, record, req.Quantity, before.Quantity, key, reference); retryErr != nil {
			readAfter, readErr = a.readStockRecordPhase(ctx, record, "readback")
			if readErr == nil && readAfter.Quantity == req.Quantity {
				if err := a.verifyCurrentMappingAndVersion(ctx, record, req); err != nil {
					return failedReadbackWithAfter(before, readAfter, "SUPERSEDED", key, false, "Core or mapping changed during Shopify write"), err
				}
				return verifiedPushResult(before, readAfter, false, key, "Shopify write confirmed by independent read-back after retry"), nil
			}
			if readErr != nil {
				return failedReadbackResult(before, "UNVERIFIED", "Shopify retry outcome and read-back are unavailable"), errors.Join(retryErr, readErr)
			}
			return failedReadbackWithAfter(before, readAfter, "MISMATCH", key, false, "Shopify retry did not reach the requested quantity"), retryErr
		}
	}
	after, err := a.readStockRecordPhase(ctx, record, "readback")
	if err != nil {
		a.recordFailure(ctx, err)
		var deferred *syncing.DeferredError
		if errors.As(err, &deferred) {
			result := failedReadbackResultWithCode(before, "DEFERRED", "READBACK_RATE_LIMITED", "Shopify acknowledged the mutation; independent read-back is waiting for API capacity")
			result.MutationAcknowledged = true
			result.IdempotencyReference = key
			return result, err
		}
		return failedReadbackResult(before, "UNVERIFIED", "Shopify response was acknowledged but independent read-back failed"), err
	}
	if after.Quantity != req.Quantity {
		return failedReadbackWithAfter(before, after, "MISMATCH", key, true, "Shopify read-back did not match the requested target"),
			&syncing.RefusedError{Channel: "shopify", Reason: "Shopify acknowledged a write but read-back did not match the Core allocation"}
	}
	if err := a.verifyCurrentMappingAndVersion(ctx, record, req); err != nil {
		return failedReadbackWithAfter(before, after, "SUPERSEDED", key, true, "Core or mapping changed during Shopify write"), err
	}
	return verifiedPushResult(before, after, true, key, "Shopify inventory acknowledged and independently read back"), nil
}

func (a *ShopifyAdapter) verifyCurrentMappingAndVersion(ctx context.Context, original ListingRecord, req syncing.PushRequest) error {
	latest, err := a.repo.Listing(ctx, req.ListingID)
	if err != nil {
		return err
	}
	if latest.MappingRevision != original.MappingRevision || latest.ChannelID != original.ChannelID || latest.VariantID != original.VariantID || latest.ShopDomain != original.ShopDomain || latest.ExternalSKU != original.ExternalSKU ||
		latest.ExternalVariantID != original.ExternalVariantID || latest.InventoryItemGID != original.InventoryItemGID ||
		latest.LocationGID != original.LocationGID || !latest.InventoryTracked || !latest.InventoryTrackedOK ||
		!latest.ListingActive || !latest.VariantActive || latest.ProductStatus != "active" || latest.QuantityBasis != "ats" ||
		latest.ChannelStatus != "connected" || latest.ChannelCode != "shopify" || latest.Environment != "sandbox" {
		return &syncing.SupersededError{Channel: "shopify", Reason: "Shopify mapping identity changed during delivery"}
	}
	core, targetVersion, _, ats, target, targetRevision, currentRevision, allocationCoreVersion, err := a.repo.CoreSnapshot(ctx, req.ListingID)
	if err != nil {
		return err
	}
	if core != req.Version || targetVersion != req.Version || target != req.Quantity || req.Quantity > ats ||
		targetRevision != req.AllocationRevision || currentRevision != req.AllocationRevision || allocationCoreVersion != req.Version {
		return &syncing.SupersededError{Channel: "shopify", Reason: "Core inventory version or allocation changed during delivery"}
	}
	return nil
}

func verifiedPushResult(before, after syncing.ChannelStockSnapshot, acknowledged bool, key, message string) syncing.PushResult {
	return syncing.PushResult{Accepted: true, Reported: after.Quantity, Message: message, VerificationStatus: "VERIFIED",
		EvidenceAvailable: true, RemoteBefore: before.Quantity, RemoteBeforeKnown: true, RemoteAfterKnown: true,
		MutationAcknowledged: acknowledged, RemoteStatesBefore: before.QuantityStates, RemoteStatesAfter: after.QuantityStates,
		IdempotencyReference: key, VerifiedAt: time.Now().UTC()}
}

func failedReadbackResult(before syncing.ChannelStockSnapshot, status, message string) syncing.PushResult {
	return failedReadbackResultWithCode(before, status, evidenceCodeForStatus(status), message)
}

func failedReadbackResultWithCode(before syncing.ChannelStockSnapshot, status, code, message string) syncing.PushResult {
	return syncing.PushResult{Message: message, VerificationStatus: status, EvidenceAvailable: true, EvidenceErrorCode: code,
		RemoteBefore: before.Quantity, RemoteBeforeKnown: true, RemoteStatesBefore: before.QuantityStates}
}

func evidenceResult(status, code string) syncing.PushResult {
	return syncing.PushResult{EvidenceAvailable: true, VerificationStatus: status, EvidenceErrorCode: code}
}

func blockedEvidenceResult(code string) syncing.PushResult {
	return evidenceResult("BLOCKED", code)
}

func evidenceCodeForStatus(status string) string {
	switch status {
	case "MISMATCH":
		return "READBACK_MISMATCH"
	case "DEFERRED":
		return "RETRY_DEFERRED"
	case "SUPERSEDED":
		return "VERSION_SUPERSEDED"
	case "BLOCKED":
		return "WRITE_BLOCKED"
	default:
		return "READBACK_UNVERIFIED"
	}
}

func failedReadbackWithAfter(before, after syncing.ChannelStockSnapshot, status, key string, acknowledged bool, message string) syncing.PushResult {
	result := failedReadbackResult(before, status, message)
	result.RemoteAfterKnown = true
	result.Reported = after.Quantity
	result.RemoteStatesAfter = after.QuantityStates
	result.IdempotencyReference = key
	result.MutationAcknowledged = acknowledged
	return result
}

func (a *ShopifyAdapter) setQuantity(ctx context.Context, record ListingRecord, quantity, changeFrom int64, key, reference string) error {
	const mutation = `mutation OctoFlowSetAvailable($input: InventorySetQuantitiesInput!, $idempotencyKey: String!) {
  inventorySetQuantities(input: $input) @idempotent(key: $idempotencyKey) {
    inventoryAdjustmentGroup { reason referenceDocumentUri changes { name delta quantityAfterChange } }
    userErrors { code field }
  }
}`
	variables := map[string]any{
		"idempotencyKey": key,
		"input": map[string]any{
			"name": "available", "reason": "correction", "referenceDocumentUri": reference,
			"quantities": []map[string]any{{"inventoryItemId": record.InventoryItemGID,
				"locationId": record.LocationGID, "quantity": quantity, "changeFromQuantity": changeFrom}},
		},
	}
	var result struct {
		InventorySetQuantities struct {
			InventoryAdjustmentGroup *struct {
				Reason string `json:"reason"`
			} `json:"inventoryAdjustmentGroup"`
			UserErrors []struct {
				Code string `json:"code"`
			} `json:"userErrors"`
		} `json:"inventorySetQuantities"`
	}
	// The mutation itself has an idempotency key, but the caller first performs an independent
	// read-back after any uncertain result before it retries it.
	if err := a.client.mutation(ctx, mutation, variables, false, &result); err != nil {
		return err
	}
	for _, userErr := range result.InventorySetQuantities.UserErrors {
		if userErr.Code == "CHANGE_FROM_QUANTITY_STALE" {
			return &ClientError{Code: "CAS_CONFLICT"}
		}
		return &ClientError{Code: "API_REJECTED"}
	}
	if result.InventorySetQuantities.InventoryAdjustmentGroup == nil {
		return &ClientError{Code: "API_REJECTED"}
	}
	return nil
}

const inventoryReadQuery = `query OctoFlowInventoryRead($id: ID!, $locationID: ID!) {
  inventoryItem(id: $id) {
    id tracked sku variant { id product { id status } }
    inventoryLevel(locationId: $locationID) {
      location { id }
      quantities(names: ["available", "committed", "reserved", "damaged", "quality_control", "safety_stock", "incoming", "on_hand"]) { name quantity }
    }
  }
}`

type shopifyMetricPhaseKey struct{}

func withShopifyMetricPhase(ctx context.Context, phase string) context.Context {
	switch phase {
	case "preflight", "readback", "reconciliation":
		return context.WithValue(ctx, shopifyMetricPhaseKey{}, phase)
	default:
		return ctx
	}
}

func (a *ShopifyAdapter) ReadStock(ctx context.Context, listingID string) (syncing.ChannelStockSnapshot, error) {
	record, err := a.repo.Listing(ctx, listingID)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if _, err := a.Channel(ctx, record.ChannelID); err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	return a.readStockRecord(ctx, record)
}

func (a *ShopifyAdapter) readStockRecord(ctx context.Context, record ListingRecord) (syncing.ChannelStockSnapshot, error) {
	return a.readStockRecordPhase(ctx, record, "reconciliation")
}

func (a *ShopifyAdapter) readStockRecordPhase(ctx context.Context, record ListingRecord, phase string) (syncing.ChannelStockSnapshot, error) {
	if !record.InventoryTrackedOK || !record.InventoryTracked || record.InventoryItemGID == "" || record.LocationGID == "" {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify inventory tracking or location mapping is missing"}
	}
	if err := a.client.requireScopes(ctx, "read_inventory"); err != nil {
		a.recordFailure(ctx, err)
		return syncing.ChannelStockSnapshot{}, err
	}
	var response struct {
		InventoryItem *struct {
			ID      string `json:"id"`
			SKU     string `json:"sku"`
			Variant *struct {
				ID      string `json:"id"`
				Product struct {
					ID     string `json:"id"`
					Status string `json:"status"`
				} `json:"product"`
			} `json:"variant"`
			Tracked        bool `json:"tracked"`
			InventoryLevel *struct {
				Location struct {
					ID string `json:"id"`
				} `json:"location"`
				Quantities []InventoryQuantity `json:"quantities"`
			} `json:"inventoryLevel"`
		} `json:"inventoryItem"`
	}
	variables := map[string]any{"id": record.InventoryItemGID, "locationID": record.LocationGID}
	if err := a.client.query(withShopifyMetricPhase(ctx, phase), inventoryReadQuery, variables, &response); err != nil {
		a.recordFailure(ctx, err)
		return syncing.ChannelStockSnapshot{}, err
	}
	if response.InventoryItem == nil || !response.InventoryItem.Tracked || response.InventoryItem.InventoryLevel == nil ||
		response.InventoryItem.InventoryLevel.Location.ID != record.LocationGID {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify inventory item is not tracked at the configured location"}
	}
	if record.CoreSKU != record.ExternalSKU {
		i := response.InventoryItem
		if i.ID != record.InventoryItemGID || i.SKU != record.ExternalSKU || i.Variant == nil || i.Variant.ID != record.ExternalVariantID || i.Variant.Product.ID != record.ExternalProductID || i.Variant.Product.Status != "ACTIVE" {
			return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "REMOTE_ALIAS_IDENTITY_CHANGED"}
		}
	}
	states := make(map[string]int64, len(response.InventoryItem.InventoryLevel.Quantities))
	for _, quantity := range response.InventoryItem.InventoryLevel.Quantities {
		if quantity.Quantity < 0 {
			return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify returned a negative inventory state"}
		}
		if _, duplicate := states[quantity.Name]; duplicate {
			return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify returned duplicate inventory states"}
		}
		states[quantity.Name] = quantity.Quantity
	}
	if quantity, ok := states["available"]; ok {
		return syncing.ChannelStockSnapshot{ListingID: record.ListingID, Quantity: quantity,
			RemoteRevision: quantity, QuantityStates: states}, nil
	}
	return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify location has no available inventory quantity"}
}

func (a *ShopifyAdapter) recordFailure(ctx context.Context, err error) {
	if a == nil || a.repo == nil || err == nil {
		return
	}
	var deferred *syncing.DeferredError
	if errors.As(err, &deferred) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	var clientErr *ClientError
	if errors.As(err, &clientErr) && clientErr.Retryable {
		return
	}
	a.repo.SetConnectionError(ctx, a.config.ShopDomain, err.Error())
	a.repo.RecordAttempt(ctx, a.config.ShopDomain, err)
}

func (a *ShopifyAdapter) CoreCurrency(ctx context.Context) (string, error) {
	var currency string
	err := a.repo.pool.QueryRow(ctx, `SELECT sh.currency FROM shopify_connections s JOIN shops sh ON sh.id=s.shop_id WHERE s.shop_domain=$1`, a.config.ShopDomain).Scan(&currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrShopifyNotConnected
	}
	return strings.TrimSpace(currency), err
}

func (r *Repository) CoreSnapshot(ctx context.Context, listingID string) (coreVersion, targetVersion, pushedVersion, ats, targetQuantity,
	targetAllocationRevision, currentAllocationRevision, allocationCoreVersion int64, err error) {
	err = r.pool.QueryRow(ctx, `SELECT b.version,l.target_version,l.pushed_version,
		(b.on_hand-b.reserved-b.safety_buffer)::bigint,COALESCE(l.target_quantity,-1),l.target_allocation_revision,
		COALESCE((SELECT p.allocation_revision FROM allocation_plans p WHERE p.variant_id=l.variant_id
			AND p.status='applying' AND p.core_version=b.version ORDER BY p.started_at DESC LIMIT 1),s.current_revision,0),
		COALESCE((SELECT p.core_version FROM allocation_plans p WHERE p.variant_id=l.variant_id
			AND p.status='applying' AND p.core_version=b.version ORDER BY p.started_at DESC LIMIT 1),s.core_version,0)
		FROM channel_listings l JOIN inventory_balances b ON b.variant_id=l.variant_id
		LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id WHERE l.id=$1::uuid`, listingID).
		Scan(&coreVersion, &targetVersion, &pushedVersion, &ats, &targetQuantity,
			&targetAllocationRevision, &currentAllocationRevision, &allocationCoreVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrShopifyListing
	}
	if ats < 0 && err == nil {
		err = errors.New("Core available inventory is inconsistent")
	}
	return
}

var _ syncing.Deliverer = (*ShopifyAdapter)(nil)
var _ syncing.StockReader = (*ShopifyAdapter)(nil)
