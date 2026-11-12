package lazada

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// InventoryAdapter exposes independent remote reads to the existing allocation and
// reconciliation pipeline. Writes stay closed until the seller's stock model and API
// permission have been verified; an unverified overwrite can create overselling.
type InventoryAdapter struct {
	Pool   *pgxpool.Pool
	Repo   *Repository
	Client *Client
}

func (a *InventoryAdapter) Channel(ctx context.Context, channelID string) (string, error) {
	var code string
	err := a.Pool.QueryRow(ctx, `SELECT c.code FROM channels c JOIN lazada_connections l ON l.channel_id=c.id
		WHERE c.id=$1::uuid AND c.environment='production' AND c.status='connected' AND l.status='connected' AND l.country='vn'`, channelID).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotConnected
	}
	return code, err
}

func (a *InventoryAdapter) RepairEnabled(context.Context, string) bool { return false }

func (a *InventoryAdapter) Push(context.Context, syncing.PushRequest) (syncing.PushResult, error) {
	return syncing.PushResult{VerificationStatus: "BLOCKED", EvidenceErrorCode: "BLOCKED_BY_PLATFORM_PERMISSION"},
		&syncing.RefusedError{Channel: "lazada", Reason: "BLOCKED_BY_PLATFORM_PERMISSION"}
}

type stockValue int64

func (v *stockValue) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		return fmt.Errorf("null Lazada stock")
	}
	n, err := strconv.ParseInt(string(trimJSONQuotes(raw)), 10, 64)
	if err != nil || n < 0 {
		return fmt.Errorf("invalid Lazada stock")
	}
	*v = stockValue(n)
	return nil
}

func trimJSONQuotes(raw []byte) []byte {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		return raw[1 : len(raw)-1]
	}
	return raw
}

type stockSKU struct {
	ID          remoteID    `json:"SkuId"`
	SellerSKU   string      `json:"SellerSku"`
	Status      string      `json:"Status"`
	Sellable    *stockValue `json:"sellableQuantity"`
	SellableAlt *stockValue `json:"SellableQuantity"`
	Quantity    *stockValue `json:"quantity"`
	FBL         []any       `json:"fblWarehouseInventories"`
	Warehouses  []any       `json:"multiWarehouseInventories"`
	Campaigns   []any       `json:"channelInventories"`
}

func (sku stockSKU) readableQuantity() (int64, bool) {
	if !strings.EqualFold(sku.Status, "active") || len(sku.FBL) != 0 || len(sku.Warehouses) != 0 || len(sku.Campaigns) != 0 {
		return 0, false
	}
	quantity := sku.Sellable
	if quantity == nil {
		quantity = sku.SellableAlt
	}
	if quantity == nil {
		quantity = sku.Quantity
	}
	if quantity == nil {
		return 0, false
	}
	return int64(*quantity), true
}

func (a *InventoryAdapter) ReadStock(ctx context.Context, listingID string) (syncing.ChannelStockSnapshot, error) {
	var channelID, itemID, skuID, sellerSKU string
	err := a.Pool.QueryRow(ctx, `SELECT c.id::text,l.external_product_id,l.external_variant_id,l.external_sku
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN lazada_connections lc ON lc.channel_id=c.id
		WHERE l.id=$1::uuid AND c.code='lazada' AND c.environment='production' AND c.status='connected'
		AND lc.status='connected' AND l.listed AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL`, listingID).
		Scan(&channelID, &itemID, &skuID, &sellerSKU)
	if errors.Is(err, pgx.ErrNoRows) {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "MAPPING_UNVERIFIED"}
	}
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	token, err := a.Repo.AccessToken(ctx, channelID, a.Client)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	var response struct {
		Data struct {
			ID     remoteID   `json:"item_id"`
			Status string     `json:"status"`
			SKUs   []stockSKU `json:"skus"`
		} `json:"data"`
	}
	if err = a.Client.Get(ctx, "/product/item/get", token, url.Values{"item_id": {itemID}}, &response); err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if string(response.Data.ID) != itemID || !strings.EqualFold(response.Data.Status, "active") {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "REMOTE_IDENTITY_MISMATCH"}
	}
	for _, sku := range response.Data.SKUs {
		if string(sku.ID) != skuID {
			continue
		}
		if sku.SellerSKU != sellerSKU {
			return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "STOCK_MODEL_OR_IDENTITY_UNVERIFIED"}
		}
		quantity, ok := sku.readableQuantity()
		if !ok {
			return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "STOCK_MODEL_OR_QUANTITY_UNVERIFIED"}
		}
		return syncing.ChannelStockSnapshot{ListingID: listingID, Quantity: quantity, ObservedAt: time.Now().UTC()}, nil
	}
	return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "SKU_NOT_FOUND"}
}

var _ syncing.Deliverer = (*InventoryAdapter)(nil)
var _ syncing.StockReader = (*InventoryAdapter)(nil)
var _ syncing.RepairCapability = (*InventoryAdapter)(nil)
