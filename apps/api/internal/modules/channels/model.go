// Package channels serves the shop's selling channels and the SKU mappings behind them.
//
// It exists because "multi-channel" was, until now, a column on an order. Everything a
// reconciliation needs — how many listings a channel carries, what stock it was last told,
// what it says it has, and whether those three agree — had nowhere to live.
package channels

import (
	"errors"
	"regexp"
)

var (
	ErrValidation   = errors.New("invalid channel query")
	ErrNotFound     = errors.New("channel not found")
	ErrInconsistent = errors.New("channel integrity error")
	ErrConflict     = errors.New("channel mapping conflict")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validUUID(s string) bool {
	return uuidPattern.MatchString(s) && s != "00000000-0000-0000-0000-000000000000"
}

// Channel lifecycle, mirroring the CHECK on channels.status.
//
//	disconnected ──> connected ──> syncing ──> connected
//	      ▲               │            │
//	      └───────────────┴────────────┴──> error
//
// 'error' is a place to stop and read the message, not a state a channel rests in: the next
// successful delivery returns it to 'connected'. That is why it has no edge out to anything
// except a delivery, and why channels_error_has_message requires the reason to be present.
const (
	StatusConnected    = "connected"
	StatusDisconnected = "disconnected"
	StatusSyncing      = "syncing"
	StatusError        = "error"
)

// The four values of channels.type and channels.environment. They are separate fields and the
// UI is expected to render both: a simulator standing in for a marketplace is the single
// easiest way for a demo to be mistaken for an integration, and the pair (type, environment)
// is what makes that impossible to do by accident.
const (
	TypePOS         = "pos"
	TypeMarketplace = "marketplace"
	TypeWebsite     = "website"
	TypeSimulator   = "simulator"

	EnvironmentSandbox     = "sandbox"
	EnvironmentProduction  = "production"
	EnvironmentSimulated   = "simulated"
	EnvironmentDevelopment = "development"
)

var statusValues = map[string]bool{
	StatusConnected:    true,
	StatusDisconnected: true,
	StatusSyncing:      true,
	StatusError:        true,
}

// Channel is one selling endpoint of the shop.
type Channel struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Environment string `json:"environment"`
	Status      string `json:"status"`
	// LastError is set only when Status is "error", and is empty otherwise. The pair is not
	// optional information: a channel that says it failed and does not say why is a row an
	// operator has to guess about.
	LastError string `json:"last_error,omitempty"`
	LastSync  string `json:"last_sync,omitempty"`
	// MappingCount is the number of mapped SKUs, counted in SQL so it describes the whole
	// channel rather than the page a client happens to be holding.
	MappingCount int64 `json:"mapping_count"`
}

type ChannelList struct {
	Channels []Channel `json:"channels"`
	// NextCursor is empty when the page was not full, i.e. there is nothing more to walk.
	NextCursor string `json:"next_cursor,omitempty"`
}

