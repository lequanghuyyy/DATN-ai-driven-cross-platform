package ebay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// InventoryAdapter reads eBay Offer quantities and can update one verified, single-marketplace
// Sandbox offer through the shared inventory delivery pipeline.
type InventoryAdapter struct {
	config config.EbayConfig
	client *Client
	repo   *Repository
}

func (a *InventoryAdapter) RepairEnabled(context.Context, string) bool {
	return a != nil && a.config.Enabled && a.config.Environment == "sandbox" && a.config.AppEnvironment != "production" && a.config.InventoryWriteEnabled
}

func NewInventoryAdapter(cfg config.EbayConfig, client *Client, pool *pgxpool.Pool) *InventoryAdapter {
	return &InventoryAdapter{config: cfg, client: client, repo: NewRepository(pool, cfg.TokenEncryptionKey)}
}

func (a *InventoryAdapter) Channel(ctx context.Context, channelID string) (string, error) {
	_, err := a.readyToken(ctx, channelID)
	if err != nil {
		return "ebay", err
	}
	return "ebay", nil
}

func (a *InventoryAdapter) Push(ctx context.Context, req syncing.PushRequest) (syncing.PushResult, error) {
	result := syncing.PushResult{EvidenceAvailable: true, VerificationStatus: "BLOCKED", EvidenceErrorCode: "WRITE_DISABLED"}
	if a == nil || !a.config.Enabled || a.config.Environment != "sandbox" || a.config.AppEnvironment == "production" ||
		!a.config.InventoryWriteEnabled || a.client == nil || a.repo == nil {
		return blockedEbayResult("WRITE_DISABLED"), &syncing.RefusedError{Channel: "ebay", Reason: "eBay Sandbox inventory write is disabled or not configured"}
	}
	state, err := a.loadPushState(ctx, req)
	if err != nil {
		result.EvidenceErrorCode = "MAPPING_OR_VERSION_INVALID"
		return result, &syncing.RefusedError{Channel: "ebay", Reason: "eBay inventory mapping or Core version is not valid for this write"}
	}
	if req.Quantity < 0 || req.Quantity > math.MaxInt32 || !state.Listed || state.ExternalSKU != req.ExternalSKU || state.CanonicalSKU != req.SKU || state.OfferID == "" ||
		state.MarketplaceID != a.config.MarketplaceID || state.LocationKey == "" || state.SellerID == "" ||
		state.Version != req.Version || state.TargetVersion != req.Version || state.TargetQuantity != req.Quantity ||
		state.TargetAllocationRevision != req.AllocationRevision || state.CurrentAllocationRevision != req.AllocationRevision || state.AllocationCoreVersion != req.Version ||
		state.PushedVersion > req.Version || state.OnHand != req.OnHand || req.Quantity > state.ATS {
		result.EvidenceErrorCode = "STALE_OR_INCOMPLETE_MAPPING"
		return result, &syncing.SupersededError{Reason: "eBay listing mapping, allocation, or Core inventory version changed before the write"}
	}
	release, locked, err := a.acquireSellerSKU(ctx, state.SellerID, state.ExternalSKU)
	if err != nil {
		return result, err
	}
	if !locked {
		return result, &syncing.DeferredError{Reason: "Another eBay Sandbox update is processing this seller SKU", RetryAfter: time.Second}
	}
	defer release()
	token, err := a.readyToken(ctx, req.ChannelID)
	if err != nil {
		result.EvidenceErrorCode = "CHANNEL_UNAVAILABLE"
		return result, err
	}
	scopes, err := a.grantedScopes(ctx, req.ChannelID)
	if err != nil {
		return result, err
	}
	if !scopeGranted(scopes, scopeInventoryWrite) {
		result.EvidenceErrorCode = "MISSING_SCOPE"
		return result, &syncing.RefusedError{Channel: "ebay", Reason: "The connected eBay seller has not granted the sell.inventory scope; reconnect with the inventory write permission"}
	}
	if err := a.assertCurrentState(ctx, req, state); err != nil {
		result.EvidenceErrorCode = "STALE_CORE_VERSION"
		return result, &syncing.SupersededError{Reason: "A newer Core inventory version superseded this eBay write"}
	}
	offers, err := a.allOffers(ctx, token, state.ExternalSKU)
	if err != nil {
		result.EvidenceErrorCode = "REMOTE_READ_FAILED"
		return result, err
	}
	if _, ok := mappedPublishedOffer(offers, state); !ok {
		result.EvidenceErrorCode = "SHARED_SKU_ALLOCATION_UNSAFE"
		return result, &syncing.RefusedError{Channel: "ebay", Reason: "The seller SKU has multiple published offers or its remote identity no longer matches; quantity was not changed"}
	}
	itemBefore, offerBefore, obs, err := a.readMappedOffer(ctx, token, state)
	if err != nil {
		result.EvidenceErrorCode = "REMOTE_READ_FAILED"
		return result, err
	}
	effectiveBefore := minInt64(itemBefore.Availability.ShipToLocationAvailability.Quantity, offerBefore.AvailableQuantity)
	result.RemoteBefore, result.RemoteBeforeKnown = int64(effectiveBefore), true
	result.RemoteStatesBefore = map[string]int64{
		"inventory_item_available": int64(itemBefore.Availability.ShipToLocationAvailability.Quantity),
		"offer_available":          int64(offerBefore.AvailableQuantity), "effective_available": int64(effectiveBefore),
	}
	if req.Repair && req.ExpectedRemoteRevision != 0 && remoteStateRevision(state, itemBefore, offerBefore) != req.ExpectedRemoteRevision {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "REMOTE_REVISION_CHANGED"
		return result, &syncing.SupersededError{Reason: "eBay remote quantity changed after reconciliation observed it"}
	}
	if req.Quantity > int64(effectiveBefore) {
		safeToIncrease, checkErr := a.safeToIncrease(ctx, req.ChannelID, req.ListingID, int64(effectiveBefore))
		if checkErr != nil {
			return result, checkErr
		}
		if !safeToIncrease {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "ORDER_INGESTION_PENDING"
			return result, &syncing.DeferredError{Reason: "eBay order polling or unresolved order receipts are not current; upward quantity repair is deferred", RetryAfter: 2 * time.Minute}
		}
	}
	if int64(effectiveBefore) != req.Quantity || int64(itemBefore.Availability.ShipToLocationAvailability.Quantity) != req.Quantity || int64(offerBefore.AvailableQuantity) != req.Quantity {
		response, mutationObs, mutationErr := a.client.BulkUpdatePriceQuantity(ctx, token, state.ExternalSKU, state.OfferID, int(req.Quantity))
		result.RemoteRequestID, result.RemoteHTTPStatus = mutationObs.RequestID, mutationObs.HTTPStatus
		result.MutationAcknowledged = mutationErr == nil && successfulBulkResult(response, state.ExternalSKU, state.OfferID)
		if mutationErr != nil {
			var apiErr *APIError
			if errors.As(mutationErr, &apiErr) && apiErr.Code == "RATE_LIMITED" {
				result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "RATE_LIMITED"
				result.Message = retryAfterDelay(mutationObs.RetryAfter, time.Now()).String()
			}
		}
	}
	itemAfter, offerAfter, readObs, readErr := a.readMappedOffer(ctx, token, state)
	if readErr != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "UNVERIFIED", "READBACK_FAILED"
		if result.RemoteRequestID == "" {
			result.RemoteRequestID = readObs.RequestID
		}
		return result, readErr
	}
	postOffers, offersErr := a.allOffers(ctx, token, state.ExternalSKU)
	if offersErr != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "UNVERIFIED", "OFFER_READBACK_FAILED"
		return result, offersErr
	}
	if _, ok := mappedPublishedOffer(postOffers, state); !ok {
		result.VerificationStatus, result.EvidenceErrorCode = "BLOCKED", "SHARED_SKU_ALLOCATION_UNSAFE"
		return result, &syncing.RefusedError{Channel: "ebay", Reason: "The published Offer set changed during quantity sync; read-back is not safe to verify"}
	}
	result.RemoteAfterKnown = true
	result.Reported = int64(minInt64(itemAfter.Availability.ShipToLocationAvailability.Quantity, offerAfter.AvailableQuantity))
	result.RemoteStatesAfter = map[string]int64{
		"inventory_item_available": int64(itemAfter.Availability.ShipToLocationAvailability.Quantity),
		"offer_available":          int64(offerAfter.AvailableQuantity), "effective_available": result.Reported,
	}
	if result.RemoteRequestID == "" {
		result.RemoteRequestID = readObs.RequestID
	}
	if result.RemoteHTTPStatus == 0 {
		result.RemoteHTTPStatus = obs.HTTPStatus
	}
	if err := a.assertCurrentState(ctx, req, state); err != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "STALE_CORE_VERSION"
		return result, &syncing.SupersededError{Reason: "Core inventory changed during the eBay request; a newer inventory event must be delivered"}
	}
	if result.Reported != req.Quantity || int64(itemAfter.Availability.ShipToLocationAvailability.Quantity) != req.Quantity || int64(offerAfter.AvailableQuantity) != req.Quantity {
		if result.VerificationStatus == "DEFERRED" {
			delay, err := time.ParseDuration(result.Message)
			if err != nil {
				delay = 2 * time.Minute
			}
			return result, &syncing.DeferredError{Reason: "eBay rate limited the inventory write; remote state was re-read before retry", RetryAfter: delay}
		}
		result.VerificationStatus, result.EvidenceErrorCode = "MISMATCH", "READBACK_MISMATCH"
		return result, fmt.Errorf("eBay inventory read-back did not match the requested quantity")
	}
	result.Accepted = true
	result.VerificationStatus = "VERIFIED"
	result.VerifiedAt = time.Now().UTC()
	reference := sha256.Sum256([]byte(firstNonEmpty(req.JobID, req.EventID, req.CorrelationID)))
	result.IdempotencyReference = hex.EncodeToString(reference[:16])
	result.Message = "eBay Sandbox Inventory Item and Offer quantities were independently read back and verified"
	return result, nil
}

