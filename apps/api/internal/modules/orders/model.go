// Package orders closes the sale loop: one order holds and sells every line in a
// single transaction, so on_hand drops exactly once per unit sold.
package orders

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
)

var (
	ErrValidation            = errors.New("invalid order input")
	ErrNotFound              = errors.New("order not found")
	ErrStateConflict         = errors.New("order state conflict")
	ErrIdempotencyConflict   = errors.New("idempotency key reused with different input")
	ErrUnavailable           = errors.New("order storage unavailable")
	ErrInboundConflict       = errors.New("inbound order event conflict")
	ErrInboundQuarantined    = errors.New("inbound order event quarantined")
	ErrInboundNotFound       = errors.New("inbound order event not found")
	ErrInboundSourceNotFound = errors.New("inbound source not found")
	ErrUnauthorized          = errors.New("authenticated actor required")
	ErrUnsupportedAttachment = errors.New("unsupported attachment content")
	// ErrDuplicateReference means the reference is already on another order. It is distinct
	// from ErrIdempotencyConflict on purpose: a key collision is a programming error to fix,
	// whereas two legitimate sales producing one receipt number is an operational fact the
	// caller resolves by minting a different reference.
	ErrDuplicateReference = errors.New("order reference already used")
)

// MarketplaceCancellationError represents a rejection of local Core cancellation for a
// marketplace order or an order with active/succeeded fulfillments. It unwraps to ErrStateConflict
// so that all existing error matches (errors.Is(err, ErrStateConflict)) remain true.
type MarketplaceCancellationError struct {
	Message string `json:"message"`
}

func (e MarketplaceCancellationError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "marketplace order cancellation is blocked"
}

func (e MarketplaceCancellationError) Unwrap() error {
	return ErrStateConflict
}

var ErrMarketplaceCancellationBlocked = MarketplaceCancellationError{
	Message: "marketplace order cancellation is blocked; please cancel on the marketplace platform first",
}

// ErrInsufficientStock is an ALIAS, not a second sentinel.
//
// It used to be declared here as errors.New("insufficient stock") — a distinct value from
// reservations.ErrInsufficientStock despite carrying the same text. Nothing in this package
// ever raised it, and the handler deliberately matches the reservations one, so a real
// stock shortfall fell through every case to the 503 catch-all.
//
// errors.Is compares identity, not message. Two sentinels with identical text are two
// unrelated errors, which is why this is an alias rather than a declaration: one error must
// have exactly one value, or the type system stops being able to find it.
var ErrInsufficientStock = reservations.ErrInsufficientStock

var (
	referencePattern         = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
	channelPattern           = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	fulfillmentStatusPattern = regexp.MustCompile(`^(pending|picking|shipped|delivered|returned)$`)
	uuidPattern              = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	orderStatusPattern       = regexp.MustCompile(`^(placed|confirmed|packed|shipped|delivered|cancelled)$`)
)

// maxLines bounds how many balance locks one order may hold at once. Every locked row
// is held until commit, so this is the blast radius of a single transaction.
const maxLines = 50

const defaultTTL = 900 * time.Second

type Line struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

type CreateRequest struct {
	Reference         string `json:"reference"`
	ExternalID        string `json:"external_id,omitempty"`
	ChannelCode       string `json:"channel_code,omitempty"`
	CustomerName      string `json:"customer_name,omitempty"`
	CustomerPhone     string `json:"customer_phone,omitempty"`
	CustomerEmail     string `json:"customer_email,omitempty"`
	RecipientName     string `json:"recipient_name,omitempty"`
	RecipientPhone    string `json:"recipient_phone,omitempty"`
	DeliveryAddress   string `json:"delivery_address,omitempty"`
	DeliveryNote      string `json:"delivery_note,omitempty"`
	DeliveryMethod    string `json:"delivery_method,omitempty"`
	DiscountMinor     int64  `json:"discount_minor,omitempty"`
	DiscountReason    string `json:"discount_reason,omitempty"`
	PaymentMethod     string `json:"payment_method,omitempty"`
	CashReceivedMinor int64  `json:"cash_received_minor,omitempty"`
	Lines             []Line `json:"lines"`
}

