package orders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

type Service struct {
	pool *pgxpool.Pool
	// events builds the outbox for a transaction handle; nil means no outbox. See the same
	// field on reservations.Service — it is a factory over the transaction rather than a
	// recorder over the pool for the same reason.
	events func(*dbgen.Queries) outbox.Recorder
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// WithEvents returns a copy of the service that records every stock change it makes.
func (s *Service) WithEvents(factory func(*dbgen.Queries) outbox.Recorder) *Service {
	if s == nil {
		return nil
	}
	copied := *s
	copied.events = factory
	return &copied
}

// Create sells every line of a cart inside ONE transaction.
//
// Why not call reservations.Service.Reserve/Sell per line? Each of those opens its own
// transaction and commits on its own. Two transactions that lock balances in different
// orders deadlock, and a half-committed cart sells lines the customer never paid for.
// Everything below therefore shares a single pgx.Tx.
//
// Lock safety:
//   - Every balance lock is taken by TxEngine in ascending variant_id order, so two
//     concurrent multi-line orders cannot hold each other's locks in opposite directions.
//   - The order row is created inside this transaction and is invisible to everyone else,
//     so it cannot participate in a lock cycle.
//   - reservations.order_id has no foreign key to orders, so there is no cycle through
//     reservations either.
func (s *Service) Create(ctx context.Context, key string, input CreateRequest) (Order, error) {
	if s == nil || s.pool == nil {
		return Order{}, ErrUnavailable
	}
	input, err := input.normalized()
	if err != nil {
		return Order{}, err
	}
	// This public endpoint is the till checkout. Marketplace imports use the private
	// InboundService path, which supplies its own source identity.
	if input.ChannelCode != "pos" {
		return Order{}, ErrValidation
	}
	principal, authenticated := auth.PrincipalFromContext(ctx)
	if input.DiscountMinor > 0 && (!authenticated || principal.Role != auth.RoleAdmin || !validUUID(principal.ID)) {
		return Order{}, ErrUnauthorized
	}
	if input.PaymentMethod != "" && (!authenticated || !validUUID(principal.ID)) {
		return Order{}, ErrUnauthorized
	}
	hash, err := fingerprint(input)
	if err != nil {
		return Order{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Order{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	// The claim is inserted FIRST. A unique conflict waits for the winning transaction,
	// so a committed order can never exist without its stock movement, or vice versa.
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: "order", RequestKey: key, Fingerprint: hash,
		// A sale is its own explanation — the order and its items are the record — so there
		// is no operator justification to store here. Empty becomes SQL NULL rather than "",
		// because inventory_commands_reason_not_blank treats those differently on purpose.
		Reason: "",
	})
	if err != nil {
		return Order{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: "order", RequestKey: key})
		if err != nil {
			return Order{}, err
		}
		if saved.Fingerprint != hash {
			return Order{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 201 {
			return Order{}, inventory.ErrInconsistent
		}
		replayed, err := decodeOrder(saved.Response)
		if errors.Is(err, ErrDuplicateReference) {
			// Not an inconsistency: the reference is taken by a real, committed order that
			// this replay never reached. Saying so is the only honest answer — it tells the
			// caller their number collided, rather than that storage needs reconciliation.
			return Order{}, ErrDuplicateReference
		}
		return replayed, err
	}

	order, err := s.sell(ctx, tx, q, input, key)
	if err != nil {
		return Order{}, err
	}
	// Stored and returned as the SAME bytes. A replay has to be able to reproduce the
	// original response exactly, and the cheapest way to guarantee that is never to derive
	// one from the other. DecodeOrder re-checks the id on the way back out, so the
	// invariant is asserted rather than assumed.
	body, err := json.Marshal(order)
	if err != nil {
		return Order{}, err
	}
	replayed, err := decodeOrder(body)
	if err != nil {
		return Order{}, err
	}
	order = replayed
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "order", RequestKey: key, HttpStatus: 201, Response: body,
	})
	if err != nil {
		return Order{}, err
	}
	if changed != 1 {
		return Order{}, inventory.ErrInconsistent
	}
	// A commit failure is ambiguous. The caller must retry with the SAME key only.
	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}
	return order, nil
}

func (s *Service) sell(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, input CreateRequest, requestKey string) (Order, error) {
	return s.sellWithIdentity(ctx, tx, q, input, pgtype.Text{}, pgtype.Text{}, outbox.SourcePOS, requestKey)
}

func channelIDForOrder(order Order) string {
	if order.ChannelID == nil {
		return ""
	}
	return *order.ChannelID
}

func (s *Service) sellWithIdentity(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, input CreateRequest, shopID, channelID pgtype.Text, source, requestKey string) (Order, error) {
	// Resolve SKUs to variants WITHOUT locking. Balances are locked afterwards in a
	// single ascending sweep; locking here would be a second, unordered lock pass.
	type line struct {
		variantID string
		sku       string
		name      string
		price     int64
		currency  string
		quantity  int64
	}
	resolved := make([]line, 0, len(input.Lines))
	for _, l := range input.Lines {
		row, err := q.ResolveOrderVariant(ctx, l.SKU)
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, inventory.ErrNotFound
		}
		if err != nil {
			return Order{}, err
		}
		if !row.IsActive {
			return Order{}, ErrStateConflict
		}
		if !row.PriceMinor.Valid {
			return Order{}, ErrStateConflict
		}
		resolved = append(resolved, line{
			variantID: row.VariantID, sku: row.SKU, name: row.ProductName,
			price: row.PriceMinor.Int64, currency: row.Currency, quantity: l.Quantity,
		})
	}
	// All lines must share one currency: a single order total cannot mix them.
	currency := resolved[0].currency
	for _, l := range resolved {
		if l.currency != currency {
			return Order{}, ErrValidation
		}
	}

	created, err := q.InsertOrder(ctx, dbgen.InsertOrderParams{
		Reference:     input.Reference,
		ExternalID:    nullableText(input.ExternalID),
		ChannelCode:   input.ChannelCode,
		CustomerName:  nullableText(input.CustomerName),
		CustomerPhone: nullableText(input.CustomerPhone),
		Currency:      currency,
		ShopID:        shopID,
		ChannelID:     channelID,
	})
	if duplicateReference(err) {
		return Order{}, ErrDuplicateReference
	}
	if err != nil {
		return Order{}, err
	}
	orderID := created.ID

	if input.ChannelCode == "pos" {
		if input.DeliveryMethod == "" {
			input.DeliveryMethod = "Mua tại quầy"
		}
		if input.RecipientName == "" && input.CustomerName != "" {
			input.RecipientName = input.CustomerName
		}
		if input.RecipientPhone == "" && input.CustomerPhone != "" {
			input.RecipientPhone = input.CustomerPhone
		}
	}

	if _, err = tx.Exec(ctx, `UPDATE orders SET customer_email=$2,recipient_name=$3,recipient_phone=$4,delivery_address=$5,delivery_note=$6,delivery_method=$7 WHERE id=$1::uuid`,
		orderID, nullableText(input.CustomerEmail), nullableText(input.RecipientName), nullableText(input.RecipientPhone),
		nullableText(input.DeliveryAddress), nullableText(input.DeliveryNote), nullableText(input.DeliveryMethod)); err != nil {
		return Order{}, err
	}

	// The outbox is built from `q`, the transaction handle. An event written through the pool
	// instead could commit when this transaction rolls back, which would leave the Sync Center
	// reporting a sale of stock that was never sold.
	var recorder outbox.Recorder = outbox.NewSQLRecorder(q)
	if s.events != nil {
		recorder = s.events(q)
	}
	engine := reservations.NewTxEngineRecording(q, recorder)
	engine.Source = source
	engine.ChannelID = channelID.String
	isPOSSale := source == outbox.SourcePOS && input.ChannelCode == "pos"
	variantIDs := make([]string, 0, len(resolved))
	quantities := make(map[string]int64, len(resolved))
	for _, l := range resolved {
		variantIDs = append(variantIDs, l.variantID)
		quantities[l.variantID] += l.quantity
	}
	// One ordered lock pass for the whole order, in ascending variant id. That single
	// global order is what keeps two concurrent multi-line orders from deadlocking.
	lockedBalances, err := engine.LockBalances(ctx, variantIDs)
	if err != nil {
		return Order{}, err
	}
	quotaVariantIDs := make([]string, 0, len(quantities))
	for variantID := range quantities {
		quotaVariantIDs = append(quotaVariantIDs, variantID)
	}
	sort.Strings(quotaVariantIDs)
	if isPOSSale {
		// Validate the whole cart before creating holds or selling any line. The balance
		// locks are already held in the same order used by allocation workers; POS rows
		// are then locked in that order too.
		for _, variantID := range quotaVariantIDs {
			balance, ok := lockedBalances[variantID]
			if !ok {
				return Order{}, inventory.ErrInconsistent
			}
			available, err := balance.AvailableToSell()
			if err != nil {
				return Order{}, err
			}
			if quantities[variantID] > available {
				return Order{}, reservations.ErrInsufficientStock
			}
		}
		quota := posquota.NewRepository(tx)
		for _, variantID := range quotaVariantIDs {
			if _, err := quota.CheckSale(ctx, variantID, quantities[variantID]); err != nil {
				return Order{}, err
			}
		}
	}

	items := make([]Item, 0, len(resolved))
	for _, l := range resolved {
		// Hold inserts the reservation AFTER the balance lock is already held, so a line
		// that blocks never owns a row that could expire before its own transaction
		// commits. Sell then converts it inside the same transaction.
		//
		// Neither can report reservations.ErrExpired here, and that is structural rather
		// than a matter of timing. The hold this loop owns was created microseconds earlier
		// by the line above, with a deadline defaultTTL (900s) out; the earliest it could
		// reach that deadline is a 900-second transaction, which no deadline in this
		// service allows. TestOrderDeadlineCannotExpireInsideTheCreatingTransaction pins it
		// by skewing the clock ten years into the past — a hold that could be born expired
		// still sells. So an expiry here is not a case to translate but a bug elsewhere, and
		// this path deliberately lets it surface as one rather than dressing it as a
		// conflict. The 410 RESERVATION_EXPIRED arm that used to sit in the handler was
		// therefore unreachable and told the caller a tidy story that could never happen.
		hold, err := engine.Hold(ctx, l.variantID, orderID, l.quantity, defaultTTL)
		if err != nil {
			return Order{}, err
		}
		if _, err := engine.Sell(ctx, hold.ID); err != nil {
			return Order{}, err
		}
		// index is the position in the MERGED cart, which is what Normalize built with
		// first-appearance order. The line number is persisted rather than inferred on
		// read because order_items.id is a random uuid: a read that ordered by it would
		// shuffle the lines of an order the write had just returned in cart order.
		item, err := q.InsertOrderItem(ctx, dbgen.InsertOrderItemParams{
			OrderID: orderID, VariantID: l.variantID, ReservationID: hold.ID,
			SKU: l.sku, Name: l.name, Quantity: int32(l.quantity), UnitPriceMinor: l.price,
		})
		if err != nil {
			return Order{}, err
		}
		items = append(items, Item{
			VariantID: item.VariantID, ReservationID: item.ReservationID, SKU: item.SKU,
			Name: item.Name, Quantity: item.Quantity, UnitPriceMinor: item.UnitPriceMinor,
			LineTotalMinor: item.LineTotalMinor.Int64,
		})
	}
	if isPOSSale {
		quota := posquota.NewRepository(tx)
		for _, variantID := range quotaVariantIDs {
			if _, err := quota.Consume(ctx, variantID, quantities[variantID], orderID); err != nil {
				return Order{}, err
			}
		}
	}
	// The API does not promise request-line order, but create and read must return the same
	// stable representation. order_items.id is a random UUID, so ordering a later read by id
	// can randomly reverse two lines. Canonicalize by SKU before persisting the replay body;
	// GetOrder uses the same ordering.
	sort.Slice(items, func(i, j int) bool { return items[i].SKU < items[j].SKU })

	// Totals are computed from the items actually written, never from the request.
	final, err := q.FinalizeOrder(ctx, orderID)
	if err != nil {
		return Order{}, err
	}
	subtotal := final.TotalMinor
	if input.DiscountMinor > subtotal {
		return Order{}, ErrValidation
	}
	final.TotalMinor = subtotal - input.DiscountMinor
	if _, err = tx.Exec(ctx, `UPDATE orders SET subtotal_minor=$2,discount_minor=$3,total_minor=$4,updated_at=clock_timestamp() WHERE id=$1::uuid`, orderID, subtotal, input.DiscountMinor, final.TotalMinor); err != nil {
		return Order{}, err
	}
	order := toOrder(final, items)
	order.SubtotalMinor, order.DiscountMinor = subtotal, input.DiscountMinor
	if input.CustomerEmail != "" {
		v := input.CustomerEmail
		order.CustomerEmail = &v
	}
	if input.RecipientName != "" {
		v := input.RecipientName
		order.RecipientName = &v
	}
	if input.RecipientPhone != "" {
		v := input.RecipientPhone
		order.RecipientPhone = &v
	}
	if input.DeliveryAddress != "" {
		v := input.DeliveryAddress
		order.DeliveryAddress = &v
	}
	if input.DeliveryNote != "" {
		v := input.DeliveryNote
		order.DeliveryNote = &v
	}
	if input.DeliveryMethod != "" {
		v := input.DeliveryMethod
		order.DeliveryMethod = &v
	}
	if input.DiscountMinor > 0 {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok || principal.Role != auth.RoleAdmin || !validUUID(principal.ID) {
			return Order{}, ErrUnauthorized
		}
		if _, err = tx.Exec(ctx, `INSERT INTO order_discount_audit(order_id,actor_user_id,amount_minor,currency,reason,request_key) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6)`, orderID, strings.ToLower(principal.ID), input.DiscountMinor, order.Currency, input.DiscountReason, requestKey); err != nil {
			return Order{}, err
		}
	}
	if input.PaymentMethod != "" {
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok || !validUUID(principal.ID) {
			return Order{}, ErrUnauthorized
		}
		var cashReceived, change any
		if input.PaymentMethod == "cash" {
			if input.CashReceivedMinor < order.TotalMinor {
				return Order{}, ErrValidation
			}
			cashReceived = input.CashReceivedMinor
			change = input.CashReceivedMinor - order.TotalMinor
		}
		if _, err = tx.Exec(ctx, `INSERT INTO pos_payment_details(order_id,method,currency,amount_due_minor,cash_received_minor,change_minor,actor_user_id) VALUES($1::uuid,$2,$3,$4,$5,$6,$7::uuid)`, orderID, input.PaymentMethod, order.Currency, order.TotalMinor, cashReceived, change, strings.ToLower(principal.ID)); err != nil {
			return Order{}, err
		}
		payment := &POSPaymentDetails{Method: input.PaymentMethod, Currency: order.Currency, AmountDueMinor: order.TotalMinor, CreatedAt: time.Now().UTC()}
		if input.PaymentMethod == "cash" {
			received, changeAmount := input.CashReceivedMinor, input.CashReceivedMinor-order.TotalMinor
			payment.CashReceivedMinor = &received
			payment.ChangeMinor = &changeAmount
		}
		order.POSPayment = payment
	}
	return order, nil
}

