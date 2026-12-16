package onboarding

import (
	"context"
	"errors"
	"time"
)

var ErrReviewEvidence = errors.New("review evidence changed or incomplete")
var ErrReviewGroup = errors.New("review group conflicts or requires verification")

type ReviewScopeInput struct {
	ShopID          string `json:"shop_id"`
	SessionRevision string `json:"session_revision"`
	ReviewRevision  string `json:"review_revision"`
}
type ReviewBuildInput struct {
	ReviewScopeInput
	SourceIDs  []string `json:"source_ids"`
	NewProduct bool     `json:"new_product,omitempty"`
}
type ReviewTarget struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type ReviewVerification struct {
	SnapshotID string `json:"snapshot_id"`
	Name       string `json:"name"`
	Raw        string `json:"raw"`
	System     string `json:"system"`
	SizeState  string `json:"size_state"`
}
type ReviewChoice struct {
	PriceSourceID        string                  `json:"price_source_id,omitempty"`
	MetadataOverride     *ReviewMetadataOverride `json:"metadata_override,omitempty"`
	Kind                 string                  `json:"kind"`
	Members              []string                `json:"members"`
	Target               *ReviewTarget           `json:"target"`
	MetadataSourceID     string                  `json:"metadata_source_id"`
	CandidateID          *string                 `json:"candidate_id"`
	BatchID              *string                 `json:"batch_id"`
	UnitListingConfirmed bool                    `json:"unit_listing_confirmed"`
	Verifications        []ReviewVerification    `json:"verifications"`
	NewFamilyKey         string                  `json:"new_family_key"`
}
type ReviewDecisionInput struct {
	ReviewScopeInput
	Reason        string         `json:"reason,omitempty"`
	Action        string         `json:"action"`
	Choices       []ReviewChoice `json:"choices"`
	SupersedesIDs []string       `json:"supersedes_ids"`
}
type ReviewPreviewInput struct {
	ReviewScopeInput
	DecisionIDs []string `json:"decision_ids"`
}
type ReviewApproveInput struct {
	ReviewPreviewInput
	PreviewID          string `json:"preview_id"`
	Digest             string `json:"digest"`
	ConfirmCatalogOnly bool   `json:"confirm_catalog_only"`
}
type ReviewCurateInput struct {
	ReviewScopeInput
	DecisionIDs []string `json:"decision_ids"`
}

// The stored node freezes identity and revision independently of model features.
type reviewNode struct {
	ID              string   `json:"id"`
	Kind            string   `json:"kind"`
	ScopeID         string   `json:"scope_id"`
	ChannelID       string   `json:"channel_id"`
	Platform        string   `json:"platform"`
	AccountIdentity string   `json:"account_identity"`
	Generation      int64    `json:"generation"`
	Fingerprint     string   `json:"fingerprint"`
	ContentDigest   string   `json:"content_digest"`
	ProductID       string   `json:"product_id"`
	VariantID       string   `json:"variant_id"`
	SKU             string   `json:"sku"`
	Title           string   `json:"title"`
	Rule            Snapshot `json:"rule"`
	EntityKind      string   `json:"entity_kind"`
	ExistingCoreID  string   `json:"existing_core_id"`
	HasHistory      bool     `json:"has_history"`
}

func (n reviewNode) wireID() string {
	if n.Kind == "core" {
		return "core:" + n.ID
	}
	return n.ID
}

type ReviewCandidate struct {
	TargetProduct     *ReviewProductSummary `json:"target_product,omitempty"`
	ID                string                `json:"id"`
	BatchID           string                `json:"batch_id"`
	SourceID          string                `json:"source_id"`
	SourceFingerprint string                `json:"source_fingerprint"`
	Target            *ReviewTarget         `json:"target"`
	TargetFingerprint string                `json:"target_fingerprint"`
	Method            string                `json:"method"`
	Score             *float64              `json:"score"`
	ScoreKind         string                `json:"score_kind"`
	ModelVersion      *string               `json:"model_version"`
	RegistryDigest    *string               `json:"registry_digest"`
	Outcome           string                `json:"outcome"`
	Reasons           []string              `json:"reason_codes"`
	RequiresReview    bool                  `json:"requires_review"`
}

