package receiving

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
)

const (
	StatusDraft             = "DRAFT"
	StatusPartiallyReceived = "PARTIALLY_RECEIVED"
	StatusReceived          = "RECEIVED"
	StatusClosedShort       = "CLOSED_SHORT"
	StatusCancelled         = "CANCELLED"
)

const (
	RejectionStatusPending              = "PENDING"
	RejectionStatusReplacementRequested = "REPLACEMENT_REQUESTED"
	RejectionStatusPartiallyReplaced    = "PARTIALLY_REPLACED"
	RejectionStatusResolved             = "RESOLVED"
	RejectionStatusReturned             = "RETURNED"
	RejectionStatusClosed               = "CLOSED"
)

const (
	RejectionActionRequestReplacement      = "REQUEST_REPLACEMENT"
	RejectionActionReceiveReplacement      = "RECEIVE_REPLACEMENT"
	RejectionActionReturnSupplier          = "RETURN_SUPPLIER"
	RejectionActionCloseWithoutReplacement = "CLOSE_WITHOUT_REPLACEMENT"
)

var (
	ErrNotFound            = errors.New("receipt not found")
	ErrValidation          = errors.New("invalid receipt input")
	ErrInvalidStatus       = errors.New("invalid receipt status for operation")
	ErrExcessQuantity      = errors.New("received quantity exceeds expected quantity")
	ErrDuplicateNumber     = errors.New("receipt number already used")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different input")
	ErrUnavailable         = errors.New("receipt storage unavailable")
	ErrInconsistent        = errors.New("inventory or receipt state inconsistent")
	ErrStaleInventory      = errors.New("inventory balance changed since preview")
	ErrStaleReceipt        = errors.New("receipt was modified concurrently")
	ErrFileTooLarge        = errors.New("attachment exceeds 10 MB limit")
	ErrUnsupportedMedia    = errors.New("unsupported attachment format")
	ErrAttachmentLimit     = errors.New("attachment limit reached")
)

