package shopify

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

type ShopifyAdapter struct {
	config config.ShopifyConfig
	client *APIClient
	repo   *Repository
}

func NewAdapter(cfg config.ShopifyConfig, pool *pgxpool.Pool) *ShopifyAdapter {
	return NewAdapterWithClient(cfg, NewAPIClient(cfg), NewRepository(pool))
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
	if a.config.WriteEnabled {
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
	needed := map[string]bool{"ORDERS_CREATE": false, "ORDERS_CANCELLED": false}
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
	if err := a.client.requireScopes(ctx, "read_orders", "write_webhooks"); err != nil {
		return "scope_missing", nil
	}
	for topic, found := range needed {
		if found {
			continue
		}
		var result struct {
			WebhookSubscriptionCreate struct {
				Subscription *struct {
					ID string `json:"id"`
				} `json:"webhookSubscription"`
				UserErrors []struct {
					Code string `json:"code"`
				} `json:"userErrors"`
			} `json:"webhookSubscriptionCreate"`
		}
		const mutation = `mutation OctoFlowWebhookSubscription($topic: WebhookSubscriptionTopic!, $webhookSubscription: WebhookSubscriptionInput!) {
  webhookSubscriptionCreate(topic: $topic, webhookSubscription: $webhookSubscription) {
    webhookSubscription { id }
    userErrors { code field }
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
			return "error", &ClientError{Code: "API_REJECTED"}
		}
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

func (a *ShopifyAdapter) ProductVariants(ctx context.Context, after string, limit int) (ProductVariantPage, error) {
	if _, err := a.repo.ConnectionByDomain(ctx, a.config.ShopDomain); err != nil {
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
	if environment != "sandbox" || status == "disconnected" {
		return "", &syncing.RefusedError{Channel: "shopify", Reason: "Shopify channel is not connected to its Dev Store"}
	}
	if _, _, err := a.client.getToken(ctx); err != nil {
		a.recordFailure(ctx, err)
		return "", &syncing.RefusedError{Channel: "shopify", Reason: err.Error()}
	}
	return "shopify", nil
}

func (a *ShopifyAdapter) Push(ctx context.Context, req syncing.PushRequest) (syncing.PushResult, error) {
	if _, err := a.Channel(ctx, req.ChannelID); err != nil {
		return syncing.PushResult{}, err
	}
	if !a.config.WriteEnabled {
		return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "SHOPIFY_WRITE_ENABLED is false; inventory was not changed"}
	}
	record, err := a.repo.Listing(ctx, req.ListingID)
	if err != nil {
		return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify listing mapping is unavailable"}
	}
	if record.ChannelID != req.ChannelID || record.ChannelCode != "shopify" || record.Environment != "sandbox" ||
		record.ShopDomain != a.config.ShopDomain || record.ExternalSKU != req.ExternalSKU ||
		record.ExternalVariantID == "" || record.InventoryItemGID == "" ||
		!record.InventoryTrackedOK || !record.InventoryTracked || record.LocationGID != a.config.LocationGID {
		return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify listing identifiers, tracking, or configured location do not match the verified mapping"}
	}
	if req.Quantity < 0 {
		return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify target quantity is invalid"}
	}
	core, targetVersion, pushed, ats, targetQuantity, err := a.repo.CoreSnapshot(ctx, req.ListingID)
	if err != nil {
		return syncing.PushResult{}, err
	}
	if req.Version < core || req.Version < targetVersion || req.Version < pushed {
		return syncing.PushResult{}, &syncing.SupersededError{Channel: "shopify", Reason: "a newer Core inventory version already exists"}
	}
	if req.Version != core || targetVersion != core || targetQuantity < 0 || req.Quantity != targetQuantity || req.Quantity > ats {
		return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify target is not a current Core allocation"}
	}
	if pending, err := a.repo.InboundPending(ctx, req.ChannelID); err != nil {
		return syncing.PushResult{}, err
	} else if pending {
		return syncing.PushResult{}, errors.New("Shopify inventory write deferred while an inbound order is unresolved")
	}
	before, err := a.readStockRecord(ctx, record)
	if err != nil {
		a.recordFailure(ctx, err)
		return syncing.PushResult{}, err
	}
	if req.Repair && before.Quantity != req.ExpectedRemoteRevision {
		return syncing.PushResult{Accepted: false, Reported: before.Quantity, Message: "Shopify quantity changed after reconciliation read-back"},
			&syncing.RefusedError{Channel: "shopify", Reason: "Shopify compare-and-swap conflict; reconciliation must read the new quantity"}
	}
	if before.Quantity == req.Quantity {
		if err := a.repo.TouchSync(ctx, req.ChannelID); err != nil {
			return syncing.PushResult{}, err
		}
		return syncing.PushResult{Accepted: true, Reported: before.Quantity, Message: "Shopify read-back already matches the Core allocation"}, nil
	}
	if record.LastReportedQuantity.Valid && before.Quantity < record.LastReportedQuantity.Int64 && req.Quantity > before.Quantity {
		accounted, accountErr := a.repo.DecreaseAccountedByInbound(ctx, record, record.LastReportedQuantity.Int64-before.Quantity)
		if accountErr != nil {
			return syncing.PushResult{}, accountErr
		}
		if !accounted {
			return syncing.PushResult{}, errors.New("Shopify available quantity decreased without a matching processed order; inventory write deferred")
		}
	}
	if err := a.client.requireScopes(ctx, "write_inventory"); err != nil {
		a.recordFailure(ctx, err)
		return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: err.Error()}
	}
	key := stableIdempotencyKey("octoflow-shopify", req.ChannelID, req.ListingID,
		fmt.Sprint(req.Version), fmt.Sprint(req.Quantity), fmt.Sprint(req.Repair))
	reference := "octoflow://sync/" + req.ListingID + "/" + fmt.Sprint(req.Version)
	mutationErr := a.setQuantity(ctx, record, req.Quantity, before.Quantity, key, reference)
	if mutationErr != nil {
		var clientErr *ClientError
		if errors.As(mutationErr, &clientErr) && clientErr.Code == "CAS_CONFLICT" {
			a.recordFailure(ctx, mutationErr)
			return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify compare-and-swap conflict; remote quantity changed before the write"}
		}
		readAfter, readErr := a.readStockRecord(ctx, record)
		if readErr == nil && readAfter.Quantity == req.Quantity {
			if err := a.repo.TouchSync(ctx, req.ChannelID); err != nil {
				return syncing.PushResult{}, err
			}
			return syncing.PushResult{Accepted: true, Reported: readAfter.Quantity, Message: "Shopify write confirmed by independent read-back after an uncertain response"}, nil
		}
		if readErr == nil && readAfter.Quantity != before.Quantity {
			a.recordFailure(ctx, mutationErr)
			return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify compare-and-swap conflict; remote quantity changed before retry"}
		}
		if readErr != nil {
			return syncing.PushResult{}, errors.Join(mutationErr, readErr)
		}
		// The remote value still matches the original CAS operand. Retry the same logical
		// mutation with the same idempotency key; never invent a new key after uncertainty.
		if retryErr := a.setQuantity(ctx, record, req.Quantity, before.Quantity, key, reference); retryErr != nil {
			readAfter, readErr = a.readStockRecord(ctx, record)
			if readErr == nil && readAfter.Quantity == req.Quantity {
				if err := a.repo.TouchSync(ctx, req.ChannelID); err != nil {
					return syncing.PushResult{}, err
				}
				return syncing.PushResult{Accepted: true, Reported: readAfter.Quantity, Message: "Shopify write confirmed by independent read-back after retry"}, nil
			}
			if readErr != nil {
				return syncing.PushResult{}, errors.Join(retryErr, readErr)
			}
			return syncing.PushResult{}, retryErr
		}
	}
	after, err := a.readStockRecord(ctx, record)
	if err != nil {
		a.recordFailure(ctx, err)
		return syncing.PushResult{}, err
	}
	if after.Quantity != req.Quantity {
		return syncing.PushResult{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify acknowledged a write but read-back did not match the Core allocation"}
	}
	if err := a.repo.TouchSync(ctx, req.ChannelID); err != nil {
		return syncing.PushResult{}, err
	}
	return syncing.PushResult{Accepted: true, Reported: after.Quantity, Message: "Shopify inventory acknowledged and read back"}, nil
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
    id tracked
    inventoryLevel(locationId: $locationID) {
      location { id }
      quantities(names: ["available"]) { name quantity }
    }
  }
}`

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
	if !record.InventoryTrackedOK || !record.InventoryTracked || record.InventoryItemGID == "" || record.LocationGID == "" {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify inventory tracking or location mapping is missing"}
	}
	if err := a.client.requireScopes(ctx, "read_inventory"); err != nil {
		a.recordFailure(ctx, err)
		return syncing.ChannelStockSnapshot{}, err
	}
	var response struct {
		InventoryItem *struct {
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
	if err := a.client.query(ctx, inventoryReadQuery, variables, &response); err != nil {
		a.recordFailure(ctx, err)
		return syncing.ChannelStockSnapshot{}, err
	}
	if response.InventoryItem == nil || !response.InventoryItem.Tracked || response.InventoryItem.InventoryLevel == nil ||
		response.InventoryItem.InventoryLevel.Location.ID != record.LocationGID {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify inventory item is not tracked at the configured location"}
	}
	for _, quantity := range response.InventoryItem.InventoryLevel.Quantities {
		if quantity.Name == "available" && quantity.Quantity >= 0 {
			return syncing.ChannelStockSnapshot{ListingID: record.ListingID, Quantity: quantity.Quantity,
				RemoteRevision: quantity.Quantity}, nil
		}
	}
	return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "shopify", Reason: "Shopify location has no available inventory quantity"}
}

func (a *ShopifyAdapter) recordFailure(ctx context.Context, err error) {
	if a == nil || a.repo == nil || err == nil {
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

func (r *Repository) CoreSnapshot(ctx context.Context, listingID string) (coreVersion, targetVersion, pushedVersion, ats, targetQuantity int64, err error) {
	err = r.pool.QueryRow(ctx, `SELECT b.version,l.target_version,l.pushed_version,
		(b.on_hand-b.reserved-b.safety_buffer)::bigint,COALESCE(l.target_quantity,-1)
		FROM channel_listings l JOIN inventory_balances b ON b.variant_id=l.variant_id WHERE l.id=$1::uuid`, listingID).
		Scan(&coreVersion, &targetVersion, &pushedVersion, &ats, &targetQuantity)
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
