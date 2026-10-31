package receiving

import (
	"context"
	"crypto/rand"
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
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

type Commands interface {
	Create(ctx context.Context, key string, input CreateReceiptRequest) (Receipt, error)
	Get(ctx context.Context, id string) (Receipt, error)
	List(ctx context.Context, query ListReceiptsQuery) (ReceiptsPage, error)
	Receive(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error)
	Cancel(ctx context.Context, id string, key string, input CancelReceiptRequest) (Receipt, error)
}

type Service struct {
	pool   *pgxpool.Pool
	events func(*dbgen.Queries) outbox.Recorder
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) WithEvents(factory func(*dbgen.Queries) outbox.Recorder) *Service {
	if s == nil {
		return nil
	}
	copied := *s
	copied.events = factory
	return &copied
}

func fingerprint(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func generateReceiptNumber() string {
	var raw [4]byte
	_, _ = rand.Read(raw[:])
	return fmt.Sprintf("REC-%s-%s", time.Now().UTC().Format("20060102"), strings.ToUpper(hex.EncodeToString(raw[:])))
}

func (s *Service) Create(ctx context.Context, key string, input CreateReceiptRequest) (Receipt, error) {
	if s == nil || s.pool == nil {
		return Receipt{}, ErrUnavailable
	}
	if !receiptNumberPattern.MatchString(key) {
		return Receipt{}, fmt.Errorf("%w: invalid idempotency key format", ErrValidation)
	}
	input, err := input.normalized()
	if err != nil {
		return Receipt{}, err
	}
	hash, err := fingerprint(input)
	if err != nil {
		return Receipt{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Receipt{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation:   "receipt_create",
		RequestKey:  key,
		Fingerprint: hash,
		Reason:      "",
	})
	if err != nil {
		return Receipt{}, err
	}

	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation:  "receipt_create",
			RequestKey: key,
		})
		if err != nil {
			return Receipt{}, err
		}
		if saved.Fingerprint != hash {
			return Receipt{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 201 {
			return Receipt{}, ErrInconsistent
		}
		var replayed Receipt
		if err := json.Unmarshal(saved.Response, &replayed); err != nil {
			return Receipt{}, ErrInconsistent
		}
		return replayed, nil
	}

	receiptNumber := input.ReceiptNumber
	if receiptNumber == "" {
		receiptNumber = generateReceiptNumber()
	}

	var actorUserID pgtype.UUID
	var actorEmail string
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		_ = actorUserID.Scan(principal.ID)
		actorEmail = principal.Email
	}

	receiptRow, err := q.InsertReceipt(ctx, dbgen.InsertReceiptParams{
		ReceiptNumber:   receiptNumber,
		SupplierName:    input.SupplierName,
		ReferenceNumber: input.ReferenceNumber,
		Note:            input.Note,
		CreatedByUserID: actorUserID,
		CreatedByEmail:  actorEmail,
	})
	if err != nil {
		if strings.Contains(err.Error(), "receipts_number_unique") {
			return Receipt{}, ErrDuplicateNumber
		}
		return Receipt{}, err
	}

	for _, item := range input.Items {
		variant, err := q.ResolveOrderVariant(ctx, item.SKU)
		if errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, fmt.Errorf("%w: SKU %s not found", ErrNotFound, item.SKU)
		}
		if err != nil {
			return Receipt{}, err
		}

		if _, err := q.InsertReceiptItem(ctx, dbgen.InsertReceiptItemParams{
			ReceiptID:        receiptRow.ID,
			VariantID:        variant.VariantID,
			SKU:              item.SKU,
			ProductName:      variant.ProductName,
			ExpectedQuantity: item.ExpectedQuantity,
			UnitCostMinor:    optionalCost(item.UnitCostMinor),
		}); err != nil {
			return Receipt{}, err
		}
	}

	receipt, err := fetchFullReceipt(ctx, q, receiptRow.ID)
	if err != nil {
		return Receipt{}, err
	}

	body, err := json.Marshal(receipt)
	if err != nil {
		return Receipt{}, err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation:  "receipt_create",
		RequestKey: key,
		HttpStatus: 201,
		Response:   body,
	})
	if err != nil {
		return Receipt{}, err
	}
	if changed != 1 {
		return Receipt{}, ErrInconsistent
	}

	if err := tx.Commit(ctx); err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

func optionalCost(value *int64) pgtype.Int8 {
	if value == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *value, Valid: true}
}