// Transition moves an order along its lifecycle, returning the stock of a cancellation
// to on_hand in the same transaction.
//
// Lock order matches every other writer in the system — balances FIRST, in ascending
// variant_id, then the order row. A cancel that locked the order first would deadlock
// against Create the moment both touched the same SKU, because Create locks balances
// before it ever writes an order row.
//
// The status decision and the write are one conditional UPDATE, so a concurrent cancel of
// the same order cannot both succeed: the loser's WHERE clause no longer matches.
//
// A cancellation is the only way stock ever comes back through this API. It is deliberately
// not modelled as a hold: the units are long gone from `reserved`, so there is nothing to
// release, only to return. That makes this the second route that writes on_hand with no
// reservation behind it, alongside POST /api/v1/inventory/adjust, and it carries the same
// exposure — which is why both stay disabled at APP_ENV=production until auth exists.
func (s *Service) Transition(ctx context.Context, orderID, key string, input TransitionRequest) (Order, error) {
	if s == nil || s.pool == nil {
		return Order{}, ErrUnavailable
	}
	if !validUUID(orderID) || !keyPattern.MatchString(key) {
		return Order{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Order{}, err
	}
	hash, err := fingerprint(struct {
		OrderID string
		Status  string
		Reason  string
	}{OrderID: strings.ToLower(orderID), Status: input.Status, Reason: input.Reason})
	if err != nil {
		return Order{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Order{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	if err := lockOrderLifecycle(ctx, tx, strings.ToLower(orderID)); err != nil {
		return Order{}, err
	}
	if input.Status != "cancelled" {
		var channelCode string
		err = tx.QueryRow(ctx, `SELECT channel_code FROM orders WHERE id=$1::uuid`, strings.ToLower(orderID)).Scan(&channelCode)
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		if err != nil {
			return Order{}, err
		}
		// Lazada lifecycle is observed through order polling after the remote fulfillment API accepts it.
		if channelCode == "lazada" || channelCode == "tiki" {
			return Order{}, ErrStateConflict
		}
	}
	// Same claim-first discipline as Create: a unique conflict waits for the winner, so a
	// committed status change can never exist without its stock movement.
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: "order_cancel", RequestKey: key, Fingerprint: hash,
		// A cancellation's reason is NOT repeated here. It already lands in two durable
		// places — orders.cancelled_reason and order_status_history, both written by the
		// transition below — and duplicating it into the replay ledger would create a third
		// copy that could drift from the other two. See migration 00008 for why it is stored
		// rather than merely fingerprinted.
		Reason: "",
	})
	if err != nil {
		return Order{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation: "order_cancel", RequestKey: key,
		})
		if err != nil {
			return Order{}, err
		}
		if saved.Fingerprint != hash {
			return Order{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return Order{}, inventory.ErrInconsistent
		}
		return decodeOrder(saved.Response)
	}

	// Resolve the order's variants and lock their balances BEFORE the order row. A
	// fulfilment step moves no stock, so it skips this entirely and never takes a balance
	// lock it does not need.
	stock := map[string]int64{}
	var lockedBalances map[string]inventory.Balance
	if input.Status == "cancelled" {
		items, err := q.ListOrderItemVariants(ctx, strings.ToLower(orderID))
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		if err != nil {
			return Order{}, err
		}
		engine := reservations.NewTxEngine(q)
		variantIDs := make([]string, 0, len(items))
		for _, item := range items {
			stock[item.VariantID] = int64(item.Quantity)
			variantIDs = append(variantIDs, item.VariantID)
		}
		lockedBalances, err = engine.LockBalances(ctx, variantIDs)
		if err != nil {
			return Order{}, err
		}
	}

	var current string
	if input.Status == "cancelled" {
		current, err = q.GetOrderStatusForUpdate(ctx, strings.ToLower(orderID))
	} else {
		current, err = q.GetOrderStatus(ctx, strings.ToLower(orderID))
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	if input.Status == "cancelled" {
		// 1. Check eBay fulfillment records
		var ebayState string
		err := tx.QueryRow(ctx, `SELECT state FROM ebay_fulfillment_records WHERE core_order_id=$1::uuid ORDER BY updated_at DESC LIMIT 1`, strings.ToLower(orderID)).Scan(&ebayState)
		if err == nil {
			if ebayState == "processing" || ebayState == "blocked" || ebayState == "conflict" {
				return Order{}, MarketplaceCancellationError{Message: "Đơn hàng có yêu cầu vận chuyển eBay đang xử lý hoặc xung đột, không thể hủy."}
			}
			if ebayState == "succeeded" {
				return Order{}, MarketplaceCancellationError{Message: "Đơn hàng đã hoàn tất vận chuyển trên eBay, không thể hủy."}
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Order{}, err
		}

		// 2. Check Shopify fulfillment records
		var shopifyState string
		err = tx.QueryRow(ctx, `SELECT state FROM shopify_fulfillment_records WHERE order_id=$1::uuid ORDER BY updated_at DESC LIMIT 1`, strings.ToLower(orderID)).Scan(&shopifyState)
		if err == nil {
			if shopifyState == "processing" || shopifyState == "blocked" || shopifyState == "conflict" {
				return Order{}, MarketplaceCancellationError{Message: "Đơn hàng có yêu cầu vận chuyển Shopify đang xử lý hoặc xung đột, không thể hủy."}
			}
			if shopifyState == "succeeded" {
				return Order{}, MarketplaceCancellationError{Message: "Đơn hàng đã hoàn tất vận chuyển trên Shopify, không thể hủy."}
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Order{}, err
		}

		// 3. Source check: if marketplace order, verify remote cancellation
		var channelCode string
		var channelID pgtype.Text
		err = tx.QueryRow(ctx, `SELECT channel_code, channel_id::text FROM orders WHERE id=$1::uuid`, strings.ToLower(orderID)).Scan(&channelCode, &channelID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Order{}, err
		}
		if channelCode != "pos" || (channelID.Valid && channelID.String != "") {
			var remoteCancelled bool
			err = tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM order_external_snapshots
					WHERE order_id = $1::uuid
					  AND lower(coalesce(external_status, '')) IN ('cancelled', 'canceled', 'voided')
				) OR EXISTS (
					SELECT 1 FROM inbound_order_events
					WHERE internal_order_id = $1::uuid
					  AND event_type = 'cancelled'
				)
			`, strings.ToLower(orderID)).Scan(&remoteCancelled)
			if err != nil {
				return Order{}, err
			}
			if !remoteCancelled {
				return Order{}, MarketplaceCancellationError{
					Message: fmt.Sprintf("Đơn hàng từ sàn %s đang hoạt động. Vui lòng thao tác hủy trên sàn trước để đảm bảo đồng bộ tồn kho an toàn.", channelCode),
				}
			}
		}
	}
	fulfillment, allowed := transitionFulfillment(current, input.Status)
	if !allowed {
		// The order exists but this move is not one the lifecycle allows. 409 rather than
		// 404: the client asked a real question about a real order.
		return Order{}, ErrStateConflict
	}

	moved, err := q.TransitionOrderStatus(ctx, dbgen.TransitionOrderStatusParams{
		OrderID:       strings.ToLower(orderID),
		FromStatus:    current,
		ToStatus:      input.Status,
		ToFulfillment: fulfillment,
		CancelReason:  nullableText(input.Reason),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Another writer moved the status between the read above and this UPDATE. Its
		// decision was made against a state that is now gone.
		return Order{}, ErrStateConflict
	}
	if err != nil {
		return Order{}, err
	}

	// The append-only history, written in this transaction rather than after the commit.
	// A reason recorded outside the transaction that changed the status could outlive a
	// rollback and describe a move that never happened — an audit trail that lies about the
	// one thing it exists to record.
	if _, err := q.RecordOrderStatusChange(ctx, dbgen.RecordOrderStatusChangeParams{
		OrderID:    strings.ToLower(orderID),
		FromStatus: current,
		ToStatus:   input.Status,
		Reason:     nullableText(input.Reason),
	}); err != nil {
		return Order{}, err
	}

	var returned []dbgen.ReturnCancelledOrderStockRow
	if input.Status == "cancelled" {
		var err error
		returned, err = q.ReturnCancelledOrderStock(ctx, strings.ToLower(orderID))
		if err != nil {
			return Order{}, err
		}
		// Every variant the order touched must have been credited. A shortfall means one of
		// them has no balance row, which cannot happen for an order that was created
		// through this API — so this is corruption, and returning half a cancellation would
		// leave inventory quietly wrong. Roll the whole thing back.
		if len(returned) != len(stock) {
			return Order{}, inventory.ErrInconsistent
		}
		for _, row := range returned {
			want := stock[row.VariantID]
			if want == 0 {
				return Order{}, inventory.ErrInconsistent
			}
			stock[row.VariantID] = 0
		}
		for _, outstanding := range stock {
			if outstanding != 0 {
				return Order{}, inventory.ErrInconsistent
			}
		}
	}

	order, err := s.hydrate(ctx, q, tx, moved)
	if err != nil {
		return Order{}, err
	}
	if input.Status == "cancelled" && order.ChannelCode == "pos" {
		quota := posquota.NewRepository(tx)
		for _, item := range order.Items {
			if _, err := quota.Restore(ctx, item.VariantID, int64(item.Quantity), order.ID); err != nil {
				return Order{}, err
			}
		}
	}
	if order.ChannelCode == "shopify" && input.Status != "cancelled" {
		externalID := ""
		if order.ExternalID != nil {
			externalID = *order.ExternalID
		}
		if err := enqueueShopifyOrderSync(ctx, tx, order.ID, externalID, input.Status); err != nil {
			return Order{}, err
		}
	}
	if order.ChannelCode == "woocommerce" && input.Status != "cancelled" {
		if err := enqueueWooCommerceOrderSync(ctx, tx, order.ID, input.Status); err != nil {
			return Order{}, err
		}
	}

	if input.Status == "cancelled" {
		var recorder outbox.Recorder = outbox.NewSQLRecorder(q)
		if s.events != nil {
			recorder = s.events(q)
		}
		skuMap := make(map[string]string, len(order.Items))
		for _, item := range order.Items {
			skuMap[item.VariantID] = item.SKU
		}
		for _, row := range returned {
			vID := row.VariantID
			beforeBal, ok := lockedBalances[vID]
			if !ok {
				return Order{}, inventory.ErrInconsistent
			}
			beforeATS, err := beforeBal.AvailableToSell()
			if err != nil {
				return Order{}, err
			}
			beforeSnap := outbox.Snapshot{
				OnHand:          beforeBal.OnHand,
				Reserved:        beforeBal.Reserved,
				SafetyBuffer:    beforeBal.SafetyBuffer,
				AvailableToSell: beforeATS,
			}
			afterSnap := outbox.Snapshot{
				OnHand:          row.OnHand,
				Reserved:        row.Reserved,
				SafetyBuffer:    row.SafetyBuffer,
				AvailableToSell: row.OnHand - row.Reserved - row.SafetyBuffer,
			}
			event := outbox.Event{
				ChannelID:     channelIDForOrder(order),
				VariantID:     vID,
				SKU:           skuMap[vID],
				Operation:     outbox.OpRestored,
				Source:        outbox.SourceOrders,
				Before:        beforeSnap,
				After:         afterSnap,
				Version:       row.Version,
				CorrelationID: strings.ToLower(orderID),
			}
			if err := recorder.Record(ctx, event); err != nil {
				return Order{}, err
			}
		}
	}
	body, err := json.Marshal(order)
	if err != nil {
		return Order{}, err
	}
	replayed, err := decodeOrder(body)
	if err != nil {
		return Order{}, err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "order_cancel", RequestKey: key, HttpStatus: 200, Response: body,
	})
	if err != nil {
		return Order{}, err
	}
	if changed != 1 {
		return Order{}, inventory.ErrInconsistent
	}
	// A commit failure is ambiguous. The caller must retry with the SAME key only.
	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}
	return replayed, nil
}

// enqueueShopifyOrderSync commits the remote request with the local state change. A newer
// transition replaces an unfinished request; the worker reads Shopify before any write.
func enqueueShopifyOrderSync(ctx context.Context, tx pgx.Tx, orderID, externalID, status string) error {
	_, err := tx.Exec(ctx, `INSERT INTO shopify_order_progress_jobs(order_id,shopify_order_id,target_status)
		VALUES ($1::uuid,CASE WHEN $2::text ~ '^gid://shopify/Order/[1-9][0-9]*$' THEN $2::text ELSE NULL END,$3)
		ON CONFLICT (order_id) DO UPDATE SET
			target_status=EXCLUDED.target_status,shopify_order_id=COALESCE(EXCLUDED.shopify_order_id,shopify_order_progress_jobs.shopify_order_id),
			state='pending',attempt_count=0,next_attempt_at=clock_timestamp(),lease_until=NULL,
			safe_error_code=NULL,verified_at=NULL,updated_at=clock_timestamp()`, orderID, externalID, status)
	return err
}

// lockOrderLifecycle serializes a Core transition with its channel progress worker. The
// worker holds the matching session lock only while it reads, writes, and verifies remotely.
func lockOrderLifecycle(ctx context.Context, tx pgx.Tx, orderID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('order-lifecycle:'||$1,202611))`, orderID)
	return err
}

func enqueueWooCommerceOrderSync(ctx context.Context, tx pgx.Tx, orderID, status string) error {
	command, err := tx.Exec(ctx, `INSERT INTO woocommerce_order_lifecycle_jobs
		(order_id,channel_id,shop_id,external_order_id,target_status,state,safe_error_code)
		SELECT o.id,o.channel_id,o.shop_id,
			CASE WHEN o.external_id ~ '^[1-9][0-9]*$' THEN o.external_id END,$2,
			CASE WHEN o.external_id ~ '^[1-9][0-9]*$' THEN 'pending' ELSE 'blocked' END,
			CASE WHEN o.external_id ~ '^[1-9][0-9]*$' THEN NULL ELSE 'REMOTE_ORDER_ID_INVALID' END
		FROM orders o WHERE o.id=$1::uuid AND o.channel_code='woocommerce'
		  AND o.channel_id IS NOT NULL AND o.shop_id IS NOT NULL
		ON CONFLICT(order_id) DO UPDATE SET channel_id=EXCLUDED.channel_id,shop_id=EXCLUDED.shop_id,
			external_order_id=EXCLUDED.external_order_id,target_status=EXCLUDED.target_status,
			operation_id=gen_random_uuid(),revision=woocommerce_order_lifecycle_jobs.revision+1,
			state=EXCLUDED.state,attempt_count=0,next_attempt_at=clock_timestamp(),lease_token=NULL,lease_until=NULL,
			safe_error_code=EXCLUDED.safe_error_code,observed_status=NULL,observed_fulfillment_status=NULL,
			verified_at=NULL,updated_at=clock_timestamp()`, orderID, status)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return inventory.ErrInconsistent
	}
	return nil
}

// transitionTx applies a transition inside a caller-owned transaction. Inbound cancellation
// events use this same state machine and outbox path; they use the inbound event ledger as their
// idempotency boundary instead of inventory_commands.
func (s *Service) transitionTx(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, orderID string, input TransitionRequest) (Order, error) {
	orderID = strings.ToLower(orderID)
	if err := lockOrderLifecycle(ctx, tx, orderID); err != nil {
		return Order{}, err
	}
	var err error
	stock := map[string]int64{}
	var lockedBalances map[string]inventory.Balance
	if input.Status == "cancelled" {
		items, err := q.ListOrderItemVariants(ctx, orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		if err != nil {
			return Order{}, err
		}
		if len(items) == 0 {
			return Order{}, inventory.ErrInconsistent
		}
		engine := reservations.NewTxEngine(q)
		variantIDs := make([]string, 0, len(items))
		for _, item := range items {
			stock[item.VariantID] = int64(item.Quantity)
			variantIDs = append(variantIDs, item.VariantID)
		}
		lockedBalances, err = engine.LockBalances(ctx, variantIDs)
		if err != nil {
			return Order{}, err
		}
	}

	var current string
	if input.Status == "cancelled" {
		current, err = q.GetOrderStatusForUpdate(ctx, orderID)
	} else {
		current, err = q.GetOrderStatus(ctx, orderID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	if input.Status == "cancelled" {
		var hasFulfillmentConflict bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM ebay_fulfillment_records
				WHERE core_order_id = $1::uuid
				  AND state IN ('processing', 'blocked', 'conflict', 'succeeded')
			) OR EXISTS (
				SELECT 1 FROM shopify_fulfillment_records
				WHERE order_id = $1::uuid
				  AND state IN ('processing', 'blocked', 'conflict', 'succeeded')
			)
		`, orderID).Scan(&hasFulfillmentConflict)
		if err != nil {
			return Order{}, err
		}
		if hasFulfillmentConflict {
			return Order{}, ErrStateConflict
		}
	}
	fulfillment, allowed := transitionFulfillment(current, input.Status)
	if !allowed {
		return Order{}, ErrStateConflict
	}
	moved, err := q.TransitionOrderStatus(ctx, dbgen.TransitionOrderStatusParams{
		OrderID: orderID, FromStatus: current, ToStatus: input.Status,
		ToFulfillment: fulfillment, CancelReason: nullableText(input.Reason),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrStateConflict
	}
	if err != nil {
		return Order{}, err
	}
	var actorID pgtype.Text
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		actorID = nullableText(principal.ID)
	}
	if _, err := q.RecordOrderStatusChange(ctx, dbgen.RecordOrderStatusChangeParams{
		OrderID: orderID, FromStatus: current, ToStatus: input.Status,
		Reason: nullableText(input.Reason), ActorUserID: actorID,
	}); err != nil {
		return Order{}, err
	}

	var returned []dbgen.ReturnCancelledOrderStockRow
	if input.Status == "cancelled" {
		returned, err = q.ReturnCancelledOrderStock(ctx, orderID)
		if err != nil {
			return Order{}, err
		}
		if len(returned) != len(stock) {
			return Order{}, inventory.ErrInconsistent
		}
		for _, row := range returned {
			if stock[row.VariantID] == 0 {
				return Order{}, inventory.ErrInconsistent
			}
			stock[row.VariantID] = 0
		}
		for _, remaining := range stock {
			if remaining != 0 {
				return Order{}, inventory.ErrInconsistent
			}
		}
	}
	order, err := s.hydrate(ctx, q, tx, moved)
	if err != nil {
		return Order{}, err
	}
	if input.Status == "cancelled" {
		recorder := outbox.Recorder(outbox.NewSQLRecorder(q))
		if s.events != nil {
			recorder = s.events(q)
		}
		skuMap := make(map[string]string, len(order.Items))
		for _, item := range order.Items {
			skuMap[item.VariantID] = item.SKU
		}
		for _, row := range returned {
			beforeBal, ok := lockedBalances[row.VariantID]
			if !ok {
				return Order{}, inventory.ErrInconsistent
			}
			beforeATS, err := beforeBal.AvailableToSell()
			if err != nil {
				return Order{}, err
			}
			if err := recorder.Record(ctx, outbox.Event{
				ChannelID: channelIDForOrder(order),
				VariantID: row.VariantID, SKU: skuMap[row.VariantID],
				Operation: outbox.OpRestored, Source: outbox.SourceOrders,
				Before: outbox.Snapshot{OnHand: beforeBal.OnHand, Reserved: beforeBal.Reserved,
					SafetyBuffer: beforeBal.SafetyBuffer, AvailableToSell: beforeATS},
				After: outbox.Snapshot{OnHand: row.OnHand, Reserved: row.Reserved,
					SafetyBuffer:    row.SafetyBuffer,
					AvailableToSell: row.OnHand - row.Reserved - row.SafetyBuffer},
				Version: row.Version, CorrelationID: orderID,
			}); err != nil {
				return Order{}, err
			}
		}
	}
	return order, nil
}

// hydrate re-reads an order with its items inside the caller's transaction, so a replayed
// response carries the same body the first caller was given.
func (s *Service) hydrate(ctx context.Context, q *dbgen.Queries, db dbgen.DBTX, moved dbgen.TransitionOrderStatusRow) (Order, error) {
	row, err := q.GetOrder(ctx, moved.OID)
	if err != nil {
		return Order{}, err
	}
	order, err := decodeOrderRow(row)
	if err != nil {
		return Order{}, err
	}
	if err = loadExternalOrderEvidence(ctx, db, &order); err != nil {
		return Order{}, err
	}
	return order, nil
}

func loadExternalOrderEvidence(ctx context.Context, db dbgen.DBTX, order *Order) error {
	var custEmail, recipName, recipPhone, delivAddr, delivNote, delivMethod pgtype.Text
	if err := db.QueryRow(ctx, `SELECT subtotal_minor,discount_minor,customer_email,recipient_name,recipient_phone,delivery_address,delivery_note,delivery_method,
EXISTS(SELECT 1 FROM channels c JOIN lazada_connections l ON l.channel_id=c.id
       WHERE c.id=orders.channel_id AND c.code='lazada' AND c.name='Lazada VN · seller test'
         AND c.status='connected' AND l.status='connected' AND l.refresh_token_ciphertext IS NULL)
FROM orders WHERE id=$1::uuid`, order.ID).Scan(&order.SubtotalMinor, &order.DiscountMinor, &custEmail, &recipName, &recipPhone, &delivAddr, &delivNote, &delivMethod, &order.ManualPaymentConfirmationAllowed); err != nil {
		return err
	}
	if custEmail.Valid && custEmail.String != "" {
		v := custEmail.String
		order.CustomerEmail = &v
	}
	if recipName.Valid && recipName.String != "" {
		v := recipName.String
		order.RecipientName = &v
	}
	if recipPhone.Valid && recipPhone.String != "" {
		v := recipPhone.String
		order.RecipientPhone = &v
	}
	if delivAddr.Valid && delivAddr.String != "" {
		v := delivAddr.String
		order.DeliveryAddress = &v
	}
	if delivNote.Valid && delivNote.String != "" {
		v := delivNote.String
		order.DeliveryNote = &v
	}
	if delivMethod.Valid && delivMethod.String != "" {
		v := delivMethod.String
		order.DeliveryMethod = &v
	}

	if order.RecipientName == nil || order.DeliveryAddress == nil || order.CustomerEmail == nil {
		var rawPayload []byte
		err := db.QueryRow(ctx, `SELECT payload FROM inbound_order_events WHERE internal_order_id=$1::uuid ORDER BY created_at DESC LIMIT 1`, order.ID).Scan(&rawPayload)
		if err == nil && len(rawPayload) > 0 {
			enrichDeliveryFromInboundPayload(rawPayload, order)
		}
	}

	if order.ChannelCode == "pos" {
		if order.DeliveryMethod == nil {
			method := "Mua tại quầy"
			order.DeliveryMethod = &method
		}
		if order.RecipientName == nil && order.CustomerName != nil {
			order.RecipientName = order.CustomerName
		}
		if order.RecipientPhone == nil && order.CustomerPhone != nil {
			order.RecipientPhone = order.CustomerPhone
		}
	}

	var pos POSPaymentDetails
	var cash, change pgtype.Int8
	var recordedBy pgtype.Text
	err := db.QueryRow(ctx, `SELECT p.method,p.currency,p.amount_due_minor,p.cash_received_minor,p.change_minor,p.created_at,u.email
FROM pos_payment_details p LEFT JOIN users u ON u.id=p.actor_user_id WHERE p.order_id=$1::uuid`, order.ID).Scan(&pos.Method, &pos.Currency, &pos.AmountDueMinor, &cash, &change, &pos.CreatedAt, &recordedBy)
	if err == nil {
		pos.RecordedByEmail = textPointer(recordedBy)
		if cash.Valid {
			v := cash.Int64
			pos.CashReceivedMinor = &v
		}
		if change.Valid {
			v := change.Int64
			pos.ChangeMinor = &v
		}
		pos.CreatedAt = pos.CreatedAt.UTC()
		order.POSPayment = &pos
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var confirmation ManualPaymentConfirmation
	var confirmedBy pgtype.Text
	err = db.QueryRow(ctx, `SELECT c.note,u.email,c.confirmed_at
FROM order_payment_confirmations c LEFT JOIN users u ON u.id=c.actor_user_id WHERE c.order_id=$1::uuid`, order.ID).Scan(&confirmation.Note, &confirmedBy, &confirmation.ConfirmedAt)
	if err == nil {
		confirmation.ConfirmedByEmail = textPointer(confirmedBy)
		confirmation.ConfirmedAt = confirmation.ConfirmedAt.UTC()
		order.ManualPaymentConfirmation = &confirmation
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var snapshot ExternalOrderSnapshot
	var orderNumber, revision, paymentStatus, paymentMethod, provider, paymentSource, settlement pgtype.Text
	var created, updated, paymentAt pgtype.Timestamptz
	var subtotal, discount, shipping, tax, extras, total, paid, due pgtype.Text
	err = db.QueryRow(ctx, `SELECT external_order_number,external_created_at,external_updated_at,last_observed_at,source,external_revision,fingerprint,external_status,currency,core_currency,core_catalogue_total_minor,amount_observation,items_subtotal::text,discount_total::text,shipping_total::text,tax_total::text,extra_charges::text,marketplace_total::text,payment_status,payment_method,payment_provider,amount_paid::text,amount_due::text,payment_observed_at,payment_observation_source,settlement_status FROM order_external_snapshots WHERE order_id=$1::uuid`, order.ID).Scan(&orderNumber, &created, &updated, &snapshot.LastObservedAt, &snapshot.Source, &revision, &snapshot.Fingerprint, &snapshot.ExternalStatus, &snapshot.Currency, &snapshot.CoreCurrency, &snapshot.CoreCatalogueTotalMinor, &snapshot.AmountObservation, &subtotal, &discount, &shipping, &tax, &extras, &total, &paymentStatus, &paymentMethod, &provider, &paid, &due, &paymentAt, &paymentSource, &settlement)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil {
		snapshot.ExternalOrderNumber = textPointer(orderNumber)
		snapshot.ExternalRevision = textPointer(revision)
		snapshot.ExternalCreatedAt = timePointer(created)
		snapshot.ExternalUpdatedAt = timePointer(updated)
		snapshot.PaymentObservedAt = timePointer(paymentAt)
		snapshot.ItemsSubtotal = textPointer(subtotal)
		snapshot.DiscountTotal = textPointer(discount)
		snapshot.ShippingTotal = textPointer(shipping)
		snapshot.TaxTotal = textPointer(tax)
		snapshot.ExtraCharges = textPointer(extras)
		snapshot.MarketplaceTotal = textPointer(total)
		snapshot.AmountPaid = textPointer(paid)
		snapshot.AmountDue = textPointer(due)
		snapshot.PaymentStatus = textPointer(paymentStatus)
		snapshot.PaymentMethod = textPointer(paymentMethod)
		snapshot.PaymentProvider = textPointer(provider)
		snapshot.PaymentObservationSource = textPointer(paymentSource)
		snapshot.SettlementStatus = textPointer(settlement)
		order.ExternalSnapshot = &snapshot
		rows, queryErr := db.Query(ctx, `SELECT external_line_id,external_product_id,external_variant_id,sku,product_name,quantity,currency,original_unit_price::text,discount_total::text,final_line_total::text,tax_total::text,source,revision,observed_at FROM order_external_lines WHERE order_id=$1::uuid ORDER BY observed_at DESC,id DESC LIMIT 200`, order.ID)
		if queryErr != nil {
			return queryErr
		}
		order.ExternalLines = []ExternalOrderLine{}
		for rows.Next() {
			var line ExternalOrderLine
			var product, variant, sku, name, original, lineDiscount, final, taxAmount, lineRevision pgtype.Text
			if queryErr = rows.Scan(&line.ExternalLineID, &product, &variant, &sku, &name, &line.Quantity, &line.Currency, &original, &lineDiscount, &final, &taxAmount, &line.Source, &lineRevision, &line.ObservedAt); queryErr != nil {
				rows.Close()
				return queryErr
			}
			line.ExternalProductID = textPointer(product)
			line.ExternalVariantID = textPointer(variant)
			line.SKU = textPointer(sku)
			line.ProductName = textPointer(name)
			line.OriginalUnitPrice = textPointer(original)
			line.DiscountTotal = textPointer(lineDiscount)
			line.FinalLineTotal = textPointer(final)
			line.TaxTotal = textPointer(taxAmount)
			line.Revision = textPointer(lineRevision)
			order.ExternalLines = append(order.ExternalLines, line)
		}
		queryErr = rows.Err()
		rows.Close()
		if queryErr != nil {
			return queryErr
		}
	}
	payments, queryErr := db.Query(ctx, `SELECT p.source,p.external_status,p.payment_method,p.provider,p.currency,p.amount_paid::text,p.amount_due::text,p.transaction_reference,p.note,p.observed_at,u.email,p.evidence_fingerprint
FROM order_payment_observations p LEFT JOIN users u ON u.id=p.actor_user_id WHERE p.order_id=$1::uuid ORDER BY p.observed_at DESC,p.id DESC LIMIT 100`, order.ID)
	if queryErr != nil {
		return queryErr
	}
	order.PaymentObservations = []PaymentObservation{}
	for payments.Next() {
		var p PaymentObservation
		var status, method, paymentProvider, amountPaid, amountDue, transactionReference, actorEmail pgtype.Text
		if queryErr = payments.Scan(&p.Source, &status, &method, &paymentProvider, &p.Currency, &amountPaid, &amountDue, &transactionReference, &p.Note, &p.ObservedAt, &actorEmail, &p.EvidenceFingerprint); queryErr != nil {
			payments.Close()
			return queryErr
		}
		p.ExternalStatus = textPointer(status)
		p.PaymentMethod = textPointer(method)
		p.Provider = textPointer(paymentProvider)
		p.AmountPaid = textPointer(amountPaid)
		p.AmountDue = textPointer(amountDue)
		p.TransactionReference = textPointer(transactionReference)
		p.ActorEmail = textPointer(actorEmail)
		order.PaymentObservations = append(order.PaymentObservations, p)
	}
	queryErr = payments.Err()
	payments.Close()
	if queryErr != nil {
		return queryErr
	}

	// Enrich order items with media thumbnail, variant color/size, product_id, and returned quantities
	itemRows, itemErr := db.Query(ctx, `
		SELECT 
			oi.id::text,
			oi.variant_id::text,
			oi.reservation_id::text,
			oi.sku,
			oi.name,
			oi.quantity,
			oi.unit_price_minor,
			oi.line_total_minor,
			pv.product_id::text,
			pv.color,
			pv.size,
			COALESCE(
				(SELECT m.id::text FROM product_media m WHERE m.variant_id = pv.id ORDER BY m.is_primary DESC, m.position ASC, m.id ASC LIMIT 1),
				(SELECT m.id::text FROM product_media m WHERE m.product_id = pv.product_id AND m.variant_id IS NULL ORDER BY m.is_primary DESC, m.position ASC, m.id ASC LIMIT 1),
				(SELECT m.id::text FROM product_media m WHERE m.product_id = pv.product_id ORDER BY m.is_primary DESC, m.position ASC, m.id ASC LIMIT 1)
			) AS primary_media_id,
			COALESCE(
				(SELECT sum(CASE
					WHEN r.status IN ('received', 'completed', 'rejected') THEN ri.received_quantity
					ELSE 0 END)
				 FROM order_return_items ri
				 JOIN order_returns r ON r.id = ri.return_id
				 WHERE ri.order_item_id = oi.id),
				0
			)::integer AS returned_quantity
		FROM order_items oi
		LEFT JOIN product_variants pv ON pv.id = oi.variant_id
		WHERE oi.order_id = $1::uuid
		ORDER BY oi.sku ASC
	`, order.ID)
	if itemErr == nil {
		defer itemRows.Close()
		var enriched []Item
		for itemRows.Next() {
			var it Item
			var itemID, variantID, resID, sku, name string
			var qty int32
			var unitPrice, lineTotal int64
			var prodID, color, size, mediaID pgtype.Text
			var retQty int32
			if scanErr := itemRows.Scan(&itemID, &variantID, &resID, &sku, &name, &qty, &unitPrice, &lineTotal, &prodID, &color, &size, &mediaID, &retQty); scanErr == nil {
				it = Item{
					ID:               itemID,
					VariantID:        variantID,
					ReservationID:    resID,
					SKU:              sku,
					Name:             name,
					Quantity:         qty,
					UnitPriceMinor:   unitPrice,
					LineTotalMinor:   lineTotal,
					ReturnedQuantity: retQty,
				}
				if prodID.Valid && prodID.String != "" {
					v := prodID.String
					it.ProductID = &v
				}
				if color.Valid && color.String != "" {
					v := color.String
					it.Color = &v
				}
				if size.Valid && size.String != "" {
					v := size.String
					it.Size = &v
				}
				if mediaID.Valid && mediaID.String != "" {
					v := mediaID.String
					it.PrimaryMediaID = &v
				}
				enriched = append(enriched, it)
			}
		}
		if len(enriched) > 0 {
			order.Items = enriched
		}
	}

	enrichUnifiedShipping(ctx, db, order)
	enrichMarketplaceCancellationGuard(ctx, db, order)

	return nil
}

func enrichMarketplaceCancellationGuard(ctx context.Context, db dbgen.DBTX, order *Order) {
	guard := MarketplaceCancellationGuard{
		ChannelCode: order.ChannelCode,
	}

	// 1. Check Core lifecycle boundary
	if order.Status == "shipped" || order.Status == "delivered" {
		guard.CanCancel = false
		reason := "Đơn hàng đã xuất kho hoặc đã giao thành công, không thể hủy."
		guard.BlockedReason = &reason
		order.CancellationGuard = &guard
		return
	}
	if order.Status == "cancelled" {
		guard.CanCancel = false
		reason := "Đơn hàng đã ở trạng thái hủy."
		guard.BlockedReason = &reason
		order.CancellationGuard = &guard
		return
	}

	// 2. Check eBay fulfillment records
	var ebayState string
	err := db.QueryRow(ctx, `SELECT state FROM ebay_fulfillment_records WHERE core_order_id=$1::uuid ORDER BY updated_at DESC LIMIT 1`, order.ID).Scan(&ebayState)
	if err == nil {
		if ebayState == "processing" || ebayState == "blocked" || ebayState == "conflict" {
			guard.CanCancel = false
			guard.HasFulfillment = true
			reason := "Đơn hàng có yêu cầu vận chuyển eBay đang xử lý hoặc xung đột, không thể hủy."
			guard.BlockedReason = &reason
			order.CancellationGuard = &guard
			return
		}
		if ebayState == "succeeded" {
			guard.CanCancel = false
			guard.HasFulfillment = true
			reason := "Đơn hàng đã hoàn tất vận chuyển trên eBay, không thể hủy."
			guard.BlockedReason = &reason
			order.CancellationGuard = &guard
			return
		}
	}

	// 3. Check Shopify fulfillment records
	var shopifyState string
	err = db.QueryRow(ctx, `SELECT state FROM shopify_fulfillment_records WHERE order_id=$1::uuid ORDER BY updated_at DESC LIMIT 1`, order.ID).Scan(&shopifyState)
	if err == nil {
		if shopifyState == "processing" || shopifyState == "blocked" || shopifyState == "conflict" {
			guard.CanCancel = false
			guard.HasFulfillment = true
			reason := "Đơn hàng có yêu cầu vận chuyển Shopify đang xử lý hoặc xung đột, không thể hủy."
			guard.BlockedReason = &reason
			order.CancellationGuard = &guard
			return
		}
		if shopifyState == "succeeded" {
			guard.CanCancel = false
			guard.HasFulfillment = true
			reason := "Đơn hàng đã hoàn tất vận chuyển trên Shopify, không thể hủy."
			guard.BlockedReason = &reason
			order.CancellationGuard = &guard
			return
		}
	}

	// 4. Source checks: marketplace vs POS
	if order.ChannelCode != "pos" || (order.ChannelID != nil && *order.ChannelID != "") {
		guard.RequiresRemote = true
		var remoteCancelled bool
		err = db.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM order_external_snapshots
				WHERE order_id = $1::uuid
				  AND lower(coalesce(external_status, '')) IN ('cancelled', 'canceled', 'voided')
			) OR EXISTS (
				SELECT 1 FROM inbound_order_events
				WHERE internal_order_id = $1::uuid
				  AND event_type = 'cancelled'
			)
		`, order.ID).Scan(&remoteCancelled)
		if err == nil && remoteCancelled {
			guard.RemoteCancelled = true
			guard.CanCancel = true
		} else {
			guard.RemoteCancelled = false
			guard.CanCancel = false
			reason := fmt.Sprintf("Đơn hàng từ sàn %s đang hoạt động. Vui lòng thao tác hủy trên sàn trước để đảm bảo đồng bộ tồn kho an toàn.", order.ChannelCode)
			guard.BlockedReason = &reason
		}
	} else {
		// POS order
		guard.RequiresRemote = false
		guard.CanCancel = true
	}

	order.CancellationGuard = &guard
}

func enrichUnifiedShipping(ctx context.Context, db dbgen.DBTX, order *Order) {
	if order.ChannelCode == "tiki" {
		var raw []byte
		if err := db.QueryRow(ctx, `SELECT details FROM order_shipping_observations WHERE order_id=$1::uuid`, order.ID).Scan(&raw); err == nil {
			var observed UnifiedShippingDetails
			if json.Unmarshal(raw, &observed) == nil {
				observed.RecipientName, observed.RecipientPhone = order.RecipientName, order.RecipientPhone
				observed.DeliveryAddress, observed.DeliveryMethod = order.DeliveryAddress, order.DeliveryMethod
				order.UnifiedShipping = &observed
				return
			}
		}
	}
	shipping := UnifiedShippingDetails{
		DeliveryMethod:  order.DeliveryMethod,
		RecipientName:   order.RecipientName,
		RecipientPhone:  order.RecipientPhone,
		DeliveryAddress: order.DeliveryAddress,
		DeliveryNote:    order.DeliveryNote,
	}

	// 1. Check Shopify fulfillment records
	var sState, sCompany, sNumber, sURL, sError, sRemoteID pgtype.Text
	var sVerifiedAt, sCreatedAt pgtype.Timestamptz
	err := db.QueryRow(ctx, `
		SELECT state, tracking_company, tracking_number, tracking_url, safe_error_code, remote_fulfillment_id, verified_at, created_at
		FROM shopify_fulfillment_records WHERE order_id = $1::uuid
		ORDER BY updated_at DESC LIMIT 1
	`, order.ID).Scan(&sState, &sCompany, &sNumber, &sURL, &sError, &sRemoteID, &sVerifiedAt, &sCreatedAt)
	if err == nil {
		shipping.VerificationSource = "shopify_fulfillment"
		if sCompany.Valid && strings.TrimSpace(sCompany.String) != "" {
			v := strings.TrimSpace(sCompany.String)
			shipping.Carrier = &v
		}
		if sNumber.Valid && strings.TrimSpace(sNumber.String) != "" {
			v := strings.TrimSpace(sNumber.String)
			shipping.TrackingNumber = &v
		}
		if sURL.Valid && strings.TrimSpace(sURL.String) != "" {
			v := strings.TrimSpace(sURL.String)
			shipping.TrackingURL = &v
		}
		if sRemoteID.Valid && strings.TrimSpace(sRemoteID.String) != "" {
			v := strings.TrimSpace(sRemoteID.String)
			shipping.RemoteFulfillmentID = &v
		}
		if sState.Valid && strings.TrimSpace(sState.String) != "" {
			v := strings.TrimSpace(sState.String)
			shipping.RemoteState = &v
		}
		if sError.Valid && strings.TrimSpace(sError.String) != "" {
			v := strings.TrimSpace(sError.String)
			shipping.DiagnosticError = &v
		}
		if sCreatedAt.Valid {
			t := sCreatedAt.Time.UTC()
			shipping.HandoverDate = &t
		}
		if sVerifiedAt.Valid {
			t := sVerifiedAt.Time.UTC()
			shipping.ShippedDate = &t
		}
		if order.Status == "delivered" {
			shipping.DeliveryStatus = "delivered"
			t := order.UpdatedAt.UTC()
			shipping.DeliveredDate = &t
		} else if sState.String == "succeeded" {
			shipping.DeliveryStatus = "in_transit"
		} else if sState.String == "processing" {
			shipping.DeliveryStatus = "handover_processing"
		} else if sState.String == "failed" || sState.String == "conflict" || sState.String == "blocked" {
			shipping.DeliveryStatus = "failed"
		} else {
			shipping.DeliveryStatus = "pending_preparation"
		}

		order.UnifiedShipping = &shipping
		return
	}

	// 2. Check eBay fulfillment records
	var eState, eCarrier, eNumber, eError, eRemoteID pgtype.Text
	var eVerifiedAt, eShippedDate, eCreatedAt pgtype.Timestamptz
	err = db.QueryRow(ctx, `
		SELECT state, shipping_carrier_code, tracking_number, safe_error_code, remote_fulfillment_id, verified_at, shipped_date, created_at
		FROM ebay_fulfillment_records WHERE core_order_id = $1::uuid
		ORDER BY updated_at DESC LIMIT 1
	`, order.ID).Scan(&eState, &eCarrier, &eNumber, &eError, &eRemoteID, &eVerifiedAt, &eShippedDate, &eCreatedAt)
	if err == nil {
		shipping.VerificationSource = "ebay_fulfillment"
		if eCarrier.Valid && strings.TrimSpace(eCarrier.String) != "" {
			v := strings.TrimSpace(eCarrier.String)
			shipping.Carrier = &v
		}
		if eNumber.Valid && strings.TrimSpace(eNumber.String) != "" {
			v := strings.TrimSpace(eNumber.String)
			shipping.TrackingNumber = &v
		}
		if eRemoteID.Valid && strings.TrimSpace(eRemoteID.String) != "" {
			v := strings.TrimSpace(eRemoteID.String)
			shipping.RemoteFulfillmentID = &v
		}
		if eState.Valid && strings.TrimSpace(eState.String) != "" {
			v := strings.TrimSpace(eState.String)
			shipping.RemoteState = &v
		}
		if eError.Valid && strings.TrimSpace(eError.String) != "" {
			v := strings.TrimSpace(eError.String)
			shipping.DiagnosticError = &v
		}
		if eCreatedAt.Valid {
			t := eCreatedAt.Time.UTC()
			shipping.HandoverDate = &t
		}
		if eShippedDate.Valid {
			t := eShippedDate.Time.UTC()
			shipping.ShippedDate = &t
		}
		if order.Status == "delivered" {
			shipping.DeliveryStatus = "delivered"
			t := order.UpdatedAt.UTC()
			shipping.DeliveredDate = &t
		} else if eState.String == "succeeded" {
			shipping.DeliveryStatus = "in_transit"
		} else if eState.String == "processing" {
			shipping.DeliveryStatus = "handover_processing"
		} else if eState.String == "failed" || eState.String == "conflict" || eState.String == "blocked" {
			shipping.DeliveryStatus = "failed"
		} else {
			shipping.DeliveryStatus = "pending_preparation"
		}

		order.UnifiedShipping = &shipping
		return
	}

	// 3. Fallback for POS / WooCommerce / Core orders
	if order.ChannelCode == "pos" {
		shipping.VerificationSource = "pos_direct"
		if order.Status == "delivered" {
			shipping.DeliveryStatus = "delivered"
			t := order.UpdatedAt.UTC()
			shipping.DeliveredDate = &t
		} else if order.Status == "cancelled" {
			shipping.DeliveryStatus = "cancelled"
		} else {
			shipping.DeliveryStatus = "ready_for_handover"
		}
	} else if order.ChannelCode == "woocommerce" {
		shipping.VerificationSource = "woocommerce_channel"
		switch order.Status {
		case "delivered":
			shipping.DeliveryStatus = "delivered"
			t := order.UpdatedAt.UTC()
			shipping.DeliveredDate = &t
		case "shipped":
			shipping.DeliveryStatus = "in_transit"
			t := order.UpdatedAt.UTC()
			shipping.ShippedDate = &t
		case "packed":
			shipping.DeliveryStatus = "ready_for_handover"
			t := order.UpdatedAt.UTC()
			shipping.HandoverDate = &t
		case "cancelled":
			shipping.DeliveryStatus = "cancelled"
		default:
			shipping.DeliveryStatus = "pending_preparation"
		}
	} else {
		shipping.VerificationSource = "core_lifecycle"
		switch order.Status {
		case "delivered":
			shipping.DeliveryStatus = "delivered"
			t := order.UpdatedAt.UTC()
			shipping.DeliveredDate = &t
		case "shipped":
			shipping.DeliveryStatus = "in_transit"
			t := order.UpdatedAt.UTC()
			shipping.ShippedDate = &t
		case "packed":
			shipping.DeliveryStatus = "ready_for_handover"
			t := order.UpdatedAt.UTC()
			shipping.HandoverDate = &t
		case "cancelled":
			shipping.DeliveryStatus = "cancelled"
		default:
			shipping.DeliveryStatus = "pending_preparation"
		}
	}

	order.UnifiedShipping = &shipping
}

func enrichDeliveryFromInboundPayload(raw []byte, order *Order) {
	var snap struct {
		CustomerName    string `json:"customer_name"`
		CustomerPhone   string `json:"customer_phone"`
		CustomerEmail   string `json:"customer_email"`
		RecipientName   string `json:"recipient_name"`
		RecipientPhone  string `json:"recipient_phone"`
		DeliveryAddress string `json:"delivery_address"`
		DeliveryNote    string `json:"delivery_note"`
		DeliveryMethod  string `json:"delivery_method"`

		// Shopify
		Email        string `json:"email"`
		ContactEmail string `json:"contact_email"`
		Note         string `json:"note"`
		Customer     *struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Email     string `json:"email"`
			Phone     string `json:"phone"`
		} `json:"customer"`
		ShippingAddress *struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Name      string `json:"name"`
			Phone     string `json:"phone"`
			Address1  string `json:"address1"`
			Address2  string `json:"address2"`
			City      string `json:"city"`
			Province  string `json:"province"`
			Zip       string `json:"zip"`
			Country   string `json:"country"`
		} `json:"shipping_address"`
		BillingAddress *struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Name      string `json:"name"`
			Phone     string `json:"phone"`
			Address1  string `json:"address1"`
			Address2  string `json:"address2"`
			City      string `json:"city"`
			Province  string `json:"province"`
			Zip       string `json:"zip"`
			Country   string `json:"country"`
		} `json:"billing_address"`
		ShippingLines []struct {
			Title       string `json:"title"`
			MethodTitle string `json:"method_title"`
		} `json:"shipping_lines"`

		// WooCommerce
		CustomerNote string `json:"customer_note"`
		Billing      *struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Phone     string `json:"phone"`
			Email     string `json:"email"`
			Address1  string `json:"address_1"`
			Address2  string `json:"address_2"`
			City      string `json:"city"`
			State     string `json:"state"`
			Postcode  string `json:"postcode"`
			Country   string `json:"country"`
		} `json:"billing"`
		Shipping *struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Phone     string `json:"phone"`
			Address1  string `json:"address_1"`
			Address2  string `json:"address_2"`
			City      string `json:"city"`
			State     string `json:"state"`
			Postcode  string `json:"postcode"`
			Country   string `json:"country"`
		} `json:"shipping"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		return
	}

	if order.CustomerEmail == nil {
		email := strings.TrimSpace(snap.CustomerEmail)
		if email == "" && snap.Customer != nil {
			email = strings.TrimSpace(snap.Customer.Email)
		}
		if email == "" {
			email = strings.TrimSpace(snap.Email)
		}
		if email == "" {
			email = strings.TrimSpace(snap.ContactEmail)
		}
		if email == "" && snap.Billing != nil {
			email = strings.TrimSpace(snap.Billing.Email)
		}
		if email != "" {
			order.CustomerEmail = &email
		}
	}

	if order.CustomerName == nil {
		cName := strings.TrimSpace(snap.CustomerName)
		if cName == "" && snap.Customer != nil {
			cName = strings.TrimSpace(strings.TrimSpace(snap.Customer.FirstName) + " " + strings.TrimSpace(snap.Customer.LastName))
		}
		if cName == "" && snap.Billing != nil {
			cName = strings.TrimSpace(strings.TrimSpace(snap.Billing.FirstName) + " " + strings.TrimSpace(snap.Billing.LastName))
		}
		if cName == "" && snap.BillingAddress != nil {
			cName = strings.TrimSpace(snap.BillingAddress.Name)
			if cName == "" {
				cName = strings.TrimSpace(strings.TrimSpace(snap.BillingAddress.FirstName) + " " + strings.TrimSpace(snap.BillingAddress.LastName))
			}
		}
		if cName != "" {
			order.CustomerName = &cName
		}
	}

	if order.CustomerPhone == nil {
		cPhone := strings.TrimSpace(snap.CustomerPhone)
		if cPhone == "" && snap.Customer != nil {
			cPhone = strings.TrimSpace(snap.Customer.Phone)
		}
		if cPhone == "" && snap.Billing != nil {
			cPhone = strings.TrimSpace(snap.Billing.Phone)
		}
		if cPhone == "" && snap.BillingAddress != nil {
			cPhone = strings.TrimSpace(snap.BillingAddress.Phone)
		}
		if cPhone != "" {
			order.CustomerPhone = &cPhone
		}
	}

	if order.RecipientName == nil {
		rName := strings.TrimSpace(snap.RecipientName)
		if rName == "" && snap.Shipping != nil {
			rName = strings.TrimSpace(strings.TrimSpace(snap.Shipping.FirstName) + " " + strings.TrimSpace(snap.Shipping.LastName))
		}
		if rName == "" && snap.ShippingAddress != nil {
			rName = strings.TrimSpace(snap.ShippingAddress.Name)
			if rName == "" {
				rName = strings.TrimSpace(strings.TrimSpace(snap.ShippingAddress.FirstName) + " " + strings.TrimSpace(snap.ShippingAddress.LastName))
			}
		}
		if rName != "" {
			order.RecipientName = &rName
		}
	}

	if order.RecipientPhone == nil {
		rPhone := strings.TrimSpace(snap.RecipientPhone)
		if rPhone == "" && snap.Shipping != nil {
			rPhone = strings.TrimSpace(snap.Shipping.Phone)
		}
		if rPhone == "" && snap.ShippingAddress != nil {
			rPhone = strings.TrimSpace(snap.ShippingAddress.Phone)
		}
		if rPhone != "" {
			order.RecipientPhone = &rPhone
		}
	}

	if order.DeliveryAddress == nil {
		addr := strings.TrimSpace(snap.DeliveryAddress)
		if addr == "" && snap.Shipping != nil {
			var parts []string
			for _, p := range []string{snap.Shipping.Address1, snap.Shipping.Address2, snap.Shipping.City, snap.Shipping.State, snap.Shipping.Postcode, snap.Shipping.Country} {
				p = strings.TrimSpace(p)
				if p != "" {
					parts = append(parts, p)
				}
			}
			addr = strings.Join(parts, ", ")
		}
		if addr == "" && snap.ShippingAddress != nil {
			var parts []string
			for _, p := range []string{snap.ShippingAddress.Address1, snap.ShippingAddress.Address2, snap.ShippingAddress.City, snap.ShippingAddress.Province, snap.ShippingAddress.Zip, snap.ShippingAddress.Country} {
				p = strings.TrimSpace(p)
				if p != "" {
					parts = append(parts, p)
				}
			}
			addr = strings.Join(parts, ", ")
		}
		if addr != "" {
			order.DeliveryAddress = &addr
		}
	}

	if order.DeliveryNote == nil {
		note := strings.TrimSpace(snap.DeliveryNote)
		if note == "" {
			note = strings.TrimSpace(snap.Note)
		}
		if note == "" {
			note = strings.TrimSpace(snap.CustomerNote)
		}
		if note != "" {
			order.DeliveryNote = &note
		}
	}

	if order.DeliveryMethod == nil {
		method := strings.TrimSpace(snap.DeliveryMethod)
		if method == "" && len(snap.ShippingLines) > 0 {
			method = strings.TrimSpace(snap.ShippingLines[0].Title)
			if method == "" {
				method = strings.TrimSpace(snap.ShippingLines[0].MethodTitle)
			}
		}
		if method != "" {
			order.DeliveryMethod = &method
		}
	}
}

func textPointer(value pgtype.Text) *string {
	if !value.Valid {
		return nil
	}
	v := value.String
	return &v
}
func timePointer(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	v := value.Time.UTC()
	return &v
}

func (s *Service) Get(ctx context.Context, orderID string) (Order, error) {
	if s == nil || s.pool == nil {
		return Order{}, ErrUnavailable
	}
	if !validUUID(orderID) {
		return Order{}, ErrValidation
	}
	row, err := dbgen.New(s.pool).GetOrder(ctx, strings.ToLower(orderID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	order, err := decodeOrderRow(row)
	if err != nil {
		return Order{}, err
	}
	if err = loadExternalOrderEvidence(ctx, s.pool, &order); err != nil {
		return Order{}, err
	}
	return order, nil
}

// History returns the append-only status changes already recorded for an order. This first
// page is intentionally bounded; current order lifecycles produce only a handful of rows.
// The query's total ordering is (changed_at DESC, id DESC), so equal timestamps remain stable.
func (s *Service) History(ctx context.Context, orderID string) (OrderHistory, error) {
	if s == nil || s.pool == nil {
		return OrderHistory{}, ErrUnavailable
	}
	if !validUUID(orderID) {
		return OrderHistory{}, ErrValidation
	}
	if _, err := s.Get(ctx, orderID); err != nil {
		return OrderHistory{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT h.id,h.from_status,h.to_status,h.reason,h.changed_at,h.actor_user_id,u.email
FROM order_status_history h LEFT JOIN users u ON u.id=h.actor_user_id
WHERE h.order_id=$1::uuid ORDER BY h.changed_at DESC,h.id DESC LIMIT 100`, strings.ToLower(orderID))
	if err != nil {
		return OrderHistory{}, err
	}
	defer rows.Close()
	history := OrderHistory{History: make([]StatusChange, 0, 16)}
	for rows.Next() {
		var change StatusChange
		if err := rows.Scan(&change.ID, &change.FromStatus, &change.ToStatus, &change.Reason, &change.ChangedAt, &change.ActorUserID, &change.ActorEmail); err != nil {
			return OrderHistory{}, err
		}
		change.ChangedAt = change.ChangedAt.UTC()
		history.History = append(history.History, change)
	}
	if err := rows.Err(); err != nil {
		return OrderHistory{}, err
	}
	return history, nil
}

