package onboarding

import (
	"context"
	"time"
)

type HandoffConfirmInput struct {
	ShopID                   string    `json:"shop_id"`
	ExpectedRevision         string    `json:"expected_revision"`
	PreviewID                string    `json:"preview_id"`
	Digest                   string    `json:"digest"`
	VariantIDs               []string  `json:"variant_ids"`
	WindowFrom               time.Time `json:"window_from"`
	WindowTo                 time.Time `json:"window_to"`
	ControlAllBudgetListings bool      `json:"control_all_budget_listings"`
	ConfirmCoreEffects       bool      `json:"confirm_core_effects"`
	ConfirmOpenOrders        bool      `json:"confirm_open_orders"`
	TikiZeroListingIDs       []string  `json:"tiki_zero_listing_ids"`
}
type HandoffResumeInput struct {
	ShopID                    string               `json:"shop_id"`
	ExpectedExecutionRevision string               `json:"expected_execution_revision"`
	Reconfirm                 *HandoffConfirmInput `json:"reconfirm,omitempty"`
}
type HandoffExecution struct {
	ID          string        `json:"id"`
	SessionID   string        `json:"session_id"`
	ShopID      string        `json:"shop_id"`
	PreviewID   string        `json:"preview_id"`
	Revision    string        `json:"revision"`
	Phase       string        `json:"phase"`
	Status      string        `json:"status"`
	Reason      string        `json:"reason"`
	CoreApplied bool          `json:"core_applied"`
	WindowFrom  time.Time     `json:"window_from"`
	WindowTo    time.Time     `json:"window_to"`
	Steps       []HandoffStep `json:"steps"`
	Repeated    bool          `json:"repeated"`
}
type HandoffStep struct {
	ListingID string `json:"listing_id"`
	Phase     string `json:"phase"`
	Target    int64  `json:"target_quantity"`
	Observed  *int64 `json:"observed_quantity"`
	Status    string `json:"status"`
	Attempts  int    `json:"attempts"`
}
type Handoffs interface {
	ConfirmHandoff(context.Context, string, string, string, HandoffConfirmInput) (HandoffExecution, error)
	ReadHandoff(context.Context, string, string, string, string) (HandoffExecution, error)
	ResumeHandoff(context.Context, string, string, string, HandoffResumeInput) (HandoffExecution, error)
}

// This capability is server supplied, never evidence asserted by an API caller.
// A missing provider blocks before any stock/marketplace effect. Implementations
// must preserve native environment, account, location and conditional-write gates.
type HandoffProvider interface {
	Quiesce(context.Context, HandoffScope) (HandoffControl, error)
	VerifyControl(context.Context, HandoffScope, HandoffControl) error
	Observe(context.Context, HandoffScope, CutoverTarget) (HandoffObservation, error)
	SetQuantity(context.Context, HandoffScope, CutoverTarget, int64, string) error
	Release(context.Context, HandoffScope, HandoffControl) error
}
type HandoffScope struct {
	ControlReceipt                                      string
	ExecutionID, ActorID, ShopID, SessionID, LeaseToken string
	WindowFrom, WindowTo                                time.Time
	Targets                                             []CutoverTarget
	Guard                                               func(context.Context) error
	ObservationTime                                     func(context.Context) (time.Time, error)
	InventoryBindings                                   map[string]HandoffInventoryBinding
}
type HandoffControl struct {
	ReceiptID  string    `json:"receipt_id"`
	Until      time.Time `json:"until"`
	ListingIDs []string  `json:"listing_ids"`
	Verified   bool      `json:"verified"`
}
type HandoffObservation struct {
	ListingID      string    `json:"listing_id"`
	ProductID      string    `json:"external_product_id"`
	VariantID      string    `json:"external_variant_id"`
	SKU            string    `json:"external_sku"`
	AccountKey     string    `json:"account_key"`
	Generation     string    `json:"generation"`
	Quantity       int64     `json:"quantity"`
	ReceiptID      string    `json:"receipt_id"`
	ObservedAt     time.Time `json:"observed_at"`
	InventoryScope string    `json:"inventory_scope"`
	Policy         string    `json:"policy"`
	RemoteSKU      string    `json:"remote_sku"`
}
type HandoffInventoryBinding struct {
	Scope     string `json:"scope"`
	Policy    string `json:"policy"`
	RemoteSKU string `json:"remote_sku"`
}
type handoffData struct {
	Input             CutoverInput                       `json:"preview_input"`
	Rows              []CutoverRow                       `json:"rows"`
	Sources           []ReadScope                        `json:"sources"`
	Control           HandoffControl                     `json:"control"`
	InitialObserved   map[string]int64                   `json:"initial_observed"`
	SourceCycles      map[string]int64                   `json:"source_cycles"`
	InventoryBindings map[string]HandoffInventoryBinding `json:"inventory_bindings"`
	CoreProof         map[string]string                  `json:"core_proof"`
	RecoveryObserved  map[string][]int64                 `json:"recovery_observed,omitempty"`
}
