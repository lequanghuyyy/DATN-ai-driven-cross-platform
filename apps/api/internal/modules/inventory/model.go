// Package inventory owns inventory rules. Only reading is exposed in this milestone.
package inventory

import (
	"errors"
	"regexp"
	"time"
)

var (
	ErrInvalidSKU   = errors.New("invalid canonical SKU")
	ErrNotFound     = errors.New("SKU not found")
	ErrInactiveSKU  = errors.New("inventory adjustment requires an active SKU")
	ErrInconsistent = errors.New("inventory integrity error")
)
var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)

// Do not infer variant attributes from the business identifier or silently rename it.
func ValidateSKU(sku string) error {
	if !skuPattern.MatchString(sku) {
		return ErrInvalidSKU
	}
	return nil
}

type Balance struct {
	OnHand       int64 `json:"on_hand"`
	Reserved     int64 `json:"reserved"`
	SafetyBuffer int64 `json:"safety_buffer"`
}

func (b Balance) AvailableToSell() (int64, error) {
	// Subtract rather than add so adversarial large inputs cannot overflow.
	if b.OnHand < 0 || b.Reserved < 0 || b.SafetyBuffer < 0 || b.Reserved > b.OnHand || b.SafetyBuffer > b.OnHand-b.Reserved {
		return 0, ErrInconsistent
	}
	return b.OnHand - b.Reserved - b.SafetyBuffer, nil
}

type Snapshot struct {
	VariantID      string     `json:"variant_id"`
	ProductID      string     `json:"product_id"`
	SKU            string     `json:"sku"`
	ProductName    string     `json:"product_name,omitempty"`
	Category       string     `json:"category,omitempty"`
	ProductStatus  string     `json:"product_status,omitempty"`
	IsActive       bool       `json:"is_active"`
	PrimaryMediaID string     `json:"primary_media_id,omitempty"`
	Color          string     `json:"color"`
	Size           string     `json:"size"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
	Balance
	AvailableToSell int64  `json:"available_to_sell"`
	Version         int64  `json:"version"`
	POSMode         string `json:"pos_mode"`
	DesiredPOSMode  string `json:"desired_pos_mode"`
	DesiredPOSQuota int64  `json:"desired_pos_quota"`
	ActivePOSQuota  int64  `json:"active_pos_quota"`
	POSRemaining    int64  `json:"pos_remaining"`
	POSRevision     int64  `json:"pos_revision"`
	POSTransition   string `json:"pos_transition_state"`
	OnlineBudget    int64  `json:"online_budget"`
	POSSellable     int64  `json:"pos_sellable"`
	// StockMode is how the online listings show this SKU's stock: "split" (each holds its own part, the default) or
	// "shared" (each shows the whole online budget). Empty on answers that do not read it.
	StockMode string `json:"stock_mode,omitempty"`
}
