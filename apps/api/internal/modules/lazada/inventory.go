package lazada

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

// InventoryAdapter reads Lazada's independently reported sellable quantity and writes only
// after the seller enables the inventory-write gate and one stock source is verified.
type InventoryAdapter struct {
	Config config.LazadaConfig
	Pool   *pgxpool.Pool
	Repo   *Repository
	Client *Client
}

const dropshippingCode = "dropshipping"

func managesDropshipping(cfg config.LazadaConfig, channelID string, accessOnly bool) bool {
	return accessOnly && channelID != "" && cfg.TestDropshippingChannelID == channelID
}

type inventoryListing struct {
	ManagedDropshipping                                   bool
	MappingRevision                                       string
	IdentityVerified                                      bool
	ListingID, ChannelID, VariantID, CoreSKU, ExternalSKU string
	ItemID, SKUID, AllocationState, QuantityBasis         string
	Listed, Verified, VariantActive, ProductActive        bool
	Version, OnHand, Reserved, SafetyBuffer, ATS          int64
	PushedVersion, TargetVersion, TargetQuantity          int64
	TargetAllocationRevision, CurrentAllocationRevision   int64
	AllocationCoreVersion                                 int64
	ReportedQuantity                                      pgtype.Int8
	ReportedAt                                            pgtype.Timestamptz
}

func (a *InventoryAdapter) Channel(ctx context.Context, channelID string) (string, error) {
	if a == nil || a.Pool == nil {
		return "", syncing.ErrUnavailable
	}
	var code string
	err := a.Pool.QueryRow(ctx, `SELECT c.code FROM channels c JOIN lazada_connections l ON l.channel_id=c.id
		WHERE c.id=$1::uuid AND c.code='lazada' AND c.environment='production' AND c.status='connected'
		AND l.status='connected' AND l.country='vn'`, channelID).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotConnected
	}
	return code, err
}

func (a *InventoryAdapter) writeConfigured() bool {
	return a != nil && a.Config.Enabled && a.Config.WriteEnabled && a.Config.InventoryWriteEnabled &&
		a.Pool != nil && a.Repo != nil && a.Client != nil
}

func (a *InventoryAdapter) RepairEnabled(ctx context.Context, channelID string) bool {
	if !a.writeConfigured() {
		return false
	}
	code, err := a.Channel(ctx, channelID)
	return err == nil && code == "lazada"
}

func (a *InventoryAdapter) loadListing(ctx context.Context, listingID string) (inventoryListing, error) {
	var state inventoryListing
	var accessOnly bool
	err := a.Pool.QueryRow(ctx, `SELECT l.id::text,l.channel_id::text,l.variant_id::text,v.sku,l.external_sku,
		COALESCE(l.external_product_id,''),COALESCE(l.external_variant_id,''),COALESCE(l.allocation_state,'excluded'),COALESCE(l.quantity_basis,''),
		l.listed,(l.external_verified_at IS NOT NULL),v.is_active,(p.status='active'),
		b.version,b.on_hand,b.reserved,b.safety_buffer,GREATEST(0,b.on_hand::bigint-b.reserved::bigint-b.safety_buffer::bigint),
		l.pushed_version,COALESCE(l.target_version,0),COALESCE(l.target_quantity,-1),
		COALESCE(l.target_allocation_revision,0),
		COALESCE((SELECT plan.allocation_revision FROM allocation_plans plan WHERE plan.variant_id=l.variant_id
			AND plan.status='applying' AND plan.core_version=b.version ORDER BY plan.started_at DESC LIMIT 1),s.current_revision,0),
		COALESCE((SELECT plan.core_version FROM allocation_plans plan WHERE plan.variant_id=l.variant_id
			AND plan.status='applying' AND plan.core_version=b.version ORDER BY plan.started_at DESC LIMIT 1),s.core_version,0),
		l.reported_quantity,l.reported_at,(lc.access_token_expires_at IS NULL AND lc.refresh_token_expires_at IS NULL AND lc.refresh_token_ciphertext IS NULL)
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN lazada_connections lc ON lc.channel_id=c.id
		JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id
		JOIN inventory_balances b ON b.variant_id=v.id LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
		WHERE l.id=$1::uuid AND c.code='lazada' AND c.environment='production' AND c.status='connected'
		AND lc.status='connected' AND lc.country='vn'`, listingID).
		Scan(&state.ListingID, &state.ChannelID, &state.VariantID, &state.CoreSKU, &state.ExternalSKU,
			&state.ItemID, &state.SKUID, &state.AllocationState, &state.QuantityBasis, &state.Listed, &state.Verified,
			&state.VariantActive, &state.ProductActive, &state.Version, &state.OnHand, &state.Reserved, &state.SafetyBuffer, &state.ATS,
			&state.PushedVersion, &state.TargetVersion, &state.TargetQuantity, &state.TargetAllocationRevision,
			&state.CurrentAllocationRevision, &state.AllocationCoreVersion, &state.ReportedQuantity, &state.ReportedAt, &accessOnly)
	state.ManagedDropshipping = managesDropshipping(a.Config, state.ChannelID, accessOnly)
	if errors.Is(err, pgx.ErrNoRows) {
		return inventoryListing{}, &syncing.RefusedError{Channel: "lazada", Reason: "MAPPING_UNVERIFIED"}
	}
	if err == nil {
		relation, e := listingidentity.Resolve(ctx, a.Pool, listingidentity.Request{ChannelID: state.ChannelID, ListingID: state.ListingID, VariantID: state.VariantID, ExternalProductID: state.ItemID, ExternalVariantID: state.SKUID, ObservedSKU: state.ExternalSKU})
		if e != nil {
			return state, e
		}
		state.IdentityVerified = relation.CoreSKU == state.CoreSKU
		state.MappingRevision = relation.Revision
	}
	return state, err
}