type ebayPushState struct {
	ListingID, ChannelID, CanonicalSKU, ExternalSKU, OfferID, ExternalListingID, MarketplaceID, LocationKey, SellerID string
	Listed                                                                                                            bool
	Version, PushedVersion, TargetVersion, TargetQuantity, ReportedQuantity                                           int64
	TargetAllocationRevision, CurrentAllocationRevision, AllocationCoreVersion                                        int64
	OnHand, Reserved, SafetyBuffer                                                                                    int64
	ATS                                                                                                               int64
}

func (a *InventoryAdapter) loadPushState(ctx context.Context, req syncing.PushRequest) (ebayPushState, error) {
	var state ebayPushState
	err := a.repo.pool.QueryRow(ctx, `SELECT l.id::text,l.channel_id::text,v.sku,l.external_sku,
		COALESCE(l.external_offer_id,''),COALESCE(l.external_listing_id,''),COALESCE(l.external_marketplace_id,''),
		COALESCE(l.merchant_location_key,''),e.seller_user_id,l.listed,b.version,b.on_hand,b.reserved,b.safety_buffer,
		l.pushed_version,l.target_version,COALESCE(l.target_quantity,-1),COALESCE(l.reported_quantity,-1),
		l.target_allocation_revision,
		COALESCE((SELECT plan.allocation_revision FROM allocation_plans plan WHERE plan.variant_id=l.variant_id
			AND plan.status='applying' AND plan.core_version=b.version ORDER BY plan.started_at DESC LIMIT 1),s.current_revision,0),
		COALESCE((SELECT plan.core_version FROM allocation_plans plan WHERE plan.variant_id=l.variant_id
			AND plan.status='applying' AND plan.core_version=b.version ORDER BY plan.started_at DESC LIMIT 1),s.core_version,0),
		GREATEST(0,b.on_hand::bigint-b.reserved::bigint-b.safety_buffer::bigint)
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		JOIN ebay_connections e ON e.channel_id=c.id JOIN product_variants v ON v.id=l.variant_id
		JOIN inventory_balances b ON b.variant_id=v.id JOIN products p ON p.id=v.product_id
		LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
		WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND l.variant_id=$3::uuid AND c.code='ebay' AND c.environment='sandbox'
		AND p.is_active=true AND v.is_active=true`, req.ListingID, req.ChannelID, req.VariantID).
		Scan(&state.ListingID, &state.ChannelID, &state.CanonicalSKU, &state.ExternalSKU, &state.OfferID, &state.ExternalListingID,
			&state.MarketplaceID, &state.LocationKey, &state.SellerID, &state.Listed, &state.Version, &state.OnHand, &state.Reserved,
			&state.SafetyBuffer, &state.PushedVersion, &state.TargetVersion, &state.TargetQuantity, &state.ReportedQuantity,
			&state.TargetAllocationRevision, &state.CurrentAllocationRevision, &state.AllocationCoreVersion, &state.ATS)
	return state, err
}

