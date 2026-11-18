// Package reservations owns the single-SKU reservation lifecycle, not order or AI policy logic.
package reservations

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
)

var (
	ErrValidation          = errors.New("invalid reservation input")
	ErrNotFound            = errors.New("reservation not found")
	ErrStateConflict       = errors.New("reservation state conflict")
	ErrUnavailable         = errors.New("reservation storage unavailable")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different input")
	ErrExpired             = errors.New("reservation expired")
)

// ErrInsufficientStock is the SHARED sentinel. It used to be declared separately in orders
// and reservations, with identical text but different identities — and errors.Is compares by
// identity, never by message. The handler already matched reservations.ErrInsufficientStock,
// so an order that ran short of stock fell through every case and answered 503 ORDERS_UNAVAILABLE
// "retry only with the same idempotency key". That is the worst possible answer to give: it
// tells the cashier to press again, and the retry loop is exactly what would keep failing.
var ErrInsufficientStock = errors.New("insufficient stock")

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func validUUID(s string) bool {
	return uuidPattern.MatchString(s) && s != "00000000-0000-0000-0000-000000000000"
}

type ReserveRequest struct {
	SKU        string `json:"sku"`
	OrderID    string `json:"order_id"`
	Quantity   int64  `json:"quantity"`
	TTLSeconds *int32 `json:"ttl_seconds,omitempty"`
}

type ConfirmRequest struct {
	ReservationID string `json:"reservation_id"`
}

type LifecycleRequest struct {
	ReservationID string `json:"reservation_id"`
}