func (s inventoryListing) validReadMapping() bool {
	return s.Listed && s.Verified && s.VariantActive && s.ProductActive &&
		s.QuantityBasis == "ats" && s.CoreSKU != "" && (s.ExternalSKU == s.CoreSKU || s.IdentityVerified) &&
		s.ItemID != "" && s.SKUID != ""
}

func (s inventoryListing) validMapping() bool {
	return s.validReadMapping() && (s.AllocationState == "participating" || s.AllocationState == "joining" || s.AllocationState == "leaving")
}

func validPushState(s inventoryListing, req syncing.PushRequest) bool {
	return s.validMapping() && s.ListingID == req.ListingID && s.ChannelID == req.ChannelID && s.VariantID == req.VariantID &&
		s.CoreSKU == req.SKU && s.ExternalSKU == req.ExternalSKU && req.ChannelCode == "lazada" &&
		req.Quantity >= 0 && req.Quantity <= s.ATS && req.OnHand == s.OnHand &&
		s.Version == req.Version && s.Version > 0 && s.TargetVersion == req.Version && s.TargetQuantity == req.Quantity &&
		s.TargetAllocationRevision == req.AllocationRevision && s.CurrentAllocationRevision == req.AllocationRevision &&
		s.AllocationCoreVersion == req.Version && s.PushedVersion <= req.Version &&
		s.Reserved >= 0 && s.SafetyBuffer >= 0 && s.Reserved <= s.OnHand && s.SafetyBuffer <= s.OnHand-s.Reserved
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
	ID          remoteID         `json:"SkuId"`
	SellerSKU   string           `json:"SellerSku"`
	Status      string           `json:"Status"`
	Withheld    *stockValue      `json:"withholdQuantity"`
	Occupied    *stockValue      `json:"occupyQuantity"`
	Sellable    *stockValue      `json:"sellableQuantity"`
	SellableAlt *stockValue      `json:"SellableQuantity"`
	Quantity    *stockValue      `json:"quantity"` // Physical quantity is deliberately never used as ATS.
	FBL         []any            `json:"fblWarehouseInventories"`
	Warehouses  []warehouseStock `json:"multiWarehouseInventories"`
	Campaigns   []any            `json:"channelInventories"`
}

type warehouseStock struct {
	Withheld *stockValue `json:"withholdQuantity"`
	Occupied *stockValue `json:"occupyQuantity"`
	Type     string      `json:"warehouseType"`
	Code     string      `json:"warehouseCode"`
	Sellable *stockValue `json:"sellableQuantity"`
}

// Match the warehouse code, never warehouseType (shared by multiple warehouses).
func (sku stockSKU) dropshippingQuantity() (int64, bool) {
	if len(sku.FBL) != 0 || len(sku.Campaigns) != 0 {
		return 0, false
	}
	var found *stockValue
	for _, wh := range sku.Warehouses {
		if wh.Code == "" {
			return 0, false
		}
		if wh.Code != dropshippingCode {
			continue
		}
		if found != nil || wh.Sellable == nil || (wh.Type != "" && wh.Type != dropshippingCode) {
			return 0, false
		}
		found = wh.Sellable
	}
	if found == nil {
		return 0, false
	}
	return int64(*found), true
}

