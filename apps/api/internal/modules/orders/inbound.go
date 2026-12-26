package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

const (
	InboundCreated                   = "created"
	InboundUpdated                   = "updated"
	InboundCancelled                 = "cancelled"
	InboundPaymentObserved           = "payment_observed"
	InboundProcessed                 = "processed"
	InboundQuarantined               = "quarantined"
	InboundRejected                  = "rejected"
	InboundConflict                  = "conflict"
	maxInboundPayload                = 256 << 10
	reasonMappingMissing             = "mapping_missing"
	reasonChannelUnavailable         = "channel_unavailable"
	reasonChannelOwnership           = "channel_ownership"
	reasonCancellationBeforeCreation = "cancellation_before_creation"
	reasonCancellationStateConflict  = "cancellation_state_conflict"
	reasonExternalOrderConflict      = "external_order_conflict"
	reasonCancellationReplay         = "cancellation_replay"
	reasonOrderUpdateBeforeCreation  = "order_update_before_creation"
	reasonOrderProgressConflict      = "order_progress_conflict"
	reasonInsufficientStock          = "insufficient_stock"
)

// eBay Fulfillment order IDs can contain "!" (for example legacy listing/order segments).
// Keep the allowlist narrow while accepting that documented external identifier character.
var inboundIdentifier = regexp.MustCompile(`^[A-Za-z0-9._:/!-]{1,128}$`)

// CanonicalOrderEvent is independent of any marketplace payload. External identifiers stay
// external until ResolveInboundListing returns the canonical variant and SKU.
type CanonicalOrderEvent struct {
	ShopID               string                  `json:"shop_id"`
	ChannelID            string                  `json:"channel_id"`
	ExternalOrderID      string                  `json:"external_order_id"`
	EventID              string                  `json:"event_id"`
	EventType            string                  `json:"event_type"`
	LifecycleTarget      string                  `json:"lifecycle_target,omitempty"`
	ExternalStatus       string                  `json:"external_status"`
	Source               string                  `json:"source,omitempty"`
	EventTimestamp       time.Time               `json:"event_timestamp"`
	Currency             string                  `json:"currency"`
	ExternalOrderNumber  string                  `json:"external_order_number,omitempty"`
	ExternalCreatedAt    *time.Time              `json:"external_created_at,omitempty"`
	ExternalUpdatedAt    *time.Time              `json:"external_updated_at,omitempty"`
	ExternalRevision     string                  `json:"external_revision,omitempty"`
	ConnectionGeneration string                  `json:"connection_generation,omitempty"`
	Shipping             *UnifiedShippingDetails `json:"shipping,omitempty"`
	ItemsSubtotal        *string                 `json:"items_subtotal,omitempty"`
	DiscountTotal        *string                 `json:"discount_total,omitempty"`
	ShippingTotal        *string                 `json:"shipping_total,omitempty"`
	TaxTotal             *string                 `json:"tax_total,omitempty"`
	ExtraCharges         *string                 `json:"extra_charges,omitempty"`
	MarketplaceTotal     *string                 `json:"marketplace_total,omitempty"`
	PaymentStatus        string                  `json:"payment_status,omitempty"`
	PaymentMethod        string                  `json:"payment_method,omitempty"`
	PaymentProvider      string                  `json:"payment_provider,omitempty"`
	AmountPaid           *string                 `json:"amount_paid,omitempty"`
	AmountDue            *string                 `json:"amount_due,omitempty"`
	PaymentObservedAt    *time.Time              `json:"payment_observed_at,omitempty"`
	Refunds              []CanonicalRefund       `json:"refunds,omitempty"`
	CustomerName         string                  `json:"customer_name,omitempty"`
	CustomerPhone        string                  `json:"customer_phone,omitempty"`
	CustomerEmail        string                  `json:"customer_email,omitempty"`
	RecipientName        string                  `json:"recipient_name,omitempty"`
	RecipientPhone       string                  `json:"recipient_phone,omitempty"`
	DeliveryAddress      string                  `json:"delivery_address,omitempty"`
	DeliveryNote         string                  `json:"delivery_note,omitempty"`
	DeliveryMethod       string                  `json:"delivery_method,omitempty"`
	Reason               string                  `json:"reason,omitempty"`
	Lines                []CanonicalOrderLine    `json:"lines,omitempty"`
}

type CanonicalRefund struct {
	ExternalRefundID string    `json:"external_refund_id"`
	Status           string    `json:"status"`
	Amount           *string   `json:"amount,omitempty"`
	Currency         string    `json:"currency"`
	ObservedAt       time.Time `json:"observed_at"`
}

type CanonicalOrderLine struct {
	ExternalLineID    string  `json:"external_line_id,omitempty"`
	ExternalProductID string  `json:"external_product_id,omitempty"`
	ExternalListingID string  `json:"external_listing_id,omitempty"`
	ExternalVariantID string  `json:"external_variant_id,omitempty"`
	SKU               string  `json:"sku,omitempty"`
	ExternalSKU       string  `json:"external_sku,omitempty"`
	ProductName       string  `json:"product_name,omitempty"`
	Quantity          int64   `json:"quantity"`
	OriginalUnitPrice *string `json:"original_unit_price,omitempty"`
	DiscountTotal     *string `json:"discount_total,omitempty"`
	FinalLineTotal    *string `json:"final_line_total,omitempty"`
	TaxTotal          *string `json:"tax_total,omitempty"`
}

// ChannelAdapter is the only boundary a real marketplace adapter must implement. The domain
// service consumes CanonicalOrderEvent and does not know a simulator or marketplace payload.
type ChannelAdapter interface {
	Normalize([]byte) (CanonicalOrderEvent, error)
}

// SimulatorAdapter deliberately has no marketplace semantics. It only decodes the development
// simulator's documented payload into the same canonical event consumed by real adapters later.
type SimulatorAdapter struct{}

func (SimulatorAdapter) Normalize(raw []byte) (CanonicalOrderEvent, error) {
	if len(raw) == 0 || len(raw) > maxInboundPayload {
		return CanonicalOrderEvent{}, ErrValidation
	}
	var event CanonicalOrderEvent
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return CanonicalOrderEvent{}, ErrValidation
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return CanonicalOrderEvent{}, ErrValidation
	}
	event.Source = "simulator"
	if event.Currency != "VND" {
		return CanonicalOrderEvent{}, ErrValidation
	}
	if err := validateInboundEvent(event); err != nil {
		return CanonicalOrderEvent{}, err
	}
	return event, nil
}

type InboundResult struct {
	EventRecordID   string   `json:"event_record_id"`
	EventID         string   `json:"event_id"`
	Status          string   `json:"status"`
	OrderID         string   `json:"order_id,omitempty"`
	Reason          string   `json:"reason,omitempty"`
	MissingListings []string `json:"missing_listings,omitempty"`
}

type InboundCommands interface {
	Receive(context.Context, ChannelAdapter, []byte) (InboundResult, error)
	Reprocess(context.Context, string) (InboundResult, error)
}

type TransactionalInboundCommands interface {
	ReceiveTx(context.Context, pgx.Tx, ChannelAdapter, []byte) (InboundResult, error)
}

type InboundService struct {
	pool            *pgxpool.Pool
	events          func(*dbgen.Queries) outbox.Recorder
	tikiOrderImport bool
	tikiFingerprint string
	intake          OrderIntakeGate
}

// Optional, default-off durable onboarding boundary. Prepare commits normalized
// inbox evidence before a normal delivery can be acknowledged or cursor moved.
// Transactional callers already own durable raw receipts and CaptureTx commits
// atomically with their receipt/checkpoint transaction.
type OrderIntakeGate interface {
	Prepare(context.Context, CanonicalOrderEvent) error
	CaptureTx(context.Context, pgx.Tx, CanonicalOrderEvent) (bool, string, error)
	LinkCoreTx(context.Context, pgx.Tx, CanonicalOrderEvent, string) error
}

func (s *InboundService) WithOrderIntake(gate OrderIntakeGate) *InboundService {
	if s == nil {
		return nil
	}
	copied := *s
	copied.intake = gate
	return &copied
}

func (s *InboundService) WithTikiOrderImport(enabled bool, credentialFingerprint string) *InboundService {
	copied := *s
	copied.tikiOrderImport = enabled
	copied.tikiFingerprint = credentialFingerprint
	return &copied
}

func NewInboundService(pool *pgxpool.Pool) *InboundService { return &InboundService{pool: pool} }

func (s *InboundService) WithEvents(factory func(*dbgen.Queries) outbox.Recorder) *InboundService {
	if s == nil {
		return nil
	}
	copied := *s
	copied.events = factory
	return &copied
}

