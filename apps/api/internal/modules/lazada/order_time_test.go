package lazada

import (
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func TestOrderKeepsLazadaCreationTimeAcrossTimeZonesAndReplays(t *testing.T) {
	updated := time.Date(2026, 12, 10, 8, 20, 0, 0, time.UTC)
	header := orderHeader{ID: "531554400380318", CreatedAt: "2026-12-10 16:19:59 +0800", Currency: "VND"}
	first := makeOrderEvent("shop", "channel", header, updated, nil, orders.InboundCreated, "")
	want := time.Date(2026, 12, 10, 8, 19, 59, 0, time.UTC)
	if first.ExternalCreatedAt == nil || !first.ExternalCreatedAt.Equal(want) || !first.EventTimestamp.Equal(updated) {
		t.Fatalf("marketplace creation and update times were conflated: %+v", first)
	}
	header.CreatedAt = "2026-12-10T15:19:59+07:00"
	replay := makeOrderEvent("shop", "channel", header, updated, nil, orders.InboundCreated, "")
	if replay.EventID != first.EventID {
		t.Fatal("equivalent provider offsets changed event identity")
	}
	header.CreatedAt = ""
	legacy := makeOrderEvent("shop", "channel", header, updated, nil, orders.InboundCreated, "")
	if legacy.ExternalCreatedAt != nil || legacy.EventID == first.EventID {
		t.Fatal("creation evidence must not be guessed or conflict with an older event without it")
	}
}
