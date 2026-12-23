package onboarding

import (
	"context"
	"time"
)

type CutoverCount struct {
	VariantID            string `json:"variant_id"`
	PhysicalCount        *int64 `json:"physical_count"`
	CountBasis           string `json:"count_basis"`
	UnavailableNonOrder  int64  `json:"unavailable_non_order"`
	UnavailableConfirmed bool   `json:"unavailable_confirmed"`
}
type CutoverTargetInput struct {
	ListingID       string `json:"listing_id"`
	Quantity        int64  `json:"quantity"`
	TikiZeroConsent bool   `json:"tiki_zero_consent"`
}
type CutoverInput struct {
	ShopID           string               `json:"shop_id"`
	ExpectedRevision string               `json:"expected_revision"`
	Counts           []CutoverCount       `json:"counts"`
	Targets          []CutoverTargetInput `json:"targets"`
}
type CutoverObligation struct {
	RegistryID    string   `json:"registry_id"`
	ObservationID string   `json:"observation_id"`
	CoreOrderID   string   `json:"core_order_id"`
	LineID        string   `json:"line_id"`
	VariantID     string   `json:"variant_id"`
	ChannelID     string   `json:"channel_id"`
	Quantity      int64    `json:"quantity"`
	Accounted     string   `json:"accounted"`
	Reason        string   `json:"reason"`
	EvidenceIDs   []string `json:"evidence_ids"`
}
type CutoverTarget struct {
	ListingID                string   `json:"listing_id"`
	ChannelID                string   `json:"channel_id"`
	Platform                 string   `json:"platform"`
	ProductID                string   `json:"external_product_id"`
	VariantID                string   `json:"external_variant_id"`
	SKU                      string   `json:"external_sku"`
	MappingRevision          string   `json:"mapping_revision"`
	Generation               string   `json:"generation"`
	AccountKey               string   `json:"account_key"`
	SnapshotID               string   `json:"snapshot_id"`
	Fingerprint              string   `json:"fingerprint"`
	Current                  *int64   `json:"current_quantity"`
	Observed                 *int64   `json:"observed_quantity"`
	InFlight                 int64    `json:"in_flight_quantity"`
	Proposed                 *int64   `json:"proposed_quantity"`
	Preserved                int64    `json:"preserved_quantity"`
	InWriteScope             bool     `json:"in_write_scope"`
	RequiresCheckoutControl  bool     `json:"requires_checkout_control"`
	RequiresDecreaseReadback bool     `json:"requires_decrease_readback"`
	TikiZeroConsented        bool     `json:"tiki_zero_consented"`
	TikiZeroConsentRequired  bool     `json:"tiki_zero_consent_required"`
	Issues                   []string `json:"issues"`
}
type CutoverRow struct {
	VariantID            string              `json:"variant_id"`
	SKU                  string              `json:"sku"`
	Count                *int64              `json:"physical_count"`
	CountBasis           string              `json:"count_basis"`
	UnavailableNonOrder  int64               `json:"unavailable_non_order"`
	UnavailableConfirmed bool                `json:"unavailable_confirmed"`
	Managed              bool                `json:"managed_core"`
	CurrentOnHand        int64               `json:"current_on_hand"`
	Reserved             int64               `json:"reserved"`
	SafetyBuffer         int64               `json:"safety_buffer"`
	InventoryVersion     string              `json:"inventory_version"`
	POSRevision          string              `json:"pos_revision"`
	POSRemaining         int64               `json:"pos_remaining"`
	AccountedSold        int64               `json:"accounted_open_sold"`
	AccountedHeld        int64               `json:"accounted_open_held"`
	Unreflected          int64               `json:"unreflected_open"`
	ProjectedOnHand      int64               `json:"projected_on_hand"`
	CurrentATS           int64               `json:"current_ats"`
	ProjectedATS         int64               `json:"projected_ats"`
	CountDiscrepancy     *int64              `json:"count_discrepancy"`
	Unallocated          int64               `json:"unallocated"`
	Obligations          []CutoverObligation `json:"obligations"`
	Targets              []CutoverTarget     `json:"targets"`
	Issues               []string            `json:"issues"`
	Reviewable           bool                `json:"reviewable"`
}
type CutoverPreview struct {
	ID              string            `json:"id"`
	Version         string            `json:"version"`
	ShopID          string            `json:"shop_id"`
	SessionID       string            `json:"session_id"`
	ActorID         string            `json:"actor_id"`
	SessionRevision string            `json:"session_revision"`
	Digest          string            `json:"digest"`
	ProofDigest     string            `json:"proof_digest"`
	CreatedAt       time.Time         `json:"created_at"`
	ExpiresAt       time.Time         `json:"expires_at"`
	Rows            []CutoverRow      `json:"rows"`
	Coverage        []CutoverCoverage `json:"coverage"`
	Issues          []string          `json:"issues"`
	PreviewOnly     bool              `json:"preview_only"`
	CanActivate     bool              `json:"can_activate"`
	Reviewable      bool              `json:"reviewable"`
	Stale           bool              `json:"stale"`
	Repeated        bool              `json:"repeated"`
}

// Source range is the native page receipt, never a runtime observation clock.
type CutoverCoverage struct {
	ChannelID    string     `json:"channel_id"`
	ScopeID      string     `json:"scope_id"`
	RunID        string     `json:"run_id"`
	AccountKey   string     `json:"account_key"`
	Environment  string     `json:"environment"`
	Generation   string     `json:"generation"`
	CoveredFrom  *time.Time `json:"covered_from"`
	CoveredTo    *time.Time `json:"covered_to"`
	ObservedAt   *time.Time `json:"observed_at"`
	LastSequence string     `json:"last_sequence"`
	Reason       string     `json:"reason"`
}
type Cutovers interface {
	CutoverPreview(context.Context, string, string, string, CutoverInput) (CutoverPreview, error)
	CutoverRead(context.Context, string, string, string, string) (CutoverPreview, error)
}
