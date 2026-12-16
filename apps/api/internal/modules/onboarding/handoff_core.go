package onboarding

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

type handoffBlocked struct{ Code string }

func (e *handoffBlocked) Error() string { return e.Code }

type handoffOrder struct {
	History HistoricalOrder
	Source  ReadScope
}

func (s *HandoffService) orderGroups(ctx context.Context, tx pgx.Tx, d handoffData) ([]handoffOrder, error) {
	ids := map[string]bool{}
	variants := map[string]bool{}
	for _, r := range d.Rows {
		variants[r.VariantID] = true
		for _, o := range r.Obligations {
			ids[o.RegistryID] = true
		}
	}
	keys := []string{}
	for id := range ids {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	out := []handoffOrder{}
	for _, id := range keys {
		h, e := loadHistoricalOrder(ctx, tx, id)
		if e != nil {
			return nil, e
		}
		if h.Order == nil || !historicalLinesComplete(*h.Order) || h.Order.State != "open" {
			return nil, &handoffBlocked{"ORDER_LINES_OR_STATE_UNVERIFIED"}
		}
		if len(h.Order.Refunds) > 0 {
			return nil, &handoffBlocked{"PENDING_REFUND_REQUIRES_RECONCILIATION"}
		}
		var channel string
		if e = tx.QueryRow(ctx, `SELECT a.channel_id::text FROM external_order_registry r JOIN external_order_accounts a ON a.id=r.account_id WHERE r.id=$1::uuid`, id).Scan(&channel); e != nil {
			return nil, e
		}
		var source ReadScope
		for _, src := range d.Sources {
			if src.ChannelID == channel {
				source = src
			}
		}
		if source.ChannelID == "" {
			return nil, ErrOrderIdentity
		}
		if source.Platform == "tiki" && !s.AllowTikiImport {
			return nil, &handoffBlocked{"TIKI_ORDER_IMPORT_DISABLED"}
		}
		for _, l := range h.Order.Lines {
			v := h.VerifiedLines["native:"+l.ID]
			if !variants[v] {
				return nil, &handoffBlocked{"MIXED_SCOPE_ORDER"}
			}
			if h.CoreOrderID == "" && (l.Fulfilled == nil || l.Cancelled == nil || *l.Fulfilled != 0 || *l.Cancelled != 0) {
				return nil, &handoffBlocked{"PARTIAL_ORDER_REQUIRES_RECONCILIATION"}
			}
			if h.CoreOrderID == "" && (l.UnitPrice == nil || l.LineTotal == nil || h.Order.Total == nil) {
				return nil, &handoffBlocked{"ORDER_PRICE_EVIDENCE_MISSING"}
			}
		}
		out = append(out, handoffOrder{h, source})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Source.ChannelID+"|"+a.History.Order.ExternalOrderID < b.Source.ChannelID+"|"+b.History.Order.ExternalOrderID
	})
	return out, nil
}

type handoffOwnedRecorder struct {
	tx pgx.Tx
	id string
}

func (r handoffOwnedRecorder) Record(ctx context.Context, e outbox.Event) error {
	if e.VariantID == "" || e.SKU == "" || e.Version < 0 {
		return outbox.ErrInvalidEvent
	}
	row, err := dbgen.New(r.tx).AppendEvent(ctx, dbgen.AppendEventParams{ChannelID: pgtype.Text{String: e.ChannelID, Valid: e.ChannelID != ""}, VariantID: e.VariantID, SKU: e.SKU, Operation: e.Operation, Source: e.Source, Before: handoffJSON(e.Before), After: handoffJSON(e.After), Version: e.Version, CorrelationID: pgtype.Text{String: e.CorrelationID, Valid: e.CorrelationID != ""}})
	if err != nil {
		return err
	}
	_, err = r.tx.Exec(ctx, `UPDATE sync_events SET cutover_execution_id=$2::uuid WHERE id=$1`, row.ID, r.id)
	return err
}

type handoffAdapter struct{}