func (a *InventoryAdapter) assertCurrentState(ctx context.Context, req syncing.PushRequest, old ebayPushState) error {
	var channelStatus, connectionStatus, sellerID, marketplace string
	var verified, sellerReady bool
	var scopes []string
	err := a.repo.pool.QueryRow(ctx, `SELECT c.status,e.connection_status,e.seller_user_id,e.marketplace_id,
		e.granted_scopes,COALESCE(v.status='VERIFIED',false),COALESCE(v.seller_registration_completed,false)
		FROM channels c JOIN ebay_connections e ON e.channel_id=c.id
		LEFT JOIN LATERAL (SELECT status,seller_registration_completed FROM ebay_verification_runs
			WHERE channel_id=c.id ORDER BY verified_at DESC,id DESC LIMIT 1) v ON true
		WHERE c.id=$1::uuid AND c.code='ebay' AND c.environment='sandbox'`, req.ChannelID).
		Scan(&channelStatus, &connectionStatus, &sellerID, &marketplace, &scopes, &verified, &sellerReady)
	if err != nil || channelStatus != "connected" || connectionStatus != "connected" || sellerID == "" ||
		marketplace != a.config.MarketplaceID || !verified || !sellerReady || !scopeGranted(scopes, scopeInventoryWrite) {
		return errors.New("eBay inventory write connection or scope is no longer valid")
	}
	current, err := a.loadPushState(ctx, req)
	if err != nil || current.Version != req.Version || current.Version != old.Version || current.ATS < req.Quantity ||
		current.TargetVersion != req.Version || current.TargetQuantity != req.Quantity || current.OnHand != req.OnHand ||
		current.TargetAllocationRevision != req.AllocationRevision || current.CurrentAllocationRevision != req.AllocationRevision || current.AllocationCoreVersion != req.Version ||
		current.Reserved != old.Reserved || current.SafetyBuffer != old.SafetyBuffer || current.PushedVersion != old.PushedVersion ||
		current.CanonicalSKU != old.CanonicalSKU || current.OfferID != old.OfferID ||
		current.ExternalSKU != old.ExternalSKU || current.ExternalListingID != old.ExternalListingID ||
		current.MarketplaceID != old.MarketplaceID || current.LocationKey != old.LocationKey || current.SellerID != old.SellerID || !current.Listed {
		return errors.New("eBay inventory target is stale")
	}
	return nil
}