func validateInboundEvent(event CanonicalOrderEvent) error {
	if !validUUID(event.ShopID) || !validUUID(event.ChannelID) ||
		!inboundIdentifier.MatchString(event.ExternalOrderID) ||
		!inboundIdentifier.MatchString(event.EventID) ||
		event.EventType != InboundCreated && event.EventType != InboundUpdated && event.EventType != InboundCancelled && event.EventType != InboundPaymentObserved ||
		event.ExternalStatus == "" || len(event.ExternalStatus) > 64 ||
		!inboundCurrency.MatchString(event.Currency) || event.Currency != strings.ToUpper(event.Currency) || event.EventTimestamp.IsZero() ||
		event.EventTimestamp.After(time.Now().Add(24*time.Hour)) {
		return ErrValidation
	}
	if event.Source != "" && event.Source != "webhook" && event.Source != "polling" && event.Source != "simulator" {
		return ErrValidation
	}
	if len(event.ExternalOrderNumber) > 128 || len(event.ExternalRevision) > 128 || len(event.PaymentStatus) > 32 || len(event.PaymentMethod) > 64 || len(event.PaymentProvider) > 64 {
		return ErrValidation
	}
	if len(event.ConnectionGeneration) > 20 || event.ConnectionGeneration != "" && !regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(event.ConnectionGeneration) {
		return ErrValidation
	}
	if event.Shipping != nil && (len(pointerString(event.Shipping.Carrier)) > 200 || len(pointerString(event.Shipping.TrackingNumber)) > 128 ||
		len(pointerString(event.Shipping.RemoteState)) > 64 || event.Shipping.TrackingURL != nil || event.Shipping.TrackingNumber != nil && strings.ContainsAny(*event.Shipping.TrackingNumber, "\r\n")) {
		return ErrValidation
	}
	for _, amount := range []*string{event.ItemsSubtotal, event.DiscountTotal, event.ShippingTotal, event.TaxTotal, event.ExtraCharges, event.MarketplaceTotal, event.AmountPaid, event.AmountDue} {
		if amount != nil && !validExternalAmount(*amount) {
			return ErrValidation
		}
	}
	for _, refund := range event.Refunds {
		if !inboundIdentifier.MatchString(refund.ExternalRefundID) || strings.TrimSpace(refund.Status) == "" || len(refund.Status) > 32 ||
			!inboundCurrency.MatchString(refund.Currency) || refund.Currency != strings.ToUpper(refund.Currency) || refund.ObservedAt.IsZero() || refund.ObservedAt.After(time.Now().Add(24*time.Hour)) {
			return ErrValidation
		}
		if refund.Amount != nil && !validExternalAmount(*refund.Amount) {
			return ErrValidation
		}
	}
	if len(event.CustomerName) > 200 || len(event.CustomerPhone) > 64 || len(event.CustomerEmail) > 200 ||
		len(event.RecipientName) > 200 || len(event.RecipientPhone) > 64 || len(event.DeliveryAddress) > 500 ||
		len(event.DeliveryNote) > 500 || len(event.DeliveryMethod) > 100 || len(event.Reason) > maxReasonLength {
		return ErrValidation
	}
	if event.EventType == InboundCreated && len(event.Lines) == 0 {
		return ErrValidation
	}
	if event.EventType == InboundUpdated && event.LifecycleTarget != "" &&
		(event.LifecycleTarget != "confirmed" && event.LifecycleTarget != "packed" &&
			event.LifecycleTarget != "shipped" && event.LifecycleTarget != "delivered" || len(event.Lines) == 0) {
		return ErrValidation
	}
	if event.EventType != InboundUpdated && event.LifecycleTarget != "" {
		return ErrValidation
	}
	if event.EventType == InboundPaymentObserved && event.PaymentStatus == "" && event.AmountPaid == nil && event.AmountDue == nil && len(event.Refunds) == 0 {
		return ErrValidation
	}
	if len(event.Lines) > maxLines {
		return ErrValidation
	}
	var units int64
	for _, line := range event.Lines {
		if (line.ExternalListingID == "" && line.ExternalVariantID == "") ||
			len(line.ExternalListingID) > 128 || len(line.ExternalVariantID) > 128 || line.Quantity < 1 {
			return ErrValidation
		}
		if line.ExternalListingID != "" && !inboundIdentifier.MatchString(line.ExternalListingID) ||
			line.ExternalVariantID != "" && !inboundIdentifier.MatchString(line.ExternalVariantID) {
			return ErrValidation
		}
		if len(line.ExternalLineID) > 128 || len(line.ExternalProductID) > 128 || len(line.SKU) > 128 || len(line.ExternalSKU) > 128 || len(line.ProductName) > 500 {
			return ErrValidation
		}
		for _, amount := range []*string{line.OriginalUnitPrice, line.DiscountTotal, line.FinalLineTotal, line.TaxTotal} {
			if amount != nil && !validExternalAmount(*amount) {
				return ErrValidation
			}
		}
		units += line.Quantity
		if units > 1<<31-1 {
			return ErrValidation
		}
	}
	if event.EventType == InboundCancelled && strings.TrimSpace(event.Reason) == "" {
		return ErrValidation
	}
	return nil
}

var externalAmountPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,15})(?:\.[0-9]{1,4})?$`)

func validExternalAmount(value string) bool {
	return externalAmountPattern.MatchString(strings.TrimSpace(value))
}
func ValidateExternalAmount(value string) bool { return validExternalAmount(value) }

var inboundCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

func pointerString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// ValidateCanonicalOrderEvent is the shared validation boundary for marketplace adapters.
// InboundService calls each adapter's Normalize method before persistence, so concrete
// adapters must be able to apply the exact same Core contract as the simulator.
func ValidateCanonicalOrderEvent(event CanonicalOrderEvent) error {
	return validateInboundEvent(event)
}

func (s *InboundService) Receive(ctx context.Context, adapter ChannelAdapter, raw []byte) (InboundResult, error) {
	if s == nil || s.pool == nil {
		return InboundResult{}, ErrUnavailable
	}
	if adapter == nil || len(raw) == 0 || len(raw) > maxInboundPayload {
		return InboundResult{}, ErrValidation
	}
	event, err := adapter.Normalize(raw)
	if err != nil {
		return InboundResult{}, err
	}
	return s.receiveCanonical(ctx, event)
}

func (s *InboundService) receiveCanonical(ctx context.Context, event CanonicalOrderEvent) (InboundResult, error) {
	if s.intake != nil {
		if err := s.intake.Prepare(ctx, event); err != nil {
			return InboundResult{}, err
		}
	}
	// Keep the event identity and intake preparation across rolled-back attempts.
	for attempt := 1; ; attempt++ {
		result, committing, err := s.receiveAttempt(ctx, event)
		delay := inboundRetryDelay(attempt, committing, err)
		if delay == 0 {
			return result, err
		}
		select {
		case <-ctx.Done():
			return InboundResult{}, ctx.Err()
		case <-time.After(delay):
		}
	}
}

// PostgreSQL aborts the entire transaction on a serialization failure or
// deadlock. A lost connection is safe to retry only before sending COMMIT.
func inboundRetryDelay(attempt int, committing bool, err error) time.Duration {
	if err == nil || attempt >= 3 || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return 0
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "40P01", "40001":
			return time.Duration(attempt) * 15 * time.Millisecond
		case "57P01", "57P02", "57P03": // shutting down, crashed or still recovering
		default:
			return 0
		}
	} else if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0
	}
	if committing {
		return 0
	}
	return time.Duration(attempt) * 250 * time.Millisecond
}

// The second return value says whether COMMIT was attempted.
func (s *InboundService) receiveAttempt(ctx context.Context, event CanonicalOrderEvent) (InboundResult, bool, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return InboundResult{}, false, err
	}
	defer tx.Rollback(context.Background())
	result, err := s.receiveCanonicalTx(ctx, tx, event)
	if err != nil {
		return InboundResult{}, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return InboundResult{}, true, err
	}
	return result, true, nil
}

// The caller owns commit; this uses exactly the same canonical validation and lifecycle.
func (s *InboundService) ReceiveTx(ctx context.Context, tx pgx.Tx, adapter ChannelAdapter, raw []byte) (InboundResult, error) {
	if s == nil || s.pool == nil || tx == nil || adapter == nil || len(raw) == 0 || len(raw) > maxInboundPayload {
		return InboundResult{}, ErrValidation
	}
	event, err := adapter.Normalize(raw)
	if err != nil {
		return InboundResult{}, err
	}
	if err = ValidateCanonicalOrderEvent(event); err != nil {
		return InboundResult{}, err
	}
	return s.receiveCanonicalTx(ctx, tx, event)
}

func (s *InboundService) receiveCanonicalTx(ctx context.Context, tx pgx.Tx, event CanonicalOrderEvent) (InboundResult, error) {
	payload, err := json.Marshal(event)
	if err != nil {
		return InboundResult{}, err
	}
	fingerprintValue, err := fingerprint(event)
	if err != nil {
		return InboundResult{}, err
	}
	q := dbgen.New(tx)
	if err := q.LockInboundOrderIdentity(ctx, dbgen.LockInboundOrderIdentityParams{
		ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalOrderID: event.ExternalOrderID,
	}); err != nil {
		return InboundResult{}, err
	}
	if _, err := q.GetInboundChannel(ctx, dbgen.GetInboundChannelParams{ShopID: event.ShopID, ChannelID: event.ChannelID}); errors.Is(err, pgx.ErrNoRows) {
		return InboundResult{}, ErrInboundSourceNotFound
	} else if err != nil {
		return InboundResult{}, err
	}
	inserted, err := q.InsertInboundEvent(ctx, dbgen.InsertInboundEventParams{
		ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalOrderID: event.ExternalOrderID,
		ExternalEventID: event.EventID, EventType: event.EventType, ExternalStatus: event.ExternalStatus,
		EventTimestamp: pgtype.Timestamptz{Time: event.EventTimestamp.UTC(), Valid: true},
		Currency:       event.Currency, Payload: payload, PayloadFingerprint: fingerprintValue,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		existing, err := q.GetInboundEventForUpdate(ctx, dbgen.GetInboundEventForUpdateParams{
			ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalEventID: event.EventID,
		})
		if err != nil {
			return InboundResult{}, err
		}
		if existing.PayloadFingerprint != fingerprintValue {
			return InboundResult{}, ErrInboundConflict
		}
		if existing.Status == InboundConflict {
			return InboundResult{}, ErrInboundConflict
		}
		if existing.Status == InboundProcessed {
			if s.intake != nil {
				allowed, reason, gateErr := s.intake.CaptureTx(ctx, tx, event)
				if gateErr != nil {
					return InboundResult{}, gateErr
				}
				if !allowed && (reason == "CORE_ACCOUNT_UNVERIFIED" || reason == "CORE_ACCOUNT_MISMATCH") {
					return InboundResult{EventRecordID: existing.ID, EventID: event.EventID, Status: InboundQuarantined, Reason: reason}, nil
				}
				// A verified historical replay has no new lifecycle effect. Its
				// original processed receipt stays valid even after newer observations.
			}
			return inboundResult(existing.ID, existing.ExternalEventID, existing.Status, existing.InternalOrderID, existing.MissingListings, existing.RejectionReason), nil
		}
	} else if err != nil {
		return InboundResult{}, err
	}
	eventRowID := inserted.ID
	if eventRowID == "" {
		// The insert conflicted, so the row selected above is the durable event identity.
		existing, getErr := q.GetInboundEventForUpdate(ctx, dbgen.GetInboundEventForUpdateParams{
			ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalEventID: event.EventID,
		})
		if getErr != nil {
			return InboundResult{}, getErr
		}
		eventRowID = existing.ID
	}
	result, err := s.processInboundTx(ctx, tx, q, event, eventRowID)
	if err != nil {
		return InboundResult{}, err
	}
	return result, nil
}

func (s *InboundService) processInboundTx(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID string) (InboundResult, error) {
	if s.intake != nil {
		allowed, reason, err := s.intake.CaptureTx(ctx, tx, event)
		if err != nil {
			return InboundResult{}, err
		}
		if !allowed {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reason, reason, nil, nil)
		}
	}
	result, err := s.applyInboundTx(ctx, tx, q, event, eventRowID)
	if err == nil && s.intake != nil && result.OrderID != "" {
		err = s.intake.LinkCoreTx(ctx, tx, event, result.OrderID)
	}
	return result, err
}

func (s *InboundService) applyInboundTx(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID string) (InboundResult, error) {
	channel, err := q.GetInboundChannel(ctx, dbgen.GetInboundChannelParams{ShopID: event.ShopID, ChannelID: event.ChannelID})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.updateInbound(ctx, q, eventRowID, InboundRejected, reasonChannelOwnership, "channel does not belong to shop", nil, nil)
	}
	if err != nil {
		return InboundResult{}, err
	}
	if channel.Status != "connected" && channel.Status != "syncing" {
		return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonChannelUnavailable, "channel is not accepting inbound orders", nil, nil)
	}
	if channel.Code == "tiki" {
		if _, err := tx.Exec(ctx, `LOCK TABLE shops IN SHARE MODE`); err != nil {
			return InboundResult{}, err
		}
		var tenantOK bool
		if err := tx.QueryRow(ctx, `SELECT count(*)=1 AND count(*) FILTER(WHERE id=$1::uuid)=1 FROM shops`, event.ShopID).Scan(&tenantOK); err != nil {
			return InboundResult{}, err
		}
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT q.enabled AND t.status='connected' AND q.generation=t.generation
			AND q.credential_fingerprint=t.credential_fingerprint AND t.credential_fingerprint=$3 AND q.seller_sid=t.sid AND t.generation::text=$2
			FROM tiki_connections t JOIN tiki_order_queues q ON q.channel_id=t.channel_id
			WHERE t.channel_id=$1::uuid FOR SHARE OF t,q`, event.ChannelID, event.ConnectionGeneration, s.tikiFingerprint).Scan(&allowed)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return InboundResult{}, err
		}
		if !tenantOK || !s.tikiOrderImport || s.tikiFingerprint == "" || event.Source != "polling" || !allowed {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonChannelUnavailable, "Tiki order import disabled or connection generation changed", nil, nil)
		}
	}

	if event.EventType == InboundCancelled {
		if ok, e := inboundAliasLifecycleReady(ctx, tx, event); e != nil {
			return InboundResult{}, e
		} else if !ok {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonMappingMissing, "approved external identity changed or is not active", nil, nil)
		}
		if channel.Code == "woocommerce" && event.Source == "polling" && event.ExternalStatus == "cancelled" {
			closed, err := closeRefusedWooSale(ctx, tx, eventRowID)
			if err != nil {
				return InboundResult{}, err
			}
			if closed {
				return s.updateInbound(ctx, q, eventRowID, InboundProcessed, "", "cancelled before any Core reservation", nil, nil)
			}
		}
		return s.processInboundCancellation(ctx, tx, q, event, eventRowID)
	}
	if event.EventType == InboundUpdated {
		if ok, e := inboundAliasLifecycleReady(ctx, tx, event); e != nil {
			return InboundResult{}, e
		} else if !ok {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonMappingMissing, "approved external identity changed or is not active", nil, nil)
		}
		return s.processInboundOrderUpdate(ctx, tx, q, event, eventRowID)
	}
	if event.EventType == InboundPaymentObserved {
		if ok, e := inboundAliasLifecycleReady(ctx, tx, event); e != nil {
			return InboundResult{}, e
		} else if !ok {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonMappingMissing, "approved external identity changed or is not active", nil, nil)
		}
		return s.processInboundPaymentObservation(ctx, tx, q, event, eventRowID)
	}

	mapped, missing, reason, err := s.resolveInboundLines(ctx, tx, q, event)
	if err != nil {
		return InboundResult{}, err
	}
	if len(missing) > 0 {
		return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonMappingMissing, reason, missing, nil)
	}
	identity := dbgen.GetInboundOrderParams{ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalOrderID: event.ExternalOrderID}
	existing, err := q.GetInboundOrder(ctx, identity)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return InboundResult{}, err
	}
	var order Order
	if errors.Is(err, pgx.ErrNoRows) {
		if event.EventType == InboundUpdated {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonOrderUpdateBeforeCreation,
				"order progress arrived before its Core order; it will be retried after order creation", nil, nil)
		}
		lines := make([]Line, 0, len(mapped))
		for _, line := range mapped {
			lines = append(lines, Line{SKU: line.sku, Quantity: line.quantity})
		}
		// The channel has already sold these units, so "not enough stock" cannot be answered
		// by refusing the order: that rolled everything back, left no record, and the caller
		// retried forever. Run the sale in a savepoint so a short line leaves no partial holds,
		// then keep the receipt as a visible quarantined event. A later delivery or poll of the
		// same order re-runs this path and completes it once the stock exists.
		sale, err := tx.Begin(ctx)
		if err != nil {
			return InboundResult{}, err
		}
		order, err = s.createInboundOrder(ctx, sale, q.WithTx(sale), event, channel.Code, lines)
		if errors.Is(err, ErrInsufficientStock) {
			if rollbackErr := sale.Rollback(ctx); rollbackErr != nil {
				return InboundResult{}, rollbackErr
			}
			slog.Default().Warn("marketplace order exceeds Core stock; kept as a quarantined receipt",
				"channel", channel.Code, "external_order_id", event.ExternalOrderID)
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonInsufficientStock,
				"the marketplace sold more units than Core stock can cover; add stock or cancel the order on the marketplace", nil, nil)
		}
		if err != nil {
			_ = sale.Rollback(ctx)
			return InboundResult{}, err
		}
		if err := sale.Commit(ctx); err != nil {
			return InboundResult{}, err
		}
	} else {
		order, err = s.orderFromID(ctx, q, existing.OID)
		if err != nil {
			return InboundResult{}, err
		}
		if !s.inboundOrderMatches(ctx, q, order.ID, mapped) {
			return s.updateInbound(ctx, q, eventRowID, InboundConflict, reasonExternalOrderConflict, "external order already exists with different lines", nil, nil)
		}
		if err := s.enrichMarketplaceOrderContact(ctx, tx, order, event); err != nil {
			return InboundResult{}, err
		}
	}
	if err := persistExternalSnapshot(ctx, tx, order, event); err != nil {
		return InboundResult{}, err
	}
	result, err := s.updateInbound(ctx, q, eventRowID, InboundProcessed, "", "", nil, &order)
	if err != nil {
		return InboundResult{}, err
	}
	// A cancellation received before creation is intentionally deferred. Once the order exists,
	// apply those durable deferred events in timestamp/order sequence in this same transaction.
	pending, err := q.ListPendingInboundCancellations(ctx, dbgen.ListPendingInboundCancellationsParams(identity))
	if err != nil {
		return InboundResult{}, err
	}
	for _, pendingRow := range pending {
		var cancel CanonicalOrderEvent
		if err := json.Unmarshal(pendingRow.Payload, &cancel); err != nil {
			return InboundResult{}, err
		}
		if channel.Code == "tiki" {
			// Queue notices are not authoritative snapshots. The durable receipt retry
			// must refetch latest detail instead of applying a cached pre-create cancel.
			continue
		}
		if s.intake != nil {
			allowed, _, gateErr := s.intake.CaptureTx(ctx, tx, cancel)
			if gateErr != nil {
				return InboundResult{}, gateErr
			}
			if !allowed {
				continue
			}
		}
		order, err = s.cancelInboundOrder(ctx, tx, q, cancel, pendingRow.ID, order.ID)
		if err != nil {
			return InboundResult{}, err
		}
	}
	if event.EventType == InboundCreated {
		order, err = s.processPendingOrderUpdates(ctx, tx, q, identity, order)
		if err != nil {
			return InboundResult{}, err
		}
	}
	result.OrderID = order.ID
	return result, nil
}

