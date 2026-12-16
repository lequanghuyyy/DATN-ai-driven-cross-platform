package onboarding

import (
	"context"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
)

type CatalogPreviewInput struct {
	ReviewScopeInput
	DecisionIDs []string `json:"decision_ids"`
}
type CatalogCommitInput struct {
	CatalogPreviewInput
	PreviewID          string `json:"preview_id"`
	Digest             string `json:"digest"`
	ConfirmCatalogOnly bool   `json:"confirm_catalog_only"`
}
type CatalogLink struct {
	SnapshotID      string            `json:"snapshot_id"`
	ChannelID       string            `json:"channel_id"`
	Platform        string            `json:"platform"`
	AccountIdentity string            `json:"account_identity"`
	Generation      string            `json:"generation"`
	ProductID       string            `json:"external_product_id"`
	VariantID       string            `json:"external_variant_id"`
	SKU             string            `json:"external_sku"`
	Fingerprint     string            `json:"fingerprint"`
	ListingID       string            `json:"listing_id"`
	Active          bool              `json:"active"`
	ReasonCodes     []string          `json:"reason_codes"`
	Metadata        map[string]string `json:"source_metadata"`
}
type CatalogChange struct {
	PriceSourceID    string                         `json:"price_source_id,omitempty"`
	DecisionID       string                         `json:"decision_id"`
	ChoiceIndex      int                            `json:"choice_index"`
	Action           string                         `json:"action"`
	FamilyKey        string                         `json:"family_key"`
	MetadataSourceID string                         `json:"metadata_source_id"`
	SourceImageURLs  []string                       `json:"source_image_urls"`
	ProductID        string                         `json:"product_id"`
	VariantID        string                         `json:"variant_id"`
	CoreFingerprint  string                         `json:"core_fingerprint"`
	Create           *products.CreateProductRequest `json:"create"`
	ExistingCore     *CatalogCoreMetadata           `json:"existing_core"`
	Links            []CatalogLink                  `json:"links"`
	Blocked          bool                           `json:"blocked"`
	ReasonCodes      []string                       `json:"reason_codes"`
}
type CatalogCoreMetadata struct {
	Name        string  `json:"name"`
	SKU         string  `json:"sku"`
	MasterSKU   string  `json:"master_sku"`
	Color       string  `json:"color"`
	Size        string  `json:"size"`
	Brand       string  `json:"brand"`
	Description string  `json:"description"`
	Currency    string  `json:"currency"`
	PriceMinor  *int64  `json:"price_minor"`
	Barcode     *string `json:"barcode"`
}
type CatalogPreview struct {
	ID              string          `json:"id"`
	Digest          string          `json:"digest"`
	SessionRevision string          `json:"session_revision"`
	ReviewRevision  string          `json:"review_revision"`
	DecisionIDs     []string        `json:"decision_ids"`
	Changes         []CatalogChange `json:"changes"`
	ExpiresAt       time.Time       `json:"expires_at"`
	Repeated        bool            `json:"repeated"`
}
type CatalogReceipt struct {
	PreviewID      string          `json:"preview_id"`
	Digest         string          `json:"digest"`
	ReviewRevision string          `json:"review_revision"`
	Changes        []CatalogChange `json:"changes"`
	CatalogOnly    bool            `json:"catalog_only"`
	Repeated       bool            `json:"repeated"`
}
type Catalogs interface {
	CatalogPreview(context.Context, string, string, string, CatalogPreviewInput) (CatalogPreview, error)
	CatalogCommit(context.Context, string, string, string, CatalogCommitInput) (CatalogReceipt, error)
	CatalogBatches(context.Context, string, string, string, string, int) (CatalogBatchPage, error)
}
type CatalogBatch struct {
	Receipt     CatalogReceipt `json:"receipt"`
	CommittedAt time.Time      `json:"committed_at"`
}
type CatalogBatchPage struct {
	Items           []CatalogBatch `json:"items"`
	NextAfter       string         `json:"next_after,omitempty"`
	SessionRevision string         `json:"session_revision"`
	ReviewRevision  string         `json:"review_revision"`
}
type CatalogProblem struct {
	Code        string   `json:"code"`
	DecisionIDs []string `json:"decision_ids"`
}

func (e *CatalogProblem) Error() string { return e.Code }