func (a *InventoryAdapter) grantedScopes(ctx context.Context, channelID string) ([]string, error) {
	var scopes []string
	err := a.repo.pool.QueryRow(ctx, `SELECT granted_scopes FROM ebay_connections WHERE channel_id=$1::uuid AND connection_status='connected'`, channelID).Scan(&scopes)
	return scopes, err
}

func (a *InventoryAdapter) acquireSellerSKU(ctx context.Context, sellerID, sku string) (func(), bool, error) {
	conn, err := a.repo.pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	lockName := "ebay-inventory:" + sellerID + ":" + sku
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 1139))`, lockName).Scan(&locked); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !locked {
		conn.Release()
		return func() {}, false, nil
	}
	return func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1,1139))`, lockName)
		conn.Release()
	}, true, nil
}

func (a *InventoryAdapter) allOffers(ctx context.Context, token, sku string) ([]Offer, error) {
	const limit, maxPages = 100, 20
	var offers []Offer
	for pageNumber, offset := 0, 0; pageNumber < maxPages; pageNumber++ {
		page, _, err := a.client.GetOffers(ctx, token, sku, limit, offset)
		if err != nil {
			return nil, err
		}
		if page.Total < 0 || len(page.Offers) > limit || (page.Offset != 0 && page.Offset != offset) || (page.Total > 0 && offset+len(page.Offers) > page.Total) {
			return nil, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
		}
		if len(page.Offers) == 0 {
			if page.Total > offset {
				return nil, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
			}
			return offers, nil
		}
		offers = append(offers, page.Offers...)
		offset += len(page.Offers)
		if (page.Total > 0 && offset >= page.Total) || (page.Total == 0 && len(page.Offers) < limit) {
			return offers, nil
		}
		if pageNumber+1 == maxPages {
			return nil, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
		}
	}
	return nil, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
}

