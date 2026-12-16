package onboarding

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func handoffInventoryBinding(ctx context.Context, tx pgx.Tx, t CutoverTarget) (HandoffInventoryBinding, error) {
	b := HandoffInventoryBinding{RemoteSKU: t.SKU}
	var raw []byte
	e := tx.QueryRow(ctx, `SELECT normalized FROM onboarding_variant_snapshots WHERE id=$1::uuid`, t.SnapshotID).Scan(&raw)
	if e != nil {
		return b, e
	}
	var v VariantSnapshot
	if e = json.Unmarshal(raw, &v); e != nil {
		return b, e
	}
	var meta map[string]string
	if e = json.Unmarshal(v.RawAllowed["source_metadata"], &meta); e != nil {
		return b, e
	}
	switch t.Platform {
	case "shopify":
		b.Scope = meta["inventory_item_gid"] + "|" + meta["selected_location_gid"]
		b.Policy = "tracked=" + meta["inventory_tracked"]
	case "woocommerce":
		b.Scope = t.VariantID
		b.Policy = meta["stock_mode"] + "|" + meta["backorders"]
	case "lazada":
		b.Scope = meta["warehouse_mode"]
		b.Policy = "fbl=" + meta["fbl"]
	case "tiki":
		b.RemoteSKU = meta["tiki_sku"]
		if e = tx.QueryRow(ctx, `SELECT warehouse_id FROM tiki_listing_metadata WHERE listing_id=$1::uuid`, t.ListingID).Scan(&b.Scope); e != nil {
			return b, e
		}
		b.Policy = meta["inventory_type"]
	default:
		return b, ErrOrderIdentity
	}
	if b.Scope == "" || b.Policy == "" {
		return b, ErrOrderIdentity
	}
	return b, nil
}
func handoffProductProof(v VariantSnapshot) (string, error) {
	var e error
	v, e = validateVariant(v)
	if e != nil {
		return "", e
	}
	var meta map[string]string
	if e = json.Unmarshal(v.RawAllowed["source_metadata"], &meta); e != nil {
		return "", e
	}
	for k := range meta {
		if strings.Contains(k, "quantity") {
			delete(meta, k)
		}
	}
	return sessionHash([]any{v.ProductID, v.VariantID, v.SKU, v.Title, v.Description, v.Status, v.Currency, v.Attributes, v.ImageURLs, v.Price, meta}), nil
}
func (w *HandoffWorker) saveRefresh(ctx context.Context, r *handoffRecord) error {
	tag, e := w.Service.pool.Exec(ctx, `UPDATE onboarding_cutover_executions SET data=$3,lease_until=clock_timestamp()+interval '45 seconds' WHERE id=$1::uuid AND lease_token=$2::uuid AND lease_until>clock_timestamp() AND status='RUNNING'`, r.View.ID, r.Token, handoffJSON(r.Data))
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	return nil
}
func (w *HandoffWorker) refresh(ctx context.Context, r *handoffRecord) error {
	if r.Data.SourceCycles == nil {
		r.Data.SourceCycles = map[string]int64{}
	}
	if r.RefreshTo == nil {
		var at time.Time
		e := w.Service.pool.QueryRow(ctx, `UPDATE onboarding_cutover_executions SET refresh_to=clock_timestamp() WHERE id=$1::uuid AND lease_token=$2::uuid RETURNING refresh_to`, r.View.ID, r.Token).Scan(&at)
		if e != nil {
			return e
		}
		r.RefreshTo = &at
	}
	intake := NewOrderIntake(w.Service.pool)
	for _, source := range r.Data.Sources {
		reader := w.Readers[source.Platform]
		if reader == nil {
			return fmt.Errorf("source reader unavailable")
		}
		scope := source
		scope.CutoverID = r.View.ID
		scope.CutoverLeaseToken = r.Token
		scope.To = *r.RefreshTo
		if e := w.guard(ctx, *r, false); e != nil {
			return e
		}
		if e := w.Provider.VerifyControl(ctx, w.scope(*r, false), r.Data.Control); e != nil {
			return e
		}
		caps, e := reader.Capabilities(ctx, scope)
		if e != nil {
			return e
		}
		if caps.Version != "1.0.0" || !caps.Orders || !caps.OrderDetail || !caps.VariantDetail {
			return ErrSessionUnavailable
		}
		capture, e := intake.CaptureStatus(ctx, r.Actor, source.SessionID, source.ScopeID)
		if e != nil {
			return e
		}
		if r.Data.SourceCycles[source.ScopeID] != capture.Cycle || !capture.LatestRefetched {
			capture, e = intake.BeginCapture(ctx, r.Actor, source.SessionID, source.ScopeID)
			if e != nil {
				return e
			}
			scope.From = capture.OverlapFrom
			for pages := 0; !capture.PagesComplete && !strings.HasPrefix(capture.Cursor, "handoff-detail"); pages++ {
				if pages >= 1000 {
					return ErrSessionInvalid
				}
				if e = w.guard(ctx, *r, false); e != nil {
					return e
				}
				page, err := reader.ReadOrders(ctx, scope, PageRequest{Cursor: capture.Cursor, Limit: 100})
				if err != nil {
					return err
				}
				if !page.PaginationVerified || page.InputCursor != capture.Cursor || !page.CoveredFrom.Equal(scope.From) || !page.CoveredTo.Equal(scope.To) {
					return ErrSessionStale
				}
				for i := range page.Orders {
					d := &page.Orders[i]
					if !sameReadScope(scope, *d) {
						return ErrOrderIdentity
					}
					d.Source = "polling"
					d.DeliveryKey = "handoff:" + sessionHash([]any{r.View.ID, capture.Cycle, capture.Cursor, d.Order.ExternalOrderID})
				}
				next := page.NextCursor
				if !page.More {
					next = "handoff-detail"
				}
				capture, e = intake.CatchupPage(ctx, r.Actor, source.SessionID, source.ScopeID, OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: capture.Cursor, NextCursor: next, Deliveries: page.Orders, nativePage: &page})
				if e != nil {
					return e
				}
				if e = w.saveRefresh(ctx, r); e != nil {
					return e
				}
			}
			if !capture.PagesComplete {
				capture, e = intake.refreshReadTarget(ctx, Lease{ActorID: r.Actor, SessionID: source.SessionID, ScopeID: source.ScopeID}, capture.Revision)
				if e != nil {
					return e
				}
				ids, e := intake.PendingReadbacks(ctx, r.Actor, source.SessionID, source.ScopeID, "", 100)
				if e != nil {
					return e
				}
				after := ""
				for len(ids) > 0 {
					ds := []OrderDelivery{}
					for _, id := range ids {
						if e = w.guard(ctx, *r, false); e != nil {
							return e
						}
						d, err := reader.ReadOrder(ctx, scope, id)
						if err != nil {
							return err
						}
						if !sameReadScope(scope, d) || d.Order.ExternalOrderID != id {
							return ErrOrderIdentity
						}
						d.Source = "polling"
						d.DeliveryKey = "handoff-detail:" + sessionHash([]any{r.View.ID, capture.Cycle, id})
						ds = append(ds, d)
					}
					after = ids[len(ids)-1]
					ids, e = intake.PendingReadbacks(ctx, r.Actor, source.SessionID, source.ScopeID, after, 100)
					if e != nil {
						return e
					}
					next := capture.Cursor + "x"
					if len(next) > 2000 {
						return ErrSessionInvalid
					}
					capture, e = intake.CatchupPage(ctx, r.Actor, source.SessionID, source.ScopeID, OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: capture.Cursor, NextCursor: next, Deliveries: ds})
					if e != nil {
						return e
					}
					if e = w.saveRefresh(ctx, r); e != nil {
						return e
					}
				}
				at, e := intake.ObservationTime(ctx)
				if e != nil {
					return e
				}
				capture, e = intake.CatchupPage(ctx, r.Actor, source.SessionID, source.ScopeID, OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: capture.Cursor, Done: true, ObservedAt: at})
				if e != nil {
					return e
				}
			}
			capture, e = intake.FinishCatchup(ctx, r.Actor, source.SessionID, source.ScopeID, capture.Revision, true)
			if e != nil {
				return e
			}
			if !capture.LatestRefetched || capture.HighSequence == nil {
				return ErrSessionStale
			}
			r.Data.SourceCycles[source.ScopeID] = capture.Cycle
			if e = w.saveRefresh(ctx, r); e != nil {
				return e
			}
		}
		for _, target := range handoffTargets(r.Data) {
			if target.ChannelID != source.ChannelID {
				continue
			}
			fresh, e := reader.ReadVariant(ctx, scope, target.ProductID, target.VariantID)
			if e != nil {
				return e
			}
			var raw []byte
			if e = w.Service.pool.QueryRow(ctx, `SELECT normalized FROM onboarding_variant_snapshots WHERE id=$1::uuid AND fingerprint=$2`, target.SnapshotID, target.Fingerprint).Scan(&raw); e != nil {
				return e
			}
			var old VariantSnapshot
			if e = json.Unmarshal(raw, &old); e != nil {
				return e
			}
			a, e := handoffProductProof(old)
			if e != nil {
				return e
			}
			b, e := handoffProductProof(fresh)
			if e != nil {
				return e
			}
			if a != b {
				return ErrSessionStale
			}
			observed, e := w.observe(ctx, *r, target, false)
			if e != nil {
				return e
			}
			recovery := false
			for _, q := range r.Data.RecoveryObserved[target.ListingID] {
				if q == observed.Quantity {
					recovery = true
				}
			}
			if !recovery && observed.Quantity != r.Data.InitialObserved[target.ListingID] && (target.Current == nil || observed.Quantity != *target.Current) {
				return ErrSessionStale
			}
			r.Data.InitialObserved[target.ListingID] = observed.Quantity
		}
	}
	return w.saveRefresh(ctx, r)
}
