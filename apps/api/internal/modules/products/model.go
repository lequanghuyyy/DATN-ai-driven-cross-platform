// Package products serves the catalogue and handles its catalog-field commands.
package products

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var (
	ErrValidation          = errors.New("invalid product query")
	ErrNotFound            = errors.New("product not found")
	ErrInconsistent        = errors.New("product integrity error")
	ErrStaleProductVersion = errors.New("product was updated since it was read")
	ErrActorRequired       = errors.New("an authenticated actor is required for a catalog change")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// The nil UUID is a valid UUID to the pattern and useless as a product id: it is what a
// cursor sentinel is made of, and a caller who sends it is asking for a product that cannot
// exist. products.Reader.Get rejected only on shape, so this package distinguishes the two
// only where a sentinel is actually in play — the write path, where the id becomes a UUID
// written into a log row. Refusing it there costs nothing and keeps the ledger honest.
func validUUID(s string) bool {
	return uuidPattern.MatchString(s) && s != "00000000-0000-0000-0000-000000000000"
}

// ProductStatus mirrors the CHECK on products.status.
const (
	StatusPaused     = "paused"
	StatusActive     = "active"
	StatusDraft      = "draft"
	StatusArchived   = "archived"
	StatusOutOfStock = "out_of_stock"
)

// Totals are summed in SQL. A client must never re-derive available-to-sell from the
// variant rows it happens to have received — a partial page would give a wrong answer.
type Totals struct {
	VariantCount    int64 `json:"variant_count"`
	OnHand          int64 `json:"on_hand"`
	Reserved        int64 `json:"reserved"`
	SafetyBuffer    int64 `json:"safety_buffer"`
	AvailableToSell int64 `json:"available_to_sell"`
}

type Product struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Category       string   `json:"category"`
	Brand          string   `json:"brand,omitempty"`
	Description    string   `json:"description,omitempty"`
	MasterSKU      string   `json:"master_sku,omitempty"`
	PrimaryMediaID string   `json:"primary_media_id,omitempty"`
	ChannelCodes   []string `json:"channel_codes,omitempty"`
	Currency       string   `json:"currency"`
	Status         string   `json:"status"`
	ProductCatalogFields
	Totals
}

// ProductCatalogFields stores optional marketplace data with explicit canonical units:
// weight in grams and dimensions in millimeters.
type ProductCatalogFields struct {
	ShortDescription string            `json:"short_description,omitempty"`
	Attributes       map[string]string `json:"attributes,omitempty"`
	WeightGrams      *int64            `json:"weight_grams,omitempty"`
	LengthMM         *int64            `json:"length_mm,omitempty"`
	WidthMM          *int64            `json:"width_mm,omitempty"`
	HeightMM         *int64            `json:"height_mm,omitempty"`
	Condition        string            `json:"condition,omitempty"`
}

type Variant struct {
	POSRevision             int64           `json:"pos_revision"`
	POSRemaining            int64           `json:"pos_remaining"`
	CanReserveBeforePublish bool            `json:"can_reserve_before_publish"`
	ExcludedChannels        []string        `json:"excluded_channels"`
	DefaultShared           bool            `json:"default_shared"`
	PublicationShared       bool            `json:"publication_shared"`
	AvailableOnline         int64           `json:"available_online"`
	ID                      string          `json:"id"`
	SKU                     string          `json:"sku"`
	Color                   string          `json:"color,omitempty"`
	ColorDescription        string          `json:"color_description,omitempty"`
	Package                 json.RawMessage `json:"package,omitempty"`
	Size                    string          `json:"size,omitempty"`
	PriceMinor              *int64          `json:"price_minor"`
	Barcode                 *string         `json:"barcode"`
	VariantIsActive         bool            `json:"variant_is_active"`
	IsActive                bool            `json:"is_active"`
	OnHand                  int64           `json:"on_hand"`
	Reserved                int64           `json:"reserved"`
	SafetyBuffer            int64           `json:"safety_buffer"`
	AvailableToSell         int64           `json:"available_to_sell"`
}

type Detail struct {
	Product
	ProductVersion int64     `json:"product_version"`
	Variants       []Variant `json:"variants"`
}

type ListParams struct {
	Cursor   string
	Limit    int
	Status   string
	Category string
	Query    string
}

type ProductList struct {
	Products []Product `json:"products"`
	// NextCursor is empty unless the limit+1 query proved another row exists.
	NextCursor string `json:"next_cursor,omitempty"`
}

var statusValues = map[string]bool{
	StatusPaused:     true,
	StatusActive:     true,
	StatusDraft:      true,
	StatusArchived:   true,
	StatusOutOfStock: true,
}

// Keep these transitions in sync with WriteProductStatus. Archive is terminal.
var productTransitions = map[string]map[string]bool{
	StatusDraft:      {StatusActive: true},
	StatusActive:     {StatusArchived: true, StatusOutOfStock: true, StatusPaused: true},
	StatusArchived:   {},
	StatusPaused:     {StatusActive: true, StatusArchived: true},
	StatusOutOfStock: {StatusActive: true, StatusPaused: true, StatusArchived: true},
}

// TransitionProductRequest moves one product along its lifecycle.
//
// Status is required and is the whole request. There is deliberately no free-text reason: a
// product status change does not move money and does not touch stock, so unlike an order
// cancellation there is nothing here a person would have to explain afterwards. Adding a
// reason column later is cheap; having asked for one and stored it nowhere would not be.
type TransitionProductRequest struct {
	Status string `json:"status"`
}

func (r TransitionProductRequest) normalized() (TransitionProductRequest, error) {
	r.Status = strings.TrimSpace(r.Status)
	if !statusValues[r.Status] {
		return r, ErrValidation
	}
	return r, nil
}

// targetStatus applies a transition and says whether the lifecycle allows it.
//
// The from-status MUST be the product's ACTUAL status, read in the same transaction. This
// function cannot know it, and taking it as a parameter keeps that requirement visible at the
// call site instead of hiding it behind a lookup that would reintroduce the race.
func targetStatus(from, to string) (string, bool) {
	allowed, known := productTransitions[from]
	if !known {
		return "", false
	}
	return to, allowed[to]
}
