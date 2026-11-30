package tiki

import (
	"context"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

const (
	inventoryReadBlockReason  = channels.TikiInventoryReadBlocked
	inventoryWriteBlockReason = channels.TikiInventoryWriteBlocked
)

// InventoryAdapter exposes the unsupported contract to shared workers without inventing stock.
// Catalog warehouse observations are not a verified scalar ATS readback.
type InventoryAdapter struct {
	repo *Repository
}

func NewInventoryAdapter(repo *Repository) *InventoryAdapter {
	return &InventoryAdapter{repo: repo}
}

func (a *InventoryAdapter) Channel(ctx context.Context, id string) (string, error) {
	if a == nil || a.repo == nil || !uuidPattern.MatchString(id) {
		return "tiki", ErrNotConnected
	}
	c, err := a.repo.Status(ctx, id)
	if err != nil {
		return "tiki", err
	}
	if c == nil || c.ChannelID != id || c.Status != "connected" {
		return "tiki", ErrNotConnected
	}
	return "tiki", nil
}

func (*InventoryAdapter) Push(context.Context, syncing.PushRequest) (syncing.PushResult, error) {
	// Refuse even direct/repair/stale calls; no flag or force-resync can authorize this contract.
	return syncing.PushResult{
		EvidenceAvailable: true, VerificationStatus: "BLOCKED",
		EvidenceErrorCode: inventoryWriteBlockReason, Message: inventoryWriteBlockReason,
	}, &syncing.RefusedError{Channel: "tiki", Reason: inventoryWriteBlockReason}
}

func (*InventoryAdapter) ReadStock(context.Context, string) (syncing.ChannelStockSnapshot, error) {
	// A zero snapshot with an error is deliberately not a remote observation of zero units.
	return syncing.ChannelStockSnapshot{}, &syncing.RefusedError{Channel: "tiki", Reason: inventoryReadBlockReason}
}

func (*InventoryAdapter) RepairEnabled(context.Context, string) bool { return false }

var (
	_ syncing.Deliverer        = (*InventoryAdapter)(nil)
	_ syncing.StockReader      = (*InventoryAdapter)(nil)
	_ syncing.RepairCapability = (*InventoryAdapter)(nil)
)
