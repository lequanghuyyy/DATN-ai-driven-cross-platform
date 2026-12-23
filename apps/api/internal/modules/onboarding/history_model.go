package onboarding

import (
	"context"
	"encoding/json"
	"time"
)

type HistoricalBackfillInput struct {
	ShopID           string    `json:"shop_id"`
	ScopeID          string    `json:"scope_id"`
	ExpectedRevision string    `json:"expected_revision"`
	From             time.Time `json:"orders_from"`
	To               time.Time `json:"orders_to"`
}
type HistoricalResumeInput struct {
	ShopID           string `json:"shop_id"`
	ExpectedRevision string `json:"expected_revision"`
}
type HistoricalLineLinkInput struct {
	ShopID              string `json:"shop_id"`
	ObservationID       string `json:"observation_id"`
	LineKey             string `json:"line_key"`
	VariantID           string `json:"variant_id"`
	EvidenceFingerprint string `json:"evidence_fingerprint"`
	Reason              string `json:"reason"`
	Confirmed           bool   `json:"confirmed"`
}
type HistoricalJob struct {
	Capabilities json.RawMessage `json:"source_capabilities"`
	ID           string          `json:"id"`
	SessionID    string          `json:"session_id"`
	ScopeID      string          `json:"scope_id"`
	Revision     string          `json:"revision"`
	Status       string          `json:"status"`
	Reason       string          `json:"reason"`
	Pages        int             `json:"page_count"`
	From         time.Time       `json:"orders_from"`
	To           time.Time       `json:"orders_to"`
}
type HistoricalCoverage struct {
	From     *time.Time `json:"covered_from"`
	To       *time.Time `json:"covered_to"`
	Complete bool       `json:"source_complete"`
	Reason   string     `json:"reason"`
	Count    int        `json:"order_count"`
}
type HistoricalOrder struct {
	TakeoverEligible bool              `json:"takeover_eligible"`
	RegistryID       string            `json:"registry_id"`
	ObservationID    string            `json:"observation_id"`
	Fingerprint      string            `json:"fingerprint"`
	CoreOrderID      string            `json:"core_order_id"`
	Classification   string            `json:"classification"`
	Reason           string            `json:"reason"`
	UnresolvedLines  []string          `json:"unresolved_lines"`
	VerifiedLines    map[string]string `json:"verified_lines"`
	Order            *OrderEvidence    `json:"order"`
}
type HistoricalReport struct {
	TotalOrders int                  `json:"total_orders"`
	Job         HistoricalJob        `json:"job"`
	Coverage    []HistoricalCoverage `json:"coverage"`
	Orders      []HistoricalOrder    `json:"orders"`
	NextAfter   string               `json:"next_after,omitempty"`
}
type HistoricalImports interface {
	Backfill(context.Context, string, string, string, HistoricalBackfillInput) (HistoricalJob, error)
	ResumeHistory(context.Context, string, string, string, HistoricalResumeInput) (HistoricalJob, error)
	HistoryReport(context.Context, string, string, string, string, string, int) (HistoricalReport, error)
	LinkHistoricalLine(context.Context, string, string, string, HistoricalLineLinkInput) (HistoricalOrder, error)
}
