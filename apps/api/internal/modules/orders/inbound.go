package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

const (
	InboundCreated                   = "created"
	InboundCancelled                 = "cancelled"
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
)

// eBay Fulfillment order IDs can contain "!" (for example legacy listing/order segments).
// Keep the allowlist narrow while accepting that documented external identifier character.
var inboundIdentifier = regexp.MustCompile(`^[A-Za-z0-9._:/!-]{1,128}$`)

// CanonicalOrderEvent is independent of any marketplace payload. External identifiers stay
// external until ResolveInboundListing returns the canonical variant and SKU.
type CanonicalOrderEvent struct {
	ShopID          string               `json:"shop_id"`
	ChannelID       string               `json:"channel_id"`
	ExternalOrderID string               `json:"external_order_id"`
	EventID         string               `json:"event_id"`
	EventType       string               `json:"event_type"`
	ExternalStatus  string               `json:"external_status"`
	Source          string               `json:"source,omitempty"`
	EventTimestamp  time.Time            `json:"event_timestamp"`
	Currency        string               `json:"currency"`
	CustomerName    string               `json:"customer_name,omitempty"`
	CustomerPhone   string               `json:"customer_phone,omitempty"`
	Reason          string               `json:"reason,omitempty"`
	Lines           []CanonicalOrderLine `json:"lines,omitempty"`
}

type CanonicalOrderLine struct {
	ExternalListingID string `json:"external_listing_id,omitempty"`
	ExternalVariantID string `json:"external_variant_id,omitempty"`
	Quantity          int64  `json:"quantity"`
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

type InboundService struct {
	pool *pgxpool.Pool
}

func NewInboundService(pool *pgxpool.Pool) *InboundService { return &InboundService{pool: pool} }

func validateInboundEvent(event CanonicalOrderEvent) error {
	if !validUUID(event.ShopID) || !validUUID(event.ChannelID) ||
		!inboundIdentifier.MatchString(event.ExternalOrderID) ||
		!inboundIdentifier.MatchString(event.EventID) ||
		event.EventType != InboundCreated && event.EventType != InboundCancelled ||
		event.ExternalStatus == "" || len(event.ExternalStatus) > 64 ||
		!inboundCurrency.MatchString(event.Currency) || event.Currency != strings.ToUpper(event.Currency) || event.EventTimestamp.IsZero() ||
		event.EventTimestamp.After(time.Now().Add(24*time.Hour)) {
		return ErrValidation
	}
	if event.Source != "" && event.Source != "webhook" && event.Source != "polling" && event.Source != "simulator" {
		return ErrValidation
	}
	if len(event.CustomerName) > 200 || len(event.CustomerPhone) > 64 || len(event.Reason) > maxReasonLength {
		return ErrValidation
	}
	if event.EventType == InboundCreated && len(event.Lines) == 0 {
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

var inboundCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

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
	payload, err := json.Marshal(event)
	if err != nil {
		return InboundResult{}, err
	}
	fingerprintValue, err := fingerprint(event)
	if err != nil {
		return InboundResult{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return InboundResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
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
	result, err := s.processInboundTx(ctx, q, event, eventRowID)
	if err != nil {
		return InboundResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return InboundResult{}, err
	}
	return result, nil
}

func (s *InboundService) processInboundTx(ctx context.Context, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID string) (InboundResult, error) {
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

	if event.EventType == InboundCancelled {
		return s.processInboundCancellation(ctx, q, event, eventRowID)
	}

	mapped, missing, reason, err := s.resolveInboundLines(ctx, q, event)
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
		lines := make([]Line, 0, len(mapped))
		for _, line := range mapped {
			lines = append(lines, Line{SKU: line.sku, Quantity: line.quantity})
		}
		order, err = s.createInboundOrder(ctx, q, event, channel.Code, lines)
		if err != nil {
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
		order, err = s.cancelInboundOrder(ctx, q, cancel, pendingRow.ID, order.ID)
		if err != nil {
			return InboundResult{}, err
		}
	}
	result.OrderID = order.ID
	return result, nil
}

type mappedInboundLine struct {
	variantID string
	sku       string
	quantity  int64
}

func (s *InboundService) resolveInboundLines(ctx context.Context, q *dbgen.Queries, event CanonicalOrderEvent) ([]mappedInboundLine, []string, string, error) {
	merged := map[string]int64{}
	canonicalSKU := map[string]string{}
	order := []string{}
	missing := []string{}
	for _, line := range event.Lines {
		row, err := q.ResolveInboundListing(ctx, dbgen.ResolveInboundListingParams{
			ShopID: event.ShopID, ChannelID: event.ChannelID,
			ExternalListingID: nullableText(line.ExternalListingID),
			ExternalVariantID: nullableText(line.ExternalVariantID),
		})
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
		if !row.Listed || !row.IsActive || row.ProductStatus != "active" || !row.PriceMinor.Valid {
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

func (s *InboundService) createInboundOrder(ctx context.Context, q *dbgen.Queries, event CanonicalOrderEvent, channelCode string, lines []Line) (Order, error) {
	input := CreateRequest{Reference: inboundReference(event.ShopID, event.ChannelID, event.ExternalOrderID), ExternalID: event.ExternalOrderID, ChannelCode: channelCode,
		CustomerName: event.CustomerName, CustomerPhone: event.CustomerPhone, Lines: lines}
	return NewService(s.pool).sellWithIdentity(ctx, q, input, pgxText(event.ShopID), pgxText(event.ChannelID), outbox.SourceOrders)
}

func (s *InboundService) processInboundCancellation(ctx context.Context, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID string) (InboundResult, error) {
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
	current, err := q.GetOrderStatus(ctx, order.ID)
	if err != nil {
		return InboundResult{}, err
	}
	if current != "cancelled" {
		if _, ok := transitionFulfillment(current, "cancelled"); !ok {
			return s.updateInbound(ctx, q, eventRowID, InboundQuarantined, reasonCancellationStateConflict, "order is beyond the cancellation boundary", nil, nil)
		}
	}
	order, err = s.cancelInboundOrder(ctx, q, event, eventRowID, order.ID)
	if err != nil {
		return InboundResult{}, err
	}
	return InboundResult{EventRecordID: eventRowID, EventID: event.EventID, Status: InboundProcessed, OrderID: order.ID}, nil
}

func (s *InboundService) cancelInboundOrder(ctx context.Context, q *dbgen.Queries, event CanonicalOrderEvent, eventRowID, orderID string) (Order, error) {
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
	order, err := NewService(s.pool).transitionTx(ctx, q, orderID, TransitionRequest{Status: "cancelled", Reason: event.Reason})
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
	result, err := s.processInboundTx(ctx, q, event, row.ID)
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