func (sku stockSKU) readableQuantity() (int64, bool) {
	if !strings.EqualFold(sku.Status, "active") {
		return 0, false
	}
	return sku.sellableQuantity()
}

func (sku stockSKU) sellableQuantity() (int64, bool) {
	if len(sku.FBL) != 0 || len(sku.Campaigns) != 0 {
		return 0, false
	}
	if sku.Sellable != nil && sku.SellableAlt != nil && *sku.Sellable != *sku.SellableAlt {
		return 0, false
	}
	quantity := sku.Sellable
	if quantity == nil {
		quantity = sku.SellableAlt
	}
	if len(sku.Warehouses) > 0 {
		if len(sku.Warehouses) != 1 {
			return 0, false
		}
		warehouse := sku.Warehouses[0]
		if !strings.EqualFold(warehouse.Code, dropshippingCode) || warehouse.Sellable == nil {
			return 0, false
		}
		if quantity != nil && *quantity != *warehouse.Sellable {
			return 0, false
		}
		quantity = warehouse.Sellable
	}
	if quantity == nil {
		return 0, false
	}
	return int64(*quantity), true
}

type stockResponse struct {
	Data struct {
		ID     remoteID   `json:"item_id"`
		Status string     `json:"status"`
		SKUs   []stockSKU `json:"skus"`
	} `json:"data"`
}

func (a *InventoryAdapter) readRemoteStock(ctx context.Context, state inventoryListing) (syncing.ChannelStockSnapshot, error) {
	token, err := a.Repo.AccessToken(ctx, state.ChannelID, a.Client)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	var response stockResponse
	if err := a.Client.Get(ctx, "/product/item/get", token, url.Values{"item_id": {state.ItemID}}, &response); err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	return stockSnapshot(state, response)
}

func stockSnapshot(state inventoryListing, response stockResponse) (syncing.ChannelStockSnapshot, error) {
	if string(response.Data.ID) != state.ItemID || !strings.EqualFold(response.Data.Status, "active") {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "REMOTE_IDENTITY_MISMATCH"}
	}
	var match *stockSKU
	for i := range response.Data.SKUs {
		if string(response.Data.SKUs[i].ID) != state.SKUID {
			continue
		}
		if match != nil {
			return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "DUPLICATE_REMOTE_SKU_ID"}
		}
		match = &response.Data.SKUs[i]
	}
	if match == nil {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "SKU_NOT_FOUND"}
	}
	if match.SellerSKU != state.ExternalSKU {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "STOCK_MODEL_OR_IDENTITY_UNVERIFIED"}
	}
	quantity, ok := match.readableQuantity()
	if state.ManagedDropshipping {
		quantity, ok = match.dropshippingQuantity()
		ok = ok && strings.EqualFold(match.Status, "active")
	}
	if !ok {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "STOCK_MODEL_OR_QUANTITY_UNVERIFIED"}
	}
	states := map[string]int64{"sellable_quantity": quantity}
	withheld, occupied := match.Withheld, match.Occupied
	for _, wh := range match.Warehouses {
		if wh.Code == dropshippingCode {
			withheld, occupied = wh.Withheld, wh.Occupied
		}
	}
	if withheld != nil && occupied != nil {
		states["withhold_quantity"] = int64(*withheld)
		states["occupy_quantity"] = int64(*occupied)
	}
	revision := remoteStockRevision(state.ItemID, state.SKUID, match.Status, match.SellerSKU, quantity)
	return syncing.ChannelStockSnapshot{ListingID: state.ListingID, Quantity: quantity, RemoteVersion: revision,
		RemoteRevision: revision, ObservedAt: time.Now().UTC(), QuantityStates: states}, nil
}

func remoteStockRevision(itemID, skuID, status, sellerSKU string, quantity int64) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(itemID + "|" + skuID + "|" + strings.ToLower(status) + "|" + sellerSKU + "|" + strconv.FormatInt(quantity, 10)))
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

func (a *InventoryAdapter) ReadStock(ctx context.Context, listingID string) (syncing.ChannelStockSnapshot, error) {
	if a == nil || a.Pool == nil || a.Repo == nil || a.Client == nil {
		return syncing.ChannelStockSnapshot{}, syncing.ErrUnavailable
	}
	state, err := a.loadListing(ctx, listingID)
	if err != nil {
		return syncing.ChannelStockSnapshot{}, err
	}
	if !state.validReadMapping() {
		return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "lazada", Reason: "MAPPING_UNVERIFIED"}
	}
	return a.readRemoteStock(ctx, state)
}

