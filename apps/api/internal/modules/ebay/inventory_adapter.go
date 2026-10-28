package ebay

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// InventoryAdapter exposes an independently read eBay Offer quantity to the shared
// reconciliation reader. Push always refuses: no eBay inventory mutation is implemented.
type InventoryAdapter struct {
	config config.EbayConfig
	client *Client
	repo   *Repository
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
	if _, err := a.readyToken(ctx, req.ChannelID); err != nil {
		return blockedEbayResult("CHANNEL_UNAVAILABLE"), err
	}
	return blockedEbayResult("WRITE_DISABLED"), &syncing.RefusedError{Channel: "ebay", Reason: "eBay inventory writes are not implemented; the remote offer was not changed"}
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
	return syncing.ChannelStockSnapshot{ListingID: record.ListingID, Quantity: int64(offer.AvailableQuantity),
		ObservedAt: time.Now().UTC(), QuantityStates: states}, nil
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
