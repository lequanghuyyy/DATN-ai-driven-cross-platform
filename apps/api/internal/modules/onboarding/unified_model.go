package onboarding

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type UnifiedFilter struct {
	ShopID      string     `json:"shop_id"`
	ChannelID   string     `json:"channel_id,omitempty"`
	ChannelCode string     `json:"channel_code,omitempty"`
	SessionID   string     `json:"session_id,omitempty"`
	Status      string     `json:"status,omitempty"`
	State       string     `json:"state,omitempty"`
	Kind        string     `json:"kind,omitempty"`
	SKU         string     `json:"sku,omitempty"`
	Query       string     `json:"q,omitempty"`
	From        *time.Time `json:"from,omitempty"`
	To          *time.Time `json:"to,omitempty"`
	Revision    string     `json:"dataset_revision,omitempty"`
	Cursor      string     `json:"cursor,omitempty"`
	Limit       int        `json:"limit"`
}
type UnifiedOrder struct {
	ID                string    `json:"id"`
	Href              string    `json:"href"`
	CoreOrderID       string    `json:"core_order_id"`
	RegistryID        string    `json:"registry_id"`
	CommandOrderID    string    `json:"command_order_id"`
	CanOperate        bool      `json:"can_operate"`
	ShopID            string    `json:"shop_id"`
	ChannelID         string    `json:"channel_id"`
	ChannelCode       string    `json:"channel_code"`
	ExternalOrderID   string    `json:"external_order_id"`
	Reference         string    `json:"reference"`
	SourceDate        time.Time `json:"source_date"`
	Kind              string    `json:"kind"`
	State             string    `json:"state"`
	Status            string    `json:"status"`
	PaymentStatus     string    `json:"payment_status"`
	FulfillmentStatus string    `json:"fulfillment_status"`
	Currency          string    `json:"currency"`
	TotalAmount       *string   `json:"total_amount"`
	AmountSource      string    `json:"amount_source"`
	SourceReason      string    `json:"source_reason"`
}
type UnifiedMoney struct {
	Currency     string `json:"currency"`
	TotalAmount  string `json:"total_amount"`
	KnownCount   int64  `json:"known_count"`
	UnknownCount int64  `json:"unknown_count"`
}
type UnifiedSummary struct {
	Revision     string            `json:"dataset_revision"`
	TotalCount   int64             `json:"total_count"`
	HistoryCount int64             `json:"history_count"`
	CoreCount    int64             `json:"core_count"`
	OpenCount    int64             `json:"open_count"`
	BlockedCount int64             `json:"blocked_count"`
	Money        []UnifiedMoney    `json:"money"`
	Coverage     []UnifiedCoverage `json:"coverage"`
}
type UnifiedCoverage struct {
	Capabilities  json.RawMessage      `json:"source_capabilities"`
	JobID         string               `json:"job_id"`
	SessionID     string               `json:"session_id"`
	ScopeID       string               `json:"scope_id"`
	ChannelID     string               `json:"channel_id"`
	Status        string               `json:"status"`
	Reason        string               `json:"reason"`
	RequestedFrom time.Time            `json:"requested_from"`
	RequestedTo   time.Time            `json:"requested_to"`
	Observed      []HistoricalCoverage `json:"observed"`
}
type UnifiedOrderPage struct {
	Orders     []UnifiedOrder `json:"orders"`
	NextCursor string         `json:"next_cursor,omitempty"`
	Summary    UnifiedSummary `json:"summary"`
}
type UnifiedOrderDetail struct {
	Verification     UnifiedVerification `json:"verification"`
	Order            UnifiedOrder        `json:"order"`
	Commercial       *HistoricalOrder    `json:"commercial"`
	Latest           *OrderEvidence      `json:"latest"`
	Core             *orders.Order       `json:"core"`
	HistoryLinkURL   string              `json:"history_link_url"`
	HistorySessionID string              `json:"history_session_id"`
	Revision         string              `json:"dataset_revision"`
}
type UnifiedVerification struct {
	CanVerify     bool                    `json:"can_verify"`
	Reason        string                  `json:"reason"`
	SessionID     string                  `json:"session_id"`
	RegistryID    string                  `json:"registry_id"`
	ObservationID string                  `json:"observation_id"`
	Fingerprint   string                  `json:"evidence_fingerprint"`
	Lines         []UnifiedLinePermission `json:"lines"`
}
type UnifiedLinePermission struct {
	LineKey           string `json:"line_key"`
	CanVerify         bool   `json:"can_verify"`
	Reason            string `json:"reason"`
	VerifiedVariantID string `json:"verified_variant_id"`
}
type UnifiedOrders interface {
	ListUnified(context.Context, string, UnifiedFilter) (UnifiedOrderPage, error)
	DetailUnified(context.Context, string, string, string) (UnifiedOrderDetail, error)
	ResolveUnified(context.Context, string, string, string, string) (UnifiedOrder, error)
	SummaryUnified(context.Context, string, UnifiedFilter) (UnifiedSummary, error)
	ExportUnified(context.Context, string, UnifiedFilter, io.Writer) error
	AuthorizeOrderCommand(context.Context, string, string, string) error
}
