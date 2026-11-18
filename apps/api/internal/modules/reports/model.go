// Package reports serves the analytics screen from the core database.
//
// Every number here is an aggregate of rows the rest of the API wrote. Nothing is inferred
// from a SKU string, no category is guessed, and a period with no sales produces rows of zero
// rather than no rows — a chart that drops the empty days draws a line through the gap as if
// nothing happened, which reads as growth.
//
// The package is read-only by construction. A report that could write would be a second way
// to reach the numbers the ledger already owns.
package reports

import (
	"context"
	"errors"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

var (
	ErrValidation   = errors.New("invalid report query")
	ErrInconsistent = errors.New("report integrity error")
)

// Period is a closed-open range [From, To) in UTC. Half-open is not pedantry: an inclusive
// upper bound counts every order placed exactly at midnight on the last day twice, once in
// this period and once in the next.
type Period struct {
	From time.Time
	To   time.Time
	Key  string
}

// Periods returns the window for a named period, anchored to `now`. An unknown key is an
// error rather than a silent default: a report that quietly shows seven days when the reader
// asked for ninety is worse than one that refuses.
func Periods(key string, now time.Time) (Period, error) {
	anchor := now.UTC().Truncate(24 * time.Hour)
	var days int
	switch key {
	case "7d":
		days = 7
	case "30d":
		days = 30
	case "90d":
		days = 90
	default:
		return Period{}, ErrValidation
	}
	return Period{From: anchor.AddDate(0, 0, -(days - 1)), To: anchor.AddDate(0, 0, 1), Key: key}, nil
}

// Days is the bucket count the period spans, used to render the velocity series without
// having to count the rows that came back.
func (p Period) Days() int {
	return int(p.To.Sub(p.From).Hours() / 24)
}

// Filter narrows every figure that has that dimension. Channel applies to the headline, the
// daily series, the SKU rows and the channel shares; category applies to those plus inventory.
// Both are optional; an empty string means "no filter", which is distinct from a filter that
// matches nothing. Sync and drift are global and deliberately ignore both — the screen labels
// them as unfiltered rather than letting a filtered KPI appear to disagree with them.
type Filter struct {
	Channel  string
	Category string
}

// Metrics are the headline figures. Gross and non-cancelled order value are both published
// rather than only the second: a reader comparing this to a bank statement needs to see the
// cancellation that stands between them, or the difference becomes an unexplained variance.
//
// The names say ORDER VALUE, not revenue. There is no payment ledger behind this API, so a
// field called "revenue" would be a claim the data cannot support — and `non_cancelled` is
// exactly the predicate applied, so the label can be checked against the query.
type Metrics struct {
	OrderCount                  int64  `json:"order_count"`
	CancelledOrders             int64  `json:"cancelled_orders"`
	RefundedOrders              int64  `json:"refunded_orders"`
	UnitsGross                  int64  `json:"units_gross"`
	UnitsSold                   int64  `json:"units_sold"`
	UnitsCancelled              int64  `json:"units_cancelled"`
	GrossOrderValueMinor        int64  `json:"gross_order_value_minor"`
	NonCancelledOrderValueMinor int64  `json:"non_cancelled_order_value_minor"`
	Currency                    string `json:"currency"`
	ReturnedSellableUnits       int64  `json:"returned_sellable_units"`
	CompletedReturns            int64  `json:"completed_returns"`
}

type ExternalCurrencyValue struct {
	Currency              string  `json:"currency"`
	Source                string  `json:"source"`
	OrdersObserved        int64   `json:"orders_observed"`
	MarketplaceTotal      *string `json:"marketplace_total,omitempty"`
	PaymentEvidenceCount  int64   `json:"payment_evidence_count"`
	PaymentEvidenceAmount *string `json:"payment_evidence_amount,omitempty"`
}

// AverageOrderValue is non-cancelled order value over non-cancelled orders, in minor units,
// rounded down. It is derived on read rather than stored so it cannot drift from the totals
// beside it. Zero orders means zero, never a division guarded into a number that looks like a
// real sale.
func (m Metrics) AverageOrderValue() int64 {
	if m.OrderCount-m.CancelledOrders <= 0 {
		return 0
	}
	return m.NonCancelledOrderValueMinor / (m.OrderCount - m.CancelledOrders)
}

type DayBucket struct {
	Date                        string `json:"date"`
	OrderCount                  int64  `json:"order_count"`
	UnitsSold                   int64  `json:"units_sold"`
	NonCancelledOrderValueMinor int64  `json:"non_cancelled_order_value_minor"`
}

type SkuRow struct {
	SKU                         string `json:"sku"`
	Name                        string `json:"name"`
	Category                    string `json:"category"`
	OrderCount                  int64  `json:"order_count"`
	UnitsSold                   int64  `json:"units_sold"`
	NonCancelledOrderValueMinor int64  `json:"non_cancelled_order_value_minor"`
}

type ChannelShare struct {
	ChannelCode                 string `json:"channel_code"`
	OrderCount                  int64  `json:"order_count"`
	UnitsSold                   int64  `json:"units_sold"`
	NonCancelledOrderValueMinor int64  `json:"non_cancelled_order_value_minor"`
	SharePct                    int64  `json:"share_pct"`
}

type InventoryHealth struct {
	VariantCount  int64 `json:"variant_count"`
	OnHand        int64 `json:"on_hand"`
	Reserved      int64 `json:"reserved"`
	OutOfStock    int64 `json:"out_of_stock"`
	LowStock      int64 `json:"low_stock"`
	WithOpenHolds int64 `json:"with_open_holds"`
}

type SyncHealth struct {
	EventCount       int64 `json:"event_count"`
	Delivered        int64 `json:"delivered"`
	Pending          int64 `json:"pending"`
	Failed           int64 `json:"failed"`
	Dead             int64 `json:"dead"`
	DeadBeforePeriod int64 `json:"dead_before_period"`
}

type ListingDrift struct {
	ListingCount   int64 `json:"listing_count"`
	Drifted        int64 `json:"drifted"`
	AwaitingReport int64 `json:"awaiting_report"`
	Unlisted       int64 `json:"unlisted"`
	BehindCore     int64 `json:"behind_core"`
	// ATSBasis and LegacyBasis count the listed mappings on each basis. They are reported
	// rather than hidden so a reader can see how much of the reconciliation is still being
	// judged on the old gross on_hand basis — a number that should fall to zero as listings
	// are re-pushed, and that would be invisible if the two bases were merged.
	ATSBasis    int64 `json:"ats_basis"`
	LegacyBasis int64 `json:"legacy_basis"`
}

type Summary struct {
	Period                 string                  `json:"period"`
	From                   time.Time               `json:"from"`
	To                     time.Time               `json:"to"`
	GeneratedAt            time.Time               `json:"generated_at"`
	Source                 string                  `json:"source"`
	Currency               string                  `json:"currency"`
	Metrics                Metrics                 `json:"metrics"`
	ExternalCurrencyValues []ExternalCurrencyValue `json:"external_currency_values"`
	SalesByDay             []DayBucket             `json:"sales_by_day"`
	TopSkus                []SkuRow                `json:"top_skus"`
	Channels               []ChannelShare          `json:"channels"`
	Inventory              InventoryHealth         `json:"inventory"`
	// AverageOrderValue is non-cancelled order value over the non-cancelled orders, computed
	// by the service and published rather than left for each client to divide. Two clients
	// dividing the same two fields can round differently and then disagree about the same
	// period.
	AverageOrderValue int64        `json:"average_order_value_minor"`
	Sync              SyncHealth   `json:"sync"`
	Drift             ListingDrift `json:"drift"`
	ChannelOptions    []string     `json:"channel_options"`
	CategoryOptions   []string     `json:"category_options"`
}

type Reader interface {
	Summary(ctx context.Context, period Period, filter Filter) (Summary, error)
}

type Service struct {
	repo *Repository
}

func NewService(db dbgen.DBTX) *Service {
	return &Service{repo: NewRepository(db)}
}
