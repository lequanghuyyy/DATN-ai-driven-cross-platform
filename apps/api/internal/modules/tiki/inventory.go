package tiki

import (
	"context"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
)

const (
	inventoryReadBlockReason  = channels.TikiInventoryReadBlocked
	inventoryWriteBlockReason = channels.TikiInventoryWriteBlocked
)

// InventoryAdapter delivers shared allocation commands to a verified seller warehouse.
type InventoryAdapter struct {
	repo   *Repository
	client *Client
}

func NewInventoryAdapter(repo *Repository, clients ...*Client) *InventoryAdapter {
	a := &InventoryAdapter{repo: repo}
	if len(clients) > 0 {
		a.client = clients[0]
	}
	return a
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
