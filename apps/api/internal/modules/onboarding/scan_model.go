package onboarding

import (
	"context"
	"encoding/json"
	"time"
)

// Reader v1 is shared by the four adapters. A successful empty page must still
// explicitly attest pagination/coverage. It never means permission was granted.
type ReaderCapabilities struct {
	Version                                               string `json:"version"`
	Catalog, Orders, OrderDetail, VariantDetail           bool
	Drafts, StableCatalogToken, AuthoritativeCatalogTotal bool
	FamilyCoverage                                        bool
}
type ReadScope struct {
	CatalogOnly                   bool
	OrderCheckID, OrderCheckToken string
	// Historical jobs carry a DB-verified leased subwindow. Empty retains the
	// original exact scan/capture overlap window in every native adapter.
	CutoverID, CutoverLeaseToken                                                           string
	HistoryJobID, HistoryLeaseToken                                                        string
	ShopID, SessionID, ScopeID, ChannelID, Platform, Environment, AccountKey, IdentityHash string
	Generation, SessionRevision                                                            int64
	From, To                                                                               time.Time
}
type PageRequest struct {
	Cursor string
	Limit  int
}
type CatalogPage struct {
	InputCursor, NextCursor, SnapshotToken string
	More, PaginationVerified               bool
	Total                                  *int64
	ProductTotal                           *int64
	Families                               []FamilyCoverage
	Variants                               []VariantSnapshot
}
type FamilyCoverage struct {
	ProductID        string
	ExpectedVariants int
	Complete         bool
}
type VariantSnapshot struct {
	ProductID      string                     `json:"external_product_id"`
	VariantID      string                     `json:"external_variant_id"`
	SKU            string                     `json:"original_sku"`
	Title          string                     `json:"title"`
	Description    string                     `json:"description,omitempty"`
	Status         string                     `json:"listing_status"`
	Currency       string                     `json:"currency"`
	RequiresReview bool                       `json:"requires_review"`
	ReasonCodes    []string                   `json:"reason_codes"`
	Attributes     map[string]string          `json:"attributes"`
	ImageURLs      []string                   `json:"image_urls"`
	Price          *string                    `json:"observed_price,omitempty"`
	Stock          *int64                     `json:"observed_stock,omitempty"`
	SourceAt       time.Time                  `json:"source_at"`
	RawAllowed     map[string]json.RawMessage `json:"raw_allowed"`
	Images         []ImageObservation         `json:"images"`
}
type ImageObservation struct {
	URLHash     string `json:"url_hash"`
	ContentHash string `json:"content_hash,omitempty"`
	MIME        string `json:"mime,omitempty"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Bytes       int    `json:"bytes"`
}
type OrderReadPage struct {
	InputCursor, NextCursor  string
	More, PaginationVerified bool
	CoveredFrom, CoveredTo   time.Time
	Orders                   []OrderDelivery
	Total                    *int64
	SnapshotToken            string
}
type NativeReader interface {
	Capabilities(context.Context, ReadScope) (ReaderCapabilities, error)
	ReadCatalog(context.Context, ReadScope, PageRequest) (CatalogPage, error)
	ReadVariant(context.Context, ReadScope, string, string) (VariantSnapshot, error)
	ReadOrders(context.Context, ReadScope, PageRequest) (OrderReadPage, error)
	ReadOrder(context.Context, ReadScope, string) (OrderDelivery, error)
}
type ReadFailure struct {
	Code       string
	HTTPStatus int
	RetryAfter time.Duration
	Retryable  bool
}

func (e *ReadFailure) Error() string { return e.Code }

type stagedCatalog struct {
	RunID string
	Page  CatalogPage
	Caps  ReaderCapabilities
}