func (a *InventoryAdapter) safeToIncrease(ctx context.Context, state inventoryListing, manuallyConfirmed bool) error {
	var safe bool
	err := a.Pool.QueryRow(ctx, `SELECT ($3 OR COALESCE((SELECT last_success_at >= clock_timestamp()-interval '20 minutes'
		AND last_error_code IS NULL FROM lazada_order_poll_checkpoints WHERE channel_id=$1::uuid),false))
		AND NOT EXISTS(SELECT 1 FROM lazada_order_receipts r JOIN lazada_order_item_snapshots i
			ON i.channel_id=r.channel_id AND i.external_order_id=r.external_order_id
			WHERE r.channel_id=$1::uuid AND i.seller_sku=$2 AND r.ingestion_status NOT IN ('processed','ignored'))`,
		state.ChannelID, state.ExternalSKU, manuallyConfirmed).Scan(&safe)
	if err != nil {
		return err
	}
	if !safe {
		if manuallyConfirmed {
			return &syncing.DeferredError{Reason: "A matching Lazada order is unresolved; inventory increase is deferred", RetryAfter: 2 * time.Minute}
		}
		return &syncing.DeferredError{Reason: "Lazada order polling is stale or a matching Lazada order is unresolved; inventory increase is deferred", RetryAfter: 2 * time.Minute}
	}
	pending, err := syncing.HasPendingInboundForListing(ctx, a.Pool, state.ListingID)
	if err != nil {
		return err
	}
	if pending {
		return &syncing.DeferredError{Reason: "A matching Lazada order has not finished importing into Core; inventory increase is deferred", RetryAfter: 2 * time.Minute}
	}
	return nil
}

// A manual confirmation owns only the quantity independently read in its preview and preflight.
func (a *InventoryAdapter) manuallyConfirmedStep(ctx context.Context, req syncing.PushRequest, observed int64) (bool, error) {
	var confirmed bool
	err := a.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM allocation_execution_steps s
		JOIN allocation_plans p ON p.id=s.plan_id
		JOIN allocation_plan_items i ON i.plan_id=p.id AND i.listing_id=s.listing_id
		WHERE s.id::text=$1 AND s.listing_id=$2::uuid AND s.status='in_progress'
		AND s.target_quantity=$3 AND p.variant_id=$4::uuid AND p.allocation_revision=$5
		AND p.status='applying' AND p.plan_kind='reallocation' AND p.publication_workflow_id IS NULL
		AND p.preview_source='manual'
		AND s.before_quantity=$6 AND i.reported_quantity=$6 AND i.preflight_observed_quantity=$6)`,
		req.EventID, req.ListingID, req.Quantity, req.VariantID, req.AllocationRevision, observed).Scan(&confirmed)
	return confirmed, err
}

// An additive write with a lost response is safe to retry only after a later successful
// order poll has allowed the original request time to settle. Until then, leave it queued.
func (a *InventoryAdapter) unresolvedWrite(ctx context.Context, listingID string) (bool, error) {
	var unresolved bool
	err := a.Pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM channel_sync_evidence e
		WHERE e.listing_id=$1::uuid AND e.channel_code='lazada' AND e.error_code='WRITE_OUTCOME_UNVERIFIED'
		AND e.verification_status IN ('UNVERIFIED','DEFERRED')
		AND NOT EXISTS(SELECT 1 FROM channel_sync_evidence v WHERE v.listing_id=e.listing_id
			AND v.id>e.id AND v.verification_status='VERIFIED')
		AND NOT EXISTS(SELECT 1 FROM lazada_order_poll_checkpoints p WHERE p.channel_id=e.channel_id
			AND p.last_success_at>=e.created_at+interval '2 minutes' AND p.last_error_code IS NULL))`, listingID).Scan(&unresolved)
	return unresolved, err
}

func (a *InventoryAdapter) decreaseAccountedByOrders(ctx context.Context, snapshot syncing.ReconciliationSnapshot, decrease int64) (bool, error) {
	if !snapshot.HasReported || snapshot.ReportedAt.IsZero() || snapshot.ExternalVariantID == "" || decrease < 1 {
		return false, nil
	}
	var accounted bool
	err := a.Pool.QueryRow(ctx, `SELECT COALESCE(sum((line->>'quantity')::bigint),0) >= $4
		FROM inbound_order_events e CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.payload->'lines','[]'::jsonb)) line
		WHERE e.channel_id=$1::uuid AND e.event_type='created' AND e.status='processed' AND e.created_at >= $2
		AND line->>'external_variant_id'=$3`, snapshot.ChannelID, snapshot.ReportedAt, snapshot.ExternalVariantID, decrease).Scan(&accounted)
	return accounted, err
}

