package orders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

type returnQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func actorFrom(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !validUUID(p.ID) {
		return auth.Principal{}, ErrUnauthorized
	}
	return p, nil
}
func returnCommandHash(value any) (string, error) {
	b, e := json.Marshal(value)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
func claimReturnCommand(ctx context.Context, tx pgx.Tx, operation, key, hash string) ([]byte, bool, error) {
	var one int
	err := tx.QueryRow(ctx, `INSERT INTO inventory_commands(operation,request_key,fingerprint) VALUES($1,$2,$3) ON CONFLICT(operation,request_key) DO NOTHING RETURNING 1`, operation, key, hash).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		var oldHash string
		var status int16
		var body []byte
		if err = tx.QueryRow(ctx, `SELECT fingerprint,http_status,response FROM inventory_commands WHERE operation=$1 AND request_key=$2`, operation, key).Scan(&oldHash, &status, &body); err != nil {
			return nil, false, err
		}
		if oldHash != hash {
			return nil, false, ErrIdempotencyConflict
		}
		if status != 200 {
			return nil, false, inventory.ErrInconsistent
		}
		return body, true, nil
	}
	return nil, false, err
}
func completeReturnCommand(ctx context.Context, tx pgx.Tx, operation, key string, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE inventory_commands SET http_status=200,response=$3::jsonb WHERE operation=$1 AND request_key=$2`, operation, key, string(body))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return inventory.ErrInconsistent
	}
	return nil
}

func (s *Service) Returns(ctx context.Context, orderID string) (ReturnsSummary, error) {
	if s == nil || s.pool == nil {
		return ReturnsSummary{}, ErrUnavailable
	}
	if !validUUID(orderID) {
		return ReturnsSummary{}, ErrValidation
	}
	if _, err := s.Get(ctx, orderID); err != nil {
		return ReturnsSummary{}, err
	}
	result := ReturnsSummary{Returns: []OrderReturn{}, ReturnableItems: []ReturnableItem{}, RefundObservations: []RefundObservation{}}
	rows, err := s.pool.Query(ctx, `SELECT oi.id::text,oi.sku,oi.name,oi.quantity,COALESCE(sum(CASE
  WHEN r.status='requested' THEN ri.requested_quantity
  WHEN r.status IN ('received','completed','rejected') THEN ri.received_quantity
  ELSE 0 END),0)::integer
FROM order_items oi LEFT JOIN order_return_items ri ON ri.order_item_id=oi.id LEFT JOIN order_returns r ON r.id=ri.return_id
WHERE oi.order_id=$1::uuid GROUP BY oi.id ORDER BY oi.sku`, strings.ToLower(orderID))
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var x ReturnableItem
		if err = rows.Scan(&x.OrderItemID, &x.SKU, &x.Name, &x.SoldQuantity, &x.PreviouslyRequested); err != nil {
			rows.Close()
			return result, err
		}
		x.RemainingQuantity = x.SoldQuantity - x.PreviouslyRequested
		if x.RemainingQuantity < 0 {
			rows.Close()
			return result, inventory.ErrInconsistent
		}
		result.ReturnableItems = append(result.ReturnableItems, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	rs, err := s.pool.Query(ctx, `SELECT id::text FROM order_returns WHERE order_id=$1::uuid ORDER BY created_at DESC,id DESC`, strings.ToLower(orderID))
	if err != nil {
		return result, err
	}
	var ids []string
	for rs.Next() {
		var id string
		if err = rs.Scan(&id); err != nil {
			rs.Close()
			return result, err
		}
		ids = append(ids, id)
	}
	err = rs.Err()
	rs.Close()
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		ret, e := loadReturn(ctx, s.pool, id)
		if e != nil {
			return result, e
		}
		result.Returns = append(result.Returns, ret)
	}
	refunds, err := s.pool.Query(ctx, `SELECT external_refund_id,status,amount::text,currency,source,observed_at
FROM order_refund_observations WHERE order_id=$1::uuid ORDER BY observed_at DESC,id DESC LIMIT 100`, strings.ToLower(orderID))
	if err != nil {
		return result, err
	}
	for refunds.Next() {
		var observation RefundObservation
		var amount pgtype.Text
		if err = refunds.Scan(&observation.ExternalRefundID, &observation.Status, &amount, &observation.Currency, &observation.Source, &observation.ObservedAt); err != nil {
			refunds.Close()
			return result, err
		}
		observation.Amount = textPointer(amount)
		observation.ObservedAt = observation.ObservedAt.UTC()
		result.RefundObservations = append(result.RefundObservations, observation)
	}
	if err = refunds.Err(); err != nil {
		refunds.Close()
		return result, err
	}
	refunds.Close()
	return result, nil
}

func (s *Service) CreateReturn(ctx context.Context, orderID, key string, input ReturnCreateRequest) (OrderReturn, error) {
	if s == nil || s.pool == nil {
		return OrderReturn{}, ErrUnavailable
	}
	if !validUUID(orderID) || !keyPattern.MatchString(key) {
		return OrderReturn{}, ErrValidation
	}
	actor, err := actorFrom(ctx)
	if err != nil {
		return OrderReturn{}, err
	}
	input, err = input.normalized()
	if err != nil {
		return OrderReturn{}, err
	}
	hash, err := returnCommandHash(struct {
		OrderID, ActorID string
		Input            ReturnCreateRequest
	}{strings.ToLower(orderID), strings.ToLower(actor.ID), input})
	if err != nil {
		return OrderReturn{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return OrderReturn{}, err
	}
	defer rollbackReturn(tx)
	body, replay, err := claimReturnCommand(ctx, tx, "order_return_create", key, hash)
	if err != nil {
		return OrderReturn{}, err
	}
	if replay {
		var ret OrderReturn
		if err = json.Unmarshal(body, &ret); err != nil {
			return ret, err
		}
		if err = tx.Commit(ctx); err != nil {
			return OrderReturn{}, err
		}
		return ret, nil
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1::uuid FOR UPDATE`, strings.ToLower(orderID)).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderReturn{}, ErrNotFound
	}
	if err != nil {
		return OrderReturn{}, err
	}
	if status != "delivered" {
		return OrderReturn{}, ErrStateConflict
	}
	for _, line := range input.Items {
		var sold, requested int32
		err = tx.QueryRow(ctx, `SELECT oi.quantity,COALESCE(sum(CASE
  WHEN r.status='requested' THEN ri.requested_quantity
  WHEN r.status IN ('received','completed','rejected') THEN ri.received_quantity
  ELSE 0 END),0)::integer FROM order_items oi LEFT JOIN order_return_items ri ON ri.order_item_id=oi.id LEFT JOIN order_returns r ON r.id=ri.return_id WHERE oi.id=$1::uuid AND oi.order_id=$2::uuid GROUP BY oi.id`, line.OrderItemID, strings.ToLower(orderID)).Scan(&sold, &requested)
		if errors.Is(err, pgx.ErrNoRows) {
			return OrderReturn{}, ErrValidation
		}
		if err != nil {
			return OrderReturn{}, err
		}
		if line.Quantity > sold-requested {
			return OrderReturn{}, ErrStateConflict
		}
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO order_returns(order_id,reason,created_by) VALUES($1::uuid,$2,$3::uuid) RETURNING id::text`, strings.ToLower(orderID), input.Reason, strings.ToLower(actor.ID)).Scan(&id)
	if err != nil {
		return OrderReturn{}, err
	}
	for _, line := range input.Items {
		if _, err = tx.Exec(ctx, `INSERT INTO order_return_items(return_id,order_item_id,requested_quantity) VALUES($1::uuid,$2::uuid,$3)`, id, line.OrderItemID, line.Quantity); err != nil {
			return OrderReturn{}, err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO order_return_status_history(return_id,to_status,actor_user_id,reason) VALUES($1::uuid,'requested',$2::uuid,$3)`, id, strings.ToLower(actor.ID), input.Reason); err != nil {
		return OrderReturn{}, err
	}
	ret, err := loadReturn(ctx, tx, id)
	if err != nil {
		return ret, err
	}
	if err = completeReturnCommand(ctx, tx, "order_return_create", key, ret); err != nil {
		return ret, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ret, err
	}
	return ret, nil
}