func (s *Service) Get(ctx context.Context, id string) (Receipt, error) {
	if s == nil || s.pool == nil {
		return Receipt{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(id) {
		return Receipt{}, ErrNotFound
	}
	q := dbgen.New(s.pool)
	return fetchFullReceipt(ctx, q, id)
}

func (s *Service) List(ctx context.Context, query ListReceiptsQuery) (ReceiptsPage, error) {
	if s == nil || s.pool == nil {
		return ReceiptsPage{}, ErrUnavailable
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	cursorTime := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	cursorID := "ffffffff-ffff-ffff-ffff-ffffffffffff"
	if query.Cursor != "" {
		t, id, err := cursor.DecodeTime(query.Cursor)
		if err != nil {
			return ReceiptsPage{}, fmt.Errorf("%w: %v", ErrValidation, err)
		}
		cursorTime = t
		cursorID = id
	}

	var statusFilter pgtype.Text
	if query.Status != "" && query.Status != "all" {
		statusUpper := strings.ToUpper(query.Status)
		if statusUpper != StatusDraft && statusUpper != StatusPartiallyReceived && statusUpper != StatusReceived && statusUpper != StatusCancelled {
			return ReceiptsPage{}, fmt.Errorf("%w: invalid status filter", ErrValidation)
		}
		_ = statusFilter.Scan(statusUpper)
	}

	var queryFilter pgtype.Text
	trimmedQuery := strings.TrimSpace(query.Query)
	if trimmedQuery != "" {
		_ = queryFilter.Scan(trimmedQuery)
	}

	var cursorCreatedAt pgtype.Timestamptz
	_ = cursorCreatedAt.Scan(cursorTime)

	q := dbgen.New(s.pool)
	rows, err := q.ListReceipts(ctx, dbgen.ListReceiptsParams{
		CursorCreatedAt: cursorCreatedAt,
		CursorID:        cursorID,
		StatusFilter:    statusFilter,
		Query:           queryFilter,
		PageLimit:       int32(limit + 1),
	})
	if err != nil {
		return ReceiptsPage{}, err
	}

	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}

	items := make([]ReceiptSummary, len(rows))
	for i, r := range rows {
		items[i] = ReceiptSummary{
			ID:              r.ID,
			ReceiptNumber:   r.ReceiptNumber,
			SupplierName:    r.SupplierName,
			ReferenceNumber: r.ReferenceNumber,
			Status:          r.Status,
			Note:            r.Note,
			CreatedByUserID: r.CreatedByUserID,
			CreatedByEmail:  r.CreatedByEmail,
			CancelledReason: r.CancelledReason,
			CreatedAt:       r.CreatedAt.Time.UTC(),
			UpdatedAt:       r.UpdatedAt.Time.UTC(),
			ReceivedAt:      timeFromNullable(r.ReceivedAt),
			ItemCount:       r.ItemCount,
			TotalExpected:   r.TotalExpected,
			TotalReceived:   r.TotalReceived,
		}
	}

	var nextCursor string
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		nextCursor = cursor.Encode(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)
	}

	return ReceiptsPage{
		Items:      items,
		NextCursor: nextCursor,
	}, nil
}

func (s *Service) Receive(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error) {
	if s == nil || s.pool == nil {
		return Receipt{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(id) {
		return Receipt{}, ErrNotFound
	}
	if !receiptNumberPattern.MatchString(key) {
		return Receipt{}, fmt.Errorf("%w: invalid idempotency key format", ErrValidation)
	}
	input, err := input.normalized()
	if err != nil {
		return Receipt{}, err
	}
	hash, err := fingerprint(struct {
		ReceiptID string         `json:"receipt_id"`
		Input     ReceiveRequest `json:"input"`
	}{
		ReceiptID: strings.ToLower(id),
		Input:     input,
	})
	if err != nil {
		return Receipt{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Receipt{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation:   "receipt_receive",
		RequestKey:  key,
		Fingerprint: hash,
		Reason:      input.Note,
	})
	if err != nil {
		return Receipt{}, err
	}

	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation:  "receipt_receive",
			RequestKey: key,
		})
		if err != nil {
			return Receipt{}, err
		}
		if saved.Fingerprint != hash {
			return Receipt{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return Receipt{}, ErrInconsistent
		}
		var replayed Receipt
		if err := json.Unmarshal(saved.Response, &replayed); err != nil {
			return Receipt{}, ErrInconsistent
		}
		return replayed, nil
	}

	// 1. Lock receipt row
	receiptRow, err := q.GetReceiptForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, ErrNotFound
	}
	if err != nil {
		return Receipt{}, err
	}

	if receiptRow.Status == StatusCancelled || receiptRow.Status == StatusReceived {
		return Receipt{}, fmt.Errorf("%w: cannot receive items for receipt in status %s", ErrInvalidStatus, receiptRow.Status)
	}

	// 2. Lock receipt items
	existingItems, err := q.ListReceiptItemsForUpdate(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	itemMap := make(map[string]dbgen.ListReceiptItemsForUpdateRow)
	for _, item := range existingItems {
		itemMap[item.SKU] = item
	}

	// Verify all input items exist and do not exceed remaining quantity
	type processedItem struct {
		existing         dbgen.ListReceiptItemsForUpdateRow
		input            ReceiveItemInput
		acceptedQuantity int32
		rejectedQuantity int32
		onHandBefore     int64
		onHandAfter      int64
	}
	toProcess := make([]processedItem, 0, len(input.Items))

	for _, reqItem := range input.Items {
		existing, ok := itemMap[reqItem.SKU]
		if !ok {
			return Receipt{}, fmt.Errorf("%w: SKU %s does not belong to receipt", ErrValidation, reqItem.SKU)
		}
		totalDelta := reqItem.AcceptedQuantity + reqItem.RejectedQuantity
		if int64(existing.ReceivedQuantity)+int64(totalDelta) > int64(existing.ExpectedQuantity) {
			return Receipt{}, fmt.Errorf("%w: received quantity for SKU %s (%d + %d) would exceed expected quantity (%d)",
				ErrExcessQuantity, reqItem.SKU, existing.ReceivedQuantity, totalDelta, existing.ExpectedQuantity)
		}
		toProcess = append(toProcess, processedItem{
			existing:         existing,
			input:            reqItem,
			acceptedQuantity: reqItem.AcceptedQuantity,
			rejectedQuantity: reqItem.RejectedQuantity,
		})
	}

	// 3. DEADLOCK PREVENTION: Lock balances in ascending variant_id order for all involved variants
	variantAccepted := make(map[string]int32)
	variantSKUs := make(map[string]string)
	allVariantIDsMap := make(map[string]bool)
	for _, p := range toProcess {
		allVariantIDsMap[p.existing.VariantID] = true
		variantSKUs[p.existing.VariantID] = p.existing.SKU
		if p.acceptedQuantity > 0 {
			variantAccepted[p.existing.VariantID] += p.acceptedQuantity
		}
	}

	sortedVariantIDs := make([]string, 0, len(allVariantIDsMap))
	for vID := range allVariantIDsMap {
		sortedVariantIDs = append(sortedVariantIDs, vID)
	}
	sort.Strings(sortedVariantIDs)

	variantBalancesBefore := make(map[string]outbox.Snapshot)
	variantBalancesAfter := make(map[string]outbox.Snapshot)
	variantVersions := make(map[string]int64)

	for _, vID := range sortedVariantIDs {
		bal, err := q.LockReservationBalance(ctx, vID)
		if errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, fmt.Errorf("%w: inventory balance missing for variant %s", ErrInconsistent, vID)
		}
		if err != nil {
			return Receipt{}, err
		}
		beforeSnap := outbox.Snapshot{
			OnHand:          bal.OnHand,
			Reserved:        bal.Reserved,
			SafetyBuffer:    bal.SafetyBuffer,
			AvailableToSell: bal.OnHand - bal.Reserved - bal.SafetyBuffer,
		}
		variantBalancesBefore[vID] = beforeSnap
		variantVersions[vID] = bal.Version

		accepted := variantAccepted[vID]
		if accepted > 0 {
			newBal, err := q.IncreaseOnHand(ctx, dbgen.IncreaseOnHandParams{
				VariantID:        vID,
				AcceptedQuantity: int64(accepted),
			})
			if err != nil {
				return Receipt{}, err
			}
			afterSnap := outbox.Snapshot{
				OnHand:          newBal.OnHand,
				Reserved:        newBal.Reserved,
				SafetyBuffer:    newBal.SafetyBuffer,
				AvailableToSell: newBal.AvailableToSell,
			}
			variantBalancesAfter[vID] = afterSnap
			variantVersions[vID] = newBal.Version
		} else {
			variantBalancesAfter[vID] = beforeSnap
		}
	}

	// 4. Record transactional outbox events for accepted stock changes
	var recorder outbox.Recorder = outbox.NewSQLRecorder(q)
	if s.events != nil {
		recorder = s.events(q)
	}

	for _, vID := range sortedVariantIDs {
		accepted := variantAccepted[vID]
		if accepted <= 0 {
			continue // rejected-only: no physical stock change, no outbox event
		}
		sku := variantSKUs[vID]
		event := outbox.Event{
			VariantID:     vID,
			SKU:           sku,
			Operation:     outbox.OpReceived,
			Source:        outbox.SourceReceiving,
			Before:        variantBalancesBefore[vID],
			After:         variantBalancesAfter[vID],
			Version:       variantVersions[vID],
			CorrelationID: strings.ToLower(id),
		}
		if err := recorder.Record(ctx, event); err != nil {
			return Receipt{}, err
		}
	}

	// 5. Create Receipt Event
	nextBatch, err := q.GetNextReceiptBatchNumber(ctx, id)
	if err != nil {
		return Receipt{}, err
	}

	var actorUserID pgtype.UUID
	var actorEmail string
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		_ = actorUserID.Scan(principal.ID)
		actorEmail = principal.Email
	}

	eventRow, err := q.InsertReceiptEvent(ctx, dbgen.InsertReceiptEventParams{
		ReceiptID:   id,
		BatchNumber: nextBatch,
		ActorUserID: actorUserID,
		ActorEmail:  actorEmail,
		Note:        input.Note,
	})
	if err != nil {
		return Receipt{}, err
	}

	// 6. Update items and record event items
	for _, p := range toProcess {
		vID := p.existing.VariantID
		onHandBefore := variantBalancesBefore[vID].OnHand
		onHandAfter := variantBalancesAfter[vID].OnHand

		if _, err := q.InsertReceiptEventItem(ctx, dbgen.InsertReceiptEventItemParams{
			EventID:          eventRow.ID,
			ReceiptItemID:    p.existing.ID,
			VariantID:        vID,
			SKU:              p.existing.SKU,
			AcceptedQuantity: p.acceptedQuantity,
			RejectedQuantity: p.rejectedQuantity,
			RejectionReason:  p.input.RejectionReason,
			OnHandBefore:     onHandBefore,
			OnHandAfter:      onHandAfter,
		}); err != nil {
			return Receipt{}, err
		}

		totalDelta := p.acceptedQuantity + p.rejectedQuantity
		if _, err := q.UpdateReceiptItemQuantities(ctx, dbgen.UpdateReceiptItemQuantitiesParams{
			ItemID:        p.existing.ID,
			ReceivedDelta: totalDelta,
			AcceptedDelta: p.acceptedQuantity,
			RejectedDelta: p.rejectedQuantity,
		}); err != nil {
			return Receipt{}, err
		}
	}

	// 6. Check overall receipt status
	refreshedItems, err := q.ListReceiptItems(ctx, id)
	if err != nil {
		return Receipt{}, err
	}

	allComplete := true
	for _, item := range refreshedItems {
		if item.ReceivedQuantity < item.ExpectedQuantity {
			allComplete = false
			break
		}
	}

	newStatus := StatusPartiallyReceived
	if allComplete {
		newStatus = StatusReceived
	}

	now := time.Now().UTC()
	var receivedAt pgtype.Timestamptz
	_ = receivedAt.Scan(now)

	if _, err := q.UpdateReceiptStatus(ctx, dbgen.UpdateReceiptStatusParams{
		ReceiptID:  id,
		Status:     newStatus,
		ReceivedAt: receivedAt,
	}); err != nil {
		return Receipt{}, err
	}

	fullReceipt, err := fetchFullReceipt(ctx, q, id)
	if err != nil {
		return Receipt{}, err
	}

	body, err := json.Marshal(fullReceipt)
	if err != nil {
		return Receipt{}, err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation:  "receipt_receive",
		RequestKey: key,
		HttpStatus: 200,
		Response:   body,
	})
	if err != nil {
		return Receipt{}, err
	}
	if changed != 1 {
		return Receipt{}, ErrInconsistent
	}

	if err := tx.Commit(ctx); err != nil {
		return Receipt{}, err
	}
	return fullReceipt, nil
}