func (a *InventoryAdapter) BeforeReconciliationRepair(ctx context.Context, snapshot syncing.ReconciliationSnapshot) (syncing.ReconciliationDecision, error) {
	if a == nil || a.Pool == nil {
		return syncing.ReconciliationDecision{}, syncing.ErrUnavailable
	}
	state, err := a.loadListing(ctx, snapshot.ListingID)
	if err != nil || !state.validMapping() || state.ChannelID != snapshot.ChannelID || state.VariantID != snapshot.VariantID ||
		state.ExternalSKU != snapshot.ExternalSKU || state.SKUID != snapshot.ExternalVariantID || state.Version != snapshot.CoreVersion ||
		state.TargetVersion != snapshot.CoreVersion || state.TargetQuantity != snapshot.Target ||
		state.CurrentAllocationRevision != snapshot.AllocationRevision || state.TargetAllocationRevision != snapshot.AllocationRevision {
		return syncing.ReconciliationDecision{Continue: false, State: "mapping_conflict", Action: "skip", Reason: "Lazada listing mapping or approved Core allocation changed"}, nil
	}
	if snapshot.HasReported && snapshot.Observed.Quantity < snapshot.ReportedQuantity {
		accounted, accountErr := a.decreaseAccountedByOrders(ctx, snapshot, snapshot.ReportedQuantity-snapshot.Observed.Quantity)
		if accountErr != nil {
			return syncing.ReconciliationDecision{}, accountErr
		}
		if !accounted {
			return syncing.ReconciliationDecision{Continue: false, State: "remote_decrease_unaccounted", Action: "defer_inbound", Reason: "Lazada sellable stock decreased without a matching imported Core order"}, nil
		}
	}
	if pending, pendingErr := syncing.HasPendingInboundForListing(ctx, a.Pool, snapshot.ListingID); pendingErr != nil {
		return syncing.ReconciliationDecision{}, pendingErr
	} else if pending {
		return syncing.ReconciliationDecision{Continue: false, State: "pending_order_ingestion", Action: "defer_inbound", Reason: "A matching Lazada order has not finished importing into Core"}, nil
	}
	if !snapshot.HasReported && snapshot.Observed.Quantity != 0 {
		return syncing.ReconciliationDecision{Continue: false, State: "unverified", Action: "skip", Reason: "Lazada stock baseline is unknown; only a verified zero quantity can establish the first baseline"}, nil
	}
	if snapshot.Target > snapshot.Observed.Quantity {
		if err := a.safeToIncrease(ctx, state, false); err != nil {
			var deferred *syncing.DeferredError
			if errors.As(err, &deferred) {
				return syncing.ReconciliationDecision{Continue: false, State: "deferred", Action: "defer_inbound", Reason: deferred.Error()}, nil
			}
			return syncing.ReconciliationDecision{}, err
		}
	}
	return syncing.ReconciliationDecision{Continue: true}, nil
}