// Mapping is one canonical SKU offered on one channel.
//
// CoreOnHand and friends are POINTERS because a listing whose variant has no balance row is a
// broken row, not a sold-out one. Reporting it as zero would render it indistinguishable from
// a variant the shop has genuinely sold out of, and the reconciliation that exists to catch
// exactly that would be the thing that hid it.
type Mapping struct {
	ID                    string  `json:"id"`
	ChannelID             string  `json:"channel_id"`
	VariantID             string  `json:"variant_id"`
	ProductID             string  `json:"product_id"`
	ProductName           string  `json:"product_name"`
	ProductCategory       string  `json:"product_category"`
	ProductBrand          string  `json:"product_brand,omitempty"`
	ProductCode           *string `json:"product_code"`
	ProductVariantCount   int64   `json:"product_variant_count"`
	VariantColor          string  `json:"variant_color,omitempty"`
	ColorDescription      string  `json:"color_description,omitempty"`
	VariantSize           string  `json:"variant_size,omitempty"`
	Barcode               *string `json:"barcode"`
	PriceMinor            *int64  `json:"price_minor"`
	Currency              string  `json:"currency"`
	TotalReceived         int64   `json:"total_received"`
	PendingInbound        int64   `json:"pending_inbound"`
	AwaitingShipment      int64   `json:"awaiting_shipment"`
	InTransit             int64   `json:"in_transit"`
	UnitsSold30Days       int64   `json:"units_sold_30d"`
	PendingReturn         int64   `json:"pending_return"`
	ExternalSKU           string  `json:"external_sku"`
	ExternalProduct       string  `json:"external_product_id,omitempty"`
	ExternalVariant       string  `json:"external_variant_id,omitempty"`
	ExternalInventoryItem string  `json:"external_inventory_item_id,omitempty"`
	ExternalLocation      string  `json:"external_location_id,omitempty"`
	InventoryTracked      bool    `json:"inventory_tracking_enabled"`
	MappingStatus         string  `json:"mapping_status"`
	IssueReason           string  `json:"issue_reason,omitempty"`
	LastVerifiedAt        string  `json:"last_verified_at,omitempty"`
	CanonicalSKU          string  `json:"canonical_sku"`
	Listed                bool    `json:"listed"`
	VariantIsActive       bool    `json:"variant_is_active"`
	PushedVersion         int64   `json:"pushed_version"`
	TargetQuantity        *int64  `json:"target_quantity"`
	TargetVersion         int64   `json:"target_version"`
	TargetAt              string  `json:"target_at,omitempty"`
	PushedOnHand          *int64  `json:"pushed_on_hand"`
	ReportedOnHand        *int64  `json:"reported_on_hand"`
	ReportedAt            string  `json:"reported_at,omitempty"`
	WooRemoteRevision     *int64  `json:"woocommerce_remote_revision,omitempty"`
	WooRemoteObservedAt   string  `json:"woocommerce_remote_observed_at,omitempty"`
	// PushedQuantity and ReportedQuantity are the SAME reconciliation, measured on the
	// available-to-sell basis the channel was actually told to hold. They exist alongside the
	// on_hand pair rather than replacing it: an old row is compared on on_hand and a new one on
	// ATS, and which pair to read is decided by QuantityBasis, not guessed from the values.
	PushedQuantity   *int64 `json:"pushed_quantity"`
	ReportedQuantity *int64 `json:"reported_quantity"`
	// QuantityBasis is "ats" or "legacy". A legacy row's quantities are gross on_hand numbers
	// from before this change and must be read as such.
	QuantityBasis string `json:"quantity_basis"`
	// LegacyOnHand is the frozen pre-migration gross push, kept so a legacy row's basis stays
	// explainable after pushed_on_hand starts moving under the dual write.
	LegacyOnHand                   *int64 `json:"legacy_on_hand"`
	CoreOnHand                     *int64 `json:"core_on_hand"`
	CoreReserved                   *int64 `json:"core_reserved"`
	CoreSafetyBuffer               *int64 `json:"core_safety_buffer"`
	CoreVersion                    *int64 `json:"core_version"`
	LatestSyncStatus               string `json:"latest_sync_status,omitempty"`
	LatestSyncVerifiedAt           string `json:"latest_sync_verified_at,omitempty"`
	LatestSyncAttemptAt            string `json:"latest_sync_attempt_at,omitempty"`
	LatestSyncErrorCode            string `json:"latest_sync_error_code,omitempty"`
	LatestSyncRequestedAvailable   *int64 `json:"latest_sync_requested_available"`
	LatestSyncRemoteAfter          *int64 `json:"latest_sync_remote_after"`
	LatestSyncCoreVersion          *int64 `json:"latest_sync_core_version"`
	LatestSyncTargetVersion        *int64 `json:"latest_sync_target_version"`
	LatestSyncMutationAcknowledged *bool  `json:"latest_sync_mutation_acknowledged"`
	SyncPending                    bool   `json:"sync_pending"`
	// Drifted says whether the CHANNEL disagrees with the core. It is a separate fact from
	// PushState on purpose: a listing can be both late and wrong ("superseded" and drifted),
	// and collapsing the two into one state would force the reader to lose whichever the
	// enum did not have room for.
	//
	// It is computed on the server, so every client classifies the same listing the same
	// way instead of each re-deriving the rule — and re-deriving it wrongly is exactly how a
	// reconciliation ends up disagreeing with itself.
	Drifted bool `json:"drifted"`
	// PushState describes the DELIVERY, not the agreement:
	//
	//	never       nothing has ever been pushed to this listing
	//	unknown     something was pushed, the channel has not answered
	//	superseded  a newer core change has not been pushed yet
	//	current     what the channel reports is what the core holds, at the pushed version
	PushState string `json:"push_state"`
}

type MappingList struct {
	Mappings        []Mapping             `json:"mappings"`
	NextCursor      string                `json:"next_cursor,omitempty"`
	TotalCount      int64                 `json:"total_count"`
	Summary         ChannelProductSummary `json:"summary"`
	Issues          []MappingIssue        `json:"issues"`
	IssueCount      int64                 `json:"issue_count"`
	NextIssueCursor string                `json:"next_issue_cursor,omitempty"`
}

// ChannelProductSummary describes the full channel catalogue. Stock totals are nil whenever
// one or more mapped variants has no balance row, rather than presenting a misleading partial sum.
type ChannelProductSummary struct {
	ProductCount         int64  `json:"product_count"`
	VariantCount         int64  `json:"variant_count"`
	MissingBalanceCount  int64  `json:"missing_balance_count"`
	TotalOnHand          *int64 `json:"total_on_hand"`
	TotalReserved        *int64 `json:"total_reserved"`
	TotalAvailableToSell *int64 `json:"total_available_to_sell"`
	TotalReceived        int64  `json:"total_received"`
	PendingInbound       int64  `json:"pending_inbound"`
	AwaitingShipment     int64  `json:"awaiting_shipment"`
	InTransit            int64  `json:"in_transit"`
	PendingReturn        int64  `json:"pending_return"`
}

// MappingIssue is safe, operator-facing evidence for a listing that could not be mapped or
// that disappeared from a complete remote snapshot. It intentionally excludes API responses.
type MappingIssue struct {
	ExternalVariantID string `json:"external_variant_id"`
	ExternalProductID string `json:"external_product_id"`
	SKU               string `json:"sku,omitempty"`
	ProductTitle      string `json:"product_title,omitempty"`
	Reason            string `json:"reason"`
	LastSeenAt        string `json:"last_seen_at"`
}

// push_state values. A listing is one of these three and the three are genuinely different
// states an operator acts on differently.
const (
	PushNever      = "never"      // listed but nothing has ever been sent
	PushCurrent    = "current"    // delivery for the current Core version has landed
	PushSuperseded = "superseded" // the core has moved since the last successful push
	PushDrifted    = "drifted"    // the channel says something the core does not
	PushUnknown    = "unknown"    // the channel has not answered yet
)

// quantity_basis values, mirroring the CHECK on channel_listings.quantity_basis.
//
//	legacy  the quantities on this row are gross on_hand numbers from before the ATS change
//	ats     the quantities are available-to-sell, the number a channel should actually hold
const (
	BasisLegacy = "legacy"
	BasisATS    = "ats"
)

type ListParams struct {
	Cursor      string
	IssueCursor string
	Limit       int
}