func inboundAliasLifecycleReady(ctx context.Context, tx pgx.Tx, event CanonicalOrderEvent) (bool, error) {
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regprocedure('onboarding_order_effect_allowed(uuid,uuid)') IS NOT NULL`).Scan(&installed); err != nil {
		return false, err
	}
	predicate := "NOT onboarding_variant_write_allowed(l.channel_id,l.variant_id) OR NOT l.listed"
	if installed {
		predicate = "NOT onboarding_order_effect_allowed(l.channel_id,l.variant_id)"
	}
	var invalid bool
	// A catalog-linked listing keeps its reviewed identity requirements even
	// when a later Core/native rename makes the two SKU strings equal.
	q := `SELECT EXISTS(SELECT 1 FROM orders o JOIN order_items oi ON oi.order_id=o.id JOIN channel_listings l ON l.channel_id=o.channel_id AND l.variant_id=oi.variant_id JOIN product_variants v ON v.id=oi.variant_id
 WHERE o.shop_id=$1::uuid AND o.channel_id=$2::uuid AND o.external_id=$3
 AND (l.external_sku<>v.sku OR EXISTS(SELECT 1 FROM onboarding_catalog_identities i WHERE i.listing_id=l.id))
 AND (NOT listing_identity_verified(l.id) OR REVIEWED_EFFECT_PREDICATE
 OR ($4<>'' AND onboarding_current_generation(l.channel_id)::text<>$4)))`
	q = strings.Replace(q, "REVIEWED_EFFECT_PREDICATE", predicate, 1)
	e := tx.QueryRow(ctx, q, event.ShopID, event.ChannelID, event.ExternalOrderID, event.ConnectionGeneration).Scan(&invalid)
	return !invalid, e
}

func (s *InboundService) processInboundOrderUpdate(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID string) (InboundResult, error) {
	identity := dbgen.GetInboundOrderParams{ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalOrderID: event.ExternalOrderID}
	existing, err := q.GetInboundOrder(ctx, identity)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonOrderUpdateBeforeCreation,
			"order progress arrived before its Core order; it will be retried after order creation", nil, nil)
	}
	if err != nil {
		return InboundResult{}, err
	}
	order, err := s.orderFromID(ctx, q, existing.OID)
	if err != nil {
		return InboundResult{}, err
	}
	if event.LifecycleTarget == "" {
		if err := s.enrichMarketplaceOrderContact(ctx, tx, order, event); err != nil {
			return InboundResult{}, err
		}
		// Statuses such as Shopify On hold have no Core lifecycle equivalent. Still persist
		// their timestamp as external evidence so a delayed older progress event cannot move
		// Core forward after Shopify has already changed again.
		if err := persistExternalSnapshot(ctx, tx, order, event); err != nil {
			return InboundResult{}, err
		}
		return s.updateInbound(ctx, q, eventRowID, InboundProcessed, "", "", nil, &order)
	}
	mapped, missing, reason, err := s.resolveInboundLines(ctx, tx, q, event)
	if err != nil {
		return InboundResult{}, err
	}
	if len(missing) > 0 {
		return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonMappingMissing, reason, missing, nil)
	}
	if !s.inboundOrderMatches(ctx, q, order.ID, mapped) {
		return s.updateInbound(ctx, q, eventRowID, InboundConflict, reasonExternalOrderConflict,
			"external order update does not match the imported Core order lines", nil, nil)
	}
	if err := s.enrichMarketplaceOrderContact(ctx, tx, order, event); err != nil {
		return InboundResult{}, err
	}
	order, conflict, err := s.applyObservedLifecycle(ctx, tx, q, order, event)
	if err != nil {
		return InboundResult{}, err
	}
	if conflict {
		return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonOrderProgressConflict,
			"Shopify fulfillment progress conflicts with the terminal Core order state", nil, nil)
	}
	if err := persistExternalSnapshot(ctx, tx, order, event); err != nil {
		return InboundResult{}, err
	}
	return s.updateInbound(ctx, q, eventRowID, InboundProcessed, "", "", nil, &order)
}

// Customer enrichment is independent of Core fulfillment and inventory. The identity
// was resolved through GetInboundOrder under the inbound advisory lock. Only blank
// fields are filled, so existing source values and merchant edits remain authoritative.
func (s *InboundService) enrichMarketplaceOrderContact(ctx context.Context, tx pgx.Tx, order Order, event CanonicalOrderEvent) error {
	if (order.ChannelCode != "shopify" && order.ChannelCode != "lazada" && order.ChannelCode != "tiki") || (event.Source != "webhook" && event.Source != "polling") {
		return nil
	}
	if event.CustomerName == "" && event.CustomerPhone == "" && event.CustomerEmail == "" &&
		event.RecipientName == "" && event.RecipientPhone == "" && event.DeliveryAddress == "" &&
		event.DeliveryNote == "" && event.DeliveryMethod == "" {
		return nil
	}
	observedAt := event.EventTimestamp.UTC()
	if event.ExternalUpdatedAt != nil {
		observedAt = event.ExternalUpdatedAt.UTC()
	}
	var latest pgtype.Timestamptz
	err := tx.QueryRow(ctx, `SELECT external_updated_at FROM order_external_snapshots WHERE order_id=$1::uuid`, order.ID).Scan(&latest)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if latest.Valid && observedAt.Before(latest.Time) {
		return nil
	}
	if order.ChannelCode == "shopify" {
		var latestShopify pgtype.Timestamptz
		err = tx.QueryRow(ctx, `SELECT event_timestamp FROM shopify_order_external_status
			WHERE channel_id=$1::uuid AND external_order_id=$2`, event.ChannelID, event.ExternalOrderID).Scan(&latestShopify)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if latestShopify.Valid && observedAt.Before(latestShopify.Time) {
			return nil
		}
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET
		customer_name=COALESCE(NULLIF(BTRIM(customer_name),''),NULLIF(BTRIM($2::text),'')),
		customer_phone=COALESCE(NULLIF(BTRIM(customer_phone),''),NULLIF(BTRIM($3::text),'')),
		customer_email=COALESCE(NULLIF(BTRIM(customer_email),''),NULLIF(BTRIM($4::text),'')),
		recipient_name=COALESCE(NULLIF(BTRIM(recipient_name),''),NULLIF(BTRIM($5::text),'')),
		recipient_phone=COALESCE(NULLIF(BTRIM(recipient_phone),''),NULLIF(BTRIM($6::text),'')),
		delivery_address=COALESCE(NULLIF(BTRIM(delivery_address),''),NULLIF(BTRIM($7::text),'')),
		delivery_note=COALESCE(NULLIF(BTRIM(delivery_note),''),NULLIF(BTRIM($8::text),'')),
		delivery_method=COALESCE(NULLIF(BTRIM(delivery_method),''),NULLIF(BTRIM($9::text),'')),
		updated_at=clock_timestamp()
		WHERE id=$1::uuid AND shop_id=$10::uuid AND channel_id=$11::uuid AND external_id=$12
		AND ((NULLIF(BTRIM(customer_name),'') IS NULL AND NULLIF(BTRIM($2::text),'') IS NOT NULL)
		OR (NULLIF(BTRIM(customer_phone),'') IS NULL AND NULLIF(BTRIM($3::text),'') IS NOT NULL)
		OR (NULLIF(BTRIM(customer_email),'') IS NULL AND NULLIF(BTRIM($4::text),'') IS NOT NULL)
		OR (NULLIF(BTRIM(recipient_name),'') IS NULL AND NULLIF(BTRIM($5::text),'') IS NOT NULL)
		OR (NULLIF(BTRIM(recipient_phone),'') IS NULL AND NULLIF(BTRIM($6::text),'') IS NOT NULL)
		OR (NULLIF(BTRIM(delivery_address),'') IS NULL AND NULLIF(BTRIM($7::text),'') IS NOT NULL)
		OR (NULLIF(BTRIM(delivery_note),'') IS NULL AND NULLIF(BTRIM($8::text),'') IS NOT NULL)
		OR (NULLIF(BTRIM(delivery_method),'') IS NULL AND NULLIF(BTRIM($9::text),'') IS NOT NULL))`,
		order.ID, event.CustomerName, event.CustomerPhone, event.CustomerEmail, event.RecipientName,
		event.RecipientPhone, event.DeliveryAddress, event.DeliveryNote, event.DeliveryMethod,
		event.ShopID, event.ChannelID, event.ExternalOrderID)
	return err
}