func (a *InventoryAdapter) RecordReconciliationObservation(ctx context.Context, snapshot syncing.ReconciliationSnapshot) error {
	if a == nil || a.Pool == nil {
		return syncing.ErrUnavailable
	}
	state, err := a.loadListing(ctx, snapshot.ListingID)
	if err != nil {
		return err
	}
	if !state.validMapping() || state.ChannelID != snapshot.ChannelID || state.VariantID != snapshot.VariantID ||
		state.ExternalSKU != snapshot.ExternalSKU || state.SKUID != snapshot.ExternalVariantID || state.Version != snapshot.CoreVersion ||
		state.TargetVersion != snapshot.CoreVersion || state.TargetQuantity != snapshot.Target ||
		state.CurrentAllocationRevision != snapshot.AllocationRevision || state.TargetAllocationRevision != snapshot.AllocationRevision ||
		snapshot.Observed.ListingID != snapshot.ListingID || snapshot.Observed.Quantity < 0 {
		return syncing.ErrInconsistent
	}
	if state.ReportedQuantity.Valid != snapshot.HasReported ||
		state.ReportedQuantity.Valid && (state.ReportedQuantity.Int64 != snapshot.ReportedQuantity || !state.ReportedAt.Valid || !state.ReportedAt.Time.Equal(snapshot.ReportedAt)) {
		return nil
	}
	if snapshot.HasReported && snapshot.Observed.Quantity < snapshot.ReportedQuantity {
		accounted, accountErr := a.decreaseAccountedByOrders(ctx, snapshot, snapshot.ReportedQuantity-snapshot.Observed.Quantity)
		if accountErr != nil {
			return accountErr
		}
		if !accounted {
			return nil
		}
	}
	if !snapshot.HasReported {
		if snapshot.Observed.Quantity != 0 {
			return nil
		}
		if err := a.safeToIncrease(ctx, state, false); err != nil {
			var deferred *syncing.DeferredError
			if errors.As(err, &deferred) {
				return nil
			}
			return err
		}
	}
	result, err := a.Pool.Exec(ctx, `UPDATE channel_listings l SET reported_quantity=$3,reported_at=clock_timestamp(),updated_at=clock_timestamp()
		FROM channels c,inventory_balances b,variant_allocation_state s
		WHERE l.id=$1::uuid AND l.channel_id=$2::uuid AND c.id=l.channel_id AND c.code='lazada' AND c.environment='production'
		AND b.variant_id=l.variant_id AND b.version=$4 AND s.variant_id=l.variant_id AND s.current_revision=$5 AND s.core_version=$4
		AND l.listed AND l.allocation_state IN ('participating','joining','leaving') AND l.quantity_basis='ats'
		AND l.external_verified_at IS NOT NULL AND l.external_sku=$6 AND l.external_variant_id=$7
		AND l.target_version=$4 AND l.target_quantity=$8 AND l.target_allocation_revision=$5`,
		snapshot.ListingID, snapshot.ChannelID, snapshot.Observed.Quantity, snapshot.CoreVersion, snapshot.AllocationRevision,
		snapshot.ExternalSKU, snapshot.ExternalVariantID, snapshot.Target)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return syncing.ErrInconsistent
	}
	return nil
}

type stockAdjustment struct {
	ID               remoteID              `json:"SkuId"`
	SellableQuantity int64                 `json:"SellableQuantity,omitempty"`
	Warehouses       *warehouseAdjustments `json:"MultiWarehouseInventories,omitempty"`
}
type warehouseAdjustments struct {
	Items []warehouseAdjustment `json:"MultiWarehouseInventory"`
}
type warehouseAdjustment struct {
	Code  string `json:"WarehouseCode"`
	Delta int64  `json:"SellableQuantity"`
}

type adjustStockPayload struct {
	Request struct {
		Product struct {
			Skus struct {
				Sku []stockAdjustment `json:"Sku"`
			} `json:"Skus"`
		} `json:"Product"`
	} `json:"Request"`
}

func (c *Client) AdjustSellableQuantity(ctx context.Context, token, skuID string, delta int64, managed bool) error {
	if !validRemoteItemID(skuID) || delta == 0 || delta < -1_000_000_000 || delta > 1_000_000_000 {
		return &APIError{Code: "STOCK_ADJUSTMENT_INVALID"}
	}
	sku := stockAdjustment{ID: remoteID(skuID)}
	if managed {
		sku.Warehouses = &warehouseAdjustments{Items: []warehouseAdjustment{{Code: dropshippingCode, Delta: delta}}}
	} else {
		sku.SellableQuantity = delta
	}
	var payload adjustStockPayload
	payload.Request.Product.Skus.Sku = []stockAdjustment{sku}
	var response struct {
		Data json.RawMessage `json:"data"`
	}
	return c.productWrite(ctx, "/product/stock/sellable/adjust", token, payload, &response)
}

