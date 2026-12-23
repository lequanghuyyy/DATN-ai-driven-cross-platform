//go:build integration

package orders

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestAliasLifecycleRetainsLedgerAfterCodesConverge(t *testing.T) {
	for _, kind := range []string{"core_becomes_seller", "external_becomes_core", "stale_different", "valid_active", "legacy_exact"} {
		t.Run(kind, func(t *testing.T) {
			d := testdb.New(t)
			f := testfixtures.NewAlias(t, d.Pool, "shopify", "")
			ctx := context.Background()
			if kind == "legacy_exact" {
				testfixtures.SQL(t, d.Pool, `DELETE FROM onboarding_catalog_identities WHERE listing_id=$1::uuid`, f.Listing)
				testfixtures.SQL(t, d.Pool, `UPDATE channel_listings SET external_sku=$2 WHERE id=$1::uuid`, f.Listing, f.CoreSKU)
				f.ExternalSKU = f.CoreSKU
			}
			f.Activate(t)
			s := NewInboundService(d.Pool)
			receive := func(t *testing.T, event CanonicalOrderEvent) InboundResult {
				t.Helper()
				raw, err := json.Marshal(event)
				if err != nil {
					t.Fatal(err)
				}
				out, err := s.Receive(ctx, aliasTrustedAdapter{}, raw)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			base := CanonicalOrderEvent{ShopID: f.Shop, ChannelID: f.Channel, EventType: InboundCreated, Source: "webhook", ExternalStatus: "open", EventTimestamp: time.Now().UTC().Add(-2 * time.Minute), Currency: "VND", ConnectionGeneration: "1", Lines: []CanonicalOrderLine{{ExternalProductID: f.ExternalProduct, ExternalVariantID: f.ExternalVariant, ExternalListingID: f.ExternalSKU, SKU: f.ExternalSKU, Quantity: 2}}}
			actions := []string{"cancel", "update", "update_progress", "payment"}
			created := map[string]InboundResult{}
			for _, action := range actions {
				event := base
				event.EventID, event.ExternalOrderID = "create-"+action, "ORDER-R1-"+action
				created[action] = receive(t, event)
				if created[action].Status != InboundProcessed || created[action].OrderID == "" {
					t.Fatal("initial active identity did not import", created[action])
				}
			}
			switch kind {
			case "core_becomes_seller":
				if _, err := products.NewService(d.Pool).UpdateVariant(ctx, f.Product, f.Variant, "alias-r1-rename", products.UpdateVariantRequest{SKU: &f.ExternalSKU, Reason: "Authored regression rename"}); err != nil {
					t.Fatal("Core rename via service", err)
				}
			case "external_becomes_core":
				testfixtures.SQL(t, d.Pool, `UPDATE channel_listings SET external_sku=$2 WHERE id=$1::uuid`, f.Listing, f.CoreSKU)
			case "stale_different":
				testfixtures.SQL(t, d.Pool, `UPDATE onboarding_catalog_identities SET connection_generation=connection_generation+1 WHERE listing_id=$1::uuid`, f.Listing)
			}
			valid := kind == "valid_active" || kind == "legacy_exact"
			var identity, equal bool
			if err := d.Pool.QueryRow(ctx, `SELECT listing_identity_verified(l.id),l.external_sku=v.sku FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id WHERE l.id=$1::uuid`, f.Listing).Scan(&identity, &equal); err != nil || identity != valid {
				t.Fatal("fixture did not exercise expected identity", identity, equal, err)
			}
			if (kind == "core_becomes_seller" || kind == "external_becomes_core") && !equal {
				t.Fatal("codes did not converge")
			}
			for _, action := range actions {
				t.Run(action, func(t *testing.T) {
					orderID := created[action].OrderID
					state := func() string {
						t.Helper()
						var raw []byte
						// Durable ingress quarantine is allowed; business rows, payment,
						// snapshots, inventory and stock outbox must not change.
						if err := d.Pool.QueryRow(ctx, `SELECT jsonb_build_array(
 (SELECT to_jsonb(o) FROM orders o WHERE id=$1::uuid),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM order_items x WHERE order_id=$1::uuid),
 (SELECT to_jsonb(b) FROM inventory_balances b WHERE variant_id=$2::uuid),
 (SELECT to_jsonb(x) FROM order_external_snapshots x WHERE order_id=$1::uuid),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM order_external_lines x WHERE order_id=$1::uuid),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM order_payment_observations x WHERE order_id=$1::uuid),
 (SELECT count(*) FROM sync_events))`, orderID, f.Variant).Scan(&raw); err != nil {
							t.Fatal(err)
						}
						return string(raw)
					}
					before := state()
					event := base
					event.ExternalOrderID, event.EventID = "ORDER-R1-"+action, "lifecycle-"+action
					event.EventTimestamp = base.EventTimestamp.Add(time.Minute)
					switch action {
					case "cancel":
						event.EventType, event.ExternalStatus, event.Reason, event.Lines = InboundCancelled, "cancelled", "Authored cancellation", nil
					case "update":
						event.EventType, event.ExternalStatus, event.CustomerName, event.Lines = InboundUpdated, "on_hold", "Authored update", nil
					case "update_progress":
						event.EventType, event.ExternalStatus, event.LifecycleTarget = InboundUpdated, "confirmed", "confirmed"
					case "payment":
						paid := "200"
						event.EventType, event.PaymentStatus, event.AmountPaid, event.Lines = InboundPaymentObserved, "paid", &paid, nil
					}
					if action == "payment" {
						// The historical ingress CHECK does not yet accept
						// payment_observed. Exercise its shared lifecycle guard
						// directly without changing that unrelated schema or
						// claiming that dedicated ingress event passed.
						tx, err := d.Pool.Begin(ctx)
						if err != nil {
							t.Fatal(err)
						}
						ready, err := inboundAliasLifecycleReady(ctx, tx, event)
						_ = tx.Rollback(ctx)
						if err != nil || ready != valid || state() != before {
							t.Fatal("payment lifecycle guard", ready, err, "business changed", state() != before)
						}
						// Payment fields also arrive on supported updated events.
						// Exercise that real ingress path, including its snapshot
						// and append-only payment observation, below.
						event.EventType = InboundUpdated
					}
					out := receive(t, event)
					if !valid {
						var reasonCode string
						if err := d.Pool.QueryRow(ctx, `SELECT COALESCE(reason_code,'') FROM inbound_order_events WHERE id=$1::uuid`, out.EventRecordID).Scan(&reasonCode); err != nil {
							t.Fatal(err)
						}
						if out.Status != InboundQuarantined || reasonCode != reasonMappingMissing || out.Reason != "approved external identity changed or is not active" || state() != before {
							t.Fatal("invalid ledger changed business state", out, "changed", state() != before)
						}
						return
					}
					if out.Status != InboundProcessed || state() == before {
						t.Fatal("valid active/legacy lifecycle did not progress", out)
					}
					var status, payment string
					var onHand int64
					if err := d.Pool.QueryRow(ctx, `SELECT o.status,b.on_hand,COALESCE(x.payment_status,'') FROM orders o JOIN inventory_balances b ON b.variant_id=$2::uuid JOIN order_external_snapshots x ON x.order_id=o.id WHERE o.id=$1::uuid`, orderID, f.Variant).Scan(&status, &onHand, &payment); err != nil {
						t.Fatal(err)
					}
					if action == "cancel" && (status != "cancelled" || onHand != 14) || action == "update_progress" && status != "confirmed" || action == "payment" && payment != "paid" {
						t.Fatal("valid lifecycle result", status, onHand, payment)
					}
				})
			}
		})
	}
}