// applyObservedLifecycle only advances a Core order after the complete external line set has
// already been mapped and matched. Confirmation and shipment do not touch inventory; order
// creation remains the one and only inbound stock deduction.
func (s *InboundService) applyObservedLifecycle(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, order Order, event CanonicalOrderEvent) (Order, bool, error) {
	if event.LifecycleTarget == "" {
		return order, false, nil
	}
	observedAt := event.EventTimestamp.UTC()
	if event.ExternalUpdatedAt != nil {
		observedAt = event.ExternalUpdatedAt.UTC()
	}
	var latest pgtype.Timestamptz
	err := tx.QueryRow(ctx, `SELECT external_updated_at FROM order_external_snapshots WHERE order_id=$1::uuid`, order.ID).Scan(&latest)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Order{}, false, err
	}
	if latest.Valid && observedAt.Before(latest.Time) {
		// Webhooks and polling overlap. Older observations remain in the inbound ledger but
		// cannot overwrite a newer Core lifecycle decision.
		return order, false, nil
	}
	if order.ChannelCode == "shopify" {
		var latestShopify pgtype.Timestamptz
		err = tx.QueryRow(ctx, `SELECT event_timestamp FROM shopify_order_external_status
			WHERE channel_id=$1::uuid AND external_order_id=$2`, event.ChannelID, event.ExternalOrderID).Scan(&latestShopify)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Order{}, false, err
		}
		if latestShopify.Valid && observedAt.Before(latestShopify.Time) {
			// Shopify also emits states without a Core equivalent, so its dedicated ledger
			// remains a second watermark for that channel. WooCommerce uses its snapshot.
			return order, false, nil
		}
	}
	current, err := q.GetOrderStatus(ctx, order.ID)
	if err != nil {
		return Order{}, false, err
	}
	if current == "cancelled" {
		return order, true, nil
	}
	stepsByStatus := []string{"confirmed", "packed", "shipped", "delivered"}
	currentIndex, targetIndex := -1, -1
	if current == "placed" {
		currentIndex = 0
	}
	for index, step := range stepsByStatus {
		if current == step {
			currentIndex = index + 1
		}
		if event.LifecycleTarget == step {
			targetIndex = index + 1
		}
	}
	if currentIndex < 0 || targetIndex < 0 {
		return Order{}, false, ErrValidation
	}
	var steps []string
	for index := currentIndex; index < targetIndex; index++ {
		steps = append(steps, stepsByStatus[index])
	}
	service := NewService(s.pool)
	for _, step := range steps {
		order, err = service.transitionTx(ctx, tx, q, order.ID, TransitionRequest{Status: step})
		if err != nil {
			return Order{}, false, err
		}
	}
	return order, false, nil
}

func (s *InboundService) processPendingOrderUpdates(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, identity dbgen.GetInboundOrderParams, order Order) (Order, error) {
	if order.ChannelCode == "tiki" {
		return order, nil
	} // Fresh detail is required on every retry.
	rows, err := tx.Query(ctx, `SELECT id::text, payload FROM inbound_order_events
		WHERE shop_id=$1::uuid AND channel_id=$2::uuid AND external_order_id=$3
		  AND event_type='updated' AND status='quarantined' AND reason_code=$4
		ORDER BY event_timestamp,id FOR UPDATE`, identity.ShopID, identity.ChannelID, identity.ExternalOrderID, reasonOrderUpdateBeforeCreation)
	if err != nil {
		return Order{}, err
	}
	type pendingUpdate struct {
		id      string
		payload []byte
	}
	pending := make([]pendingUpdate, 0)
	for rows.Next() {
		var item pendingUpdate
		if err := rows.Scan(&item.id, &item.payload); err != nil {
			rows.Close()
			return Order{}, err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Order{}, err
	}
	rows.Close()
	for _, item := range pending {
		var event CanonicalOrderEvent
		if err := json.Unmarshal(item.payload, &event); err != nil {
			return Order{}, ErrInboundConflict
		}
		result, err := s.processInboundTx(ctx, tx, q, event, item.id)
		if err != nil {
			return Order{}, err
		}
		if result.Status == InboundProcessed {
			order, err = s.orderFromID(ctx, q, result.OrderID)
			if err != nil {
				return Order{}, err
			}
		}
	}
	return order, nil
}

func (s *InboundService) processInboundPaymentObservation(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID string) (InboundResult, error) {
	identity := dbgen.GetInboundOrderParams{ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalOrderID: event.ExternalOrderID}
	existing, err := q.GetInboundOrder(ctx, identity)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, "payment_order_missing", "payment evidence arrived before the Core order exists", nil, nil)
	}
	if err != nil {
		return InboundResult{}, err
	}
	order, err := s.orderFromID(ctx, q, existing.OID)
	if err != nil {
		return InboundResult{}, err
	}
	if err = persistExternalSnapshot(ctx, tx, order, event); err != nil {
		return InboundResult{}, err
	}
	return s.updateInbound(ctx, q, eventRowID, InboundProcessed, "", "", nil, &order)
}

type mappedInboundLine struct {
	variantID string
	sku       string
	quantity  int64
}