func (a *InventoryAdapter) Push(ctx context.Context, req syncing.PushRequest) (syncing.PushResult, error) {
	if a != nil {
		ctx = writegate.Bind(ctx, a.Pool, writegate.Target{ChannelID: req.ChannelID, ListingID: req.ListingID, VariantID: req.VariantID})
	}
	result := syncing.PushResult{EvidenceAvailable: true}
	if !a.RepairEnabled(ctx, req.ChannelID) {
		result.VerificationStatus, result.EvidenceErrorCode = "BLOCKED", "INVENTORY_WRITE_DISABLED"
		return result, &syncing.RefusedError{Channel: "lazada", Reason: "INVENTORY_WRITE_DISABLED"}
	}
	state, err := a.loadListing(ctx, req.ListingID)
	if err != nil {
		return result, err
	}
	if !validPushState(state, req) {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "STALE_OR_UNVERIFIED_TARGET"
		return result, &syncing.SupersededError{Channel: "lazada", Reason: "Lazada mapping or Core allocation changed before inventory delivery"}
	}
	before, err := a.readRemoteStock(ctx, state)
	if err != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "UNVERIFIED", "REMOTE_READ_FAILED"
		return result, err
	}
	result.RemoteBefore, result.RemoteBeforeKnown = before.Quantity, true
	result.RemoteStatesBefore = before.QuantityStates
	if req.Repair && req.ExpectedRemoteRevision != 0 && before.RemoteRevision != req.ExpectedRemoteRevision {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "REMOTE_REVISION_CHANGED"
		return result, &syncing.SupersededError{Channel: "lazada", Reason: "Lazada sellable quantity changed after reconciliation observed it"}
	}
	if !state.ReportedQuantity.Valid && before.Quantity != 0 {
		result.VerificationStatus, result.EvidenceErrorCode = "BLOCKED", "UNKNOWN_STOCK_BASELINE"
		return result, &syncing.RefusedError{Channel: "lazada", Reason: "Lazada stock baseline is unknown; only a verified zero quantity can establish the first baseline"}
	}
	manual, err := a.manuallyConfirmedStep(ctx, req, before.Quantity)
	if err != nil {
		return result, err
	}
	if !manual && state.ReportedQuantity.Valid && before.Quantity < state.ReportedQuantity.Int64 {
		accounted, accountErr := a.decreaseAccountedByState(ctx, state, state.ReportedQuantity.Int64-before.Quantity)
		if accountErr != nil {
			return result, accountErr
		}
		if !accounted {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "REMOTE_DECREASE_UNACCOUNTED"
			return result, &syncing.DeferredError{Reason: "Lazada sellable stock decreased without a matching imported Core order", RetryAfter: 2 * time.Minute}
		}
	}
	if before.Quantity != req.Quantity && req.Quantity > before.Quantity {
		if err := a.safeToIncrease(ctx, state, manual); err != nil {
			var deferred *syncing.DeferredError
			if errors.As(err, &deferred) {
				result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "ORDER_INGESTION_PENDING"
			}
			return result, err
		}
	}
	unresolved, err := a.unresolvedWrite(ctx, req.ListingID)
	if err != nil {
		return result, err
	}
	if unresolved {
		result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "ORDER_POLL_REQUIRED"
		return result, &syncing.DeferredError{Reason: "A previous Lazada stock adjustment has an unknown outcome; waiting for a successful order poll before retrying", RetryAfter: 2 * time.Minute}
	}
	if before.Quantity == req.Quantity {
		if err := a.assertCurrent(ctx, req, state); err != nil {
			result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "STALE_CORE_VERSION"
			return result, &syncing.SupersededError{Channel: "lazada", Reason: "Core inventory or Lazada allocation changed during delivery"}
		}
		result.RemoteAfterKnown, result.Reported = true, before.Quantity
		result.RemoteStatesAfter = before.QuantityStates
		result.Accepted = true
		result.VerificationStatus = "VERIFIED"
		result.VerifiedAt = time.Now().UTC()
		result.Message = "Lazada sellable quantity already matched the target and was independently verified"
		return result, nil
	}
	token, tokenErr := a.Repo.AccessToken(ctx, req.ChannelID, a.Client)
	if tokenErr != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "UNVERIFIED", "ACCESS_TOKEN_UNAVAILABLE"
		return result, tokenErr
	}
	if err := a.assertCurrent(ctx, req, state); err != nil {
		return result, err
	}
	delta := req.Quantity - before.Quantity
	mutationErr := a.Client.AdjustSellableQuantity(ctx, token, state.SKUID, delta, state.ManagedDropshipping)
	result.MutationAcknowledged = mutationErr == nil
	knownThrottle := false
	if mutationErr != nil {
		var apiErr *APIError
		knownThrottle = errors.As(mutationErr, &apiErr) && (apiErr.Code == "ApiCallLimit" || apiErr.Code == "901" || apiErr.Code == "1000")
	}
	after, readErr := a.ReadStock(ctx, req.ListingID)
	if readErr != nil {
		if knownThrottle {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "RATE_LIMITED"
			return result, &syncing.DeferredError{Reason: "Lazada rate limited the inventory adjustment; retry is deferred", RetryAfter: 2 * time.Minute}
		}
		if mutationErr == nil || ambiguousWriteError(mutationErr) {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "WRITE_OUTCOME_UNVERIFIED"
			return result, &syncing.DeferredError{Reason: "Lazada stock adjustment outcome is unknown; waiting for a successful order poll before retrying", RetryAfter: 2 * time.Minute}
		}
		result.VerificationStatus, result.EvidenceErrorCode = "UNVERIFIED", "READBACK_FAILED"
		return result, &syncing.RefusedError{Channel: "lazada", Reason: "Lazada rejected the stock adjustment and the read-back failed"}
	}
	result.RemoteAfterKnown, result.Reported = true, after.Quantity
	result.RemoteStatesAfter = after.QuantityStates
	if err := a.assertCurrent(ctx, req, state); err != nil {
		result.VerificationStatus, result.EvidenceErrorCode = "SUPERSEDED", "STALE_CORE_VERSION"
		return result, &syncing.SupersededError{Channel: "lazada", Reason: "Core inventory or Lazada allocation changed during delivery"}
	}
	if after.Quantity != req.Quantity {
		if knownThrottle && after.Quantity == before.Quantity {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "RATE_LIMITED"
			return result, &syncing.DeferredError{Reason: "Lazada rate limited the inventory adjustment; remote stock was unchanged", RetryAfter: 2 * time.Minute}
		}
		if mutationErr == nil || ambiguousWriteError(mutationErr) {
			result.VerificationStatus, result.EvidenceErrorCode = "DEFERRED", "WRITE_OUTCOME_UNVERIFIED"
			return result, &syncing.DeferredError{Reason: "Lazada stock adjustment could not be confirmed; waiting for a successful order poll before retrying", RetryAfter: 2 * time.Minute}
		}
		result.VerificationStatus, result.EvidenceErrorCode = "MISMATCH", "READBACK_MISMATCH"
		return result, &syncing.RefusedError{Channel: "lazada", Reason: "Lazada stock adjustment did not match its independent read-back; automatic retry is blocked"}
	}
	result.Accepted = true
	result.VerificationStatus = "VERIFIED"
	result.VerifiedAt = time.Now().UTC()
	result.Message = "Lazada sellable quantity was independently read back and verified"
	if result.MutationAcknowledged {
		_, _ = a.Pool.Exec(ctx, `UPDATE lazada_connections SET capabilities=jsonb_set(capabilities,'{inventory_write}','true'::jsonb),updated_at=clock_timestamp()
			WHERE channel_id=$1::uuid AND status='connected'`, req.ChannelID)
	}
	return result, nil
}

