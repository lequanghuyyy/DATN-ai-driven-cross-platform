package shopify

import (
	"context"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

// SyncOrderTransition mirrors only the Core confirmation step to Shopify. Packing is still
// local preparation, shipping requires tracking and the existing fulfillment action, and
// delivery is a separate shipment event. The Core commit happens first; retries re-read
// Shopify and safely recover an acknowledged-but-unobserved progress mutation.
func (h *IntegrationHandler) SyncOrderTransition(ctx context.Context, order orders.Order) error {
	if order.ChannelCode != "shopify" || order.Status != "confirmed" {
		return nil
	}
	if !h.Config.Enabled || h.Adapter == nil || h.Repo == nil || h.Repo.pool == nil {
		return &ClientError{Code: "ORDER_PROGRESS_WRITE_DISABLED"}
	}
	service := shopifyFulfillmentService{Pool: h.Repo.pool, Adapter: h.Adapter, Location: h.Config.LocationGID}
	_, err := service.ReportProgress(ctx, order.ID)
	return err
}