// Presentation comes from the frozen, revalidated node; it grants no authority.
type ReviewProductSummary struct {
	Title string `json:"title"`
	SKU   string `json:"sku"`
	Color string `json:"color,omitempty"`
	Size  string `json:"size,omitempty"`
}
type ReviewGroup struct {
	Members          []string      `json:"members"`
	Target           *ReviewTarget `json:"target"`
	MetadataSourceID string        `json:"metadata_source_id"`
	RequiresReview   bool          `json:"requires_review"`
	Reasons          []string      `json:"reason_codes"`
}
type ReviewBuild struct {
	ID              string        `json:"id"`
	SessionRevision string        `json:"session_revision"`
	ReviewRevision  string        `json:"review_revision"`
	Status          string        `json:"status"`
	CandidateCount  int           `json:"candidate_count"`
	Groups          []ReviewGroup `json:"groups"`
	Repeated        bool          `json:"repeated"`
}
type ReviewCandidatePage struct {
	Grouping        *GroupingResult   `json:"grouping,omitempty"`
	Items           []ReviewCandidate `json:"items"`
	Groups          []ReviewGroup     `json:"groups"`
	NextAfter       string            `json:"next_after,omitempty"`
	SessionRevision string            `json:"session_revision"`
	ReviewRevision  string            `json:"review_revision"`
}
type ReviewDecision struct {
	Reason          string         `json:"reason,omitempty"`
	ID              string         `json:"id"`
	Action          string         `json:"action"`
	Choices         []ReviewChoice `json:"choices"`
	SupersedesIDs   []string       `json:"supersedes_ids"`
	Status          string         `json:"status"`
	ActorID         string         `json:"actor_id"`
	ApprovedBy      *string        `json:"approved_by"`
	SessionRevision string         `json:"session_revision"`
	ReviewRevision  string         `json:"review_revision"`
	CreatedAt       time.Time      `json:"created_at"`
	Repeated        bool           `json:"repeated"`
}
type ReviewDecisionPage struct {
	Items           []ReviewDecision `json:"items"`
	NextAfter       string           `json:"next_after,omitempty"`
	ReviewRevision  string           `json:"review_revision"`
	SessionRevision string           `json:"session_revision"`
}
type ReviewPreview struct {
	ID                   string         `json:"id"`
	Digest               string         `json:"digest"`
	DecisionIDs          []string       `json:"decision_ids"`
	SessionRevision      string         `json:"session_revision"`
	ReviewRevision       string         `json:"review_revision"`
	ExpiresAt            time.Time      `json:"expires_at"`
	Changes              []ReviewChoice `json:"changes"`
	RequiresConfirmation bool           `json:"requires_confirmation"`
	Repeated             bool           `json:"repeated"`
}
type ReviewReceipt struct {
	DecisionIDs    []string `json:"decision_ids"`
	ReviewRevision string   `json:"review_revision"`
	CatalogOnly    bool     `json:"catalog_only"`
	Repeated       bool     `json:"repeated"`
}
type ReviewFeedback struct {
	DecisionID  string `json:"decision_id"`
	ChoiceIndex int    `json:"choice_index"`
	Label       string `json:"label"`
	Evidence    any    `json:"evidence"`
}
type ReviewFeedbackPage struct {
	Items     []ReviewFeedback `json:"items"`
	NextAfter string           `json:"next_after,omitempty"`
}
type Reviews interface {
	Build(context.Context, string, string, string, ReviewBuildInput) (ReviewBuild, error)
	Candidates(context.Context, string, string, string, string, string, string, int) (ReviewCandidatePage, error)
	Decide(context.Context, string, string, string, ReviewDecisionInput) (ReviewDecision, error)
	Decisions(context.Context, string, string, string, string, int) (ReviewDecisionPage, error)
	Preview(context.Context, string, string, string, ReviewPreviewInput) (ReviewPreview, error)
	Approve(context.Context, string, string, string, ReviewApproveInput) (ReviewReceipt, error)
	Curate(context.Context, string, string, string, ReviewCurateInput) (ReviewReceipt, error)
	Feedback(context.Context, string, string, string, string, int) (ReviewFeedbackPage, error)
}