type Item struct {
	ID               string  `json:"id,omitempty"`
	VariantID        string  `json:"variant_id"`
	ReservationID    string  `json:"reservation_id"`
	ProductID        *string `json:"product_id,omitempty"`
	SKU              string  `json:"sku"`
	Name             string  `json:"name"`
	Color            *string `json:"color,omitempty"`
	Size             *string `json:"size,omitempty"`
	PrimaryMediaID   *string `json:"primary_media_id,omitempty"`
	Quantity         int32   `json:"quantity"`
	UnitPriceMinor   int64   `json:"unit_price_minor"`
	LineTotalMinor   int64   `json:"line_total_minor"`
	ReturnedQuantity int32   `json:"returned_quantity,omitempty"`
}

// Order carries money as integer minor units. Clients must not perform money
// arithmetic in floating point; the minor unit is the smallest indivisible amount.
type Order struct {
	DataOrigin                       string                        `json:"data_origin,omitempty"`
	DataBatch                        string                        `json:"data_batch,omitempty"`
	ID                               string                        `json:"id"`
	Reference                        string                        `json:"reference"`
	ShopID                           *string                       `json:"shop_id,omitempty"`
	ChannelID                        *string                       `json:"channel_id,omitempty"`
	ExternalID                       *string                       `json:"external_id,omitempty"`
	ChannelCode                      string                        `json:"channel_code"`
	ManualPaymentConfirmationAllowed bool                          `json:"manual_payment_confirmation_allowed,omitempty"`
	Status                           string                        `json:"status"`
	PaymentStatus                    string                        `json:"payment_status"`
	FulfillmentStatus                string                        `json:"fulfillment_status"`
	CustomerName                     *string                       `json:"customer_name,omitempty"`
	CustomerPhone                    *string                       `json:"customer_phone,omitempty"`
	CustomerEmail                    *string                       `json:"customer_email,omitempty"`
	RecipientName                    *string                       `json:"recipient_name,omitempty"`
	RecipientPhone                   *string                       `json:"recipient_phone,omitempty"`
	DeliveryAddress                  *string                       `json:"delivery_address,omitempty"`
	DeliveryNote                     *string                       `json:"delivery_note,omitempty"`
	DeliveryMethod                   *string                       `json:"delivery_method,omitempty"`
	Currency                         string                        `json:"currency"`
	ItemCount                        int32                         `json:"item_count"`
	TotalMinor                       int64                         `json:"total_minor"`
	SubtotalMinor                    int64                         `json:"subtotal_minor"`
	DiscountMinor                    int64                         `json:"discount_minor"`
	POSPayment                       *POSPaymentDetails            `json:"pos_payment,omitempty"`
	ManualPaymentConfirmation        *ManualPaymentConfirmation    `json:"manual_payment_confirmation,omitempty"`
	PlacedAt                         time.Time                     `json:"placed_at"`
	UpdatedAt                        time.Time                     `json:"updated_at"`
	Items                            []Item                        `json:"items,omitempty"`
	ExternalSnapshot                 *ExternalOrderSnapshot        `json:"external_snapshot,omitempty"`
	ExternalLines                    []ExternalOrderLine           `json:"external_lines,omitempty"`
	PaymentObservations              []PaymentObservation          `json:"payment_observations,omitempty"`
	UnifiedShipping                  *UnifiedShippingDetails       `json:"unified_shipping,omitempty"`
	CancellationGuard                *MarketplaceCancellationGuard `json:"cancellation_guard,omitempty"`
	// CancelledReason is the text a person supplied when cancelling. It is present only on a
	// cancelled order, and orders_cancelled_reason_matches_status enforces that both ways in
	// the database rather than trusting a writer here.
	//
	// It is exposed because a cancellation is the one transition that has to be explicable
	// afterwards: the units go back on the shelf, and "why" is a question an operator will ask.
	CancelledReason *string `json:"cancelled_reason,omitempty"`
}