func (s *InboundService) resolveInboundLines(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent) ([]mappedInboundLine, []string, string, error) {
	merged := map[string]int64{}
	canonicalSKU := map[string]string{}
	order := []string{}
	missing := []string{}
	for _, line := range event.Lines {
		row, err := q.ResolveInboundListing(ctx, dbgen.ResolveInboundListingParams{
			ShopID: event.ShopID, ChannelID: event.ChannelID,
			ExternalProductID: nullableText(line.ExternalProductID),
			ExternalListingID: nullableText(line.ExternalListingID),
			ExternalVariantID: nullableText(line.ExternalVariantID),
		})
		if errors.Is(err, pgx.ErrNoRows) && line.ExternalProductID != "" && line.ExternalVariantID != "" {
			if reviewed, ok := s.intake.(interface {
				ApprovedListingTx(context.Context, pgx.Tx, string) (bool, error)
			}); ok {
				candidate, lookupErr := q.ResolveReviewedInboundListing(ctx, dbgen.ResolveReviewedInboundListingParams{ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalProductID: nullableText(line.ExternalProductID), ExternalListingID: nullableText(line.ExternalListingID), ExternalVariantID: nullableText(line.ExternalVariantID)})
				if lookupErr == nil {
					allowed, gateErr := reviewed.ApprovedListingTx(ctx, tx, candidate.ListingID)
					if gateErr != nil {
						return nil, nil, "", gateErr
					}
					if allowed {
						row = dbgen.ResolveInboundListingRow(candidate)
						err = nil
					}
				} else if !errors.Is(lookupErr, pgx.ErrNoRows) {
					return nil, nil, "", lookupErr
				}
			}
		}

		key := line.ExternalListingID
		if key == "" {
			key = line.ExternalVariantID
		}
		if errors.Is(err, pgx.ErrNoRows) {
			missing = append(missing, key)
			continue
		}
		if err != nil {
			return nil, nil, "", err
		}
		if (line.ExternalListingID != "" && row.ExternalSKU != line.ExternalListingID) ||
			(line.ExternalVariantID != "" && (!row.ExternalVariantID.Valid || row.ExternalVariantID.String != line.ExternalVariantID)) {
			missing = append(missing, key)
			continue
		}
		ready := row.Listed
		if row.ExternalSKU != row.SKU && row.ChannelCode != "tiki" {
			observed := line.ExternalListingID
			if observed == "" {
				observed = line.SKU
			}
			if observed != row.ExternalSKU || line.SKU != "" && line.SKU != row.ExternalSKU {
				missing = append(missing, key)
				continue
			}
		}
		if row.ExternalSKU != row.SKU && event.ConnectionGeneration != "" {
			var current string
			if e := tx.QueryRow(ctx, `SELECT onboarding_current_generation($1::uuid)::text`, event.ChannelID).Scan(&current); e != nil {
				return nil, nil, "", e
			}
			if current != event.ConnectionGeneration {
				missing = append(missing, key)
				continue
			}
		}
		if row.ChannelCode == "tiki" {
			err := tx.QueryRow(ctx, `SELECT true FROM channel_listings l
				JOIN tiki_listing_metadata m ON m.listing_id=l.id JOIN product_variants v ON v.id=l.variant_id
				JOIN products p ON p.id=v.product_id
				WHERE l.id=$1::uuid AND l.external_verified_at IS NOT NULL AND m.tiki_sku=$2
				AND m.seller_sku=l.external_sku AND listing_identity_verified(l.id) AND v.sku=$3 AND p.is_active
				FOR SHARE OF l,m,v,p`, row.ListingID, line.ExternalSKU, row.SKU).Scan(&ready)
			if errors.Is(err, pgx.ErrNoRows) {
				ready = false
			} else if err != nil {
				return nil, nil, "", err
			}
		}
		if !ready {
			if reviewed, ok := s.intake.(interface {
				ApprovedListingTx(context.Context, pgx.Tx, string) (bool, error)
			}); ok {
				ready, err = reviewed.ApprovedListingTx(ctx, tx, row.ListingID)
				if err != nil {
					return nil, nil, "", err
				}
			}
		}

		if !ready || !row.IsActive || row.ProductStatus != "active" || !row.PriceMinor.Valid {
			missing = append(missing, key)
			continue
		}
		if _, ok := merged[row.VariantID]; !ok {
			order = append(order, row.VariantID)
		}
		merged[row.VariantID] += line.Quantity
		canonicalSKU[row.VariantID] = row.SKU
	}
	if len(missing) > 0 {
		return nil, missing, "one or more external listings are not mapped or processable", nil
	}
	lines := make([]mappedInboundLine, 0, len(order))
	for _, variantID := range order {
		lines = append(lines, mappedInboundLine{variantID: variantID, sku: canonicalSKU[variantID], quantity: merged[variantID]})
	}
	return lines, nil, "", nil
}

func (s *InboundService) createInboundOrder(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent, channelCode string, lines []Line) (Order, error) {
	input := CreateRequest{
		Reference:       inboundReference(event.ShopID, event.ChannelID, event.ExternalOrderID),
		ExternalID:      event.ExternalOrderID,
		ChannelCode:     channelCode,
		CustomerName:    event.CustomerName,
		CustomerPhone:   event.CustomerPhone,
		CustomerEmail:   event.CustomerEmail,
		RecipientName:   event.RecipientName,
		RecipientPhone:  event.RecipientPhone,
		DeliveryAddress: event.DeliveryAddress,
		DeliveryNote:    event.DeliveryNote,
		DeliveryMethod:  event.DeliveryMethod,
		Lines:           lines,
	}
	svc := NewService(s.pool)
	if s.events != nil {
		svc = svc.WithEvents(s.events)
	}
	return svc.sellWithIdentity(ctx, tx, q, input, pgxText(event.ShopID), pgxText(event.ChannelID), outbox.SourceOrders, "")
}

func persistExternalSnapshot(ctx context.Context, tx pgx.Tx, order Order, event CanonicalOrderEvent) error {
	fingerprintValue, err := fingerprint(event)
	if err != nil {
		return err
	}
	source := event.Source
	if source == "" {
		source = "webhook"
	}
	observation := "unknown"
	if event.MarketplaceTotal != nil {
		observation = "observed"
	} else if event.ItemsSubtotal != nil || event.DiscountTotal != nil || event.ShippingTotal != nil || event.TaxTotal != nil || event.ExtraCharges != nil {
		observation = "partial"
	}
	updated := event.EventTimestamp
	if event.ExternalUpdatedAt != nil {
		updated = *event.ExternalUpdatedAt
	}
	_, err = tx.Exec(ctx, `INSERT INTO order_external_snapshots
(order_id,external_order_number,external_created_at,external_updated_at,last_observed_at,source,external_revision,fingerprint,external_status,currency,core_currency,core_catalogue_total_minor,amount_observation,items_subtotal,discount_total,shipping_total,tax_total,extra_charges,marketplace_total,payment_status,payment_method,payment_provider,amount_paid,amount_due,payment_observed_at,payment_observation_source)
VALUES($1::uuid,NULLIF($2,''),$3,$4,clock_timestamp(),$5,NULLIF($6,''),$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,NULLIF($19,''),NULLIF($20,''),NULLIF($21,''),$22,$23,$24,$25)
ON CONFLICT(order_id) DO UPDATE SET
external_order_number=COALESCE(EXCLUDED.external_order_number,order_external_snapshots.external_order_number),
external_created_at=COALESCE(order_external_snapshots.external_created_at,EXCLUDED.external_created_at),
external_updated_at=GREATEST(order_external_snapshots.external_updated_at,EXCLUDED.external_updated_at),
last_observed_at=clock_timestamp(),source=EXCLUDED.source,external_revision=COALESCE(EXCLUDED.external_revision,order_external_snapshots.external_revision),
fingerprint=EXCLUDED.fingerprint,external_status=EXCLUDED.external_status,currency=EXCLUDED.currency,
amount_observation=CASE WHEN EXCLUDED.marketplace_total IS NOT NULL THEN 'observed' WHEN EXCLUDED.items_subtotal IS NOT NULL OR EXCLUDED.discount_total IS NOT NULL OR EXCLUDED.shipping_total IS NOT NULL OR EXCLUDED.tax_total IS NOT NULL OR EXCLUDED.extra_charges IS NOT NULL THEN 'partial' ELSE order_external_snapshots.amount_observation END,
items_subtotal=COALESCE(EXCLUDED.items_subtotal,order_external_snapshots.items_subtotal),discount_total=COALESCE(EXCLUDED.discount_total,order_external_snapshots.discount_total),shipping_total=COALESCE(EXCLUDED.shipping_total,order_external_snapshots.shipping_total),tax_total=COALESCE(EXCLUDED.tax_total,order_external_snapshots.tax_total),extra_charges=COALESCE(EXCLUDED.extra_charges,order_external_snapshots.extra_charges),marketplace_total=COALESCE(EXCLUDED.marketplace_total,order_external_snapshots.marketplace_total),
payment_status=COALESCE(EXCLUDED.payment_status,order_external_snapshots.payment_status),payment_method=COALESCE(EXCLUDED.payment_method,order_external_snapshots.payment_method),payment_provider=COALESCE(EXCLUDED.payment_provider,order_external_snapshots.payment_provider),amount_paid=COALESCE(EXCLUDED.amount_paid,order_external_snapshots.amount_paid),amount_due=COALESCE(EXCLUDED.amount_due,order_external_snapshots.amount_due),payment_observed_at=COALESCE(EXCLUDED.payment_observed_at,order_external_snapshots.payment_observed_at),payment_observation_source=COALESCE(EXCLUDED.payment_observation_source,order_external_snapshots.payment_observation_source)
WHERE order_external_snapshots.external_updated_at IS NULL OR EXCLUDED.external_updated_at>=order_external_snapshots.external_updated_at`, order.ID, event.ExternalOrderNumber, nullableTime(event.ExternalCreatedAt), updated.UTC(), source, event.ExternalRevision, fingerprintValue, event.ExternalStatus, event.Currency, order.Currency, order.SubtotalMinor, observation, event.ItemsSubtotal, event.DiscountTotal, event.ShippingTotal, event.TaxTotal, event.ExtraCharges, event.MarketplaceTotal, event.PaymentStatus, event.PaymentMethod, event.PaymentProvider, event.AmountPaid, event.AmountDue, nullableTime(event.PaymentObservedAt), source)
	if err != nil {
		return err
	}
	// Lazada placement is the seller's original order time, including delayed imports.
	if order.ChannelCode == "lazada" {
		if _, err := tx.Exec(ctx, `UPDATE orders o SET placed_at=x.external_created_at
			FROM order_external_snapshots x WHERE x.order_id=o.id AND o.id=$1::uuid
			AND x.external_created_at IS NOT NULL AND x.external_created_at<=o.updated_at
			AND o.placed_at IS DISTINCT FROM x.external_created_at`, order.ID); err != nil {
			return err
		}
	}
	for i, line := range event.Lines {
		lineID := line.ExternalLineID
		if lineID == "" {
			lineID = fmt.Sprintf("line-%03d", i+1)
		}
		sku := line.SKU
		if line.ExternalSKU != "" {
			sku = line.ExternalSKU
		}
		_, err = tx.Exec(ctx, `INSERT INTO order_external_lines(order_id,external_line_id,external_product_id,external_variant_id,sku,product_name,quantity,currency,original_unit_price,discount_total,final_line_total,tax_total,source,revision,observed_at,fingerprint)
VALUES($1::uuid,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7,$8,$9,$10,$11,$12,$13,NULLIF($14,''),clock_timestamp(),$15) ON CONFLICT(order_id,external_line_id,fingerprint) DO NOTHING`, order.ID, lineID, line.ExternalProductID, line.ExternalVariantID, sku, line.ProductName, line.Quantity, event.Currency, line.OriginalUnitPrice, line.DiscountTotal, line.FinalLineTotal, line.TaxTotal, source, event.ExternalRevision, fingerprintValue)
		if err != nil {
			return err
		}
	}
	if event.Shipping != nil {
		raw, err := json.Marshal(event.Shipping)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO order_shipping_observations(order_id,source,observed_at,details)
			VALUES($1::uuid,$2,$3,$4) ON CONFLICT(order_id) DO UPDATE SET
			source=excluded.source,observed_at=excluded.observed_at,details=excluded.details
			WHERE excluded.observed_at>=order_shipping_observations.observed_at`, order.ID, source, updated, raw); err != nil {
			return err
		}
	}
	if event.PaymentStatus != "" || event.AmountPaid != nil || event.AmountDue != nil {
		_, err = tx.Exec(ctx, `INSERT INTO order_payment_observations(order_id,source,external_status,payment_method,provider,currency,amount_paid,amount_due,observed_at,evidence_fingerprint)
VALUES($1::uuid,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),$6,$7,$8,COALESCE($9,clock_timestamp()),$10) ON CONFLICT(order_id,evidence_fingerprint) DO NOTHING`, order.ID, source, event.PaymentStatus, event.PaymentMethod, event.PaymentProvider, event.Currency, event.AmountPaid, event.AmountDue, nullableTime(event.PaymentObservedAt), fingerprintValue)
	}
	for _, refund := range event.Refunds {
		evidence, err := fingerprint(struct {
			ExternalRefundID string  `json:"external_refund_id"`
			Status           string  `json:"status"`
			Amount           *string `json:"amount,omitempty"`
			Currency         string  `json:"currency"`
		}{refund.ExternalRefundID, refund.Status, refund.Amount, refund.Currency})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO order_refund_observations(order_id,external_refund_id,status,amount,currency,source,observed_at,evidence_fingerprint)
VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(order_id,external_refund_id,evidence_fingerprint) DO NOTHING`, order.ID, refund.ExternalRefundID, refund.Status, refund.Amount, refund.Currency, source, refund.ObservedAt.UTC(), evidence)
		if err != nil {
			return err
		}
	}
	return err
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC()
}

