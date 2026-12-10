package lazada

import (
	"context"
	"errors"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type failingOrderInbound struct {
	orders.InboundCommands
	err error
}

func (f failingOrderInbound) Receive(context.Context, orders.ChannelAdapter, []byte) (orders.InboundResult, error) {
	return orders.InboundResult{}, f.err
}

func TestInvalidRemoteOrderDoesNotStopOtherImports(t *testing.T) {
	poller := &OrderPoller{Inbound: failingOrderInbound{err: orders.ErrValidation}}
	result, err := poller.receive(context.Background(), orders.CanonicalOrderEvent{})
	if err != nil || result.Status != orders.InboundQuarantined || result.Reason != "ORDER_DATA_INVALID" {
		t.Fatalf("invalid order was not quarantined: result=%+v error=%v", result, err)
	}
}

func TestOrderImportStillStopsForStorageFailures(t *testing.T) {
	failure := errors.New("database unavailable")
	poller := &OrderPoller{Inbound: failingOrderInbound{err: failure}}
	if _, err := poller.receive(context.Background(), orders.CanonicalOrderEvent{}); !errors.Is(err, failure) {
		t.Fatalf("storage failure was swallowed: %v", err)
	}
}