var (
	receiptNumberPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
	uuidPattern          = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

const (
	maxSupplierLength      = 200
	maxReferenceLength     = 100
	maxNoteLength          = 500
	maxReasonLength        = 500
	maxItemsPerReceipt     = 100
	maxItemQuantity        = 1000000
	MaxAttachmentBytes     = 10 * 1024 * 1024 // 10 MB
	MaxAttachmentsReceipt  = 20
)

type ReceiptItem struct {
	ID                string    `json:"id"`
	ReceiptID         string    `json:"receipt_id"`
	VariantID         string    `json:"variant_id"`
	SKU               string    `json:"sku"`
	ProductName       string    `json:"product_name"`
	ExpectedQuantity  int32     `json:"expected_quantity"`
	UnitCostMinor     *int64    `json:"unit_cost_minor"`
	ReceivedQuantity  int32     `json:"received_quantity"`
	InspectedQuantity int32     `json:"inspected_quantity"`
	AcceptedQuantity  int32     `json:"accepted_quantity"`
	RejectedQuantity  int32     `json:"rejected_quantity"`
	RemainingQuantity int32     `json:"remaining_quantity"`
	ReplacedQuantity  int32     `json:"replaced_quantity"`
	ShortQuantity     int32     `json:"short_quantity"`
	CreatedAt         time.Time `json:"created_at"`
}

type ReceiptEventItem struct {
	ID               string `json:"id"`
	ReceiptItemID    string `json:"receipt_item_id"`
	VariantID        string `json:"variant_id"`
	SKU              string `json:"sku"`
	AcceptedQuantity int32  `json:"accepted_quantity"`
	RejectedQuantity int32  `json:"rejected_quantity"`
	RejectionReason  string `json:"rejection_reason"`
	OnHandBefore     int64  `json:"on_hand_before"`
	OnHandAfter      int64  `json:"on_hand_after"`
}

type ReceiptEvent struct {
	ID          string             `json:"id"`
	ReceiptID   string             `json:"receipt_id"`
	BatchNumber int32              `json:"batch_number"`
	ActorUserID string             `json:"actor_user_id,omitempty"`
	ActorEmail  string             `json:"actor_email"`
	Note        string             `json:"note"`
	CreatedAt   time.Time          `json:"created_at"`
	Items       []ReceiptEventItem `json:"items"`
}

type ReceiptRejectionAction struct {
	ID               string    `json:"id"`
	RejectionID      string    `json:"rejection_id"`
	ReceiptID        string    `json:"receipt_id"`
	ActionType       string    `json:"action_type"`
	Quantity         int32     `json:"quantity"`
	AcceptedQuantity int32     `json:"accepted_quantity"`
	RejectedQuantity int32     `json:"rejected_quantity"`
	RejectionReason  string    `json:"rejection_reason"`
	Note             string    `json:"note"`
	ActorUserID      string    `json:"actor_user_id,omitempty"`
	ActorEmail       string    `json:"actor_email"`
	CreatedAt        time.Time `json:"created_at"`
}

type ReceiptRejection struct {
	ID                           string                   `json:"id"`
	ReceiptID                    string                   `json:"receipt_id"`
	ReceiptItemID                string                   `json:"receipt_item_id"`
	EventID                      string                   `json:"event_id"`
	VariantID                    string                   `json:"variant_id"`
	SKU                          string                   `json:"sku"`
	ProductName                  string                   `json:"product_name"`
	RejectedQuantity             int32                    `json:"rejected_quantity"`
	RejectionReason              string                   `json:"rejection_reason"`
	Status                       string                   `json:"status"`
	ReplacementRequestedQuantity int32                    `json:"replacement_requested_quantity"`
	ReplacementAcceptedQuantity  int32                    `json:"replacement_accepted_quantity"`
	ReplacementRejectedQuantity  int32                    `json:"replacement_rejected_quantity"`
	ReturnedQuantity             int32                    `json:"returned_quantity"`
	ClosedQuantity               int32                    `json:"closed_quantity"`
	UnresolvedQuantity           int32                    `json:"unresolved_quantity"`
	CreatedByUserID              string                   `json:"created_by_user_id,omitempty"`
	CreatedByEmail               string                   `json:"created_by_email"`
	CreatedAt                    time.Time                `json:"created_at"`
	UpdatedAt                    time.Time                `json:"updated_at"`
	Actions                      []ReceiptRejectionAction `json:"actions"`
}

type ReceiptAttachment struct {
	ID               string    `json:"id"`
	ReceiptID        string    `json:"receipt_id"`
	FileName         string    `json:"file_name"`
	MimeType         string    `json:"mime_type"`
	ByteSize         int32     `json:"byte_size"`
	SHA256           string    `json:"sha256"`
	Description      string    `json:"description"`
	UploadedByUserID string    `json:"uploaded_by_user_id,omitempty"`
	UploadedByEmail  string    `json:"uploaded_by_email"`
	CreatedAt        time.Time `json:"created_at"`
}

type ReceiptAttachmentContent struct {
	ReceiptAttachment
	Bytes []byte
}

type ReceiptSummary struct {
	ID                    string     `json:"id"`
	ReceiptNumber         string     `json:"receipt_number"`
	SupplierName          string     `json:"supplier_name"`
	ReferenceNumber       string     `json:"reference_number"`
	Status                string     `json:"status"`
	Note                  string     `json:"note"`
	CreatedByUserID       string     `json:"created_by_user_id,omitempty"`
	CreatedByEmail        string     `json:"created_by_email"`
	CancelledReason       string     `json:"cancelled_reason,omitempty"`
	ClosedShortReason     string     `json:"closed_short_reason,omitempty"`
	ClosedShortByEmail    string     `json:"closed_short_by_email,omitempty"`
	ClosedShortAt         *time.Time `json:"closed_short_at,omitempty"`
	Version               int64      `json:"version"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
	ReceivedAt            *time.Time `json:"received_at,omitempty"`
	ItemCount             int32      `json:"item_count"`
	TotalExpected         int32      `json:"total_expected"`
	TotalReceived         int32      `json:"total_received"`
	TotalInspected        int32      `json:"total_inspected"`
	TotalAccepted         int32      `json:"total_accepted"`
	TotalRejected         int32      `json:"total_rejected"`
	TotalRemaining        int32      `json:"total_remaining"`
	PendingRejectionCount int32      `json:"pending_rejection_count"`
}

type Receipt struct {
	ID                  string              `json:"id"`
	ReceiptNumber       string              `json:"receipt_number"`
	SupplierName        string              `json:"supplier_name"`
	ReferenceNumber     string              `json:"reference_number"`
	Status              string              `json:"status"`
	Note                string              `json:"note"`
	CreatedByUserID     string              `json:"created_by_user_id,omitempty"`
	CreatedByEmail      string              `json:"created_by_email"`
	CancelledReason     string              `json:"cancelled_reason,omitempty"`
	ClosedShortReason   string              `json:"closed_short_reason,omitempty"`
	ClosedShortByUserID string              `json:"closed_short_by_user_id,omitempty"`
	ClosedShortByEmail  string              `json:"closed_short_by_email,omitempty"`
	ClosedShortAt       *time.Time          `json:"closed_short_at,omitempty"`
	Version             int64               `json:"version"`
	CreatedAt           time.Time           `json:"created_at"`
	UpdatedAt           time.Time           `json:"updated_at"`
	ReceivedAt          *time.Time          `json:"received_at,omitempty"`
	ItemCount           int32               `json:"item_count"`
	TotalExpected       int32               `json:"total_expected"`
	TotalReceived       int32               `json:"total_received"`
	TotalInspected      int32               `json:"total_inspected"`
	TotalAccepted       int32               `json:"total_accepted"`
	TotalRejected       int32               `json:"total_rejected"`
	TotalRemaining      int32               `json:"total_remaining"`
	Items               []ReceiptItem       `json:"items"`
	Events              []ReceiptEvent      `json:"events"`
	Rejections          []ReceiptRejection  `json:"rejections"`
	Attachments         []ReceiptAttachment `json:"attachments"`
}

type ReceiptsPage struct {
	Items      []ReceiptSummary `json:"items"`
	NextCursor string           `json:"next_cursor,omitempty"`
}

type CreateItemInput struct {
	SKU              string `json:"sku"`
	ExpectedQuantity int32  `json:"expected_quantity"`
	UnitCostMinor    *int64 `json:"unit_cost_minor,omitempty"`
}

type CreateReceiptRequest struct {
	ReceiptNumber   string            `json:"receipt_number,omitempty"`
	SupplierName    string            `json:"supplier_name"`
	ReferenceNumber string            `json:"reference_number,omitempty"`
	Note            string            `json:"note,omitempty"`
	Items           []CreateItemInput `json:"items"`
}

type UpdateReceiptRequest struct {
	SupplierName    string            `json:"supplier_name"`
	ReferenceNumber string            `json:"reference_number,omitempty"`
	Note            string            `json:"note,omitempty"`
	ExpectedVersion *int64            `json:"expected_version,omitempty"`
	Items           []CreateItemInput `json:"items"`
}

type CloseShortReceiptRequest struct {
	Reason          string `json:"reason"`
	ExpectedVersion *int64 `json:"expected_version,omitempty"`
}

type RejectionActionRequest struct {
	ActionType               string `json:"action_type"`
	Quantity                 int32  `json:"quantity"`
	AcceptedQuantity         int32  `json:"accepted_quantity,omitempty"`
	RejectedQuantity         int32  `json:"rejected_quantity,omitempty"`
	RejectionReason          string `json:"rejection_reason,omitempty"`
	Note                     string `json:"note,omitempty"`
	ExpectedInventoryVersion *int64 `json:"expected_inventory_version,omitempty"`
}

type ReceiveItemInput struct {
	SKU                      string `json:"sku"`
	AcceptedQuantity         int32  `json:"accepted_quantity"`
	RejectedQuantity         int32  `json:"rejected_quantity"`
	RejectionReason          string `json:"rejection_reason,omitempty"`
	ExpectedInventoryVersion *int64 `json:"expected_inventory_version,omitempty"`
}

type ReceiveRequest struct {
	Note  string             `json:"note,omitempty"`
	Items []ReceiveItemInput `json:"items"`
}

type ReceivePreviewItem struct {
	SKU                    string   `json:"sku"`
	ProductName            string   `json:"product_name"`
	VariantID              string   `json:"variant_id"`
	ExpectedQuantity       int32    `json:"expected_quantity"`
	ReceivedQuantityBefore int32    `json:"received_quantity_before"`
	AcceptedQuantity       int32    `json:"accepted_quantity"`
	RejectedQuantity       int32    `json:"rejected_quantity"`
	RejectionReason        string   `json:"rejection_reason,omitempty"`
	RemainingBefore        int32    `json:"remaining_before"`
	RemainingAfter         int32    `json:"remaining_after"`
	CurrentOnHand          int64    `json:"current_on_hand"`
	ProjectedOnHand        int64    `json:"projected_on_hand"`
	InventoryVersion       int64    `json:"inventory_version"`
	Valid                  bool     `json:"valid"`
	Errors                 []string `json:"errors"`
}

type ReceivePreviewResult struct {
	ReceiptID           string               `json:"receipt_id"`
	ReceiptNumber       string               `json:"receipt_number"`
	SupplierName        string               `json:"supplier_name"`
	ReceiptStatus       string               `json:"receipt_status"`
	TotalSKUs           int32                `json:"total_skus"`
	TotalAccepted       int32                `json:"total_accepted"`
	TotalRejected       int32                `json:"total_rejected"`
	TotalRemainingAfter int32                `json:"total_remaining_after"`
	Items               []ReceivePreviewItem `json:"items"`
	Valid               bool                 `json:"valid"`
	Errors              []string             `json:"errors"`
}

type ReceiptAuditEntry struct {
	ID          string          `json:"id"`
	ReceiptID   string          `json:"receipt_id"`
	Action      string          `json:"action"`
	ActorUserID string          `json:"actor_user_id,omitempty"`
	ActorEmail  string          `json:"actor_email"`
	Changes     json.RawMessage `json:"changes"`
	CreatedAt   time.Time       `json:"created_at"`
}

type CancelReceiptRequest struct {
	Reason string `json:"reason"`
}

type ListReceiptsQuery struct {
	Limit  int
	Cursor string
	Status string
	Query  string
}

func text(value string, limit int) string {
	trimmed := strings.TrimSpace(value)
	if utf8.RuneCountInString(trimmed) > limit {
		trimmed = strings.TrimSpace(string([]rune(trimmed)[:limit]))
	}
	return trimmed
}

func normalizeItems(items []CreateItemInput) ([]CreateItemInput, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: at least one item is required", ErrValidation)
	}
	if len(items) > maxItemsPerReceipt {
		return nil, fmt.Errorf("%w: cannot exceed %d items per receipt", ErrValidation, maxItemsPerReceipt)
	}

	type mergedItem struct {
		expected int32
		unitCost *int64
	}
	merged := make(map[string]mergedItem)
	order := make([]string, 0, len(items))
	for _, item := range items {
		sku := strings.TrimSpace(item.SKU)
		if err := inventory.ValidateSKU(sku); err != nil {
			return nil, fmt.Errorf("%w: invalid SKU %q", ErrValidation, sku)
		}
		if item.ExpectedQuantity <= 0 || item.ExpectedQuantity > maxItemQuantity {
			return nil, fmt.Errorf("%w: expected_quantity must be between 1 and %d", ErrValidation, maxItemQuantity)
		}
		if item.UnitCostMinor != nil && *item.UnitCostMinor < 0 {
			return nil, fmt.Errorf("%w: unit_cost_minor must be a non-negative integer", ErrValidation)
		}
		if item.UnitCostMinor != nil {
			cost := *item.UnitCostMinor
			item.UnitCostMinor = &cost
		}
		previous, exists := merged[sku]
		if !exists {
			order = append(order, sku)
		} else if !sameOptionalCost(previous.unitCost, item.UnitCostMinor) {
			return nil, fmt.Errorf("%w: duplicate SKU %q has different unit_cost_minor values", ErrValidation, sku)
		}
		newTotal := previous.expected + item.ExpectedQuantity
		if newTotal > maxItemQuantity {
			return nil, fmt.Errorf("%w: consolidated quantity for %q exceeds %d", ErrValidation, sku, maxItemQuantity)
		}
		merged[sku] = mergedItem{expected: newTotal, unitCost: item.UnitCostMinor}
	}

	normalizedItems := make([]CreateItemInput, len(order))
	for i, sku := range order {
		item := merged[sku]
		normalizedItems[i] = CreateItemInput{
			SKU:              sku,
			ExpectedQuantity: item.expected,
			UnitCostMinor:    item.unitCost,
		}
	}
	return normalizedItems, nil
}

func (r CreateReceiptRequest) normalized() (CreateReceiptRequest, error) {
	r.SupplierName = text(r.SupplierName, maxSupplierLength)
	if r.SupplierName == "" {
		return r, fmt.Errorf("%w: supplier_name is required", ErrValidation)
	}
	r.ReferenceNumber = text(r.ReferenceNumber, maxReferenceLength)
	r.Note = text(r.Note, maxNoteLength)

	r.ReceiptNumber = strings.TrimSpace(r.ReceiptNumber)
	if r.ReceiptNumber != "" && !receiptNumberPattern.MatchString(r.ReceiptNumber) {
		return r, fmt.Errorf("%w: receipt_number format is invalid", ErrValidation)
	}

	normalizedItems, err := normalizeItems(r.Items)
	if err != nil {
		return r, err
	}
	r.Items = normalizedItems
	return r, nil
}

func (r UpdateReceiptRequest) normalized() (UpdateReceiptRequest, error) {
	r.SupplierName = text(r.SupplierName, maxSupplierLength)
	if r.SupplierName == "" {
		return r, fmt.Errorf("%w: supplier_name is required", ErrValidation)
	}
	r.ReferenceNumber = text(r.ReferenceNumber, maxReferenceLength)
	r.Note = text(r.Note, maxNoteLength)

	if r.ExpectedVersion != nil && *r.ExpectedVersion < 1 {
		return r, fmt.Errorf("%w: expected_version must be at least 1", ErrValidation)
	}

	normalizedItems, err := normalizeItems(r.Items)
	if err != nil {
		return r, err
	}
	r.Items = normalizedItems
	return r, nil
}

func (r CloseShortReceiptRequest) normalized() (CloseShortReceiptRequest, error) {
	r.Reason = text(r.Reason, maxReasonLength)
	if r.Reason == "" {
		return r, fmt.Errorf("%w: reason is required to close receipt short", ErrValidation)
	}
	if r.ExpectedVersion != nil && *r.ExpectedVersion < 1 {
		return r, fmt.Errorf("%w: expected_version must be at least 1", ErrValidation)
	}
	return r, nil
}

func (r RejectionActionRequest) normalized() (RejectionActionRequest, error) {
	r.ActionType = strings.TrimSpace(r.ActionType)
	r.Note = text(r.Note, maxNoteLength)
	r.RejectionReason = text(r.RejectionReason, maxReasonLength)

	switch r.ActionType {
	case RejectionActionRequestReplacement, RejectionActionReturnSupplier, RejectionActionCloseWithoutReplacement:
		if r.Quantity <= 0 || r.Quantity > maxItemQuantity {
			return r, fmt.Errorf("%w: quantity must be between 1 and %d", ErrValidation, maxItemQuantity)
		}
	case RejectionActionReceiveReplacement:
		if r.AcceptedQuantity < 0 || r.AcceptedQuantity > maxItemQuantity {
			return r, fmt.Errorf("%w: accepted_quantity must be non-negative", ErrValidation)
		}
		if r.RejectedQuantity < 0 || r.RejectedQuantity > maxItemQuantity {
			return r, fmt.Errorf("%w: rejected_quantity must be non-negative", ErrValidation)
		}
		if r.AcceptedQuantity+r.RejectedQuantity <= 0 {
			return r, fmt.Errorf("%w: accepted_quantity + rejected_quantity must be greater than zero", ErrValidation)
		}
		if r.RejectedQuantity > 0 && r.RejectionReason == "" {
			return r, fmt.Errorf("%w: rejection_reason is required when rejected_quantity > 0", ErrValidation)
		}
		r.Quantity = r.AcceptedQuantity + r.RejectedQuantity
	default:
		return r, fmt.Errorf("%w: invalid action_type %q", ErrValidation, r.ActionType)
	}
	return r, nil
}

func sameOptionalCost(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (r ReceiveRequest) normalized() (ReceiveRequest, error) {
	r.Note = text(r.Note, maxNoteLength)
	if len(r.Items) == 0 {
		return r, fmt.Errorf("%w: at least one receive item is required", ErrValidation)
	}

	type mergedReceive struct {
		accepted        int32
		rejected        int32
		reasons         []string
		expectedVersion *int64
	}
	merged := make(map[string]*mergedReceive)
	order := make([]string, 0, len(r.Items))
	totalDelta := 0

	for _, item := range r.Items {
		sku := strings.TrimSpace(item.SKU)
		if err := inventory.ValidateSKU(sku); err != nil {
			return r, fmt.Errorf("%w: invalid SKU %q", ErrValidation, sku)
		}
		if item.AcceptedQuantity < 0 || item.AcceptedQuantity > maxItemQuantity {
			return r, fmt.Errorf("%w: accepted_quantity must be between 0 and %d", ErrValidation, maxItemQuantity)
		}
		if item.RejectedQuantity < 0 || item.RejectedQuantity > maxItemQuantity {
			return r, fmt.Errorf("%w: rejected_quantity must be between 0 and %d", ErrValidation, maxItemQuantity)
		}
		if item.ExpectedInventoryVersion != nil && *item.ExpectedInventoryVersion < 1 {
			return r, fmt.Errorf("%w: expected_inventory_version must be at least 1", ErrValidation)
		}
		if item.AcceptedQuantity+item.RejectedQuantity == 0 {
			continue // skip empty lines
		}
		totalDelta += int(item.AcceptedQuantity + item.RejectedQuantity)

		reason := text(item.RejectionReason, maxReasonLength)
		if item.RejectedQuantity > 0 && reason == "" {
			return r, fmt.Errorf("%w: rejection_reason is required when rejected_quantity > 0 for SKU %q", ErrValidation, sku)
		}
		if item.RejectedQuantity == 0 {
			reason = ""
		}
		if _, exists := merged[sku]; !exists {
			order = append(order, sku)
			merged[sku] = &mergedReceive{expectedVersion: item.ExpectedInventoryVersion}
		} else if item.ExpectedInventoryVersion != nil {
			if merged[sku].expectedVersion != nil && *merged[sku].expectedVersion != *item.ExpectedInventoryVersion {
				return r, fmt.Errorf("%w: duplicate SKU %q has conflicting expected_inventory_version values", ErrValidation, sku)
			}
			merged[sku].expectedVersion = item.ExpectedInventoryVersion
		}
		m := merged[sku]
		m.accepted += item.AcceptedQuantity
		m.rejected += item.RejectedQuantity
		if reason != "" {
			m.reasons = append(m.reasons, reason)
		}
	}

	if totalDelta == 0 {
		return r, fmt.Errorf("%w: total received quantity across all lines must be greater than zero", ErrValidation)
	}

	normalizedItems := make([]ReceiveItemInput, len(order))
	for i, sku := range order {
		m := merged[sku]
		combinedReason := strings.Join(m.reasons, "; ")
		if utf8.RuneCountInString(combinedReason) > maxReasonLength {
			combinedReason = text(combinedReason, maxReasonLength)
		}
		normalizedItems[i] = ReceiveItemInput{
			SKU:                      sku,
			AcceptedQuantity:         m.accepted,
			RejectedQuantity:         m.rejected,
			RejectionReason:          combinedReason,
			ExpectedInventoryVersion: m.expectedVersion,
		}
	}
	r.Items = normalizedItems
	return r, nil
}

func (r CancelReceiptRequest) normalized() (CancelReceiptRequest, error) {
	r.Reason = text(r.Reason, maxReasonLength)
	if r.Reason == "" {
		return r, fmt.Errorf("%w: reason is required for cancellation", ErrValidation)
	}
	return r, nil
}
