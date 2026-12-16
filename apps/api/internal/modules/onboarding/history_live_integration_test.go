//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestHistoricalIdentityCannotSellAgainWithFlagOnOrOff(t *testing.T) {
	for _, state := range []string{"closed", "open"} {
		t.Run(state, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			product := testfixtures.ID(t, f.db.Pool, `INSERT INTO products(name,status,is_active,currency) VALUES('Existing live Core','active',true,'VND') RETURNING id::text`)
			sku := "HISTORY-LIVE"
			variant := testfixtures.ID(t, f.db.Pool, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,$2,'BLACK','M',100) RETURNING id::text`, product, sku)
			mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,50,0,0,7)`, variant)
			mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_variant_id,listed,allocation_state) VALUES($1::uuid,$2::uuid,$3,'old-variant',true,'participating')`, f.woo, variant, sku)
			se := f.create(t, f.woo)
			id := "HIST-" + state
			n := &historyNative{f: f}
			n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
				d := historyDelivery(s, id)
				d.Order.State = state
				for i := range d.Order.Lines {
					d.Order.Lines[i].VariantID = "old-variant"
					d.Order.Lines[i].ProductID = ""
					d.Order.Lines[i].ListingID = sku
					d.Order.Lines[i].SKU = sku
					if state == "open" {
						d.Order.Status = "pending"
						d.Order.Lines[i].Status = "pending"
						d.Order.Lines[i].Fulfilled = orderQuantity(0)
						d.Order.Lines[i].Cancelled = orderQuantity(0)
					}
				}
				return historyPage(s, p, d), nil
			}
			history := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
			before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
			job := historyStart(t, f, history, se, se.Scopes[0].ID, "live-fence")
			if job.Status != "COMPLETE" {
				t.Fatal(job)
			}
			for _, mode := range []string{"enabled", "disabled"} {
				t.Run(mode, func(t *testing.T) {
					gate := NewOrderIntake(f.db.Pool)
					if mode == "disabled" {
						gate = NewHistoricalOrderIntake(f.db.Pool)
					}
					inbound := orders.NewInboundService(f.db.Pool).WithOrderIntake(gate)
					for _, path := range []string{"receive", "receive_tx"} {
						event := authoredCanonical(f, f.woo, id)
						event.EventID = "live-" + mode + "-" + path
						event.Lines[0].ExternalListingID = sku
						var result orders.InboundResult
						var e error
						if path == "receive" {
							result, e = receiveAuthored(t, inbound, event)
						} else {
							raw, _ := json.Marshal(event)
							tx, err := f.db.Pool.Begin(ctx)
							if err != nil {
								t.Fatal(err)
							}
							result, e = inbound.ReceiveTx(ctx, tx, authoredCanonicalAdapter{}, raw)
							if e == nil {
								e = tx.Commit(ctx)
							}
							rollbackSession(tx)
						}
						if e != nil || result.Status != orders.InboundQuarantined || result.Reason != "UNADOPTED_SCOPE" {
							t.Fatal("history replay reached sale", path, result, e)
						}
					}
				})
			}
			if orderCount(t, f, "orders") != 0 || testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
				t.Fatal("history created Core sale/reservation/outbox")
			}
			// With the feature off, a different live identity retains legacy behavior.
			inbound := orders.NewInboundService(f.db.Pool).WithOrderIntake(NewHistoricalOrderIntake(f.db.Pool))
			event := authoredCanonical(f, f.woo, "UNRELATED-LIVE")
			event.Lines[0].ExternalListingID = sku
			created, e := receiveAuthored(t, inbound, event)
			if e != nil || created.Status != orders.InboundProcessed {
				t.Fatal("unrelated live order blocked", created, e)
			}
			id = "UNRELATED-LIVE"
			ownedJob := historyStart(t, f, history, se, se.Scopes[0].ID, "owned-core-history")
			if ownedJob.Status != "COMPLETE" {
				t.Fatal(ownedJob)
			}
			// Already-owned Core orders keep their legitimate live lifecycle; import
			// itself never moved that order or sold the line a second time.
			progress := event
			progress.EventID = "owned-progress"
			progress.EventType = orders.InboundUpdated
			progress.LifecycleTarget = "confirmed"
			progress.ExternalStatus = "confirmed"
			progress.EventTimestamp = event.EventTimestamp.Add(time.Second)
			updated, e := receiveAuthored(t, inbound, progress)
			if e != nil || updated.Status != orders.InboundProcessed {
				t.Fatal("owned live order blocked", updated, e)
			}
			var onHand int64
			var status string
			if e = f.db.Pool.QueryRow(ctx, `SELECT b.on_hand,o.status FROM inventory_balances b JOIN orders o ON o.id=$2::uuid WHERE b.variant_id=$1::uuid`, variant, created.OrderID).Scan(&onHand, &status); e != nil || onHand != 48 || status != "confirmed" || orderCount(t, f, "orders") != 1 {
				t.Fatal(onHand, status, e)
			}
		})
	}
}
