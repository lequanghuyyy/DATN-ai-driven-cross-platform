package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"
)

var ErrOrderIdentity = errors.New("external order account or identity changed")

// No buyer contact, credential or raw marketplace body is accepted by this inbox.
// Missing native item status remains missing; a header is never copied into it.
type OrderLineEvidence struct {
	SourceMetadata      map[string]string `json:"source_metadata,omitempty"`
	ID                  string            `json:"external_line_id"`
	ProductID           string            `json:"external_product_id,omitempty"`
	VariantID           string            `json:"external_variant_id,omitempty"`
	ListingID           string            `json:"external_listing_id,omitempty"`
	SKU                 string            `json:"external_sku,omitempty"`
	Status              string            `json:"external_status,omitempty"`
	Revision            string            `json:"revision,omitempty"`
	Quantity            int64             `json:"quantity"`
	CurrentQuantity     *int64            `json:"current_quantity,omitempty"`
	UnfulfilledQuantity *int64            `json:"unfulfilled_quantity,omitempty"`
	Fulfilled           *int64            `json:"fulfilled_quantity,omitempty"`
	Cancelled           *int64            `json:"cancelled_quantity,omitempty"`
	UnitPrice           *string           `json:"unit_price,omitempty"`
	LineTotal           *string           `json:"line_total,omitempty"`
	DiscountTotal       *string           `json:"discount_total,omitempty"`
	TaxTotal            *string           `json:"tax_total,omitempty"`
}
type OrderRefundEvidence struct {
	ID         string    `json:"external_refund_id"`
	Status     string    `json:"status"`
	Currency   string    `json:"currency"`
	Amount     *string   `json:"amount,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
}
type OrderEvidence struct {
	SalesOrigin       string                `json:"sales_origin,omitempty"`
	SourceMetadata    map[string]string     `json:"source_metadata,omitempty"`
	Test              *bool                 `json:"test,omitempty"`
	Redaction         string                `json:"redaction,omitempty"`
	ExternalOrderID   string                `json:"external_order_id"`
	Revision          string                `json:"revision"`
	SourceAt          time.Time             `json:"source_at"`
	State             string                `json:"order_state"`
	Status            string                `json:"external_status"`
	Currency          string                `json:"currency"`
	Total             *string               `json:"total,omitempty"`
	EventType         string                `json:"event_type,omitempty"`
	LifecycleTarget   string                `json:"lifecycle_target,omitempty"`
	PaymentStatus     string                `json:"payment_status,omitempty"`
	Amounts           map[string]*string    `json:"amounts,omitempty"`
	OrderNumber       string                `json:"external_order_number,omitempty"`
	CreatedAt         *time.Time            `json:"external_created_at,omitempty"`
	Refunds           []OrderRefundEvidence `json:"refunds,omitempty"`
	LinesComplete     bool                  `json:"lines_complete"`
	ExpectedLineCount int                   `json:"expected_line_count"`
	Lines             []OrderLineEvidence   `json:"lines"`
}
type OrderDelivery struct {
	ShopID, ChannelID, Environment, AccountKey string
	Generation                                 int64
	Source, DeliveryKey                        string
	Order                                      OrderEvidence
}
type OrderReceipt struct {
	RegistryID, ObservationID, DeliveryID string
	Sequence                              int64
	Disposition, Reason, CoreOrderID      string
	Duplicate, Stale                      bool
}
type OrderCapture struct {
	ID, SessionID, ScopeID, AccountID, Cursor             string
	Revision, LowSequence                                 int64
	HighSequence                                          *int64
	EnabledAt, OverlapFrom                                time.Time
	CaughtUpTo                                            *time.Time
	PagesComplete, LatestRefetched                        bool
	Reason                                                string
	Cycle, CycleLowSequence, TargetSequence, ReadSequence int64
	ReadStartedAt                                         time.Time
	// Task 09 never enables business takeover, even with complete observations.
	TakeoverEligible bool
}
type OrderCatchupPage struct {
	ExpectedRevision        int64
	InputCursor, NextCursor string
	Deliveries              []OrderDelivery
	Done                    bool
	// ObservedAt is a DB-clock local read completion, not native source coverage.
	ObservedAt time.Time
	nativePage *OrderReadPage
}

func normalizeOrder(d OrderDelivery) (OrderDelivery, error) {
	if !validActorShop(d.ShopID, d.ChannelID) || d.Generation < 1 || d.AccountKey == "" || len(d.AccountKey) > 1024 || d.Environment == "" || !sessionKey.MatchString(d.DeliveryKey) {
		return d, ErrSessionInvalid
	}
	if d.Source != "backfill" && d.Source != "webhook" && d.Source != "polling" && d.Source != "queue" {
		return d, ErrSessionInvalid
	}
	o := &d.Order
	// Absent and explicit unknown have identical legacy fingerprint semantics.
	if o.SalesOrigin == "unknown" {
		o.SalesOrigin = ""
	}
	switch o.SalesOrigin {
	case "", "natural", "self_purchase", "simulated", "hm_seed", "unknown":
	default:
		return d, ErrSessionInvalid
	}
	if !validOrderSourceMetadata(o.SourceMetadata) {
		return d, ErrSessionInvalid
	}
	if o.Redaction != "" && o.Redaction != "PII_NOT_REQUESTED" {
		return d, ErrSessionInvalid
	}
	if !externalOrderID(o.ExternalOrderID) || len(o.Revision) > 128 || o.SourceAt.IsZero() || o.SourceAt.Year() < 2000 || o.SourceAt.After(time.Now().Add(5*time.Minute)) || o.Currency != "VND" || len(o.Status) > 64 || (o.State != "open" && o.State != "closed" && o.State != "unknown") || len(o.Lines) > 200 || o.ExpectedLineCount < 0 || o.ExpectedLineCount > 200 {
		return d, ErrSessionInvalid
	}
	o.SourceAt = o.SourceAt.UTC().Truncate(time.Microsecond)
	o.Lines = append([]OrderLineEvidence(nil), o.Lines...)
	for _, l := range o.Lines {
		if !validLazadaLineMetadata(l.SourceMetadata) {
			return d, ErrSessionInvalid
		}
		if l.CurrentQuantity != nil && (*l.CurrentQuantity < 0 || *l.CurrentQuantity > l.Quantity) || l.UnfulfilledQuantity != nil && (*l.UnfulfilledQuantity < 0 || *l.UnfulfilledQuantity > l.Quantity) {
			return d, ErrSessionInvalid
		}
		if l.ID != "" && !externalOrderID(l.ID) || len(l.Revision) > 128 || len(l.Status) > 64 || len(l.ProductID) > 128 || len(l.VariantID) > 128 || len(l.ListingID) > 128 || len(l.SKU) > 128 || l.Quantity < 1 || l.Quantity > 2147483647 {
			return d, ErrSessionInvalid
		}
		if l.Fulfilled != nil && (*l.Fulfilled < 0 || *l.Fulfilled > l.Quantity) || l.Cancelled != nil && (*l.Cancelled < 0 || *l.Cancelled > l.Quantity) || l.Fulfilled != nil && l.Cancelled != nil && *l.Cancelled > l.Quantity-*l.Fulfilled {
			return d, ErrSessionInvalid
		}
		for _, amount := range []*string{l.UnitPrice, l.LineTotal, l.DiscountTotal, l.TaxTotal} {
			if amount != nil && !orderAmount(*amount) {
				return d, ErrSessionInvalid
			}
		}
	}
	if o.Total != nil && !orderAmount(*o.Total) {
		return d, ErrSessionInvalid
	}
	if len(o.EventType) > 32 || len(o.LifecycleTarget) > 32 || len(o.PaymentStatus) > 32 || len(o.Amounts) > 9 {
		return d, ErrSessionInvalid
	}
	for key, v := range o.Amounts {
		if key != "subtotal" && key != "discount" && key != "shipping" && key != "tax" && key != "extra" && key != "paid" && key != "due" && key != "refund" {
			return d, ErrSessionInvalid
		}
		if v != nil && !orderAmount(*v) {
			return d, ErrSessionInvalid
		}
	}
	if len(o.OrderNumber) > 128 || len(o.Refunds) > 200 {
		return d, ErrSessionInvalid
	}
	if o.CreatedAt != nil {
		v := o.CreatedAt.UTC().Truncate(time.Microsecond)
		if v.Year() < 2000 || v.After(time.Now().Add(5*time.Minute)) {
			return d, ErrSessionInvalid
		}
		o.CreatedAt = &v
	}
	o.Refunds = append([]OrderRefundEvidence(nil), o.Refunds...)
	for i, r := range o.Refunds {
		if !externalOrderID(r.ID) || len(r.Status) > 32 || r.Currency != "VND" || r.ObservedAt.IsZero() || r.Amount != nil && !orderAmount(*r.Amount) {
			return d, ErrSessionInvalid
		}
		o.Refunds[i].ObservedAt = r.ObservedAt.UTC().Truncate(time.Microsecond)
	}
	sort.SliceStable(o.Refunds, func(i, j int) bool { return o.Refunds[i].ID < o.Refunds[j].ID })
	sort.SliceStable(o.Lines, func(i, j int) bool { return o.Lines[i].ID < o.Lines[j].ID })
	if o.LinesComplete && (o.ExpectedLineCount != len(o.Lines) || len(o.Lines) == 0) {
		o.LinesComplete = false
	}
	return d, nil
}
func externalOrderID(v string) bool {
	if len(v) < 1 || len(v) > 128 || strings.TrimSpace(v) != v {
		return false
	}
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:/!-", r)) {
			return false
		}
	}
	return true
}
func orderAmount(s string) bool {
	if len(s) > 21 || s == "" {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 || len(parts[0]) > 16 || len(parts[0]) == 0 || len(parts[0]) > 1 && parts[0][0] == '0' {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return len(parts) == 1 || len(parts[1]) <= 4
}

// Opaque revisions are not ordered lexically. Equal source time with differing
// opaque content requires a fresh authoritative read instead of receipt-time wins.
func compareOrder(a, b OrderEvidence) int {
	if a.SourceAt.Before(b.SourceAt) {
		return -1
	}
	if a.SourceAt.After(b.SourceAt) {
		return 1
	}
	x, y := new(big.Int), new(big.Int)
	_, okX := x.SetString(a.Revision, 10)
	_, okY := y.SetString(b.Revision, 10)
	if okX && okY && x.Sign() >= 0 && y.Sign() >= 0 {
		return x.Cmp(y)
	}
	return 0
}

func lineRevisionConflict(next, previous OrderEvidence) bool {
	prior := map[string]OrderLineEvidence{}
	for _, l := range previous.Lines {
		if l.ID != "" {
			prior[l.ID] = l
		}
	}
	for _, l := range next.Lines {
		old, ok := prior[l.ID]
		if !ok || l.ID == "" {
			continue
		}
		if old.ProductID != "" && l.ProductID != "" && old.ProductID != l.ProductID || old.VariantID != "" && l.VariantID != "" && old.VariantID != l.VariantID {
			return true
		}
		x, y := new(big.Int), new(big.Int)
		_, a := x.SetString(l.Revision, 10)
		_, b := y.SetString(old.Revision, 10)
		if a && b && x.Sign() >= 0 && y.Sign() >= 0 && x.Cmp(y) < 0 {
			return true
		}
	}
	return false
}
func orderPayload(o OrderEvidence) []byte { b, _ := json.Marshal(o); return b }

// Deliver acknowledges only after the transaction (including inbox evidence) is
// committed. A failed or lost ACK can be retried with the same delivery key.
func (s *OrderIntake) Deliver(ctx context.Context, d OrderDelivery, ack func(OrderReceipt) error) (OrderReceipt, error) {
	r, e := s.Receive(ctx, d)
	if e != nil {
		return r, e
	}
	if ack != nil {
		e = ack(r)
	}
	return r, e
}