func (s *Service) Cancel(ctx context.Context, id string, key string, input CancelReceiptRequest) (Receipt, error) {
	if s == nil || s.pool == nil {
		return Receipt{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(id) {
		return Receipt{}, ErrNotFound
	}
	if !receiptNumberPattern.MatchString(key) {
		return Receipt{}, fmt.Errorf("%w: invalid idempotency key format", ErrValidation)
	}
	input, err := input.normalized()
	if err != nil {
		return Receipt{}, err
	}
	hash, err := fingerprint(struct {
		ReceiptID string               `json:"receipt_id"`
		Input     CancelReceiptRequest `json:"input"`
	}{
		ReceiptID: strings.ToLower(id),
		Input:     input,
	})
	if err != nil {
		return Receipt{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Receipt{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation:   "receipt_cancel",
		RequestKey:  key,
		Fingerprint: hash,
		Reason:      input.Reason,
	})
	if err != nil {
		return Receipt{}, err
	}

	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation:  "receipt_cancel",
			RequestKey: key,
		})
		if err != nil {
			return Receipt{}, err
		}
		if saved.Fingerprint != hash {
			return Receipt{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return Receipt{}, ErrInconsistent
		}
		var replayed Receipt
		if err := json.Unmarshal(saved.Response, &replayed); err != nil {
			return Receipt{}, ErrInconsistent
		}
		return replayed, nil
	}

	receiptRow, err := q.GetReceiptForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, ErrNotFound
	}
	if err != nil {
		return Receipt{}, err
	}

	if receiptRow.Status != StatusDraft {
		return Receipt{}, fmt.Errorf("%w: cannot cancel receipt in status %s (only DRAFT receipts can be cancelled)", ErrInvalidStatus, receiptRow.Status)
	}

	var reasonText pgtype.Text
	_ = reasonText.Scan(input.Reason)

	if _, err := q.UpdateReceiptStatus(ctx, dbgen.UpdateReceiptStatusParams{
		ReceiptID:       id,
		Status:          StatusCancelled,
		CancelledReason: reasonText,
	}); err != nil {
		return Receipt{}, err
	}

	fullReceipt, err := fetchFullReceipt(ctx, q, id)
	if err != nil {
		return Receipt{}, err
	}

	body, err := json.Marshal(fullReceipt)
	if err != nil {
		return Receipt{}, err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation:  "receipt_cancel",
		RequestKey: key,
		HttpStatus: 200,
		Response:   body,
	})
	if err != nil {
		return Receipt{}, err
	}
	if changed != 1 {
		return Receipt{}, ErrInconsistent
	}

	if err := tx.Commit(ctx); err != nil {
		return Receipt{}, err
	}
	return fullReceipt, nil
}