func (a *InventoryAdapter) readMappedOffer(ctx context.Context, token string, state ebayPushState) (InventoryItem, Offer, Observation, error) {
	offer, offerObs, err := a.client.GetOffer(ctx, token, state.OfferID)
	if err != nil {
		return InventoryItem{}, Offer{}, offerObs, err
	}
	item, itemObs, err := a.client.GetInventoryItem(ctx, token, state.ExternalSKU)
	if err != nil {
		return InventoryItem{}, Offer{}, itemObs, err
	}
	if offer.OfferID != state.OfferID || offer.SKU != state.ExternalSKU || offer.MarketplaceID != state.MarketplaceID ||
		offer.MerchantLocationKey != state.LocationKey || !strings.EqualFold(offer.Status, "PUBLISHED") || offer.AvailableQuantity < 0 ||
		(state.ExternalListingID != "" && offer.Listing.ListingID != state.ExternalListingID) ||
		item.SKU != state.ExternalSKU || item.Availability.ShipToLocationAvailability.Quantity < 0 {
		return InventoryItem{}, Offer{}, offerObs, &syncing.RefusedError{Channel: "ebay", Reason: "eBay offer or Inventory Item identity changed during quantity sync"}
	}
	return item, offer, offerObs, nil
}

func (a *InventoryAdapter) safeToIncrease(ctx context.Context, channelID, listingID string, remoteQuantity int64) (bool, error) {
	var safe bool
	err := a.repo.pool.QueryRow(ctx, `SELECT COALESCE((SELECT last_successful_poll_at > clock_timestamp()-interval '5 minutes'
		AND last_modified_at > clock_timestamp()-interval '5 minutes'
		AND (last_error_code IS NULL OR (last_error_at IS NOT NULL AND last_error_at <= last_successful_poll_at))
		FROM ebay_order_poll_cursors WHERE channel_id=$1::uuid),false)
		AND NOT EXISTS (SELECT 1 FROM ebay_order_poll_failures f WHERE f.channel_id=$1::uuid AND f.recovery_status <> 'resolved')
		AND NOT EXISTS (SELECT 1 FROM ebay_order_receipts r WHERE r.channel_id=$1::uuid
			AND r.ingestion_status IN ('processing','failed','quarantined'))
		AND NOT EXISTS (SELECT 1 FROM inbound_order_events e WHERE e.channel_id=$1::uuid AND e.status IN ('received','quarantined'))
		AND NOT EXISTS (
			SELECT 1 FROM channel_listings l
			WHERE l.id=$2::uuid AND l.reported_quantity IS NOT NULL AND l.reported_quantity > $3
			AND COALESCE((SELECT sum((line->>'quantity')::bigint)
				FROM ebay_order_receipts r CROSS JOIN LATERAL jsonb_array_elements(COALESCE(r.line_items,'[]'::jsonb)) line
				WHERE r.channel_id=$1::uuid AND r.ingestion_status='imported' AND r.last_modified_at >= COALESCE(l.reported_at,'-infinity'::timestamptz)
				AND line->>'sku'=l.external_sku),0) <> l.reported_quantity - $3
		)`, channelID, listingID, remoteQuantity).Scan(&safe)
	return safe, err
}

