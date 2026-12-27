// Package publications coordinates product publication intent across sales channels.
// Publication, catalog delivery, mapping, and inventory delivery remain separate facts.
package publications

import (
	"errors"
	"regexp"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

var (
	ErrUnavailable         = errors.New("publication storage unavailable")
	ErrInvalid             = errors.New("invalid publication request")
	ErrNotFound            = errors.New("product or channel not found")
	ErrStaleProductVersion = errors.New("product was updated since it was read")
	ErrIdempotencyConflict = errors.New("idempotency key was reused for a different request")
	ErrActorRequired       = errors.New("an authenticated actor is required")
	ErrNotRetryable        = errors.New("publication request cannot be retried")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var requestKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
var shopifyPublicationGIDPattern = regexp.MustCompile(`^gid://shopify/Publication/[1-9][0-9]*$`)

type Operation string

const (
	OperationDraft             Operation = "draft"
	OperationPublish           Operation = "publish"
	OperationUnpublish         Operation = "unpublish"
	OperationCatalogSync       Operation = "catalog_sync"
	OperationPriceSync         Operation = "price_sync"
	OperationInventory         Operation = "inventory_sync"
	OperationInventoryActivate Operation = "inventory_activate"
	OperationRetry             Operation = "retry"
)

type PreflightIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

type ChannelPublication struct {
	TikiDelivery           *tiki.DeliveryStatus  `json:"tiki_delivery,omitempty"`
	TikiSpec               *tiki.PublicationSpec `json:"tiki_spec,omitempty"`
	TikiWriteEnabled       *bool                 `json:"tiki_write_enabled,omitempty"`
	ChannelID              string                `json:"channel_id"`
	ChannelCode            string                `json:"channel_code"`
	ChannelName            string                `json:"channel_name"`
	Environment            string                `json:"environment"`
	ConnectionState        string                `json:"connection_state"`
	PublicationState       string                `json:"publication_state"`
	MappingState           string                `json:"mapping_state"`
	CatalogSyncState       string                `json:"catalog_sync_state"`
	InventorySyncState     string                `json:"inventory_sync_state"`
	AllocationStates       []string              `json:"allocation_states"`
	InventoryTrackingReady bool                  `json:"inventory_tracking_ready"`
	ReadyToSell            bool                  `json:"ready_to_sell"`
	ProductVersion         int64                 `json:"product_version"`
	RemoteProductID        string                `json:"remote_product_id,omitempty"`
	RemoteListingID        string                `json:"remote_listing_id,omitempty"`
	ActiveOperation        string                `json:"active_operation,omitempty"`
	RemotePublicationID    string                `json:"remote_publication_id,omitempty"`
	LastErrorCode          string                `json:"last_error_code,omitempty"`
	CanCreateDraft         bool                  `json:"can_create_draft"`
	CanPublish             bool                  `json:"can_publish"`
	CanUnpublish           bool                  `json:"can_unpublish"`
	CanActivateInventory   bool                  `json:"can_activate_inventory"`
	UpdatedAt              string                `json:"updated_at,omitempty"`
}

type PublicationCollection struct {
	ProductID      string               `json:"product_id"`
	ProductVersion int64                `json:"product_version"`
	Channels       []ChannelPublication `json:"channels"`
}

type ActionInput struct {
	AutoPublish            bool                  `json:"auto_publish,omitempty"`
	RetryRequestID         string                `json:"retry_request_id,omitempty"`
	ConfigurationOnly      bool                  `json:"configuration_only,omitempty"`
	TikiSpec               *tiki.PublicationSpec `json:"tiki_spec,omitempty"`
	ChannelID              string                `json:"channel_id"`
	Operation              Operation             `json:"operation"`
	ExpectedProductVersion int64                 `json:"expected_product_version"`
	PublicationID          string                `json:"publication_id,omitempty"`
	Confirm                bool                  `json:"confirm,omitempty"`
}

type Preview struct {
	RetryRequestID string                      `json:"retry_request_id,omitempty"`
	TikiProduct    *tiki.PublicationProjection `json:"tiki_product,omitempty"`
	ProductID      string                      `json:"product_id"`
	ChannelID      string                      `json:"channel_id"`
	Operation      Operation                   `json:"operation"`
	ProductVersion int64                       `json:"product_version"`
	Supported      bool                        `json:"supported"`
	Ready          bool                        `json:"ready"`
	Issues         []PreflightIssue            `json:"issues"`
}

type RequestResult struct {
	ID               string           `json:"id"`
	ProductID        string           `json:"product_id"`
	ChannelID        string           `json:"channel_id"`
	Operation        Operation        `json:"operation"`
	ProductVersion   int64            `json:"product_version"`
	State            string           `json:"state"`
	PublicationState string           `json:"publication_state"`
	CatalogSyncState string           `json:"catalog_sync_state"`
	ShopifyJobID     string           `json:"shopify_product_sync_job_id,omitempty"`
	PublicationID    string           `json:"publication_id,omitempty"`
	CorrelationID    string           `json:"correlation_id"`
	AttemptCount     int              `json:"attempt_count"`
	LastErrorCode    string           `json:"last_error_code,omitempty"`
	IdempotentReplay bool             `json:"idempotent_replay,omitempty"`
	Issues           []PreflightIssue `json:"issues"`
	CreatedAt        string           `json:"created_at"`
	UpdatedAt        string           `json:"updated_at"`
}

type RetryInput struct {
	RequestID string `json:"request_id"`
	Confirm   bool   `json:"confirm"`
}

type HistoryRequest struct {
	TrackingReason string           `json:"tracking_reason,omitempty"`
	ID             string           `json:"id"`
	Operation      Operation        `json:"operation"`
	ProductVersion int64            `json:"product_version"`
	State          string           `json:"state"`
	AttemptCount   int              `json:"attempt_count"`
	LastErrorCode  string           `json:"last_error_code,omitempty"`
	CorrelationID  string           `json:"correlation_id"`
	ActorUserID    string           `json:"actor_user_id,omitempty"`
	Issues         []PreflightIssue `json:"issues"`
	CreatedAt      string           `json:"created_at"`
	UpdatedAt      string           `json:"updated_at"`
	VerifiedAt     string           `json:"verified_at,omitempty"`
}

type Attempt struct {
	ID            string `json:"id"`
	RequestID     string `json:"request_id,omitempty"`
	Operation     string `json:"operation"`
	AttemptNumber int    `json:"attempt_number"`
	State         string `json:"state"`
	ErrorCode     string `json:"safe_error_code,omitempty"`
	CorrelationID string `json:"correlation_id"`
	CreatedAt     string `json:"created_at"`
	StartedAt     string `json:"started_at,omitempty"`
	FinishedAt    string `json:"finished_at,omitempty"`
}

type Evidence struct {
	ID         string `json:"id"`
	AttemptID  string `json:"attempt_id"`
	Type       string `json:"evidence_type"`
	Evidence   any    `json:"evidence"`
	RecordedAt string `json:"recorded_at"`
}

type History struct {
	ProductID string           `json:"product_id"`
	ChannelID string           `json:"channel_id"`
	Requests  []HistoryRequest `json:"requests"`
	Attempts  []Attempt        `json:"attempts"`
	Evidence  []Evidence       `json:"evidence"`
}