type rawEventItem struct {
	ID               string `json:"id"`
	ReceiptItemID    string `json:"receipt_item_id"`
	VariantID        string `json:"variant_id"`
	SKU              string `json:"sku"`
	AcceptedQuantity int32  `json:"accepted_quantity"`
	RejectedQuantity int32  `json:"rejected_quantity"`
	RejectionReason  string `json:"rejection_reason"`
	OnHandBefore     int64  `json:"on_hand_before"`
	OnHandAfter      int64  `json:"on_hand_after"`
}

type rawEvent struct {
	ID          string         `json:"id"`
	ReceiptID   string         `json:"receipt_id"`
	BatchNumber int32          `json:"batch_number"`
	ActorUserID *string        `json:"actor_user_id"`
	ActorEmail  string         `json:"actor_email"`
	Note        string         `json:"note"`
	CreatedAt   string         `json:"created_at"`
	Items       []rawEventItem `json:"items"`
}

type rawReceiptItem struct {
	ID               string `json:"id"`
	ReceiptID        string `json:"receipt_id"`
	VariantID        string `json:"variant_id"`
	SKU              string `json:"sku"`
	ProductName      string `json:"product_name"`
	ExpectedQuantity int32  `json:"expected_quantity"`
	UnitCostMinor    *int64 `json:"unit_cost_minor"`
	ReceivedQuantity int32  `json:"received_quantity"`
	AcceptedQuantity int32  `json:"accepted_quantity"`
	RejectedQuantity int32  `json:"rejected_quantity"`
	CreatedAt        string `json:"created_at"`
}