// ConfirmPayment records an operator's manual confirmation. It has no inventory or
// fulfillment side effects, and both the payment audit and idempotency response commit
// atomically with payment_status.
func (s *Service) ConfirmPayment(ctx context.Context, orderID, key string, input PaymentConfirmRequest) (Order, error) {
	if s == nil || s.pool == nil {
		return Order{}, ErrUnavailable
	}
	if !validUUID(orderID) || !keyPattern.MatchString(key) {
		return Order{}, ErrValidation
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || !validUUID(principal.ID) {
		return Order{}, ErrUnauthorized
	}
	input, err := input.normalized()
	if err != nil {
		return Order{}, err
	}
	hash, err := fingerprint(struct {
		OrderID, ActorID string
		Input            PaymentConfirmRequest
	}{strings.ToLower(orderID), strings.ToLower(principal.ID), input})
	if err != nil {
		return Order{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Order{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	var claimed int
	err = tx.QueryRow(ctx, `INSERT INTO inventory_commands(operation,request_key,fingerprint)
VALUES ('order_payment',$1,$2) ON CONFLICT (operation,request_key) DO NOTHING RETURNING 1`, key, hash).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		var savedHash string
		var status int16
		var body []byte
		if err = tx.QueryRow(ctx, `SELECT fingerprint,http_status,response FROM inventory_commands WHERE operation='order_payment' AND request_key=$1`, key).Scan(&savedHash, &status, &body); err != nil {
			return Order{}, err
		}
		if savedHash != hash {
			return Order{}, ErrIdempotencyConflict
		}
		if status != 200 {
			return Order{}, inventory.ErrInconsistent
		}
		var result Order
		if err = json.Unmarshal(body, &result); err != nil {
			return Order{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return Order{}, err
		}
		return result, nil
	}
	if err != nil {
		return Order{}, err
	}
	var channelCode string
	var internalOrder, testLazadaOrder, platformAlreadyPaid bool
	err = tx.QueryRow(ctx, `SELECT o.channel_code,o.channel_id IS NULL,
EXISTS(SELECT 1 FROM channels c JOIN lazada_connections l ON l.channel_id=c.id
       WHERE c.id=o.channel_id AND c.code='lazada' AND c.name='Lazada VN · seller test'
         AND c.status='connected' AND l.status='connected' AND l.refresh_token_ciphertext IS NULL),
lower(COALESCE(e.payment_status,'')) IN ('paid','success','succeeded')
FROM orders o LEFT JOIN order_external_snapshots e ON e.order_id=o.id
WHERE o.id=$1::uuid FOR UPDATE OF o`, strings.ToLower(orderID)).Scan(&channelCode, &internalOrder, &testLazadaOrder, &platformAlreadyPaid)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	if !internalOrder && (channelCode != "lazada" || !testLazadaOrder || platformAlreadyPaid) {
		return Order{}, ErrStateConflict
	}
	if testLazadaOrder && (!input.ConfirmReceived || input.TransactionReference == "") {
		return Order{}, ErrValidation
	}
	var exists bool
	err = tx.QueryRow(ctx, `UPDATE orders SET payment_status='paid',updated_at=clock_timestamp()
WHERE id=$1::uuid AND payment_status='pending' AND status<>'cancelled' AND
(channel_id IS NULL OR (channel_code='lazada' AND EXISTS(
  SELECT 1 FROM channels c JOIN lazada_connections l ON l.channel_id=c.id
  WHERE c.id=orders.channel_id AND c.code='lazada' AND c.name='Lazada VN · seller test'
    AND c.status='connected' AND l.status='connected' AND l.refresh_token_ciphertext IS NULL
))) RETURNING true`, strings.ToLower(orderID)).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		var found bool
		if e := tx.QueryRow(ctx, `SELECT true FROM orders WHERE id=$1::uuid`, strings.ToLower(orderID)).Scan(&found); errors.Is(e, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		} else if e != nil {
			return Order{}, e
		}
		return Order{}, ErrStateConflict
	}
	if err != nil {
		return Order{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO order_payment_confirmations(order_id,actor_user_id,note) VALUES($1::uuid,$2::uuid,$3)`, strings.ToLower(orderID), strings.ToLower(principal.ID), input.Note)
	if err != nil {
		return Order{}, err
	}
	var paidAmount int64
	var paidCurrency string
	if err = tx.QueryRow(ctx, `SELECT total_minor,currency FROM orders WHERE id=$1::uuid`, strings.ToLower(orderID)).Scan(&paidAmount, &paidCurrency); err != nil {
		return Order{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO order_payment_observations(order_id,source,external_status,currency,amount_paid,transaction_reference,note,observed_at,actor_user_id,evidence_fingerprint)
VALUES($1::uuid,'manual','confirmed',$2,$3,NULLIF($4,''),$5,clock_timestamp(),$6::uuid,$7) ON CONFLICT(order_id,evidence_fingerprint) DO NOTHING`, strings.ToLower(orderID), paidCurrency, paidAmount, input.TransactionReference, input.Note, strings.ToLower(principal.ID), hash); err != nil {
		return Order{}, err
	}
	row, err := dbgen.New(tx).GetOrder(ctx, strings.ToLower(orderID))
	if err != nil {
		return Order{}, err
	}
	result, err := decodeOrderRow(row)
	if err != nil {
		return Order{}, err
	}
	if err = loadExternalOrderEvidence(ctx, tx, &result); err != nil {
		return Order{}, err
	}
	body, err := json.Marshal(result)
	if err != nil {
		return Order{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE inventory_commands SET http_status=200,response=$2::jsonb WHERE operation='order_payment' AND request_key=$1`, key, string(body)); err != nil {
		return Order{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Order{}, err
	}
	return result, nil
}

// BulkShip applies the single allowed batch move (packed -> shipped) atomically. Orders are
// locked by UUID order. Marketplace progress jobs commit with the same transaction.
func (s *Service) BulkShip(ctx context.Context, key string, input BulkShipRequest) (BulkShipResult, error) {
	if s == nil || s.pool == nil {
		return BulkShipResult{}, ErrUnavailable
	}
	if !keyPattern.MatchString(key) {
		return BulkShipResult{}, ErrValidation
	}
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || !validUUID(principal.ID) {
		return BulkShipResult{}, ErrUnauthorized
	}
	input, err := input.normalized()
	if err != nil {
		return BulkShipResult{}, err
	}
	hash, err := fingerprint(struct {
		OrderIDs []string
		ActorID  string
	}{input.OrderIDs, strings.ToLower(principal.ID)})
	if err != nil {
		return BulkShipResult{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return BulkShipResult{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	var claimed int
	err = tx.QueryRow(ctx, `INSERT INTO inventory_commands(operation,request_key,fingerprint) VALUES('order_bulk',$1,$2)
ON CONFLICT(operation,request_key) DO NOTHING RETURNING 1`, key, hash).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		var savedHash string
		var status int16
		var body []byte
		if err = tx.QueryRow(ctx, `SELECT fingerprint,http_status,response FROM inventory_commands WHERE operation='order_bulk' AND request_key=$1`, key).Scan(&savedHash, &status, &body); err != nil {
			return BulkShipResult{}, err
		}
		if savedHash != hash {
			return BulkShipResult{}, ErrIdempotencyConflict
		}
		if status != 200 {
			return BulkShipResult{}, inventory.ErrInconsistent
		}
		var replay BulkShipResult
		if err = json.Unmarshal(body, &replay); err != nil {
			return BulkShipResult{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return BulkShipResult{}, err
		}
		return replay, nil
	}
	if err != nil {
		return BulkShipResult{}, err
	}
	for _, id := range input.OrderIDs {
		if err = lockOrderLifecycle(ctx, tx, id); err != nil {
			return BulkShipResult{}, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT id::text,status,channel_code FROM orders WHERE id=ANY($1::uuid[]) ORDER BY id FOR UPDATE`, input.OrderIDs)
	if err != nil {
		return BulkShipResult{}, err
	}
	count, eligible := 0, true
	for rows.Next() {
		var id, status, channelCode string
		if err = rows.Scan(&id, &status, &channelCode); err != nil {
			rows.Close()
			return BulkShipResult{}, err
		}
		count++
		if status != "packed" || channelCode == "lazada" || channelCode == "tiki" {
			eligible = false
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return BulkShipResult{}, err
	}
	if count != len(input.OrderIDs) {
		return BulkShipResult{}, ErrNotFound
	}
	if !eligible {
		return BulkShipResult{}, ErrStateConflict
	}
	moved, err := tx.Query(ctx, `UPDATE orders SET status='shipped',fulfillment_status='shipped',updated_at=clock_timestamp()
WHERE id=ANY($1::uuid[]) AND status='packed' RETURNING id::text`, input.OrderIDs)
	if err != nil {
		return BulkShipResult{}, err
	}
	var movedIDs []string
	for moved.Next() {
		var id string
		if err = moved.Scan(&id); err != nil {
			moved.Close()
			return BulkShipResult{}, err
		}
		movedIDs = append(movedIDs, id)
	}
	err = moved.Err()
	moved.Close()
	if err != nil {
		return BulkShipResult{}, err
	}
	if len(movedIDs) != len(input.OrderIDs) {
		return BulkShipResult{}, ErrStateConflict
	}
	for _, id := range movedIDs {
		if _, err = tx.Exec(ctx, `INSERT INTO order_status_history(order_id,from_status,to_status,actor_user_id) VALUES($1::uuid,'packed','shipped',$2::uuid)`, id, strings.ToLower(principal.ID)); err != nil {
			return BulkShipResult{}, err
		}
		var channelCode, externalID string
		if err = tx.QueryRow(ctx, `SELECT channel_code,COALESCE(external_id,'') FROM orders WHERE id=$1::uuid`, id).Scan(&channelCode, &externalID); err != nil {
			return BulkShipResult{}, err
		}
		if channelCode == "shopify" {
			if err = enqueueShopifyOrderSync(ctx, tx, id, externalID, "shipped"); err != nil {
				return BulkShipResult{}, err
			}
		} else if channelCode == "woocommerce" {
			if err = enqueueWooCommerceOrderSync(ctx, tx, id, "shipped"); err != nil {
				return BulkShipResult{}, err
			}
		}
	}
	result := BulkShipResult{Orders: make([]Order, 0, len(movedIDs))}
	q := dbgen.New(tx)
	for _, id := range input.OrderIDs {
		row, e := q.GetOrder(ctx, id)
		if e != nil {
			return BulkShipResult{}, e
		}
		order, e := decodeOrderRow(row)
		if e != nil {
			return BulkShipResult{}, e
		}
		result.Orders = append(result.Orders, order)
	}
	body, err := json.Marshal(result)
	if err != nil {
		return BulkShipResult{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE inventory_commands SET http_status=200,response=$2::jsonb WHERE operation='order_bulk' AND request_key=$1`, key, string(body)); err != nil {
		return BulkShipResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return BulkShipResult{}, err
	}
	return result, nil
}

func (s *Service) List(ctx context.Context, page ListParams) (OrderList, error) {
	if s == nil || s.pool == nil {
		return OrderList{}, ErrUnavailable
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	if (page.Status != "" && !orderStatusPattern.MatchString(page.Status)) ||
		(page.Channel != "" && !channelPattern.MatchString(page.Channel)) ||
		(page.Fulfillment != "" && !fulfillmentStatusPattern.MatchString(page.Fulfillment)) || len(page.Query) > 256 {
		return OrderList{}, ErrValidation
	}
	var statusArg, channelArg, fulfillmentArg, queryArg any
	if page.Status != "" {
		statusArg = page.Status
	}
	if page.Channel != "" {
		channelArg = page.Channel
	}
	if page.Fulfillment != "" {
		fulfillmentArg = page.Fulfillment
	}
	if page.Query != "" {
		queryArg = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(page.Query)
	}
	// Counts are computed over the same server-side search/channel/fulfillment/date scope.
	// total_count honors the selected status; status_counts intentionally omit that one filter
	// so tabs remain useful for showing the distribution in the current search scope.
	var total int64
	var statusCounts = map[string]int64{}
	var placedCount, confirmedCount, packedCount, shippedCount, deliveredCount, cancelledCount int64
	countSQL := `SELECT
  count(*) FILTER (WHERE ($1::text IS NULL OR o.status = $1::text)),
  count(*) FILTER (WHERE o.status = 'placed'),
  count(*) FILTER (WHERE o.status = 'confirmed'),
  count(*) FILTER (WHERE o.status = 'packed'),
  count(*) FILTER (WHERE o.status = 'shipped'),
  count(*) FILTER (WHERE o.status = 'delivered'),
  count(*) FILTER (WHERE o.status = 'cancelled')
FROM orders o
WHERE ($2::text IS NULL OR o.channel_code = $2::text)
  AND ($3::text IS NULL OR o.fulfillment_status = $3::text)
  AND ($4::text IS NULL OR lower(o.reference) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.external_id, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.customer_name, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.customer_phone, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\')
  AND ($5::timestamptz IS NULL OR o.placed_at >= $5::timestamptz)
  AND ($6::timestamptz IS NULL OR o.placed_at < $6::timestamptz)`
	if err := s.pool.QueryRow(ctx, countSQL, statusArg, channelArg, fulfillmentArg, queryArg, page.PlacedFrom, page.PlacedTo).Scan(
		&total, &placedCount, &confirmedCount, &packedCount, &shippedCount, &deliveredCount, &cancelledCount,
	); err != nil {
		return OrderList{}, err
	}
	statusCounts["placed"] = placedCount
	statusCounts["confirmed"] = confirmedCount
	statusCounts["packed"] = packedCount
	statusCounts["shipped"] = shippedCount
	statusCounts["delivered"] = deliveredCount
	statusCounts["cancelled"] = cancelledCount
	metrics := OrderMetrics{CurrencyValues: []OrderCurrencyMetric{}}
	metricScope := `WHERE ($1::text IS NULL OR o.status = $1::text)
  AND ($2::text IS NULL OR o.channel_code = $2::text)
  AND ($3::text IS NULL OR o.fulfillment_status = $3::text)
  AND ($4::text IS NULL OR lower(o.reference) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.external_id, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.customer_name, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.customer_phone, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\')
  AND ($5::timestamptz IS NULL OR o.placed_at >= $5::timestamptz)
  AND ($6::timestamptz IS NULL OR o.placed_at < $6::timestamptz)`
	currencyRows, err := s.pool.Query(ctx, `SELECT o.currency,
  COALESCE(sum(o.subtotal_minor),0)::bigint,
  COALESCE(sum(o.total_minor) FILTER (WHERE o.status <> 'cancelled'),0)::bigint,
  COALESCE(sum(o.total_minor) FILTER (WHERE o.status <> 'cancelled' AND o.payment_status = 'paid' AND EXISTS (SELECT 1 FROM order_payment_confirmations pc WHERE pc.order_id=o.id)),0)::bigint,
  COALESCE(sum(o.subtotal_minor) FILTER (WHERE o.status = 'cancelled'),0)::bigint
FROM orders o `+metricScope+` GROUP BY o.currency ORDER BY o.currency`, statusArg, channelArg, fulfillmentArg, queryArg, page.PlacedFrom, page.PlacedTo)
	if err != nil {
		return OrderList{}, err
	}
	for currencyRows.Next() {
		var value OrderCurrencyMetric
		if err = currencyRows.Scan(&value.Currency, &value.GrossOrderValueMinor, &value.NonCancelledValueMinor, &value.ManuallyPaidValueMinor, &value.CancelledOrderValueMinor); err != nil {
			currencyRows.Close()
			return OrderList{}, err
		}
		metrics.CurrencyValues = append(metrics.CurrencyValues, value)
	}
	err = currencyRows.Err()
	currencyRows.Close()
	if err != nil {
		return OrderList{}, err
	}
	unitSQL := `WITH scoped AS (SELECT o.id,o.status FROM orders o ` + metricScope + `)
SELECT
  count(DISTINCT scoped.id) FILTER (WHERE status='cancelled'),
  count(DISTINCT scoped.id) FILTER (WHERE status='delivered'),
  COALESCE(sum(oi.quantity) FILTER (WHERE scoped.status='delivered'),0)::bigint,
  COALESCE(sum(returned.quantity) FILTER (WHERE scoped.status='delivered'),0)::bigint
FROM scoped LEFT JOIN order_items oi ON oi.order_id=scoped.id
LEFT JOIN LATERAL (
  SELECT sum(ri.requested_quantity)::bigint AS quantity
  FROM order_return_items ri JOIN order_returns r ON r.id=ri.return_id
  WHERE ri.order_item_id=oi.id AND r.status IN ('received','completed','rejected')
) returned ON true`
	if err = s.pool.QueryRow(ctx, unitSQL, statusArg, channelArg, fulfillmentArg, queryArg, page.PlacedFrom, page.PlacedTo).Scan(&metrics.CancelledOrders, &metrics.DeliveredOrders, &metrics.DeliveredUnits, &metrics.ReturnedUnits); err != nil {
		return OrderList{}, err
	}
	if metrics.ReturnedUnits > metrics.DeliveredUnits {
		return OrderList{}, inventory.ErrInconsistent
	}
	metrics.NetDeliveredUnits = metrics.DeliveredUnits - metrics.ReturnedUnits
	args := []any{statusArg, channelArg, fulfillmentArg, queryArg, page.PlacedFrom, page.PlacedTo}
	// A cursor is a validated (placed_at, id) pair. Absent means "start from the newest",
	// which the keyset predicate expresses as the maximum possible timestamp.
	var cursorPlacedAt time.Time
	cursorID := "ffffffff-ffff-ffff-ffff-ffffffffffff"
	if page.Cursor == "" {
		cursorPlacedAt = time.Unix(1<<40, 0).UTC()
	} else {
		placedAt, id, err := cursor.DecodeTime(page.Cursor)
		if err != nil {
			return OrderList{}, err
		}
		cursorPlacedAt, cursorID = placedAt, id
	}
	args = append(args, cursorPlacedAt, cursorID, int32(limit+1))
	listSQL := `SELECT o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
       o.shop_id, o.channel_id, o.fulfillment_status, o.customer_name, o.customer_phone,
       o.currency, o.item_count, o.total_minor, o.placed_at, o.updated_at, o.cancelled_reason,
       origin.source, COALESCE(origin.batch_id,'')
FROM orders o JOIN order_data_origin origin ON origin.order_id=o.id
WHERE ($1::text IS NULL OR o.status = $1::text)
  AND ($2::text IS NULL OR o.channel_code = $2::text)
  AND ($3::text IS NULL OR o.fulfillment_status = $3::text)
  AND ($4::text IS NULL OR lower(o.reference) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.external_id, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.customer_name, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\'
       OR lower(coalesce(o.customer_phone, '')) LIKE '%' || lower($4::text) || '%' ESCAPE E'\\')
  AND ($5::timestamptz IS NULL OR o.placed_at >= $5::timestamptz)
  AND ($6::timestamptz IS NULL OR o.placed_at < $6::timestamptz)
  AND (o.placed_at, o.id) < ($7::timestamptz, $8::uuid)
ORDER BY o.placed_at DESC, o.id DESC
LIMIT $9::integer`
	rows, err := s.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return OrderList{}, err
	}
	defer rows.Close()
	orders := make([]Order, 0, limit)
	for rows.Next() {
		var row dbgen.ListOrdersRow
		var source, batch string
		if err := rows.Scan(&row.OID, &row.Reference, &row.ExternalID, &row.ChannelCode, &row.Status, &row.PaymentStatus,
			&row.ShopID, &row.ChannelID, &row.FulfillmentStatus, &row.CustomerName, &row.CustomerPhone,
			&row.Currency, &row.ItemCount, &row.TotalMinor, &row.PlacedAt, &row.UpdatedAt, &row.CancelledReason, &source, &batch); err != nil {
			return OrderList{}, err
		}
		order := toListOrder(row)
		order.DataOrigin, order.DataBatch = source, batch
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		return OrderList{}, err
	}
	hasMore := len(orders) > limit
	if hasMore {
		orders = orders[:limit]
	}
	list := OrderList{Orders: orders, TotalCount: total, StatusCounts: statusCounts, Metrics: metrics}
	// The extra probe row distinguishes a full final page from an actual next page. The cursor
	// resumes strictly after the last row returned to the client, never after the probe.
	if hasMore && len(orders) > 0 {
		last := orders[len(orders)-1]
		if !last.PlacedAt.IsZero() {
			list.NextCursor = cursor.Encode(last.PlacedAt.UTC().Format(time.RFC3339Nano), last.ID)
		}
	}
	return list, nil
}

// nullableText maps "" to SQL NULL. An empty customer name is not the same fact as a
// customer name that happens to be blank, and "unknown" should not read back as "".
//
// The same rule is mandatory rather than cosmetic for a cancellation reason:
// orders_cancelled_reason_matches_status reads NULL as "this order is not cancelled", so a
// fulfilment step that stored "" instead would fail the constraint, and one that stored a
// blank as if it were a reason would put text on the record that no person ever typed.
func nullableText(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}

func toOrder(row dbgen.FinalizeOrderRow, items []Item) Order {
	o := Order{
		ID:                row.OID,
		Reference:         row.Reference,
		ChannelCode:       row.ChannelCode,
		Status:            row.Status,
		PaymentStatus:     row.PaymentStatus,
		FulfillmentStatus: row.FulfillmentStatus,
		Currency:          row.Currency,
		ItemCount:         row.ItemCount,
		TotalMinor:        row.TotalMinor,
	}
	if row.ShopID.Valid {
		v := row.ShopID.String()
		o.ShopID = &v
	}
	if row.ChannelID.Valid {
		v := row.ChannelID.String()
		o.ChannelID = &v
	}
	if row.ExternalID.Valid {
		v := row.ExternalID.String
		o.ExternalID = &v
	}
	if row.CustomerName.Valid {
		v := row.CustomerName.String
		o.CustomerName = &v
	}
	if row.CustomerPhone.Valid {
		v := row.CustomerPhone.String
		o.CustomerPhone = &v
	}
	if row.CancelledReason.Valid {
		v := row.CancelledReason.String
		o.CancelledReason = &v
	}
	if row.PlacedAt.Valid {
		o.PlacedAt = row.PlacedAt.Time.UTC()
	}
	if row.UpdatedAt.Valid {
		o.UpdatedAt = row.UpdatedAt.Time.UTC()
	}
	if items != nil {
		o.Items = items
	}
	return o
}

func toListOrder(row dbgen.ListOrdersRow) Order {
	o := Order{
		ID:                row.OID,
		Reference:         row.Reference,
		ChannelCode:       row.ChannelCode,
		Status:            row.Status,
		PaymentStatus:     row.PaymentStatus,
		FulfillmentStatus: row.FulfillmentStatus,
		Currency:          row.Currency,
		ItemCount:         row.ItemCount,
		TotalMinor:        row.TotalMinor,
	}
	if row.ShopID.Valid {
		v := row.ShopID.String()
		o.ShopID = &v
	}
	if row.ChannelID.Valid {
		v := row.ChannelID.String()
		o.ChannelID = &v
	}
	if row.ExternalID.Valid {
		v := row.ExternalID.String
		o.ExternalID = &v
	}
	if row.CustomerName.Valid {
		v := row.CustomerName.String
		o.CustomerName = &v
	}
	if row.CustomerPhone.Valid {
		v := row.CustomerPhone.String
		o.CustomerPhone = &v
	}
	if row.CancelledReason.Valid {
		v := row.CancelledReason.String
		o.CancelledReason = &v
	}
	if row.PlacedAt.Valid {
		o.PlacedAt = row.PlacedAt.Time.UTC()
	}
	if row.UpdatedAt.Valid {
		o.UpdatedAt = row.UpdatedAt.Time.UTC()
	}
	return o
}

func decodeOrderRow(row dbgen.GetOrderRow) (Order, error) {
	o := toOrder(dbgen.FinalizeOrderRow{
		OID: row.OID, Reference: row.Reference, ExternalID: row.ExternalID,
		ChannelCode: row.ChannelCode, Status: row.Status, PaymentStatus: row.PaymentStatus,
		ShopID: row.ShopID, ChannelID: row.ChannelID,
		FulfillmentStatus: row.FulfillmentStatus, CustomerName: row.CustomerName,
		CustomerPhone: row.CustomerPhone, Currency: row.Currency, ItemCount: row.ItemCount,
		TotalMinor: row.TotalMinor, PlacedAt: row.PlacedAt, UpdatedAt: row.UpdatedAt,
		CancelledReason: row.CancelledReason,
	}, nil)
	o.DataOrigin, o.DataBatch = row.DataOrigin, row.DataBatch
	if !validUUID(o.ID) {
		return o, inventory.ErrInconsistent
	}
	// Items arrive as JSON from a jsonb_agg in the query.
	if row.Items != nil {
		encoded, err := json.Marshal(row.Items)
		if err != nil {
			return o, inventory.ErrInconsistent
		}
		var items []Item
		if err := json.Unmarshal(encoded, &items); err != nil {
			return o, inventory.ErrInconsistent
		}
		o.Items = items
	}
	return o, nil
}

func fingerprint(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func decodeOrder(raw []byte) (Order, error) {
	var o Order
	if err := json.Unmarshal(raw, &o); err != nil || !validUUID(o.ID) || o.ItemCount <= 0 || o.TotalMinor < 0 {
		return o, inventory.ErrInconsistent
	}
	return o, nil
}