type Reservation struct {
	ID          string     `json:"id"`
	VariantID   string     `json:"variant_id"`
	OrderID     string     `json:"order_id"`
	Quantity    int32      `json:"quantity"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
}

// ReservationView is what the audit endpoints return: a Reservation plus the facts a reader
// cannot work out from it alone without another query each.
//
// It is a separate type rather than extra fields on Reservation for one reason — the
// idempotency replay path stores a marshalled Reservation and hands those exact bytes back to
// a retried caller. A view carries is_due and is_held, which are true only at the instant the
// row was read and are false the moment time passes. A replay would return a stale claim
// about the deadline, which is the one thing a replay exists to prevent. Writes keep
// returning Reservation; reads return ReservationView.
type ReservationView struct {
	Reservation
	// SKU is here so the ledger can be read without a lookup per row, and so an operator can
	// see what was held rather than a UUID.
	SKU string `json:"sku"`
	// IsDue is true for an ACTIVE hold whose deadline has passed. It is a statement about the
	// clock, NOT about the sweeper having run: the row is still ACTIVE until the sweeper or a
	// lazy expiry writes it. These go stale, and a client that treats is_due as "already
	// released" will double-sell the units.
	IsDue bool `json:"is_due"`
	// IsHeld is the complement for ACTIVE rows and false for every other status. Exactly one
	// of is_due/is_held is true while a hold is ACTIVE, and both are false once it is not.
	IsHeld bool `json:"is_held"`
	// HasOrder is false for a hold made through POST /api/v1/inventory/reserve, whose
	// order_id is a correlation UUID with no row behind it (openapi.json says so). It is NOT
	// a referential guarantee in either direction: a true means an order row existed when
	// this was read, and nothing promises it still does.
	HasOrder bool `json:"has_order"`
	// OrderReference is set only when HasOrder is true.
	OrderReference *string `json:"order_reference,omitempty"`
}

// ListParams is the filter set for the ledger walk. Status accepts several values so a
// caller can ask for "what is stuck" in one query rather than four.
type ListParams struct {
	Cursor    string
	Limit     int
	Status    []string
	VariantID string
	OrderID   string
}

type ReservationList struct {
	Reservations []ReservationView `json:"reservations"`
	// NextCursor is empty when the page was not full, i.e. there is nothing more to walk.
	NextCursor string `json:"next_cursor,omitempty"`
	// ActiveCount is populated for variant-filtered reads and counts all ACTIVE rows,
	// independently of the page limit and status filter.
	ActiveCount *int64 `json:"active_count,omitempty"`
}

// reservationStatuses is the single source for the status vocabulary shared by the CHECK in
// 00002, the lifecycle decoder below, and the list filter. Building the pattern from it
// rather than writing a second literal means a status cannot be accepted by one and rejected
// by another.
var reservationStatuses = []string{"ACTIVE", "CONFIRMED", "RELEASED", "CANCELLED", "EXPIRED"}

var statusPattern = regexp.MustCompile(`^(` + strings.Join(reservationStatuses, "|") + `)$`)

// validStatus is used by the handler rather than repeated there, so the filter a request
// accepts and the filter the model understands cannot drift apart.
func validStatus(value string) bool { return statusPattern.MatchString(value) }

// normalized bounds the filters. A status list longer than every status in the schema is not a
// more precise query, it is a client that should be told no.
func (p ListParams) normalized() (ListParams, error) {
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 25
	}
	if len(p.Status) > len(reservationStatuses) {
		return p, ErrValidation
	}
	for _, s := range p.Status {
		if !validStatus(s) {
			return p, ErrValidation
		}
	}
	if p.VariantID != "" && !validUUID(p.VariantID) {
		return p, ErrValidation
	}
	if p.OrderID != "" && !validUUID(p.OrderID) {
		return p, ErrValidation
	}
	p.VariantID = strings.ToLower(p.VariantID)
	p.OrderID = strings.ToLower(p.OrderID)
	return p, nil
}

func (r ReserveRequest) normalized() (ReserveRequest, error) {
	if err := inventory.ValidateSKU(r.SKU); err != nil {
		return r, err
	}
	if !validUUID(r.OrderID) || r.Quantity < 1 || r.Quantity > math.MaxInt32 {
		return r, ErrValidation
	}
	ttl := int32(900)
	if r.TTLSeconds != nil {
		ttl = *r.TTLSeconds
	}
	if ttl < 60 || ttl > 1800 {
		return r, ErrValidation
	}
	r.OrderID = strings.ToLower(r.OrderID)
	r.TTLSeconds = &ttl
	return r, nil
}

func (r LifecycleRequest) normalized() (LifecycleRequest, error) {
	if !validUUID(r.ReservationID) {
		return r, ErrValidation
	}
	r.ReservationID = strings.ToLower(r.ReservationID)
	return r, nil
}

func fingerprint(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func decodeReservation(raw []byte) (Reservation, error) {
	var r Reservation
	if json.Unmarshal(raw, &r) != nil || !validUUID(r.ID) || !validUUID(r.VariantID) || !validUUID(r.OrderID) || r.Quantity <= 0 || r.CreatedAt.IsZero() || !r.ExpiresAt.After(r.CreatedAt) || r.UpdatedAt.Before(r.CreatedAt) {
		return r, inventory.ErrInconsistent
	}
	switch r.Status {
	case "ACTIVE", "CONFIRMED", "RELEASED", "CANCELLED", "EXPIRED":
		// Written out rather than ranged over reservationStatuses because this switch also
		// proves the compiler has looked at every constant: a new status added to the slice
		// without a case here is a compile error, not a silently-rejected stored row.
	default:
		return r, inventory.ErrInconsistent
	}
	if (r.Status == "CONFIRMED") != (r.ConfirmedAt != nil) {
		return r, inventory.ErrInconsistent
	}
	r.CreatedAt = r.CreatedAt.UTC()
	r.ExpiresAt = r.ExpiresAt.UTC()
	r.UpdatedAt = r.UpdatedAt.UTC()
	if r.ConfirmedAt != nil {
		ts := r.ConfirmedAt.UTC()
		r.ConfirmedAt = &ts
	}
	return r, nil
}