func (s *Service) ReceiveReturn(ctx context.Context, returnID, key string) (OrderReturn, error) {
	return s.ReceiveReturnWithInput(ctx, returnID, key, ReturnReceiveRequest{})
}

func (s *Service) ReceiveReturnWithInput(ctx context.Context, returnID, key string, input ReturnReceiveRequest) (OrderReturn, error) {
	if s == nil || s.pool == nil {
		return OrderReturn{}, ErrUnavailable
	}
	if !validUUID(returnID) || !keyPattern.MatchString(key) {
		return OrderReturn{}, ErrValidation
	}
	actor, err := actorFrom(ctx)
	if err != nil {
		return OrderReturn{}, err
	}
	explicit := input.Explicit || len(input.Items) > 0
	if explicit {
		input, err = input.normalized()
		if err != nil {
			return OrderReturn{}, err
		}
	}
	var hash string
	if explicit {
		hash, err = returnCommandHash(struct {
			ReturnID, ActorID string
			Input             ReturnReceiveRequest
		}{strings.ToLower(returnID), strings.ToLower(actor.ID), input})
	} else {
		// Preserve idempotent retries from clients using the original no-body operation.
		hash, err = returnCommandHash(struct{ ReturnID, ActorID string }{strings.ToLower(returnID), strings.ToLower(actor.ID)})
	}
	if err != nil {
		return OrderReturn{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return OrderReturn{}, err
	}
	defer rollbackReturn(tx)
	body, replay, err := claimReturnCommand(ctx, tx, "order_return_receive", key, hash)
	if err != nil {
		return OrderReturn{}, err
	}
	if replay {
		var ret OrderReturn
		if err = json.Unmarshal(body, &ret); err != nil {
			return ret, err
		}
		if err = tx.Commit(ctx); err != nil {
			return ret, err
		}
		return ret, nil
	}
	var previous string
	err = tx.QueryRow(ctx, `SELECT status FROM order_returns WHERE id=$1::uuid FOR UPDATE`, strings.ToLower(returnID)).Scan(&previous)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderReturn{}, ErrNotFound
	}
	if err != nil {
		return OrderReturn{}, err
	}
	if previous != "requested" {
		return OrderReturn{}, ErrStateConflict
	}
	rows, err := tx.Query(ctx, `SELECT id::text,requested_quantity FROM order_return_items WHERE return_id=$1::uuid ORDER BY id FOR UPDATE`, strings.ToLower(returnID))
	if err != nil {
		return OrderReturn{}, err
	}
	type returnQuantity struct {
		id        string
		requested int32
	}
	var quantities []returnQuantity
	for rows.Next() {
		var item returnQuantity
		if err = rows.Scan(&item.id, &item.requested); err != nil {
			rows.Close()
			return OrderReturn{}, err
		}
		quantities = append(quantities, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return OrderReturn{}, err
	}
	received := make(map[string]int32, len(quantities))
	if explicit {
		if len(input.Items) != len(quantities) {
			return OrderReturn{}, ErrValidation
		}
		for _, item := range input.Items {
			received[item.ReturnItemID] = item.ReceivedQuantity
		}
	} else {
		for _, item := range quantities {
			received[item.id] = item.requested
		}
	}
	var receivedTotal int64
	for _, item := range quantities {
		count, ok := received[item.id]
		if !ok || count > item.requested {
			return OrderReturn{}, ErrValidation
		}
		receivedTotal += int64(count)
	}
	if receivedTotal == 0 {
		return OrderReturn{}, ErrValidation
	}
	for _, item := range quantities {
		if _, err = tx.Exec(ctx, `UPDATE order_return_items SET received_quantity=$2 WHERE id=$1::uuid`, item.id, received[item.id]); err != nil {
			return OrderReturn{}, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE order_returns SET status='received',received_by=$2::uuid,received_at=clock_timestamp() WHERE id=$1::uuid`, strings.ToLower(returnID), strings.ToLower(actor.ID))
	if err != nil {
		return OrderReturn{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO order_return_status_history(return_id,from_status,to_status,actor_user_id) VALUES($1::uuid,'requested','received',$2::uuid)`, strings.ToLower(returnID), strings.ToLower(actor.ID)); err != nil {
		return OrderReturn{}, err
	}
	ret, err := loadReturn(ctx, tx, returnID)
	if err != nil {
		return ret, err
	}
	if err = completeReturnCommand(ctx, tx, "order_return_receive", key, ret); err != nil {
		return ret, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ret, err
	}
	return ret, nil
}

func (s *Service) CloseReturn(ctx context.Context, returnID, key, target string, input ReturnCloseRequest) (OrderReturn, error) {
	if s == nil || s.pool == nil {
		return OrderReturn{}, ErrUnavailable
	}
	if !validUUID(returnID) || !keyPattern.MatchString(key) || (target != "cancelled" && target != "rejected") {
		return OrderReturn{}, ErrValidation
	}
	actor, err := actorFrom(ctx)
	if err != nil {
		return OrderReturn{}, err
	}
	input, err = input.normalized()
	if err != nil {
		return OrderReturn{}, err
	}
	operation := "order_return_" + map[string]string{"cancelled": "cancel", "rejected": "reject"}[target]
	hash, err := returnCommandHash(struct{ ReturnID, ActorID, Target, Reason string }{strings.ToLower(returnID), strings.ToLower(actor.ID), target, input.Reason})
	if err != nil {
		return OrderReturn{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return OrderReturn{}, err
	}
	defer rollbackReturn(tx)
	body, replay, err := claimReturnCommand(ctx, tx, operation, key, hash)
	if err != nil {
		return OrderReturn{}, err
	}
	if replay {
		var ret OrderReturn
		if err = json.Unmarshal(body, &ret); err != nil {
			return ret, err
		}
		if err = tx.Commit(ctx); err != nil {
			return ret, err
		}
		return ret, nil
	}
	var current string
	err = tx.QueryRow(ctx, `SELECT status FROM order_returns WHERE id=$1::uuid FOR UPDATE`, strings.ToLower(returnID)).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderReturn{}, ErrNotFound
	}
	if err != nil {
		return OrderReturn{}, err
	}
	if (target == "cancelled" && current != "requested") || (target == "rejected" && current != "received") {
		return OrderReturn{}, ErrStateConflict
	}
	if _, err = tx.Exec(ctx, `UPDATE order_returns SET status=$2 WHERE id=$1::uuid`, strings.ToLower(returnID), target); err != nil {
		return OrderReturn{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO order_return_status_history(return_id,from_status,to_status,actor_user_id,reason) VALUES($1::uuid,$2,$3,$4::uuid,$5)`, strings.ToLower(returnID), current, target, strings.ToLower(actor.ID), input.Reason); err != nil {
		return OrderReturn{}, err
	}
	ret, err := loadReturn(ctx, tx, returnID)
	if err != nil {
		return ret, err
	}
	if err = completeReturnCommand(ctx, tx, operation, key, ret); err != nil {
		return ret, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ret, err
	}
	return ret, nil
}

type inspectedLine struct {
	ID, OrderItemID, VariantID, SKU string
	Quantity                        int32
}

func (s *Service) InspectReturn(ctx context.Context, returnID, key string, input ReturnInspectRequest) (OrderReturn, error) {
	if s == nil || s.pool == nil {
		return OrderReturn{}, ErrUnavailable
	}
	if !validUUID(returnID) || !keyPattern.MatchString(key) {
		return OrderReturn{}, ErrValidation
	}
	actor, err := actorFrom(ctx)
	if err != nil {
		return OrderReturn{}, err
	}
	input, err = input.normalized()
	if err != nil {
		return OrderReturn{}, err
	}
	hash, err := returnCommandHash(struct {
		ReturnID, ActorID string
		Input             ReturnInspectRequest
	}{strings.ToLower(returnID), strings.ToLower(actor.ID), input})
	if err != nil {
		return OrderReturn{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return OrderReturn{}, err
	}
	defer rollbackReturn(tx)
	body, replay, err := claimReturnCommand(ctx, tx, "order_return_inspect", key, hash)
	if err != nil {
		return OrderReturn{}, err
	}
	if replay {
		var ret OrderReturn
		if err = json.Unmarshal(body, &ret); err != nil {
			return ret, err
		}
		if err = tx.Commit(ctx); err != nil {
			return ret, err
		}
		return ret, nil
	}
	var current string
	err = tx.QueryRow(ctx, `SELECT status FROM order_returns WHERE id=$1::uuid FOR UPDATE`, strings.ToLower(returnID)).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderReturn{}, ErrNotFound
	}
	if err != nil {
		return OrderReturn{}, err
	}
	if current != "received" {
		return OrderReturn{}, ErrStateConflict
	}
	rows, err := tx.Query(ctx, `SELECT ri.id::text,ri.order_item_id::text,oi.variant_id::text,oi.sku,ri.received_quantity FROM order_return_items ri JOIN order_items oi ON oi.id=ri.order_item_id WHERE ri.return_id=$1::uuid ORDER BY oi.variant_id,ri.id FOR UPDATE OF ri`, strings.ToLower(returnID))
	if err != nil {
		return OrderReturn{}, err
	}
	var lines []inspectedLine
	for rows.Next() {
		var x inspectedLine
		if err = rows.Scan(&x.ID, &x.OrderItemID, &x.VariantID, &x.SKU, &x.Quantity); err != nil {
			rows.Close()
			return OrderReturn{}, err
		}
		lines = append(lines, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return OrderReturn{}, err
	}
	if len(lines) != len(input.Items) {
		return OrderReturn{}, ErrValidation
	}
	inspection := make(map[string]ReturnInspectionLine, len(input.Items))
	for _, x := range input.Items {
		inspection[x.ReturnItemID] = x
	}
	for _, line := range lines {
		item, ok := inspection[line.ID]
		if !ok || item.SellableQuantity > line.Quantity {
			return OrderReturn{}, ErrValidation
		}
		if item.SellableQuantity < line.Quantity && item.ConditionNote == "" {
			return OrderReturn{}, ErrValidation
		}
	}
	var variantIDs []string
	restock := map[string]int64{}
	for _, line := range lines {
		qty := inspection[line.ID].SellableQuantity
		if qty > 0 {
			restock[line.VariantID] += int64(qty)
			variantIDs = append(variantIDs, line.VariantID)
		}
	}
	for _, line := range lines {
		item := inspection[line.ID]
		if _, err = tx.Exec(ctx, `UPDATE order_return_items SET sellable_quantity=$2,condition_note=$3 WHERE id=$1::uuid`, line.ID, item.SellableQuantity, item.ConditionNote); err != nil {
			return OrderReturn{}, err
		}
	}
	if len(variantIDs) > 0 {
		if s.events == nil {
			return OrderReturn{}, ErrUnavailable
		}
		sort.Strings(variantIDs)
		uniq := variantIDs[:0]
		for _, id := range variantIDs {
			if len(uniq) == 0 || uniq[len(uniq)-1] != id {
				uniq = append(uniq, id)
			}
		}
		locked, lockErr := reservations.NewTxEngine(dbgen.New(tx)).LockBalances(ctx, uniq)
		if lockErr != nil {
			return OrderReturn{}, lockErr
		}
		actorUUID := pgtype.UUID{}
		_ = actorUUID.Scan(actor.ID)
		for _, id := range uniq {
			before, ok := locked[id]
			if !ok {
				return OrderReturn{}, inventory.ErrInconsistent
			}
			qty := restock[id]
			var afterOnHand, version int64
			var reserved, safety int64
			err = tx.QueryRow(ctx, `UPDATE inventory_balances SET on_hand=on_hand+$2,version=version+1,updated_at=clock_timestamp() WHERE variant_id=$1::uuid RETURNING on_hand,reserved,safety_buffer,version`, id, qty).Scan(&afterOnHand, &reserved, &safety, &version)
			if err != nil {
				return OrderReturn{}, err
			}
			ats := afterOnHand - reserved - safety
			if ats < 0 {
				return OrderReturn{}, inventory.ErrInconsistent
			}
			var sku string
			if err = tx.QueryRow(ctx, `SELECT sku FROM product_variants WHERE id=$1::uuid`, id).Scan(&sku); err != nil {
				return OrderReturn{}, err
			}
			requestKey := "return-" + strings.ToLower(returnID) + "-" + id
			reason := "Customer return inspection; return " + strings.ToLower(returnID)
			if _, err = dbgen.New(tx).InsertInventoryAdjustment(ctx, dbgen.InsertInventoryAdjustmentParams{VariantID: id, RequestKey: requestKey, Delta: int32(qty), OnHandBefore: before.OnHand, OnHandAfter: afterOnHand, Reserved: reserved, SafetyBuffer: safety, AvailableToSell: ats, Reason: reason, ActorUserID: actorUUID}); err != nil {
				return OrderReturn{}, err
			}
			if err = s.events(dbgen.New(tx)).Record(ctx, outbox.Event{VariantID: id, SKU: sku, Operation: outbox.OpRestored, Source: outbox.SourceOrders, Before: outbox.Snapshot{OnHand: before.OnHand, Reserved: before.Reserved, SafetyBuffer: before.SafetyBuffer, AvailableToSell: before.OnHand - before.Reserved - before.SafetyBuffer}, After: outbox.Snapshot{OnHand: afterOnHand, Reserved: reserved, SafetyBuffer: safety, AvailableToSell: ats}, Version: version, CorrelationID: strings.ToLower(returnID)}); err != nil {
				return OrderReturn{}, err
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE order_returns SET status='completed',inspected_by=$2::uuid,inspected_at=clock_timestamp() WHERE id=$1::uuid`, strings.ToLower(returnID), strings.ToLower(actor.ID))
	if err != nil {
		return OrderReturn{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO order_return_status_history(return_id,from_status,to_status,actor_user_id) VALUES($1::uuid,'received','completed',$2::uuid)`, strings.ToLower(returnID), strings.ToLower(actor.ID)); err != nil {
		return OrderReturn{}, err
	}
	ret, err := loadReturn(ctx, tx, returnID)
	if err != nil {
		return ret, err
	}
	if err = completeReturnCommand(ctx, tx, "order_return_inspect", key, ret); err != nil {
		return ret, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ret, err
	}
	return ret, nil
}

func rollbackReturn(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func loadReturn(ctx context.Context, q returnQuerier, id string) (OrderReturn, error) {
	var r OrderReturn
	var received, inspected pgtype.Timestamptz
	err := q.QueryRow(ctx, `SELECT id::text,order_id::text,status,reason,created_at,received_at,inspected_at FROM order_returns WHERE id=$1::uuid`, strings.ToLower(id)).Scan(&r.ID, &r.OrderID, &r.Status, &r.Reason, &r.CreatedAt, &received, &inspected)
	if err != nil {
		return r, err
	}
	r.CreatedAt = r.CreatedAt.UTC()
	if received.Valid {
		t := received.Time.UTC()
		r.ReceivedAt = &t
	}
	if inspected.Valid {
		t := inspected.Time.UTC()
		r.InspectedAt = &t
	}
	rows, err := q.Query(ctx, `SELECT ri.id::text,ri.order_item_id::text,oi.sku,oi.name,oi.quantity,ri.requested_quantity,ri.received_quantity,ri.sellable_quantity,ri.condition_note FROM order_return_items ri JOIN order_items oi ON oi.id=ri.order_item_id WHERE ri.return_id=$1::uuid ORDER BY oi.sku`, strings.ToLower(id))
	if err != nil {
		return r, err
	}
	r.Items = []ReturnItem{}
	for rows.Next() {
		var i ReturnItem
		if err = rows.Scan(&i.ID, &i.OrderItemID, &i.SKU, &i.Name, &i.SoldQuantity, &i.RequestedQuantity, &i.ReceivedQuantity, &i.SellableQuantity, &i.ConditionNote); err != nil {
			rows.Close()
			return r, err
		}
		r.Items = append(r.Items, i)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return r, err
	}
	h, err := q.Query(ctx, `SELECT h.id,h.from_status,h.to_status,h.actor_user_id::text,u.email,h.reason,h.changed_at FROM order_return_status_history h JOIN users u ON u.id=h.actor_user_id WHERE h.return_id=$1::uuid ORDER BY h.changed_at,h.id`, strings.ToLower(id))
	if err != nil {
		return r, err
	}
	r.History = []ReturnStatusChange{}
	for h.Next() {
		var x ReturnStatusChange
		var actorEmail pgtype.Text
		if err = h.Scan(&x.ID, &x.FromStatus, &x.ToStatus, &x.ActorUserID, &actorEmail, &x.Reason, &x.ChangedAt); err != nil {
			h.Close()
			return r, err
		}
		x.ActorEmail = textPointer(actorEmail)
		x.ChangedAt = x.ChangedAt.UTC()
		r.History = append(r.History, x)
	}
	err = h.Err()
	h.Close()
	if err != nil {
		return r, err
	}
	return r, nil
}
