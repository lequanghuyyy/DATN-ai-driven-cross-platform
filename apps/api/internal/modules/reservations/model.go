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
	ErrInsufficientStock   = errors.New("insufficient stock")
	ErrStateConflict       = errors.New("reservation state conflict")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different input")
	ErrExpired             = errors.New("reservation expired")
	ErrUnavailable         = errors.New("reservation storage unavailable")
)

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