type POSPaymentDetails struct {
	Method            string    `json:"method"`
	Currency          string    `json:"currency"`
	AmountDueMinor    int64     `json:"amount_due_minor"`
	CashReceivedMinor *int64    `json:"cash_received_minor,omitempty"`
	ChangeMinor       *int64    `json:"change_minor,omitempty"`
	RecordedByEmail   *string   `json:"recorded_by_email,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type ManualPaymentConfirmation struct {
	Note             string    `json:"note"`
	ConfirmedByEmail *string   `json:"confirmed_by_email,omitempty"`
	ConfirmedAt      time.Time `json:"confirmed_at"`
}

// UnifiedShippingDetails provides a consolidated, evidence-backed shipping and fulfillment
// progress view across channels, separating physical delivery status from Core lifecycle status.
type UnifiedShippingDetails struct {
	Carrier             *string    `json:"carrier,omitempty"`
	TrackingNumber      *string    `json:"tracking_number,omitempty"`
	TrackingURL         *string    `json:"tracking_url,omitempty"`
	HandoverDate        *time.Time `json:"handover_date,omitempty"`
	ShippedDate         *time.Time `json:"shipped_date,omitempty"`
	DeliveredDate       *time.Time `json:"delivered_date,omitempty"`
	DeliveryStatus      string     `json:"delivery_status"`
	VerificationSource  string     `json:"verification_source"`
	RemoteFulfillmentID *string    `json:"remote_fulfillment_id,omitempty"`
	RemoteState         *string    `json:"remote_state,omitempty"`
	DiagnosticError     *string    `json:"diagnostic_error,omitempty"`
	DeliveryMethod      *string    `json:"delivery_method,omitempty"`
	RecipientName       *string    `json:"recipient_name,omitempty"`
	RecipientPhone      *string    `json:"recipient_phone,omitempty"`
	DeliveryAddress     *string    `json:"delivery_address,omitempty"`
	DeliveryNote        *string    `json:"delivery_note,omitempty"`
}

// MarketplaceCancellationGuard communicates to operators and frontend whether manual cancellation
// is safe, blocked, or requires cancellation directly on the originating marketplace platform.
type MarketplaceCancellationGuard struct {
	CanCancel       bool    `json:"can_cancel"`
	BlockedReason   *string `json:"blocked_reason,omitempty"`
	RequiresRemote  bool    `json:"requires_remote"`
	ChannelCode     string  `json:"channel_code"`
	RemoteCancelled bool    `json:"remote_cancelled"`
	HasFulfillment  bool    `json:"has_fulfillment"`
}

type ExternalOrderSnapshot struct {
	ExternalOrderNumber      *string    `json:"external_order_number,omitempty"`
	ExternalCreatedAt        *time.Time `json:"external_created_at,omitempty"`
	ExternalUpdatedAt        *time.Time `json:"external_updated_at,omitempty"`
	LastObservedAt           time.Time  `json:"last_observed_at"`
	Source                   string     `json:"source"`
	ExternalRevision         *string    `json:"external_revision,omitempty"`
	Fingerprint              string     `json:"fingerprint"`
	ExternalStatus           string     `json:"external_status"`
	Currency                 string     `json:"currency"`
	CoreCurrency             string     `json:"core_currency"`
	CoreCatalogueTotalMinor  int64      `json:"core_catalogue_total_minor"`
	AmountObservation        string     `json:"amount_observation"`
	ItemsSubtotal            *string    `json:"items_subtotal,omitempty"`
	DiscountTotal            *string    `json:"discount_total,omitempty"`
	ShippingTotal            *string    `json:"shipping_total,omitempty"`
	TaxTotal                 *string    `json:"tax_total,omitempty"`
	ExtraCharges             *string    `json:"extra_charges,omitempty"`
	MarketplaceTotal         *string    `json:"marketplace_total,omitempty"`
	PaymentStatus            *string    `json:"payment_status,omitempty"`
	PaymentMethod            *string    `json:"payment_method,omitempty"`
	PaymentProvider          *string    `json:"payment_provider,omitempty"`
	AmountPaid               *string    `json:"amount_paid,omitempty"`
	AmountDue                *string    `json:"amount_due,omitempty"`
	PaymentObservedAt        *time.Time `json:"payment_observed_at,omitempty"`
	PaymentObservationSource *string    `json:"payment_observation_source,omitempty"`
	SettlementStatus         *string    `json:"settlement_status,omitempty"`
}
type ExternalOrderLine struct {
	ExternalLineID    string    `json:"external_line_id"`
	ExternalProductID *string   `json:"external_product_id,omitempty"`
	ExternalVariantID *string   `json:"external_variant_id,omitempty"`
	SKU               *string   `json:"sku,omitempty"`
	ProductName       *string   `json:"product_name,omitempty"`
	Quantity          int32     `json:"quantity"`
	Currency          string    `json:"currency"`
	OriginalUnitPrice *string   `json:"original_unit_price,omitempty"`
	DiscountTotal     *string   `json:"discount_total,omitempty"`
	FinalLineTotal    *string   `json:"final_line_total,omitempty"`
	TaxTotal          *string   `json:"tax_total,omitempty"`
	Source            string    `json:"source"`
	Revision          *string   `json:"revision,omitempty"`
	ObservedAt        time.Time `json:"observed_at"`
}
type PaymentObservation struct {
	Source               string    `json:"source"`
	ExternalStatus       *string   `json:"external_status,omitempty"`
	PaymentMethod        *string   `json:"payment_method,omitempty"`
	Provider             *string   `json:"provider,omitempty"`
	Currency             string    `json:"currency"`
	AmountPaid           *string   `json:"amount_paid,omitempty"`
	AmountDue            *string   `json:"amount_due,omitempty"`
	TransactionReference *string   `json:"transaction_reference,omitempty"`
	Note                 string    `json:"note,omitempty"`
	ObservedAt           time.Time `json:"observed_at"`
	ActorEmail           *string   `json:"actor_email,omitempty"`
	EvidenceFingerprint  string    `json:"evidence_fingerprint"`
}

type RefundObservation struct {
	ExternalRefundID string    `json:"external_refund_id"`
	Status           string    `json:"status"`
	Amount           *string   `json:"amount,omitempty"`
	Currency         string    `json:"currency"`
	Source           string    `json:"source"`
	ObservedAt       time.Time `json:"observed_at"`
}

// StatusChange is one entry in an order's transition history.
type StatusChange struct {
	ID         int64  `json:"id"`
	FromStatus string `json:"from_status"`
	ToStatus   string `json:"to_status"`
	// Reason is set only for a cancellation, matching the order column above.
	Reason      *string   `json:"reason,omitempty"`
	ActorUserID *string   `json:"actor_user_id,omitempty"`
	ActorEmail  *string   `json:"actor_email,omitempty"`
	ChangedAt   time.Time `json:"changed_at"`
}

// OrderHistory is the persisted status transition log. ActorUserID is present only on rows
// written after an authenticated actor was captured; older rows remain unattributed.
type OrderHistory struct {
	History []StatusChange `json:"history"`
}

type PaymentConfirmRequest struct {
	Note                 string `json:"note,omitempty"`
	TransactionReference string `json:"transaction_reference,omitempty"`
	ConfirmReceived      bool   `json:"confirm_received,omitempty"`
}

type BulkShipRequest struct {
	OrderIDs []string `json:"order_ids"`
}

func (r BulkShipRequest) normalized() (BulkShipRequest, error) {
	if len(r.OrderIDs) < 1 || len(r.OrderIDs) > 50 {
		return r, ErrValidation
	}
	seen := make(map[string]bool, len(r.OrderIDs))
	for i, id := range r.OrderIDs {
		id = strings.ToLower(strings.TrimSpace(id))
		if !validUUID(id) || seen[id] {
			return r, ErrValidation
		}
		seen[id] = true
		r.OrderIDs[i] = id
	}
	sort.Strings(r.OrderIDs)
	return r, nil
}

type BulkShipResult struct {
	Orders []Order `json:"orders"`
}

type ReturnLineRequest struct {
	OrderItemID string `json:"order_item_id"`
	Quantity    int32  `json:"quantity"`
}
type ReturnReceiveLine struct {
	ReturnItemID     string `json:"return_item_id"`
	ReceivedQuantity int32  `json:"received_quantity"`
}
type ReturnReceiveRequest struct {
	Items    []ReturnReceiveLine `json:"items"`
	Explicit bool                `json:"-"`
}

func (r ReturnReceiveRequest) normalized() (ReturnReceiveRequest, error) {
	if len(r.Items) < 1 || len(r.Items) > maxLines {
		return r, ErrValidation
	}
	seen := map[string]bool{}
	received := int64(0)
	for i, item := range r.Items {
		id := strings.ToLower(strings.TrimSpace(item.ReturnItemID))
		if !validUUID(id) || item.ReceivedQuantity < 0 || seen[id] {
			return r, ErrValidation
		}
		seen[id] = true
		r.Items[i].ReturnItemID = id
		received += int64(item.ReceivedQuantity)
	}
	if received == 0 {
		return r, ErrValidation
	}
	sort.Slice(r.Items, func(i, j int) bool { return r.Items[i].ReturnItemID < r.Items[j].ReturnItemID })
	return r, nil
}

type ReturnCreateRequest struct {
	Reason string              `json:"reason"`
	Items  []ReturnLineRequest `json:"items"`
}

func (r ReturnCreateRequest) normalized() (ReturnCreateRequest, error) {
	r.Reason = strings.TrimSpace(r.Reason)
	if r.Reason == "" || utf8.RuneCountInString(r.Reason) > 500 || len(r.Items) < 1 || len(r.Items) > maxLines {
		return r, ErrValidation
	}
	seen := map[string]bool{}
	for i, item := range r.Items {
		id := strings.ToLower(strings.TrimSpace(item.OrderItemID))
		if !validUUID(id) || item.Quantity < 1 || seen[id] {
			return r, ErrValidation
		}
		seen[id] = true
		r.Items[i].OrderItemID = id
	}
	sort.Slice(r.Items, func(i, j int) bool { return r.Items[i].OrderItemID < r.Items[j].OrderItemID })
	return r, nil
}

type ReturnInspectionLine struct {
	ReturnItemID     string `json:"return_item_id"`
	SellableQuantity int32  `json:"sellable_quantity"`
	ConditionNote    string `json:"condition_note"`
}
type ReturnInspectRequest struct {
	Items []ReturnInspectionLine `json:"items"`
}

type ReturnCloseRequest struct {
	Reason string `json:"reason"`
}

func (r ReturnCloseRequest) normalized() (ReturnCloseRequest, error) {
	r.Reason = strings.TrimSpace(r.Reason)
	if r.Reason == "" || utf8.RuneCountInString(r.Reason) > 500 {
		return r, ErrValidation
	}
	return r, nil
}

func (r ReturnInspectRequest) normalized() (ReturnInspectRequest, error) {
	if len(r.Items) < 1 || len(r.Items) > maxLines {
		return r, ErrValidation
	}
	seen := map[string]bool{}
	for i, item := range r.Items {
		id := strings.ToLower(strings.TrimSpace(item.ReturnItemID))
		note := strings.TrimSpace(item.ConditionNote)
		if !validUUID(id) || item.SellableQuantity < 0 || utf8.RuneCountInString(note) > 500 || seen[id] {
			return r, ErrValidation
		}
		seen[id] = true
		r.Items[i].ReturnItemID = id
		r.Items[i].ConditionNote = note
	}
	sort.Slice(r.Items, func(i, j int) bool { return r.Items[i].ReturnItemID < r.Items[j].ReturnItemID })
	return r, nil
}

type ReturnItem struct {
	ID                string `json:"id"`
	OrderItemID       string `json:"order_item_id"`
	SKU               string `json:"sku"`
	Name              string `json:"name"`
	SoldQuantity      int32  `json:"sold_quantity"`
	RequestedQuantity int32  `json:"requested_quantity"`
	ReceivedQuantity  int32  `json:"received_quantity"`
	SellableQuantity  int32  `json:"sellable_quantity"`
	ConditionNote     string `json:"condition_note"`
}
type ReturnStatusChange struct {
	ID          int64     `json:"id"`
	FromStatus  *string   `json:"from_status,omitempty"`
	ToStatus    string    `json:"to_status"`
	ActorUserID string    `json:"actor_user_id"`
	ActorEmail  *string   `json:"actor_email,omitempty"`
	Reason      *string   `json:"reason,omitempty"`
	ChangedAt   time.Time `json:"changed_at"`
}
type OrderReturn struct {
	ID          string               `json:"id"`
	OrderID     string               `json:"order_id"`
	Status      string               `json:"status"`
	Reason      string               `json:"reason"`
	CreatedAt   time.Time            `json:"created_at"`
	ReceivedAt  *time.Time           `json:"received_at,omitempty"`
	InspectedAt *time.Time           `json:"inspected_at,omitempty"`
	Items       []ReturnItem         `json:"items"`
	History     []ReturnStatusChange `json:"history"`
}
type ReturnableItem struct {
	OrderItemID         string `json:"order_item_id"`
	SKU                 string `json:"sku"`
	Name                string `json:"name"`
	SoldQuantity        int32  `json:"sold_quantity"`
	PreviouslyRequested int32  `json:"previously_requested"`
	RemainingQuantity   int32  `json:"remaining_quantity"`
}
type ReturnsSummary struct {
	Returns            []OrderReturn       `json:"returns"`
	ReturnableItems    []ReturnableItem    `json:"returnable_items"`
	RefundObservations []RefundObservation `json:"refund_observations"`
}

func (r PaymentConfirmRequest) normalized() (PaymentConfirmRequest, error) {
	r.Note = strings.TrimSpace(r.Note)
	r.TransactionReference = strings.TrimSpace(r.TransactionReference)
	if utf8.RuneCountInString(r.Note) > 500 || utf8.RuneCountInString(r.TransactionReference) > 128 ||
		strings.IndexFunc(r.TransactionReference, unicode.IsControl) >= 0 {
		return r, ErrValidation
	}
	return r, nil
}

func (r CreateRequest) normalized() (CreateRequest, error) {
	if !referencePattern.MatchString(r.Reference) || len(r.Lines) == 0 || len(r.Lines) > maxLines || r.DiscountMinor < 0 || r.CashReceivedMinor < 0 {
		return r, ErrValidation
	}
	if r.ChannelCode == "" {
		r.ChannelCode = "pos"
	}
	if !channelPattern.MatchString(r.ChannelCode) {
		return r, ErrValidation
	}
	r.DiscountReason = text(r.DiscountReason, 500)
	if r.DiscountMinor > 0 && (r.ChannelCode != "pos" || r.DiscountReason == "") {
		return r, ErrValidation
	}
	if r.DiscountMinor == 0 && r.DiscountReason != "" {
		return r, ErrValidation
	}
	if r.PaymentMethod != "" && (r.ChannelCode != "pos" || (r.PaymentMethod != "cash" && r.PaymentMethod != "bank_transfer" && r.PaymentMethod != "cod")) {
		return r, ErrValidation
	}
	if r.PaymentMethod != "cash" && r.CashReceivedMinor != 0 {
		return r, ErrValidation
	}
	// Merge duplicate SKUs rather than holding twice for one product. Two lines for the
	// same variant would otherwise each pass the ATS check against the same stock.
	merged := make(map[string]int64, len(r.Lines))
	order := make([]string, 0, len(r.Lines))
	for _, line := range r.Lines {
		if err := inventory.ValidateSKU(line.SKU); err != nil {
			return r, ErrValidation
		}
		if line.Quantity < 1 || line.Quantity > 1<<31-1 {
			return r, ErrValidation
		}
		if _, seen := merged[line.SKU]; !seen {
			order = append(order, line.SKU)
		}
		merged[line.SKU] += line.Quantity
	}
	lines := make([]Line, 0, len(order))
	var total int64
	for _, sku := range order {
		qty := merged[sku]
		// Guard the aggregate before the database does. A cart that sums past int32
		// cannot be turned into a single reservation row anyway.
		total += qty
		if total > 1<<31-1 {
			return r, ErrValidation
		}
		lines = append(lines, Line{SKU: sku, Quantity: qty})
	}
	r.Lines = lines
	r.CustomerName = text(r.CustomerName, 200)
	r.CustomerPhone = text(r.CustomerPhone, 64)
	r.CustomerEmail = text(r.CustomerEmail, 200)
	r.RecipientName = text(r.RecipientName, 200)
	r.RecipientPhone = text(r.RecipientPhone, 64)
	r.DeliveryAddress = text(r.DeliveryAddress, 500)
	r.DeliveryNote = text(r.DeliveryNote, 500)
	r.DeliveryMethod = text(r.DeliveryMethod, 100)
	return r, nil
}

// text trims a free-text field and caps it at the column width. An empty result stays
// empty so the caller stores NULL rather than a blank string that reads as real data.
//
// It counts RUNES, not bytes, because customer_name and a cancellation reason are written by
// people and this project's users write Vietnamese. "Nhập " is 4 runes and 9 bytes, so a
// byte-counting clip of the 200-rune customer_name keeps barely half the characters, and if
// the boundary lands mid-character PostgreSQL rejects the insert outright with SQLSTATE
// 22021 — a Vietnamese customer whose name crossed that line would have had their order
// refused. The limit is documented in characters (OpenAPI maxLength) and enforced in
// characters (PostgreSQL length()), so counting bytes could only ever disagree with both.
func text(value string, limit int) string {
	trimmed := strings.TrimSpace(value)
	if utf8.RuneCountInString(trimmed) > limit {
		trimmed = strings.TrimSpace(string([]rune(trimmed)[:limit]))
	}
	return trimmed
}

func validUUID(s string) bool {
	return uuidPattern.MatchString(s) && s != "00000000-0000-0000-0000-000000000000"
}

// duplicateReference reports whether err is the UNIQUE violation on orders.reference.
//
// It exists because that violation used to reach the client as 503 ORDERS_UNAVAILABLE
// "Storage unavailable; retry only with the same idempotency key" — advice that cannot work,
// since the same key replays the same 503 forever. The database's constraint is the authority
// on which orders exist; the caller needs it translated, not swallowed.
//
// Reference is a human-facing receipt number, so a collision is a real outcome and not a
// hypothetical: a till deriving it from a timestamp will collide after a wrap, and two tills
// minting in the same second can collide outright. 409 is the right shape — the request was
// well-formed, it conflicts with stored state, and a DIFFERENT reference succeeds.
func duplicateReference(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "orders_reference_unique"
}

// Order lifecycle: fulfil in order, or cancel, and only while the goods are still here.
//
//	placed ──> confirmed ──> packed ──> shipped ──> delivered
//	   │           │           │            │
//	   └───────────┴───────────┴────────────┴──> cancelled
//
// Two deliberate omissions, both because the alternative is a lie rather than a shortcut:
//
//   - There is NO edge into 'shipped' from 'cancelled', and none out of 'shipped' at all.
//     Once a parcel is with a courier the units are not in the shop, so returning them to
//     on_hand would make stock that cannot physically be picked. Cancelling a shipped order
//     belongs to the returns process, which is a separate flow this API does not implement.
//   - There is no 'placed' ──> 'packed' shortcut. Skipping confirmation is exactly the kind
//     of convenience that makes a status column stop meaning anything.
//
// The same edge list is mirrored in TransitionOrderStatus's SQL. The SQL is what enforces
// it under concurrency; this table is what lets the handler reject an impossible move with
// a 400 and a sentence an operator can act on, rather than a bare 409 from a WHERE clause.
// The test TestSQLTransitionGuardMatchesTheGoTable fails if they ever disagree.
var orderTransitions = map[string]map[string]string{
	"placed":    {"confirmed": "pending", "cancelled": "returned"},
	"confirmed": {"packed": "picking", "cancelled": "returned"},
	"packed":    {"shipped": "shipped", "cancelled": "returned"},
	"shipped":   {"delivered": "delivered"},
	"delivered": {},
	"cancelled": {},
}

// transitionFulfillment reports the fulfilment_status a move implies, and whether the move
// exists at all. The from-status is not checked here — the caller must supply the order's
// ACTUAL status, never one it inferred, or this becomes a map that always says yes.
func transitionFulfillment(from, to string) (string, bool) {
	next, ok := orderTransitions[from][to]
	return next, ok
}

// TransitionRequest moves one order along its lifecycle.
type TransitionRequest struct {
	Status string `json:"status"`
	// Reason is required for a cancellation and ignored for a fulfilment step. Cancelling
	// puts stock back on the shelf, so it is the one transition a person has to be able to
	// explain afterwards.
	//
	// It is stored, not merely fingerprinted. It lands in two places: orders.cancelled_reason,
	// which is what reading the order back gives you, and order_status_history, which keeps
	// the text after the order has moved on. The idempotency fingerprint carries it too, but
	// only as a digest — that proves a replay repeated the same request, and says nothing
	// about what the reason said. See db/migrations/00008.
	Reason string `json:"reason,omitempty"`
}

const maxReasonLength = 500

func (r TransitionRequest) normalized() (TransitionRequest, error) {
	r.Status = strings.TrimSpace(r.Status)
	if !orderStatusPattern.MatchString(r.Status) || r.Status == "placed" {
		// 'placed' is where an order is born, not a state it can move to.
		return r, ErrValidation
	}
	r.Reason = text(r.Reason, maxReasonLength)
	if r.Status == "cancelled" && r.Reason == "" {
		return r, ErrValidation
	}
	if r.Status != "cancelled" {
		r.Reason = ""
	}
	return r, nil
}

type ListParams struct {
	Cursor      string
	Limit       int
	Status      string
	Channel     string
	Fulfillment string
	Query       string
	PlacedFrom  *time.Time
	PlacedTo    *time.Time
}

type OrderList struct {
	Orders []Order `json:"orders"`
	// NextCursor is empty when the page was not full, i.e. there is nothing more to walk.
	NextCursor   string           `json:"next_cursor,omitempty"`
	TotalCount   int64            `json:"total_count"`
	StatusCounts map[string]int64 `json:"status_counts"`
	Metrics      OrderMetrics     `json:"metrics"`
}

type OrderCurrencyMetric struct {
	Currency                 string `json:"currency"`
	GrossOrderValueMinor     int64  `json:"gross_order_value_minor"`
	NonCancelledValueMinor   int64  `json:"non_cancelled_order_value_minor"`
	ManuallyPaidValueMinor   int64  `json:"manually_paid_order_value_minor"`
	CancelledOrderValueMinor int64  `json:"cancelled_order_value_minor"`
}

type OrderMetrics struct {
	CurrencyValues    []OrderCurrencyMetric `json:"currency_values"`
	DeliveredUnits    int64                 `json:"delivered_units"`
	ReturnedUnits     int64                 `json:"returned_units"`
	NetDeliveredUnits int64                 `json:"net_delivered_units"`
	CancelledOrders   int64                 `json:"cancelled_orders"`
	DeliveredOrders   int64                 `json:"delivered_orders"`
}