func fetchFullReceipt(ctx context.Context, q *dbgen.Queries, id string) (Receipt, error) {
	row, err := q.GetReceipt(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, ErrNotFound
	}
	if err != nil {
		return Receipt{}, err
	}

	var rawItems []rawReceiptItem
	if row.Items != nil {
		encoded, err := json.Marshal(row.Items)
		if err != nil {
			return Receipt{}, fmt.Errorf("%w: marshaling items: %v", ErrInconsistent, err)
		}
		if err := json.Unmarshal(encoded, &rawItems); err != nil {
			return Receipt{}, fmt.Errorf("%w: parsing items: %v", ErrInconsistent, err)
		}
	}

	items := make([]ReceiptItem, len(rawItems))
	var totalExpected, totalReceived int32
	for i, ri := range rawItems {
		createdAt, _ := time.Parse(time.RFC3339Nano, ri.CreatedAt)
		if createdAt.IsZero() {
			createdAt, _ = time.Parse(time.RFC3339, ri.CreatedAt)
		}
		items[i] = ReceiptItem{
			ID:                ri.ID,
			ReceiptID:         ri.ReceiptID,
			VariantID:         ri.VariantID,
			SKU:               ri.SKU,
			ProductName:       ri.ProductName,
			ExpectedQuantity:  ri.ExpectedQuantity,
			UnitCostMinor:     ri.UnitCostMinor,
			ReceivedQuantity:  ri.ReceivedQuantity,
			AcceptedQuantity:  ri.AcceptedQuantity,
			RejectedQuantity:  ri.RejectedQuantity,
			RemainingQuantity: ri.ExpectedQuantity - ri.ReceivedQuantity,
			CreatedAt:         createdAt,
		}
		totalExpected += ri.ExpectedQuantity
		totalReceived += ri.ReceivedQuantity
	}

	var rawEvents []rawEvent
	if row.Events != nil {
		encoded, err := json.Marshal(row.Events)
		if err != nil {
			return Receipt{}, fmt.Errorf("%w: marshaling events: %v", ErrInconsistent, err)
		}
		if err := json.Unmarshal(encoded, &rawEvents); err != nil {
			return Receipt{}, fmt.Errorf("%w: parsing events: %v", ErrInconsistent, err)
		}
	}

	events := make([]ReceiptEvent, len(rawEvents))
	for i, re := range rawEvents {
		createdAt, _ := time.Parse(time.RFC3339Nano, re.CreatedAt)
		if createdAt.IsZero() {
			createdAt, _ = time.Parse(time.RFC3339, re.CreatedAt)
		}
		eventItems := make([]ReceiptEventItem, len(re.Items))
		for j, rei := range re.Items {
			eventItems[j] = ReceiptEventItem{
				ID:               rei.ID,
				ReceiptItemID:    rei.ReceiptItemID,
				VariantID:        rei.VariantID,
				SKU:              rei.SKU,
				AcceptedQuantity: rei.AcceptedQuantity,
				RejectedQuantity: rei.RejectedQuantity,
				RejectionReason:  rei.RejectionReason,
				OnHandBefore:     rei.OnHandBefore,
				OnHandAfter:      rei.OnHandAfter,
			}
		}
		actorID := ""
		if re.ActorUserID != nil {
			actorID = *re.ActorUserID
		}
		events[i] = ReceiptEvent{
			ID:          re.ID,
			ReceiptID:   re.ReceiptID,
			BatchNumber: re.BatchNumber,
			ActorUserID: actorID,
			ActorEmail:  re.ActorEmail,
			Note:        re.Note,
			CreatedAt:   createdAt,
			Items:       eventItems,
		}
	}

	return Receipt{
		ID:              row.ID,
		ReceiptNumber:   row.ReceiptNumber,
		SupplierName:    row.SupplierName,
		ReferenceNumber: row.ReferenceNumber,
		Status:          row.Status,
		Note:            row.Note,
		CreatedByUserID: row.CreatedByUserID,
		CreatedByEmail:  row.CreatedByEmail,
		CancelledReason: row.CancelledReason,
		CreatedAt:       row.CreatedAt.Time.UTC(),
		UpdatedAt:       row.UpdatedAt.Time.UTC(),
		ReceivedAt:      timeFromNullable(row.ReceivedAt),
		ItemCount:       int32(len(items)),
		TotalExpected:   totalExpected,
		TotalReceived:   totalReceived,
		Items:           items,
		Events:          events,
	}, nil
}

func textFromNullable(t pgtype.Text) string {
	if !t.Valid {
		return ""
	}
	return t.String
}

func timeFromNullable(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time.UTC()
	return &v
}
