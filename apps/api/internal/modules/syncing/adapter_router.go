package syncing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

// AdapterPair binds a delivery adapter to its independent remote reader and one exact channel
// environment. A configured adapter never receives a channel from another environment.
type AdapterPair struct {
	Environment           string
	Deliverer             Deliverer
	Reader                StockReader
	InventoryWriteEnabled bool
}

type AdapterIdentityLookup interface {
	LookupChannel(context.Context, string) (string, string, error)
	LookupListing(context.Context, string) (string, string, string, error)
}

type RepairCapability interface {
	RepairEnabled(context.Context, string) bool
}

// ReconciliationSnapshot contains only the values required for a channel-specific safety
// decision. Adapters must independently read remote stock before they can approve a repair.
type ReconciliationSnapshot struct {
	ChannelID, ListingID, VariantID, ExternalSKU, ExternalVariantID string
	CoreVersion, AllocationRevision, Target, ReportedQuantity       int64
	HasReported                                                     bool
	ReportedAt                                                      time.Time
	Observed                                                        ChannelStockSnapshot
}

type ReconciliationDecision struct {
	Continue              bool
	State, Action, Reason string
}

type ReconciliationCapability interface {
	BeforeReconciliationRepair(context.Context, ReconciliationSnapshot) (ReconciliationDecision, error)
	RecordReconciliationObservation(context.Context, ReconciliationSnapshot) error
}

type ReconciliationCapabilityResolver interface {
	ReconciliationFor(context.Context, string) (ReconciliationCapability, error)
}

type RepairPolicyResolver interface {
	RepairPolicy(context.Context, string) (enabled, required bool)
}

type AdapterRouter struct {
	lookup    AdapterIdentityLookup
	simulator AdapterPair
	adapters  map[string]AdapterPair
}

func NewAdapterRouter(pool *pgxpool.Pool, simulator Deliverer, simulatedReader StockReader, adapters map[string]AdapterPair) *AdapterRouter {
	return NewAdapterRouterWithLookup(databaseAdapterLookup{pool: pool}, simulator, simulatedReader, adapters)
}

func NewAdapterRouterWithInventoryWritePolicy(pool *pgxpool.Pool, simulator Deliverer, simulatedReader StockReader, simulatorWriteEnabled bool, adapters map[string]AdapterPair) *AdapterRouter {
	return NewAdapterRouterWithWritePolicy(databaseAdapterLookup{pool: pool}, simulator, simulatedReader, simulatorWriteEnabled, adapters)
}

func NewAdapterRouterWithLookup(lookup AdapterIdentityLookup, simulator Deliverer, simulatedReader StockReader, adapters map[string]AdapterPair) *AdapterRouter {
	return NewAdapterRouterWithWritePolicy(lookup, simulator, simulatedReader, simulator != nil, adapters)
}

// NewAdapterRouterWithWritePolicy keeps simulator reads available in every environment while
// requiring the server to make its non-production write decision explicitly.
func NewAdapterRouterWithWritePolicy(lookup AdapterIdentityLookup, simulator Deliverer, simulatedReader StockReader, simulatorWriteEnabled bool, adapters map[string]AdapterPair) *AdapterRouter {
	copyAdapters := make(map[string]AdapterPair, len(adapters))
	for code, pair := range adapters {
		copyAdapters[code] = pair
	}
	return &AdapterRouter{lookup: lookup, simulator: AdapterPair{Environment: "simulated", Deliverer: simulator, Reader: simulatedReader,
		InventoryWriteEnabled: simulatorWriteEnabled}, adapters: copyAdapters}
}

func (r *AdapterRouter) pair(ctx context.Context, channelID string) (AdapterPair, string, error) {
	if r == nil || r.lookup == nil {
		return AdapterPair{}, "", ErrUnavailable
	}
	code, environment, err := r.lookup.LookupChannel(ctx, channelID)
	if err != nil {
		return AdapterPair{}, code, err
	}
	if environment == "simulated" {
		if r.simulator.Deliverer == nil {
			return AdapterPair{}, code, &RefusedError{Channel: code, Reason: "simulator adapter is not configured"}
		}
		return r.simulator, code, nil
	}
	pair, ok := r.adapters[code]
	if !ok || pair.Deliverer == nil || pair.Environment != environment {
		return AdapterPair{}, code, &RefusedError{Channel: code, Reason: "no adapter is configured for environment " + environment}
	}
	return pair, code, nil
}

func (r *AdapterRouter) Channel(ctx context.Context, channelID string) (string, error) {
	pair, code, err := r.pair(ctx, channelID)
	if err != nil {
		return code, err
	}
	resolved, err := pair.Deliverer.Channel(ctx, channelID)
	if err != nil {
		return code, err
	}
	if resolved != code {
		return code, &RefusedError{Channel: code, Reason: "adapter identity does not match the registered channel"}
	}
	return code, nil
}

