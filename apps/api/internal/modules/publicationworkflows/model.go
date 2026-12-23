// Package publicationworkflows coordinates one seller action that publishes a product to
// several channels. It deliberately does not write to a marketplace itself: every remote write
// is queued through the connector that already owns it, and every stock change goes through
// the allocation orchestrator. This package owns only the durable parent/child state, the
// read-only allocation projection shown before confirmation, and the ordered advancement
// between those existing workers.
package publicationworkflows

import (
	"errors"
	"regexp"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ebay"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

var (
	ErrUnavailable         = errors.New("publication workflow storage unavailable")
	ErrInvalid             = errors.New("invalid publication workflow request")
	ErrNotFound            = errors.New("publication workflow was not found")
	ErrStaleProductVersion = errors.New("product was updated since it was read")
	ErrIdempotencyConflict = errors.New("idempotency key was reused for a different workflow")
	ErrActorRequired       = errors.New("an authenticated administrator is required")
	ErrBlocked             = errors.New("publication workflow has unresolved blockers")
	ErrNotRetryable        = errors.New("publication workflow channel cannot be retried")
	ErrConflict            = errors.New("publication workflow state changed")
)

var (
	uuidPattern       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	requestKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

type ChannelSelection struct {
	TikiSpec      *tiki.PublicationSpec `json:"tiki_spec,omitempty"`
	ChannelID     string                `json:"channel_id"`
	PublicationID string                `json:"publication_id,omitempty"`
	EbaySpec      *ebay.EbayProductSpec `json:"ebay_spec,omitempty"`
}

type PreviewInput struct {
	ExpectedProductVersion int64              `json:"expected_product_version"`
	VariantIDs             []string           `json:"variant_ids"`
	Channels               []ChannelSelection `json:"channels"`
}

type CreateInput struct {
	AllocationSnapshot     string             `json:"allocation_snapshot,omitempty"`
	ExpectedProductVersion int64              `json:"expected_product_version"`
	VariantIDs             []string           `json:"variant_ids"`
	Channels               []ChannelSelection `json:"channels"`
	Confirm                bool               `json:"confirm"`
}

type Blocker struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	ChannelID string `json:"channel_id,omitempty"`
	VariantID string `json:"variant_id,omitempty"`
}

type VariantPreview struct {
	VariantID          string    `json:"variant_id"`
	SKU                string    `json:"sku"`
	Color              string    `json:"color,omitempty"`
	Size               string    `json:"size,omitempty"`
	OnHand             int64     `json:"on_hand"`
	Reserved           int64     `json:"reserved"`
	SafetyBuffer       int64     `json:"safety_buffer"`
	AvailableToSell    int64     `json:"available_to_sell"`
	CoreVersion        int64     `json:"core_version"`
	AllocationRevision int64     `json:"allocation_revision"`
	Sellable           bool      `json:"sellable"`
	Selected           bool      `json:"selected"`
	Issues             []Blocker `json:"issues"`
}

type ChannelPreview struct {
	TikiSpec              *tiki.PublicationSpec       `json:"tiki_spec,omitempty"`
	TikiProduct           *tiki.PublicationProjection `json:"tiki_product,omitempty"`
	ChannelID             string                      `json:"channel_id"`
	ChannelCode           string                      `json:"channel_code"`
	ChannelName           string                      `json:"channel_name"`
	Environment           string                      `json:"environment"`
	ChannelStatus         string                      `json:"channel_status"`
	ConnectionVerified    bool                        `json:"connection_verified"`
	InventoryWriteEnabled bool                        `json:"inventory_write_enabled"`
	PublicationID         string                      `json:"publication_id,omitempty"`
	EbaySpec              *ebay.EbayProductSpec       `json:"ebay_spec,omitempty"`
	AlreadyListed         bool                        `json:"already_listed"`
	MappingState          string                      `json:"mapping_state"`
	PublicationState      string                      `json:"publication_state"`
	Ready                 bool                        `json:"ready"`
	Issues                []Blocker                   `json:"issues"`
}

type AllocationItem struct {
	ListingID       string   `json:"listing_id"`
	ChannelID       string   `json:"channel_id"`
	ChannelCode     string   `json:"channel_code"`
	ExternalSKU     string   `json:"external_sku"`
	Existing        bool     `json:"existing"`
	Selected        bool     `json:"selected"`
	AlreadyListed   bool     `json:"already_listed"`
	Participating   bool     `json:"participating"`
	Eligible        bool     `json:"eligible"`
	CurrentTarget   *int64   `json:"current_target,omitempty"`
	ProposedTarget  int64    `json:"proposed_target"`
	Delta           *int64   `json:"delta,omitempty"`
	Change          string   `json:"change"`
	Issues          []string `json:"issues"`
	RequiredChanges []string `json:"required_changes"`
}

type VariantAllocation struct {
	DefaultShared   bool             `json:"default_shared"`
	AvailableOnline int64            `json:"available_online"`
	POSRevision     int64            `json:"pos_revision"`
	VariantID       string           `json:"variant_id"`
	SKU             string           `json:"sku"`
	AvailableToSell int64            `json:"available_to_sell"`
	PolicyType      string           `json:"policy_type"`
	Weights         map[string]int64 `json:"weights"`
	Items           []AllocationItem `json:"items"`
	CanExecute      bool             `json:"can_execute"`
	Issues          []string         `json:"issues"`
}

type Preview struct {
	AllocationSnapshot string              `json:"allocation_snapshot"`
	ProductID          string              `json:"product_id"`
	ProductName        string              `json:"product_name"`
	Currency           string              `json:"currency"`
	ProductVersion     int64               `json:"product_version"`
	SelectedVariantIDs []string            `json:"selected_variant_ids"`
	Variants           []VariantPreview    `json:"variants"`
	Channels           []ChannelPreview    `json:"channels"`
	Allocations        []VariantAllocation `json:"allocations"`
	Blockers           []Blocker           `json:"blockers"`
	CanStart           bool                `json:"can_start"`
}

type VariantState struct {
	VariantID          string           `json:"variant_id"`
	SKU                string           `json:"sku"`
	OnHand             int64            `json:"on_hand"`
	Reserved           int64            `json:"reserved"`
	SafetyBuffer       int64            `json:"safety_buffer"`
	AvailableToSell    int64            `json:"available_to_sell"`
	CoreVersion        int64            `json:"core_version"`
	AllocationRevision int64            `json:"allocation_revision"`
	PolicyType         string           `json:"policy_type"`
	Weights            map[string]int64 `json:"weights"`
	AllocationPlanID   string           `json:"allocation_plan_id,omitempty"`
	AllocationState    string           `json:"allocation_state"`
	LastErrorCode      string           `json:"last_error_code,omitempty"`
	LastError          string           `json:"last_error_message,omitempty"`
}

type ChannelState struct {
	ChannelID        string           `json:"channel_id"`
	ChannelCode      string           `json:"channel_code"`
	ChannelName      string           `json:"channel_name"`
	Position         int              `json:"position"`
	State            string           `json:"state"`
	Configuration    ChannelSelection `json:"configuration"`
	DraftRequestID   string           `json:"draft_request_id,omitempty"`
	DraftJobID       string           `json:"draft_job_id,omitempty"`
	PublishRequestID string           `json:"publish_request_id,omitempty"`
	PublishJobID     string           `json:"publish_job_id,omitempty"`
	AttemptCount     int              `json:"attempt_count"`
	LastErrorCode    string           `json:"last_error_code,omitempty"`
	LastError        string           `json:"last_error_message,omitempty"`
	StartedAt        string           `json:"started_at,omitempty"`
	PreparedAt       string           `json:"prepared_at,omitempty"`
	PublishedAt      string           `json:"published_at,omitempty"`
	VerifiedAt       string           `json:"verified_at,omitempty"`
	FinishedAt       string           `json:"finished_at,omitempty"`
}

type Event struct {
	ID        int64          `json:"id"`
	ChannelID string         `json:"channel_id,omitempty"`
	VariantID string         `json:"variant_id,omitempty"`
	Type      string         `json:"event_type"`
	Message   string         `json:"message"`
	Evidence  map[string]any `json:"evidence"`
	CreatedAt string         `json:"created_at"`
}

type Detail struct {
	ID                 string         `json:"id"`
	ProductID          string         `json:"product_id"`
	ProductVersion     int64          `json:"product_version"`
	State              string         `json:"state"`
	SelectedVariantIDs []string       `json:"selected_variant_ids"`
	Blockers           []Blocker      `json:"blockers"`
	Attempts           int            `json:"attempts"`
	LastErrorCode      string         `json:"last_error_code,omitempty"`
	StartedAt          string         `json:"started_at,omitempty"`
	FinishedAt         string         `json:"finished_at,omitempty"`
	CreatedAt          string         `json:"created_at"`
	UpdatedAt          string         `json:"updated_at"`
	Variants           []VariantState `json:"variants"`
	Channels           []ChannelState `json:"channels"`
	Events             []Event        `json:"events"`
	CanRetry           bool           `json:"can_retry"`
}

type Summary struct {
	ID             string         `json:"id"`
	ProductID      string         `json:"product_id"`
	ProductVersion int64          `json:"product_version"`
	State          string         `json:"state"`
	Channels       []ChannelState `json:"channels"`
	CreatedAt      string         `json:"created_at"`
	UpdatedAt      string         `json:"updated_at"`
}

type List struct {
	Items []Summary `json:"items"`
}

type RetryInput struct {
	Confirm bool `json:"confirm"`
}

// Required eBay fields are re-stated here only for the pre-confirmation projection. The eBay
// queue remains the authority and will reject anything this check misses.
func normalizeSelection(input PreviewInput) PreviewInput {
	if input.Channels == nil {
		input.Channels = []ChannelSelection{}
	}
	if input.VariantIDs == nil {
		input.VariantIDs = []string{}
	}
	return input
}