func remoteStateRevision(state ebayPushState, item InventoryItem, offer Offer) int64 {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%d|%d", state.ExternalSKU, state.OfferID,
		state.MarketplaceID, item.Availability.ShipToLocationAvailability.Quantity, offer.AvailableQuantity)))
	var revision int64
	for i := 0; i < 8; i++ {
		revision = revision<<8 | int64(h[i])
	}
	if revision == 0 {
		return 1
	}
	return revision
}

func successfulBulkResult(response BulkPriceQuantityResponse, sku, offerID string) bool {
	if len(response.Responses) != 1 {
		return false
	}
	result := response.Responses[0]
	if result.SKU != sku || result.StatusCode < 200 || result.StatusCode >= 300 || len(result.Offers) != 1 {
		return false
	}
	offer := result.Offers[0]
	return offer.OfferID == offerID && offer.StatusCode >= 200 && offer.StatusCode < 300
}

func mappedPublishedOffer(offers []Offer, state ebayPushState) (Offer, bool) {
	active := make([]Offer, 0, 1)
	for _, offer := range offers {
		if strings.EqualFold(offer.Status, "PUBLISHED") {
			active = append(active, offer)
		}
	}
	if len(active) != 1 {
		return Offer{}, false
	}
	offer := active[0]
	if offer.OfferID != state.OfferID || offer.SKU != state.ExternalSKU || offer.MarketplaceID != state.MarketplaceID ||
		offer.MerchantLocationKey != state.LocationKey || offer.AvailableQuantity < 0 ||
		(state.ExternalListingID != "" && offer.Listing.ListingID != "" && offer.Listing.ListingID != state.ExternalListingID) {
		return Offer{}, false
	}
	return offer, true
}

func minInt64(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func retryAfterDelay(value string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds >= 0 {
		delay := time.Duration(seconds) * time.Second
		if delay <= 30*time.Minute {
			return delay
		}
	}
	if when, err := http.ParseTime(value); err == nil {
		delay := when.Sub(now)
		if delay >= 0 && delay <= 30*time.Minute {
			return delay
		}
	}
	return 2 * time.Minute
}

func blockedEbayResult(code string) syncing.PushResult {
	return syncing.PushResult{EvidenceAvailable: true, VerificationStatus: "BLOCKED", EvidenceErrorCode: code,
		Message: "eBay inventory write is disabled; no remote mutation was sent"}
}

func (a *InventoryAdapter) ReadStock(ctx context.Context, listingID string) (syncing.ChannelStockSnapshot, error) {
	if a == nil || a.repo == nil || a.client == nil || !a.config.Enabled {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "ebay", Reason: "eBay Sandbox read access is not configured"}
	}
	record, err := a.stockListing(ctx, listingID)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	token, err := a.readyToken(ctx, record.ChannelID)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if !record.Listed || record.OfferID == "" || record.MarketplaceID == "" || record.LocationKey == "" {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "ebay", Reason: "eBay offer mapping is incomplete or not published"}
	}
	state := ebayPushState{ExternalSKU: record.ExternalSKU, OfferID: record.OfferID, ExternalListingID: record.ExternalListingID,
		MarketplaceID: record.MarketplaceID, LocationKey: record.LocationKey}
	offers, err := a.allOffers(ctx, token, record.ExternalSKU)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if _, ok := mappedPublishedOffer(offers, state); !ok {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "ebay", Reason: "eBay seller SKU does not have exactly one published offer matching its mapping"}
	}
	offer, _, err := a.client.GetOffer(ctx, token, record.OfferID)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if offer.OfferID != record.OfferID || offer.SKU != record.ExternalSKU || offer.MarketplaceID != record.MarketplaceID ||
		record.MarketplaceID != a.config.MarketplaceID || offer.MerchantLocationKey != record.LocationKey ||
		!strings.EqualFold(offer.Status, "PUBLISHED") || offer.AvailableQuantity < 0 ||
		(record.ExternalListingID != "" && offer.Listing.ListingID != record.ExternalListingID) {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "ebay", Reason: "eBay offer identity, marketplace, location, or published state no longer matches its mapping"}
	}
	item, _, err := a.client.GetInventoryItem(ctx, token, record.ExternalSKU)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if item.SKU != record.ExternalSKU || item.Availability.ShipToLocationAvailability.Quantity < 0 {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "ebay", Reason: "eBay Inventory Item identity or reported quantity is invalid"}
	}
	states := map[string]int64{"offer_available": int64(offer.AvailableQuantity)}
	// eBay Inventory Item availability is a distinct seller inventory value. Preserve it as
	// separate evidence; reconciliation compares only the Offer's published available quantity.
	states["inventory_item_available"] = int64(item.Availability.ShipToLocationAvailability.Quantity)
	effective := minInt64(item.Availability.ShipToLocationAvailability.Quantity, offer.AvailableQuantity)
	return syncing.ChannelStockSnapshot{ListingID: record.ListingID, Quantity: int64(effective),
		RemoteRevision: remoteStateRevision(ebayPushState{ExternalSKU: record.ExternalSKU, OfferID: record.OfferID, MarketplaceID: record.MarketplaceID}, item, offer),
		ObservedAt:     time.Now().UTC(), QuantityStates: states}, nil
}