// closeRefusedWooSale pairs a verified polling cancellation with the prior
// out-of-stock refusal under the same external-order lock. Nothing was ever
// reserved. Retain the original reason and payload for oversell reporting.
func closeRefusedWooSale(ctx context.Context, tx pgx.Tx, cancelID string) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE inbound_order_events sale
		SET status='processed',processed_at=clock_timestamp()
		FROM inbound_order_events c JOIN woocommerce_order_poll_receipts p
		  ON p.channel_id=c.channel_id AND p.external_order_id=c.external_order_id
		WHERE c.id=$1::uuid AND c.event_type='cancelled' AND c.external_status='cancelled'
		  AND c.internal_order_id IS NULL AND c.payload->>'source'='polling'
		  AND c.external_event_id ~ '^woo_[a-f0-9]{48}$'
		  AND p.ingestion_status='processing' AND p.external_status='cancelled'
		  AND p.last_modified_at=c.event_timestamp AND p.currency=c.currency AND p.core_order_id IS NULL
		  AND sale.shop_id=c.shop_id AND sale.channel_id=c.channel_id AND sale.external_order_id=c.external_order_id
		  AND sale.internal_order_id IS NULL AND sale.event_type='created' AND sale.status='quarantined'
		  AND sale.reason_code='insufficient_stock' AND sale.payload->>'source'='polling'
		  AND sale.external_event_id ~ '^woo_[a-f0-9]{48}$'
		  AND sale.event_timestamp<c.event_timestamp AND sale.currency=c.currency
		  AND sale.payload->>'external_created_at'=c.payload->>'external_created_at'
		  AND sale.payload->>'marketplace_total'=c.payload->>'marketplace_total'
		  AND jsonb_typeof(c.payload->'lines')='array' AND c.payload->'lines'<>'[]'::jsonb
		  AND sale.payload->'lines'=c.payload->'lines'
		  AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.channel_id=c.channel_id AND o.external_id=c.external_order_id)
		  AND NOT EXISTS (SELECT 1 FROM inbound_order_events other WHERE other.channel_id=c.channel_id
		    AND other.external_order_id=c.external_order_id AND other.id NOT IN (sale.id,c.id))`, cancelID)
	return tag.RowsAffected() == 1, err
}

func (s *InboundService) processInboundCancellation(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID string) (InboundResult, error) {
	row, err := q.GetInboundOrder(ctx, dbgen.GetInboundOrderParams{ShopID: event.ShopID, ChannelID: event.ChannelID, ExternalOrderID: event.ExternalOrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonCancellationBeforeCreation, "cancellation arrived before order creation", nil, nil)
	}
	if err != nil {
		return InboundResult{}, err
	}
	order, err := s.orderFromID(ctx, q, row.OID)
	if err != nil {
		return InboundResult{}, err
	}
	if order.ChannelCode == "tiki" {
		var latest pgtype.Timestamptz
		err := tx.QueryRow(ctx, `SELECT external_updated_at FROM order_external_snapshots WHERE order_id=$1::uuid`, order.ID).Scan(&latest)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return InboundResult{}, err
		}
		if latest.Valid && event.EventTimestamp.Before(latest.Time) {
			return s.updateInbound(ctx, q, eventRowID, InboundProcessed, "", "older Tiki cancellation retained without business mutation", nil, &order)
		}
		mapped, missing, reason, err := s.resolveInboundLines(ctx, tx, q, event)
		if err != nil {
			return InboundResult{}, err
		}
		if len(missing) > 0 {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonMappingMissing, reason, missing, nil)
		}
		if !s.inboundOrderMatches(ctx, q, order.ID, mapped) {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonExternalOrderConflict, "Tiki cancellation line set changed; review required", nil, nil)
		}
		// The shared cancellation guard requires durable remote cancellation evidence.
		// Store it in this same transaction before asking Core to release stock.
		if err := persistExternalSnapshot(ctx, tx, order, event); err != nil {
			return InboundResult{}, err
		}
	}
	current, err := q.GetOrderStatus(ctx, order.ID)
	if err != nil {
		return InboundResult{}, err
	}
	if current != "cancelled" {
		if _, ok := transitionFulfillment(current, "cancelled"); !ok {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonCancellationStateConflict, "order is beyond the cancellation boundary", nil, nil)
		}
	}
	order, err = s.cancelInboundOrder(ctx, tx, q, event, eventRowID, order.ID)
	if err != nil {
		return InboundResult{}, err
	}
	if err = persistExternalSnapshot(ctx, tx, order, event); err != nil {
		return InboundResult{}, err
	}
	return InboundResult{EventRecordID: eventRowID, EventID: event.EventID, Status: InboundProcessed, OrderID: order.ID}, nil
}

func (s *InboundService) cancelInboundOrder(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID, orderID string) (Order, error) {
	current, err := q.GetOrderStatus(ctx, orderID)
	if err != nil {
		return Order{}, err
	}
	if current == "cancelled" {
		order, err := s.orderFromID(ctx, q, orderID)
		if err != nil {
			return Order{}, err
		}
		_, err = s.updateInbound(ctx, q, eventRowID, InboundProcessed, reasonCancellationReplay, "already cancelled", nil, &order)
		return order, err
	}
	if _, ok := transitionFulfillment(current, "cancelled"); !ok {
		_, err := s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonCancellationStateConflict, "order is beyond the cancellation boundary", nil, nil)
		return Order{}, err
	}
	order, err := NewService(s.pool).transitionTx(ctx, tx, q, orderID, TransitionRequest{Status: "cancelled", Reason: event.Reason})
	if err != nil {
		return Order{}, err
	}
	_, err = s.updateInbound(ctx, q, eventRowID, InboundProcessed, "", "", nil, &order)
	return order, err
}

func (s *InboundService) updateInbound(ctx context.Context, q *dbgen.Queries, id, status, reasonCode, reason string, missing []string, order *Order) (InboundResult, error) {
	if missing == nil {
		missing = []string{}
	}
	missingJSON, err := json.Marshal(missing)
	if err != nil {
		return InboundResult{}, err
	}
	var internal pgtype.Text
	if order != nil {
		internal = pgxText(order.ID)
	}
	row, err := q.UpdateInboundEvent(ctx, dbgen.UpdateInboundEventParams{Status: status, InternalOrderID: internal, MissingListings: missingJSON, RejectionReason: nullableText(reason), ReasonCode: nullableText(reasonCode), ID: id})
	if err != nil {
		return InboundResult{}, err
	}
	return inboundResult(row.ID, row.ExternalEventID, row.Status, row.InternalOrderID, row.MissingListings, row.RejectionReason), nil
}

func inboundResult(recordID, eventID, status, orderID string, missingJSON []byte, reason pgtype.Text) InboundResult {
	result := InboundResult{EventRecordID: recordID, EventID: eventID, Status: status, OrderID: orderID}
	if len(missingJSON) > 0 {
		_ = json.Unmarshal(missingJSON, &result.MissingListings)
	}
	if reason.Valid {
		result.Reason = reason.String
	}
	return result
}

func inboundReference(shopID, channelID, external string) string {
	hash, _ := fingerprint(struct{ ShopID, ChannelID, External string }{shopID, channelID, external})
	return "IN-" + hash[:32]
}

func pgxText(value string) pgtype.Text { return pgtype.Text{String: value, Valid: value != ""} }

func (s *InboundService) orderFromID(ctx context.Context, q *dbgen.Queries, id string) (Order, error) {
	row, err := q.GetOrder(ctx, id)
	if err != nil {
		return Order{}, err
	}
	return decodeOrderRow(row)
}

func (s *InboundService) inboundOrderMatches(ctx context.Context, q *dbgen.Queries, orderID string, mapped []mappedInboundLine) bool {
	items, err := q.ListInboundOrderItems(ctx, orderID)
	if err != nil || len(items) != len(mapped) {
		return false
	}
	want := make(map[string]int64, len(mapped))
	for _, line := range mapped {
		want[line.variantID] = line.quantity
	}
	for _, item := range items {
		if want[item.VariantID] != int64(item.Quantity) {
			return false
		}
		delete(want, item.VariantID)
	}
	return len(want) == 0
}

func (s *InboundService) Reprocess(ctx context.Context, eventID string) (InboundResult, error) {
	if s == nil || s.pool == nil {
		return InboundResult{}, ErrUnavailable
	}
	if !validUUID(eventID) {
		return InboundResult{}, ErrValidation
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return InboundResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	q := dbgen.New(tx)
	// Read the identity without locking first. Every writer takes the identity advisory lock
	// before locking an inbound event row; this avoids the event-row -> advisory order that can
	// deadlock with a creation transaction holding the advisory lock while claiming deferred rows.
	identity, err := q.GetInboundEventByID(ctx, eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return InboundResult{}, ErrInboundNotFound
	}
	if err != nil {
		return InboundResult{}, err
	}
	if identity.Status == InboundProcessed {
		return inboundResult(identity.ID, identity.ExternalEventID, identity.Status, identity.InternalOrderID, identity.MissingListings, identity.RejectionReason), nil
	}
	if identity.Status == InboundConflict {
		return InboundResult{}, ErrInboundConflict
	}
	if identity.Status != InboundQuarantined && identity.Status != "received" {
		return inboundResult(identity.ID, identity.ExternalEventID, identity.Status, identity.InternalOrderID, identity.MissingListings, identity.RejectionReason), nil
	}
	if err := q.LockInboundOrderIdentity(ctx, dbgen.LockInboundOrderIdentityParams{
		ShopID: identity.ShopID, ChannelID: identity.ChannelID, ExternalOrderID: identity.ExternalOrderID,
	}); err != nil {
		return InboundResult{}, err
	}
	row, err := q.GetInboundEventByIDForUpdate(ctx, eventID)
	if err != nil {
		return InboundResult{}, err
	}
	if row.Status == InboundProcessed {
		return inboundResult(row.ID, row.ExternalEventID, row.Status, row.InternalOrderID, row.MissingListings, row.RejectionReason), nil
	}
	if row.Status == InboundConflict {
		return InboundResult{}, ErrInboundConflict
	}
	if row.Status != InboundQuarantined && row.Status != "received" {
		return inboundResult(row.ID, row.ExternalEventID, row.Status, row.InternalOrderID, row.MissingListings, row.RejectionReason), nil
	}
	var event CanonicalOrderEvent
	if err := json.Unmarshal(row.Payload, &event); err != nil {
		return InboundResult{}, ErrInboundConflict
	}
	result, err := s.processInboundTx(ctx, tx, q, event, row.ID)
	if err != nil {
		return InboundResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return InboundResult{}, err
	}
	return result, nil
}

// InboundHandler is intentionally usable only when the caller wires the simulator route in a
// non-production deployment. It still applies the normal HTTP size limit and adapter boundary.
type InboundHandler struct {
	Service InboundCommands
	Timeout time.Duration
}

func (h InboundHandler) ReceiveSimulator(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		http.Error(w, "inbound orders unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.ContentLength > maxInboundPayload {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxInboundPayload)
	decoder := json.NewDecoder(r.Body)
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		http.Error(w, "invalid event payload", http.StatusBadRequest)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		http.Error(w, "invalid event payload", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Receive(ctx, SimulatorAdapter{}, raw)
	if errors.Is(err, ErrInboundConflict) {
		http.Error(w, "event payload conflicts with stored event", http.StatusConflict)
		return
	}
	if errors.Is(err, ErrInboundSourceNotFound) {
		http.Error(w, "inbound source not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, ErrValidation) {
		http.Error(w, "invalid inbound event", http.StatusBadRequest)
		return
	}
	if err != nil {
		logInboundFailure(ctx, err)
		http.Error(w, "inbound event unavailable", http.StatusServiceUnavailable)
		return
	}
	status := http.StatusAccepted
	if result.Status == InboundProcessed {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}

func (h InboundHandler) Reprocess(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		http.Error(w, "inbound orders unavailable", http.StatusServiceUnavailable)
		return
	}
	eventID := strings.TrimSpace(chi.URLParam(r, "eventId"))
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := h.Service.Reprocess(ctx, eventID)
	if errors.Is(err, ErrInboundNotFound) {
		http.Error(w, "inbound event not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, ErrInboundConflict) {
		http.Error(w, "event conflict", http.StatusConflict)
		return
	}
	if errors.Is(err, ErrValidation) {
		http.Error(w, "invalid event id", http.StatusBadRequest)
		return
	}
	if err != nil {
		logInboundFailure(ctx, err)
		http.Error(w, "inbound event unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if result.Status == InboundQuarantined {
		w.WriteHeader(http.StatusAccepted)
	}
	_ = json.NewEncoder(w).Encode(result)
}

func (h InboundHandler) timeout() time.Duration {
	if h.Timeout > 0 {
		return h.Timeout
	}
	return 3 * time.Second
}

func logInboundFailure(ctx context.Context, err error) {
	// Log the failure class without channel payloads, query details or customer data.
	var pgErr *pgconn.PgError
	class := fmt.Sprintf("%T", err)
	if errors.As(err, &pgErr) {
		class = pgErr.Code
	} else if errors.Is(err, context.DeadlineExceeded) {
		class = "deadline_exceeded"
	}
	slog.WarnContext(ctx, "inbound event unavailable", "cause", class)
}