func (handoffAdapter) Normalize(raw []byte) (orders.CanonicalOrderEvent, error) {
	var e orders.CanonicalOrderEvent
	if err := json.Unmarshal(raw, &e); err != nil {
		return e, err
	}
	return e, orders.ValidateCanonicalOrderEvent(e)
}

type handoffAdoptionGate struct {
	worker *HandoffWorker
	r      handoffRecord
	order  handoffOrder
}

func (g handoffAdoptionGate) Prepare(context.Context, orders.CanonicalOrderEvent) error {
	return ErrSessionForbidden
}
func (g handoffAdoptionGate) CaptureTx(ctx context.Context, tx pgx.Tx, e orders.CanonicalOrderEvent) (bool, string, error) {
	if err := g.worker.authorized(ctx, tx, g.r); err != nil {
		return false, "", err
	}
	if e.ShopID != g.r.View.ShopID || e.ChannelID != g.order.Source.ChannelID || e.ExternalOrderID != g.order.History.Order.ExternalOrderID || e.EventID != "cutover:"+g.order.History.RegistryID {
		return false, "", ErrOrderIdentity
	}
	var okay bool
	err := tx.QueryRow(ctx, `SELECT latest_observation_id=$2::uuid AND core_order_id IS NULL AND disposition<>'RECONCILE' FROM external_order_registry WHERE id=$1::uuid`, g.order.History.RegistryID, g.order.History.ObservationID).Scan(&okay)
	return okay, "CUTOVER_EVIDENCE_CHANGED", err
}
func (g handoffAdoptionGate) LinkCoreTx(ctx context.Context, tx pgx.Tx, e orders.CanonicalOrderEvent, core string) error {
	return NewOrderIntake(g.worker.Service.pool).LinkCoreTx(ctx, tx, e, core)
}

