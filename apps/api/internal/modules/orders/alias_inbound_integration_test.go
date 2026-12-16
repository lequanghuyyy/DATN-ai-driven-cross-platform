//go:build integration

package orders

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasInboundUsesNativeIdentityAndKeepsCoreSKU(t *testing.T) {
	for _, platform := range []string{"shopify", "woocommerce", "lazada"} {
		t.Run(platform, func(t *testing.T) {
			d := testdb.New(t)
			f := testfixtures.NewAlias(t, d.Pool, platform, "")
			ctx := context.Background()
			s := NewInboundService(d.Pool)
			event := CanonicalOrderEvent{ShopID: f.Shop, ChannelID: f.Channel, ExternalOrderID: "ORDER-18", EventID: "alias-inactive", EventType: InboundCreated, ExternalStatus: "open", EventTimestamp: time.Now().UTC(), Currency: "VND", ConnectionGeneration: "1", Lines: []CanonicalOrderLine{{ExternalProductID: f.ExternalProduct, ExternalVariantID: f.ExternalVariant, ExternalListingID: f.ExternalSKU, SKU: f.ExternalSKU, Quantity: 2}}}
			receive := func(e CanonicalOrderEvent) InboundResult {
				t.Helper()
				body, _ := json.Marshal(e)
				out, err := s.Receive(ctx, SimulatorAdapter{}, body)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			if out := receive(event); out.Status != InboundQuarantined {
				t.Fatal("inactive alias impacted business", out)
			}
			f.Activate(t)
			for _, kind := range []string{"unknown_product", "unknown_variant", "reused_sku", "sku_only", "wrong_generation", "missing_observed_sku"} {
				t.Run(kind, func(t *testing.T) {
					e := event
					e.EventID = "alias-" + kind
					e.ExternalOrderID = "ORDER-" + kind
					e.Lines = append([]CanonicalOrderLine{}, event.Lines...)
					switch kind {
					case "missing_observed_sku":
						e.Lines[0].ExternalListingID = ""
						e.Lines[0].SKU = ""
					case "wrong_generation":
						e.ConnectionGeneration = "2"
					case "unknown_product":
						e.Lines[0].ExternalProductID = "wrong"
					case "unknown_variant":
						e.Lines[0].ExternalVariantID = "wrong"
					case "reused_sku":
						e.Lines[0].ExternalListingID = "REUSED"
					case "sku_only":
						e.Lines[0].ExternalProductID = ""
						e.Lines[0].ExternalVariantID = ""
					}
					if out := receive(e); out.Status != InboundQuarantined {
						t.Fatal("fell back from ID to SKU", out)
					}
				})
			}
			event.EventID = "alias-valid"
			out := receive(event)
			if out.Status != InboundProcessed || out.OrderID == "" {
				t.Fatal(out)
			}
			var sku string
			var qty int64
			if e := d.Pool.QueryRow(ctx, `SELECT sku,quantity FROM order_items WHERE order_id=$1::uuid`, out.OrderID).Scan(&sku, &qty); e != nil || sku != f.CoreSKU || qty != 2 {
				t.Fatal("order did not use canonical Core SKU", sku, qty, e)
			}
			var onHand int64
			_ = d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, f.Variant).Scan(&onHand)
			cancel := event
			cancel.EventID = "alias-cancel-stale"
			cancel.EventType = InboundCancelled
			cancel.Reason = "authored cancellation"
			cancel.Lines = nil
			testfixtures.SQL(t, d.Pool, `UPDATE onboarding_catalog_identities SET connection_generation=connection_generation+1 WHERE listing_id=$1::uuid`, f.Listing)
			if result := receive(cancel); result.Status != InboundQuarantined {
				t.Fatal("stale alias canceled Core order", result)
			}
			var unchanged int64
			_ = d.Pool.QueryRow(ctx, `SELECT on_hand FROM inventory_balances WHERE variant_id=$1::uuid`, f.Variant).Scan(&unchanged)
			if unchanged != onHand {
				t.Fatal("stale cancellation changed stock")
			}
		})
	}
}

type aliasTrustedAdapter struct{}

func (aliasTrustedAdapter) Normalize(raw []byte) (CanonicalOrderEvent, error) {
	var event CanonicalOrderEvent
	e := json.Unmarshal(raw, &event)
	if e == nil {
		e = ValidateCanonicalOrderEvent(event)
	}
	return event, e
}
func TestAliasTikiInboundKeepsBothNativeCodes(t *testing.T) {
	d := testdb.New(t)
	f := testfixtures.NewAlias(t, d.Pool, "tiki", "authored-fingerprint")
	ctx := context.Background()
	testfixtures.SQL(t, d.Pool, `INSERT INTO tiki_order_queues(channel_id,queue_code,generation,credential_fingerprint,seller_sid,enabled,approved_by) VALUES($1::uuid,gen_random_uuid(),1,'authored-fingerprint','fixture-sid',true,$2::uuid)`, f.Channel, f.Actor)
	s := NewInboundService(d.Pool).WithTikiOrderImport(true, "authored-fingerprint")
	event := CanonicalOrderEvent{ShopID: f.Shop, ChannelID: f.Channel, ExternalOrderID: "100018", EventID: "alias-tiki-inactive", EventType: InboundCreated, Source: "polling", ExternalStatus: "open", EventTimestamp: time.Now().UTC(), Currency: "VND", ConnectionGeneration: "1", Lines: []CanonicalOrderLine{{ExternalProductID: "100", ExternalVariantID: "100", ExternalSKU: "TK-18", Quantity: 2}}}
	receive := func(event CanonicalOrderEvent) InboundResult {
		t.Helper()
		raw, _ := json.Marshal(event)
		out, e := s.Receive(ctx, aliasTrustedAdapter{}, raw)
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	if out := receive(event); out.Status != InboundQuarantined {
		t.Fatal("inactive Tiki alias imported", out)
	}
	f.Activate(t)
	bad := event
	bad.EventID = "alias-tiki-reused"
	bad.Lines = append([]CanonicalOrderLine{}, event.Lines...)
	bad.Lines[0].ExternalSKU = "TK-REUSED"
	if out := receive(bad); out.Status != InboundQuarantined {
		t.Fatal("wrong Tiki SKU accepted", out)
	}
	event.EventID = "alias-tiki-valid"
	out := receive(event)
	if out.Status != InboundProcessed {
		t.Fatal(out)
	}
	var sku string
	if e := d.Pool.QueryRow(ctx, `SELECT sku FROM order_items WHERE order_id=$1::uuid`, out.OrderID).Scan(&sku); e != nil || sku != f.CoreSKU {
		t.Fatal("seller/native SKU used as Core SKU", sku, e)
	}
}