func ambiguousWriteError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return true
	}
	switch apiErr.Code {
	case "TRANSPORT_ERROR", "THROTTLED_OR_UNAVAILABLE", "HTTP_REJECTED", "INVALID_RESPONSE":
		return true
	default:
		return false
	}
}

func (a *InventoryAdapter) decreaseAccountedByState(ctx context.Context, state inventoryListing, decrease int64) (bool, error) {
	if !state.ReportedQuantity.Valid || !state.ReportedAt.Valid || state.SKUID == "" || decrease < 1 {
		return false, nil
	}
	var accounted bool
	err := a.Pool.QueryRow(ctx, `SELECT COALESCE(sum((line->>'quantity')::bigint),0) >= $4
		FROM inbound_order_events e CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.payload->'lines','[]'::jsonb)) line
		WHERE e.channel_id=$1::uuid AND e.event_type='created' AND e.status='processed' AND e.created_at >= $2
		AND line->>'external_variant_id'=$3`, state.ChannelID, state.ReportedAt.Time, state.SKUID, decrease).Scan(&accounted)
	return accounted, err
}

func (a *InventoryAdapter) assertCurrent(ctx context.Context, req syncing.PushRequest, old inventoryListing) error {
	current, err := a.loadListing(ctx, req.ListingID)
	if err != nil {
		return err
	}
	if !validPushState(current, req) || current.ManagedDropshipping != old.ManagedDropshipping || current.MappingRevision != old.MappingRevision || current.ItemID != old.ItemID || current.SKUID != old.SKUID || current.ExternalSKU != old.ExternalSKU {
		return &syncing.SupersededError{Channel: "lazada", Reason: "Lazada mapping or Core allocation changed during inventory delivery"}
	}
	return nil
}

var _ syncing.Deliverer = (*InventoryAdapter)(nil)
var _ syncing.StockReader = (*InventoryAdapter)(nil)
var _ syncing.RepairCapability = (*InventoryAdapter)(nil)
var _ syncing.ReconciliationCapability = (*InventoryAdapter)(nil)
