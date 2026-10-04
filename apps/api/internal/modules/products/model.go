// Package products serves the catalogue: products, their variants, and the stock totals
// a listing screen shows. It is read-only — nothing in this package writes.
package products

import (
	"errors"
	"regexp"
)

var (
	ErrValidation   = errors.New("invalid product query")
	ErrNotFound     = errors.New("product not found")
	ErrInconsistent = errors.New("product integrity error")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ProductStatus mirrors the CHECK on products.status. Four values, not two: the seller
// app's ProductStatus type has four, and a narrower contract would not type-check.
const (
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
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Brand       string `json:"brand,omitempty"`
	Description string `json:"description,omitempty"`
	MasterSKU   string `json:"master_sku,omitempty"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	Totals
}

type Variant struct {
	ID               string  `json:"id"`
	SKU              string  `json:"sku"`
	Color            string  `json:"color,omitempty"`
	ColorDescription string  `json:"color_description,omitempty"`
	Size             string  `json:"size,omitempty"`
	PriceMinor       *int64  `json:"price_minor"`
	Barcode          *string `json:"barcode"`
	IsActive         bool    `json:"is_active"`
	OnHand           int64   `json:"on_hand"`
	Reserved         int64   `json:"reserved"`
	SafetyBuffer     int64   `json:"safety_buffer"`
	AvailableToSell  int64   `json:"available_to_sell"`
}

type Detail struct {
	Product
	Variants []Variant `json:"variants"`
}

type ListParams struct {
	Cursor string
	Limit  int
	Status string
	Query  string
}

type ProductList struct {
	Products []Product `json:"products"`
	// NextCursor is empty when the page was not full, i.e. there is nothing more to walk.
	NextCursor string `json:"next_cursor,omitempty"`
}