func (r *AdapterRouter) Push(ctx context.Context, request PushRequest) (PushResult, error) {
	pair, code, err := r.pair(ctx, request.ChannelID)
	if err != nil {
		return PushResult{}, err
	}
	resolved, err := pair.Deliverer.Channel(ctx, request.ChannelID)
	if err != nil {
		return PushResult{}, err
	}
	if resolved != code {
		return PushResult{}, &RefusedError{Channel: code, Reason: "adapter identity does not match the registered channel"}
	}
	if lookup, ok := r.lookup.(databaseAdapterLookup); ok {
		ctx = writegate.Bind(ctx, lookup.pool, writegate.Target{ChannelID: request.ChannelID, VariantID: request.VariantID, ListingID: request.ListingID})
		if err := writegate.CheckContext(ctx); err != nil {
			return PushResult{}, &RefusedError{Channel: code, Reason: err.Error()}
		}
	}
	result, err := pair.Deliverer.Push(ctx, request)
	if err != nil {
		// Preserve adapter evidence (for example a deliberate BLOCKED status) so the caller
		// can persist why a delivery was refused instead of reducing it to a generic error.
		return result, err
	}
	if !result.Accepted {
		return result, nil
	}
	return result, nil
}

func (r *AdapterRouter) ReadStock(ctx context.Context, listingID string) (ChannelStockSnapshot, error) {
	if r == nil || r.lookup == nil {
		return ChannelStockSnapshot{}, ErrUnavailable
	}
	_, code, environment, err := r.lookup.LookupListing(ctx, listingID)
	if err != nil {
		return ChannelStockSnapshot{}, err
	}
	var pair AdapterPair
	if environment == "simulated" {
		pair = r.simulator
	} else {
		pair = r.adapters[code]
	}
	if pair.Reader == nil || pair.Environment != environment {
		return ChannelStockSnapshot{}, &RefusedError{Channel: code, Reason: "no stock reader is configured for environment " + environment}
	}
	return pair.Reader.ReadStock(ctx, listingID)
}

func (r *AdapterRouter) RepairEnabled(ctx context.Context, channelID string) bool {
	pair, _, err := r.pair(ctx, channelID)
	if err != nil {
		return false
	}
	capability, ok := pair.Deliverer.(RepairCapability)
	return ok && capability.RepairEnabled(ctx, channelID)
}

// InventoryWriteEnabled reports whether the exact channel is configured for inventory writes
// and whether its adapter's own write gate is currently open. It never infers support from
// marketplace platform documentation.
func (r *AdapterRouter) InventoryWriteEnabled(ctx context.Context, channelID string) bool {
	pair, _, err := r.pair(ctx, channelID)
	if err != nil || !pair.InventoryWriteEnabled || pair.Deliverer == nil {
		return false
	}
	if capability, ok := pair.Deliverer.(RepairCapability); ok && !capability.RepairEnabled(ctx, channelID) {
		return false
	}
	return true
}

func (r *AdapterRouter) RepairPolicy(ctx context.Context, channelID string) (bool, bool) {
	pair, _, err := r.pair(ctx, channelID)
	if err != nil {
		return false, true
	}
	capability, ok := pair.Deliverer.(RepairCapability)
	if !ok {
		return false, false
	}
	return capability.RepairEnabled(ctx, channelID), true
}

func (r *AdapterRouter) ReconciliationFor(ctx context.Context, channelID string) (ReconciliationCapability, error) {
	pair, _, err := r.pair(ctx, channelID)
	if err != nil {
		return nil, err
	}
	capability, _ := pair.Deliverer.(ReconciliationCapability)
	return capability, nil
}

type databaseAdapterLookup struct{ pool *pgxpool.Pool }

func (l databaseAdapterLookup) LookupChannel(ctx context.Context, channelID string) (string, string, error) {
	if l.pool == nil {
		return "", "", ErrUnavailable
	}
	var code, environment string
	err := l.pool.QueryRow(ctx, `SELECT code,environment FROM channels WHERE id=$1::uuid`, channelID).Scan(&code, &environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return code, environment, err
}

func (l databaseAdapterLookup) LookupListing(ctx context.Context, listingID string) (string, string, string, error) {
	if l.pool == nil {
		return "", "", "", ErrUnavailable
	}
	var channelID, code, environment string
	err := l.pool.QueryRow(ctx, `SELECT c.id::text,c.code,c.environment FROM channel_listings l
		JOIN channels c ON c.id=l.channel_id WHERE l.id=$1::uuid`, listingID).Scan(&channelID, &code, &environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", ErrNotFound
	}
	return channelID, code, environment, err
}