type ebayStockListing struct {
	ListingID         string
	ChannelID         string
	ExternalSKU       string
	OfferID           string
	ExternalListingID string
	MarketplaceID     string
	LocationKey       string
	Listed            bool
}

func (a *InventoryAdapter) stockListing(ctx context.Context, listingID string) (ebayStockListing, error) {
	var record ebayStockListing
	err := a.repo.pool.QueryRow(ctx, `SELECT l.id::text,l.channel_id::text,l.external_sku,
		COALESCE(l.external_offer_id,''),COALESCE(l.external_listing_id,''),COALESCE(l.external_marketplace_id,''),
		COALESCE(l.merchant_location_key,''),l.listed
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		WHERE l.id=$1::uuid AND c.code='ebay' AND c.environment='sandbox'`, listingID).
		Scan(&record.ListingID, &record.ChannelID, &record.ExternalSKU, &record.OfferID,
			&record.ExternalListingID, &record.MarketplaceID, &record.LocationKey, &record.Listed)
	if errors.Is(err, pgx.ErrNoRows) {
		return ebayStockListing{}, syncing.ErrNotFound
	}
	return record, err
}

func (a *InventoryAdapter) readyToken(ctx context.Context, channelID string) (string, error) {
	if a == nil || !a.config.Enabled || a.client == nil || a.repo == nil {
		return "", &syncing.RefusedError{Channel: "ebay", Reason: "eBay Sandbox read access is not configured"}
	}
	var code, environment, channelStatus, connectionStatus, sellerID, marketplace string
	var verified, sellerReady bool
	err := a.repo.pool.QueryRow(ctx, `SELECT c.code,c.environment,c.status,e.connection_status,e.seller_user_id,e.marketplace_id,
		COALESCE(v.status='VERIFIED',false),COALESCE(v.seller_registration_completed,false)
		FROM channels c JOIN ebay_connections e ON e.channel_id=c.id
		LEFT JOIN LATERAL (SELECT status,seller_registration_completed FROM ebay_verification_runs
			WHERE channel_id=c.id ORDER BY verified_at DESC,id DESC LIMIT 1) v ON true
		WHERE c.id=$1::uuid`, channelID).Scan(&code, &environment, &channelStatus, &connectionStatus, &sellerID, &marketplace, &verified, &sellerReady)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", &syncing.RefusedError{Channel: "ebay", Reason: "eBay seller connection was not found"}
	}
	if err != nil {
		return "", err
	}
	if code != "ebay" || environment != "sandbox" || channelStatus != "connected" || connectionStatus != "connected" ||
		marketplace != a.config.MarketplaceID || sellerID == "" || !verified || !sellerReady {
		return "", &syncing.RefusedError{Channel: "ebay", Reason: "eBay Sandbox seller and marketplace must pass the latest verification before inventory reads"}
	}
	token, err := a.repo.AccessToken(ctx, channelID, a.client)
	if err != nil {
		return "", &syncing.RefusedError{Channel: "ebay", Reason: "eBay seller authorization is unavailable; reconnect the Sandbox account"}
	}
	return token, nil
}

var _ syncing.Deliverer = (*InventoryAdapter)(nil)
var _ syncing.StockReader = (*InventoryAdapter)(nil)