// Only the reviewed adoption gate can admit an inactive mapping in this Core
// transaction. The ordinary inbound gate never implements this capability.
func (g handoffAdoptionGate) ApprovedListingTx(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	if err := g.worker.authorized(ctx, tx, g.r); err != nil {
		return false, err
	}
	for _, t := range handoffTargets(g.r.Data) {
		if t.ListingID == id && t.ChannelID == g.order.Source.ChannelID {
			var okay bool
			err := tx.QueryRow(ctx, `SELECT listing_identity_verified(id) FROM channel_listings WHERE id=$1::uuid`, id).Scan(&okay)
			return okay, err
		}
	}
	return false, nil
}
func handoffCanonical(o handoffOrder) orders.CanonicalOrderEvent {
	h := o.History.Order
	e := orders.CanonicalOrderEvent{ShopID: o.Source.ShopID, ChannelID: o.Source.ChannelID, ExternalOrderID: h.ExternalOrderID, ExternalOrderNumber: h.OrderNumber, ExternalCreatedAt: h.CreatedAt, ExternalRevision: h.Revision, EventID: "cutover:" + o.History.RegistryID, EventType: orders.InboundCreated, ExternalStatus: h.Status, Source: "polling", EventTimestamp: h.SourceAt, ExternalUpdatedAt: &h.SourceAt, ConnectionGeneration: strconv.FormatInt(o.Source.Generation, 10), Currency: h.Currency, MarketplaceTotal: h.Total, PaymentStatus: h.PaymentStatus, ItemsSubtotal: h.Amounts["subtotal"], DiscountTotal: h.Amounts["discount"], ShippingTotal: h.Amounts["shipping"], TaxTotal: h.Amounts["tax"], ExtraCharges: h.Amounts["extra"], AmountPaid: h.Amounts["paid"], AmountDue: h.Amounts["due"]}
	for _, l := range h.Lines {
		e.Lines = append(e.Lines, orders.CanonicalOrderLine{ExternalLineID: l.ID, ExternalProductID: l.ProductID, ExternalVariantID: l.VariantID, ExternalListingID: l.ListingID, ExternalSKU: l.SKU, SKU: l.SKU, Quantity: l.Quantity, OriginalUnitPrice: l.UnitPrice, FinalLineTotal: l.LineTotal, DiscountTotal: l.DiscountTotal, TaxTotal: l.TaxTotal})
	}
	return e
}
func (w *HandoffWorker) applyCore(ctx context.Context, r handoffRecord) error {
	if e := w.verifyDecreases(ctx, r, ""); e != nil {
		return e
	}
	tx, e := w.Service.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if e = w.authorized(ctx, tx, r); e != nil {
		return e
	}
	groups, e := w.Service.orderGroups(ctx, tx, r.Data)
	if e != nil {
		return e
	}
	for _, o := range groups {
		d := OrderDelivery{ShopID: o.Source.ShopID, ChannelID: o.Source.ChannelID, Order: *o.History.Order}
		if e = lockOrder(ctx, tx, d); e != nil {
			return e
		}
	}
	for _, src := range r.Data.Sources {
		if _, e = orderAccount(ctx, tx, OrderDelivery{ShopID: src.ShopID, ChannelID: src.ChannelID, Environment: src.Environment, AccountKey: src.AccountKey, Generation: src.Generation}); e != nil {
			return e
		}
	}
	for _, o := range groups {
		var obs string
		if e = tx.QueryRow(ctx, `SELECT latest_observation_id::text FROM external_order_registry WHERE id=$1::uuid FOR UPDATE`, o.History.RegistryID).Scan(&obs); e != nil {
			return e
		}
		if obs != o.History.ObservationID {
			return ErrSessionStale
		}
	}
	for _, row := range r.Data.Rows {
		if _, e = tx.Exec(ctx, `SELECT 1 FROM inventory_balances WHERE variant_id=$1::uuid FOR UPDATE`, row.VariantID); e != nil {
			return e
		}
	}
	for _, row := range r.Data.Rows {
		if _, e = tx.Exec(ctx, `SELECT v.id FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.id=$1::uuid FOR SHARE OF v,p NOWAIT`, row.VariantID); e != nil {
			return e
		}
	}
	if e = w.authorized(ctx, tx, r); e != nil {
		return e
	}
	var clock pgtype.Timestamptz
	if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&clock); e != nil {
		return e
	}
	loaded, e := loadCutover(ctx, tx, r.View.SessionID, r.Data.Input, clock.Time)
	if e != nil {
		return e
	}
	if sessionHash(loaded.Rows) != r.Expected {
		return ErrSessionStale
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{User: auth.User{ID: r.Actor, Role: auth.RoleAdmin}})
	factory := func(*dbgen.Queries) outbox.Recorder { return handoffOwnedRecorder{tx, r.View.ID} }
	if !r.View.CoreApplied {
		for _, row := range r.Data.Rows {
			if row.Managed {
				continue
			}
			var count CutoverCount
			for _, c := range r.Data.Input.Counts {
				if c.VariantID == row.VariantID {
					count = c
				}
			}
			if count.PhysicalCount == nil {
				return ErrSessionStale
			}
			baseline := *count.PhysicalCount - count.UnavailableNonOrder
			if baseline < 0 || baseline > 2147483647 {
				return ErrSessionInvalid
			}
			version, e := revisionNumber(row.InventoryVersion)
			if e != nil {
				return e
			}
			if baseline > 0 {
				_, e = inventory.NewAdjustService(w.Service.pool).WithEvents(factory).AdjustTx(ctx, tx, "cutover:"+r.View.ID+":"+row.VariantID, inventory.AdjustRequest{SKU: row.SKU, Delta: int32(baseline), ExpectedVersion: version, Reason: "Reviewed onboarding physical count " + r.View.ID})
				if e != nil {
					return e
				}
			}
		}
		for _, o := range groups {
			kind := "ALREADY_ACCOUNTED"
			core := o.History.CoreOrderID
			if core == "" {
				kind = "CREATED"
				svc := orders.NewInboundService(w.Service.pool).WithEvents(factory).WithOrderIntake(handoffAdoptionGate{w, r, o})
				if o.Source.Platform == "tiki" {
					var fp string
					if e = tx.QueryRow(ctx, `SELECT credential_fingerprint FROM tiki_connections WHERE channel_id=$1::uuid`, o.Source.ChannelID).Scan(&fp); e != nil {
						return e
					}
					svc = svc.WithTikiOrderImport(w.Service.AllowTikiImport, fp)
				}
				event := handoffCanonical(o)
				result, err := svc.ReceiveTx(ctx, tx, handoffAdapter{}, handoffJSON(event))
				if err != nil {
					return err
				}
				if result.Status != orders.InboundProcessed || result.OrderID == "" {
					return fmt.Errorf("reviewed order not adopted: %s", result.Reason)
				}
				core = result.OrderID
			}
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_cutover_order_receipts(registry_id,execution_id,observation_id,core_order_id,kind) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5) ON CONFLICT(registry_id) DO NOTHING`, o.History.RegistryID, r.View.ID, o.History.ObservationID, core, kind)
			if e != nil {
				return e
			}
		}
	}
	for _, row := range r.Data.Rows {
		for _, t := range row.Targets {
			if t.InWriteScope {
				_, e = tx.Exec(ctx, `INSERT INTO onboarding_order_scope_ownership(channel_id,variant_id,listing_id,execution_id,account_key,environment,connection_generation,external_product_id,external_variant_id,external_sku) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10) ON CONFLICT(channel_id,variant_id) DO UPDATE SET execution_id=excluded.execution_id,account_key=excluded.account_key,environment=excluded.environment,connection_generation=excluded.connection_generation WHERE onboarding_order_scope_ownership.listing_id=excluded.listing_id`, t.ChannelID, row.VariantID, t.ListingID, r.View.ID, t.AccountKey, sourceEnvironment(r.Data, t.ChannelID), t.Generation, t.ProductID, t.VariantID, t.SKU)
				if e != nil {
					return e
				}
			}
		}
	}
	// Keep old quota values and allocation revisions. Only advance their Core
	// epoch to the atomically committed balance; no outside channel write occurs.
	for _, row := range r.Data.Rows {
		for _, t := range row.Targets {
			if !t.InWriteScope && t.Current != nil {
				_, e = tx.Exec(ctx, `UPDATE channel_listings SET target_version=b.version FROM inventory_balances b WHERE channel_listings.id=$1::uuid AND b.variant_id=channel_listings.variant_id AND target_quantity IS NOT DISTINCT FROM $2::bigint`, t.ListingID, *t.Current)
				if e != nil {
					return e
				}
			}
		}
	}
	loaded, e = loadCutover(ctx, tx, r.View.SessionID, r.Data.Input, clock.Time)
	if e != nil {
		return e
	}
	for i, row := range loaded.Rows {
		if !row.Reviewable || row.CurrentOnHand != r.Data.Rows[i].ProjectedOnHand || row.ProjectedATS != r.Data.Rows[i].ProjectedATS {
			return ErrSessionStale
		}
	}
	r.Data.Rows = loaded.Rows
	_, e = tx.Exec(ctx, `UPDATE onboarding_cutover_executions SET phase='INCREASE',status='QUEUED',core_applied_at=COALESCE(core_applied_at,clock_timestamp()),data=$3,expected_rows_hash=$4,lease_token=NULL,lease_until=NULL,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1::uuid AND lease_token=$2::uuid`, r.View.ID, r.Token, handoffJSON(r.Data), sessionHash(loaded.Rows))
	if e != nil {
		return e
	}
	if e = handoffAudit(ctx, tx, r.View.ID, r.Actor, "CORE_APPLIED", map[string]any{"already_applied": r.View.CoreApplied, "rows": loaded.Rows}); e != nil {
		return e
	}
	if e = w.boundary("BEFORE_CORE_COMMIT"); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

func handoffCoreProof(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	var raw []byte
	e := tx.QueryRow(ctx, `SELECT jsonb_build_array(to_jsonb(v),to_jsonb(p)) FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.id=$1::uuid`, id).Scan(&raw)
	if e != nil {
		return "", e
	}
	return sessionHash(raw), nil
}

func sourceEnvironment(d handoffData, channel string) string {
	for _, s := range d.Sources {
		if s.ChannelID == channel {
			return s.Environment
		}
	}
	return ""
}
