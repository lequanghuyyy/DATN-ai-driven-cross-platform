package receiving

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
	Update(ctx context.Context, id string, key string, input UpdateReceiptRequest) (Receipt, error)
	PreviewReceive(ctx context.Context, id string, input ReceiveRequest) (ReceivePreviewResult, error)
	Receive(ctx context.Context, id string, key string, input ReceiveRequest) (Receipt, error)
	CloseShort(ctx context.Context, id string, key string, input CloseShortReceiptRequest) (Receipt, error)
	Cancel(ctx context.Context, id string, key string, input CancelReceiptRequest) (Receipt, error)
	ListAudit(ctx context.Context, id string) ([]ReceiptAuditEntry, error)
	ListRejections(ctx context.Context, receiptID string) ([]ReceiptRejection, error)
	HandleRejectionAction(ctx context.Context, receiptID string, rejectionID string, key string, input RejectionActionRequest) (ReceiptRejection, error)
	ListAttachments(ctx context.Context, receiptID string) ([]ReceiptAttachment, error)
	UploadAttachment(ctx context.Context, receiptID string, fileName string, description string, data []byte) (ReceiptAttachment, error)
	GetAttachmentContent(ctx context.Context, receiptID string, attachmentID string) (ReceiptAttachmentContent, error)
	DeleteAttachment(ctx context.Context, receiptID string, attachmentID string) error
	ExportCSV(ctx context.Context, id string) ([]byte, error)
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
		Reason:      input.Note,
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

	type resolvedItem struct {
		input   CreateItemInput
		variant dbgen.ResolveOrderVariantRow
	}
	resolvedItems := make([]resolvedItem, len(input.Items))
	for i, item := range input.Items {
		variant, err := q.ResolveOrderVariant(ctx, item.SKU)
		if errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, fmt.Errorf("%w: SKU %s not found", ErrNotFound, item.SKU)
		}
		if err != nil {
			return Receipt{}, err
		}
		resolvedItems[i] = resolvedItem{input: item, variant: variant}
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

	var totalExpected int32
	items := make([]ReceiptItem, len(resolvedItems))
	for i, rItem := range resolvedItems {
		var unitCost pgtype.Int8
		if rItem.input.UnitCostMinor != nil {
			_ = unitCost.Scan(*rItem.input.UnitCostMinor)
		}
		itemRow, err := q.InsertReceiptItem(ctx, dbgen.InsertReceiptItemParams{
			ReceiptID:        receiptRow.ID,
			VariantID:        rItem.variant.VariantID,
			SKU:              rItem.input.SKU,
			ProductName:      rItem.variant.ProductName,
			ExpectedQuantity: rItem.input.ExpectedQuantity,
			UnitCostMinor:    unitCost,
		})
		if err != nil {
			return Receipt{}, err
		}
		items[i] = ReceiptItem{
			ID:                itemRow.ID,
			ReceiptID:         itemRow.ReceiptID,
			VariantID:         itemRow.VariantID,
			SKU:               itemRow.SKU,
			ProductName:       itemRow.ProductName,
			ExpectedQuantity:  itemRow.ExpectedQuantity,
			UnitCostMinor:     rItem.input.UnitCostMinor,
			ReceivedQuantity:  0,
			InspectedQuantity: 0,
			AcceptedQuantity:  0,
			RejectedQuantity:  0,
			RemainingQuantity: itemRow.ExpectedQuantity,
			ReplacedQuantity:  0,
			ShortQuantity:     0,
			CreatedAt:         itemRow.CreatedAt.Time.UTC(),
		}
		totalExpected += itemRow.ExpectedQuantity
	}

	result := Receipt{
		ID:                  receiptRow.ID,
		ReceiptNumber:       receiptRow.ReceiptNumber,
		SupplierName:        receiptRow.SupplierName,
		ReferenceNumber:     receiptRow.ReferenceNumber,
		Status:              receiptRow.Status,
		Note:                receiptRow.Note,
		CreatedByUserID:     receiptRow.CreatedByUserID,
		CreatedByEmail:      receiptRow.CreatedByEmail,
		CancelledReason:     receiptRow.CancelledReason,
		ClosedShortReason:   receiptRow.ClosedShortReason,
		ClosedShortByUserID: receiptRow.ClosedShortByUserID,
		ClosedShortByEmail:  receiptRow.ClosedShortByEmail,
		ClosedShortAt:       timeFromNullable(receiptRow.ClosedShortAt),
		Version:             receiptRow.Version,
		CreatedAt:           receiptRow.CreatedAt.Time.UTC(),
		UpdatedAt:           receiptRow.UpdatedAt.Time.UTC(),
		ReceivedAt:          timeFromNullable(receiptRow.ReceivedAt),
		ItemCount:           int32(len(items)),
		TotalExpected:       totalExpected,
		TotalReceived:       0,
		TotalInspected:      0,
		TotalAccepted:       0,
		TotalRejected:       0,
		TotalRemaining:      totalExpected,
		Items:               items,
		Events:              []ReceiptEvent{},
		Rejections:          []ReceiptRejection{},
		Attachments:         []ReceiptAttachment{},
	}

	body, err := json.Marshal(result)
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
	return result, nil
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
		if statusUpper != StatusDraft && statusUpper != StatusPartiallyReceived && statusUpper != StatusReceived && statusUpper != StatusClosedShort && statusUpper != StatusCancelled {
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
			ID:                    r.ID,
			ReceiptNumber:         r.ReceiptNumber,
			SupplierName:          r.SupplierName,
			ReferenceNumber:       r.ReferenceNumber,
			Status:                r.Status,
			Note:                  r.Note,
			CreatedByUserID:       r.CreatedByUserID,
			CreatedByEmail:        r.CreatedByEmail,
			CancelledReason:       r.CancelledReason,
			ClosedShortReason:     r.ClosedShortReason,
			ClosedShortByEmail:    r.ClosedShortByEmail,
			ClosedShortAt:         timeFromNullable(r.ClosedShortAt),
			Version:               r.Version,
			CreatedAt:             r.CreatedAt.Time.UTC(),
			UpdatedAt:             r.UpdatedAt.Time.UTC(),
			ReceivedAt:            timeFromNullable(r.ReceivedAt),
			ItemCount:             r.ItemCount,
			TotalExpected:         r.TotalExpected,
			TotalReceived:         r.TotalReceived,
			TotalInspected:        r.TotalReceived,
			TotalAccepted:         r.TotalAccepted,
			TotalRejected:         r.TotalRejected,
			TotalRemaining:        r.TotalRemaining,
			PendingRejectionCount: r.PendingRejectionCount,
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

	if receiptRow.Status != StatusDraft && receiptRow.Status != StatusPartiallyReceived {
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

	// Pre-validate optimistic concurrency for inventory version
	itemExpectedVersions := make(map[string]*int64)
	for _, reqItem := range input.Items {
		if reqItem.ExpectedInventoryVersion != nil {
			itemExpectedVersions[reqItem.SKU] = reqItem.ExpectedInventoryVersion
		}
	}

	for _, vID := range sortedVariantIDs {
		bal, err := q.GetBalanceForUpdate(ctx, vID)
		if errors.Is(err, pgx.ErrNoRows) {
			sku := variantSKUs[vID]
			return Receipt{}, fmt.Errorf("%w: variant balance not found for SKU %s", ErrNotFound, sku)
		}
		if err != nil {
			return Receipt{}, err
		}

		sku := variantSKUs[vID]
		if expVer, ok := itemExpectedVersions[sku]; ok && expVer != nil {
			if *expVer != bal.Version {
				return Receipt{}, fmt.Errorf("%w: inventory balance version mismatch for SKU %s (expected %d, current %d)",
					ErrStaleInventory, sku, *expVer, bal.Version)
			}
		}

		beforeSnap := outbox.Snapshot{
			OnHand:          bal.OnHand,
			Reserved:        bal.Reserved,
			SafetyBuffer:    bal.SafetyBuffer,
			AvailableToSell: bal.AvailableToSell,
		}
		variantBalancesBefore[vID] = beforeSnap

		accepted := variantAccepted[vID]
		if accepted > 0 {
			updatedBal, err := q.IncreaseOnHand(ctx, dbgen.IncreaseOnHandParams{
				VariantID:        vID,
				AcceptedQuantity: int64(accepted),
			})
			if err != nil {
				return Receipt{}, err
			}
			afterSnap := outbox.Snapshot{
				OnHand:          updatedBal.OnHand,
				Reserved:        updatedBal.Reserved,
				SafetyBuffer:    updatedBal.SafetyBuffer,
				AvailableToSell: updatedBal.AvailableToSell,
			}
			variantBalancesAfter[vID] = afterSnap
			variantVersions[vID] = updatedBal.Version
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

	// 6. Update items and record event items + rejections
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

		if p.rejectedQuantity > 0 {
			if _, err := q.InsertReceiptRejection(ctx, dbgen.InsertReceiptRejectionParams{
				ReceiptID:        id,
				ReceiptItemID:    p.existing.ID,
				EventID:          eventRow.ID,
				VariantID:        vID,
				SKU:              p.existing.SKU,
				ProductName:      p.existing.ProductName,
				RejectedQuantity: p.rejectedQuantity,
				RejectionReason:  p.input.RejectionReason,
				Status:           RejectionStatusPending,
				CreatedByUserID:  actorUserID,
				CreatedByEmail:   actorEmail,
			}); err != nil {
				return Receipt{}, err
			}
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

	// 7. Check overall receipt status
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

func (s *Service) PreviewReceive(ctx context.Context, id string, input ReceiveRequest) (ReceivePreviewResult, error) {
	if s == nil || s.pool == nil {
		return ReceivePreviewResult{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(id) {
		return ReceivePreviewResult{}, ErrNotFound
	}
	input, err := input.normalized()
	if err != nil {
		return ReceivePreviewResult{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ReceivePreviewResult{}, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	q := dbgen.New(tx)
	receipt, err := q.GetReceipt(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReceivePreviewResult{}, ErrNotFound
	}
	if err != nil {
		return ReceivePreviewResult{}, err
	}

	var validationErrors []string
	if receipt.Status != StatusDraft && receipt.Status != StatusPartiallyReceived {
		validationErrors = append(validationErrors, fmt.Sprintf("cannot receive items for receipt in status %s", receipt.Status))
	}

	existingItems, err := q.ListReceiptItems(ctx, id)
	if err != nil {
		return ReceivePreviewResult{}, err
	}
	itemMap := make(map[string]dbgen.ListReceiptItemsRow)
	for _, it := range existingItems {
		itemMap[it.SKU] = it
	}

	previewItems := make([]ReceivePreviewItem, len(input.Items))
	totalAccepted := int32(0)
	totalRejected := int32(0)
	totalRemainingAfter := int32(0)

	for i, reqItem := range input.Items {
		existing, ok := itemMap[reqItem.SKU]
		itemErrors := []string{}
		if !ok {
			itemErrors = append(itemErrors, fmt.Sprintf("SKU %s does not belong to receipt", reqItem.SKU))
			previewItems[i] = ReceivePreviewItem{
				SKU:              reqItem.SKU,
				AcceptedQuantity: reqItem.AcceptedQuantity,
				RejectedQuantity: reqItem.RejectedQuantity,
				RejectionReason:  reqItem.RejectionReason,
				Valid:            false,
				Errors:           itemErrors,
			}
			continue
		}

		totalDelta := reqItem.AcceptedQuantity + reqItem.RejectedQuantity
		remBefore := existing.ExpectedQuantity - existing.ReceivedQuantity
		remAfter := remBefore - totalDelta
		if remAfter < 0 {
			itemErrors = append(itemErrors, fmt.Sprintf("received quantity (%d) would exceed expected quantity (%d)",
				existing.ReceivedQuantity+totalDelta, existing.ExpectedQuantity))
		}

		bal, err := q.GetBalance(ctx, existing.VariantID)
		curOnHand := int64(0)
		invVersion := int64(0)
		if errors.Is(err, pgx.ErrNoRows) {
			itemErrors = append(itemErrors, fmt.Sprintf("inventory balance not found for SKU %s", reqItem.SKU))
		} else if err != nil {
			return ReceivePreviewResult{}, err
		} else {
			curOnHand = bal.OnHand
			invVersion = bal.Version
			if reqItem.ExpectedInventoryVersion != nil && *reqItem.ExpectedInventoryVersion != bal.Version {
				itemErrors = append(itemErrors, fmt.Sprintf("inventory version mismatch for SKU %s: expected %d, current %d",
					reqItem.SKU, *reqItem.ExpectedInventoryVersion, bal.Version))
			}
		}

		projOnHand := curOnHand + int64(reqItem.AcceptedQuantity)
		isValid := len(itemErrors) == 0

		previewItems[i] = ReceivePreviewItem{
			SKU:                    reqItem.SKU,
			ProductName:            existing.ProductName,
			VariantID:              existing.VariantID,
			ExpectedQuantity:       existing.ExpectedQuantity,
			ReceivedQuantityBefore: existing.ReceivedQuantity,
			AcceptedQuantity:       reqItem.AcceptedQuantity,
			RejectedQuantity:       reqItem.RejectedQuantity,
			RejectionReason:        reqItem.RejectionReason,
			RemainingBefore:        remBefore,
			RemainingAfter:         remAfter,
			CurrentOnHand:          curOnHand,
			ProjectedOnHand:        projOnHand,
			InventoryVersion:       invVersion,
			Valid:                  isValid,
			Errors:                 itemErrors,
		}

		totalAccepted += reqItem.AcceptedQuantity
		totalRejected += reqItem.RejectedQuantity
		if remAfter > 0 {
			totalRemainingAfter += remAfter
		}
	}

	overallValid := len(validationErrors) == 0
	for _, it := range previewItems {
		if !it.Valid {
			overallValid = false
			break
		}
	}

	return ReceivePreviewResult{
		ReceiptID:           receipt.ID,
		ReceiptNumber:       receipt.ReceiptNumber,
		SupplierName:        receipt.SupplierName,
		ReceiptStatus:       receipt.Status,
		TotalSKUs:           int32(len(previewItems)),
		TotalAccepted:       totalAccepted,
		TotalRejected:       totalRejected,
		TotalRemainingAfter: totalRemainingAfter,
		Items:               previewItems,
		Valid:               overallValid,
		Errors:              validationErrors,
	}, nil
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

func (s *Service) Update(ctx context.Context, id string, key string, input UpdateReceiptRequest) (Receipt, error) {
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
		Input     UpdateReceiptRequest `json:"input"`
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
		Operation:   "receipt_update",
		RequestKey:  key,
		Fingerprint: hash,
		Reason:      input.Note,
	})
	if err != nil {
		return Receipt{}, err
	}

	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation:  "receipt_update",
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
		return Receipt{}, fmt.Errorf("%w: cannot edit receipt in status %s (only DRAFT receipts can be edited)", ErrInvalidStatus, receiptRow.Status)
	}

	if input.ExpectedVersion != nil && *input.ExpectedVersion != receiptRow.Version {
		return Receipt{}, fmt.Errorf("%w: receipt version mismatch (expected %d, current %d)", ErrStaleReceipt, *input.ExpectedVersion, receiptRow.Version)
	}

	existingItems, err := q.ListReceiptItemsForUpdate(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	for _, item := range existingItems {
		if item.ReceivedQuantity > 0 {
			return Receipt{}, fmt.Errorf("%w: cannot edit receipt with received items", ErrInvalidStatus)
		}
	}

	type resolvedItem struct {
		input   CreateItemInput
		variant dbgen.ResolveOrderVariantRow
	}
	resolvedItems := make([]resolvedItem, len(input.Items))
	for i, item := range input.Items {
		variant, err := q.ResolveOrderVariant(ctx, item.SKU)
		if errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, fmt.Errorf("%w: SKU %s not found", ErrNotFound, item.SKU)
		}
		if err != nil {
			return Receipt{}, err
		}
		resolvedItems[i] = resolvedItem{input: item, variant: variant}
	}

	var actorUserID pgtype.UUID
	var actorEmail string
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		_ = actorUserID.Scan(principal.ID)
		actorEmail = principal.Email
	}

	type auditItem struct {
		SKU              string `json:"sku"`
		ExpectedQuantity int32  `json:"expected_quantity"`
		UnitCostMinor    *int64 `json:"unit_cost_minor,omitempty"`
	}
	type auditState struct {
		SupplierName    string      `json:"supplier_name"`
		ReferenceNumber string      `json:"reference_number"`
		Note            string      `json:"note"`
		Items           []auditItem `json:"items"`
	}

	beforeItems := make([]auditItem, len(existingItems))
	for i, it := range existingItems {
		var cost *int64
		if it.UnitCostMinor.Valid {
			c := it.UnitCostMinor.Int64
			cost = &c
		}
		beforeItems[i] = auditItem{
			SKU:              it.SKU,
			ExpectedQuantity: it.ExpectedQuantity,
			UnitCostMinor:    cost,
		}
	}
	afterItems := make([]auditItem, len(input.Items))
	for i, it := range input.Items {
		afterItems[i] = auditItem{
			SKU:              it.SKU,
			ExpectedQuantity: it.ExpectedQuantity,
			UnitCostMinor:    it.UnitCostMinor,
		}
	}

	diffPayload, err := json.Marshal(map[string]any{
		"before": auditState{
			SupplierName:    receiptRow.SupplierName,
			ReferenceNumber: receiptRow.ReferenceNumber,
			Note:            receiptRow.Note,
			Items:           beforeItems,
		},
		"after": auditState{
			SupplierName:    input.SupplierName,
			ReferenceNumber: input.ReferenceNumber,
			Note:            input.Note,
			Items:           afterItems,
		},
	})
	if err != nil {
		return Receipt{}, err
	}

	var expVer pgtype.Int8
	if input.ExpectedVersion != nil {
		_ = expVer.Scan(*input.ExpectedVersion)
	}

	_, err = q.UpdateReceiptDraft(ctx, dbgen.UpdateReceiptDraftParams{
		ReceiptID:       id,
		SupplierName:    input.SupplierName,
		ReferenceNumber: input.ReferenceNumber,
		Note:            input.Note,
		ExpectedVersion: expVer,
	})
	if err != nil {
		return Receipt{}, err
	}

	if _, err := q.DeleteReceiptItems(ctx, id); err != nil {
		return Receipt{}, err
	}

	for _, rItem := range resolvedItems {
		var unitCost pgtype.Int8
		if rItem.input.UnitCostMinor != nil {
			_ = unitCost.Scan(*rItem.input.UnitCostMinor)
		}
		if _, err := q.InsertReceiptItem(ctx, dbgen.InsertReceiptItemParams{
			ReceiptID:        id,
			VariantID:        rItem.variant.VariantID,
			SKU:              rItem.input.SKU,
			ProductName:      rItem.variant.ProductName,
			ExpectedQuantity: rItem.input.ExpectedQuantity,
			UnitCostMinor:    unitCost,
		}); err != nil {
			return Receipt{}, err
		}
	}

	if _, err := q.InsertReceiptAudit(ctx, dbgen.InsertReceiptAuditParams{
		ReceiptID:   id,
		Action:      "update_draft",
		ActorUserID: actorUserID,
		ActorEmail:  actorEmail,
		Changes:     diffPayload,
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
		Operation:  "receipt_update",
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

func (s *Service) CloseShort(ctx context.Context, id string, key string, input CloseShortReceiptRequest) (Receipt, error) {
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
		ReceiptID string                   `json:"receipt_id"`
		Input     CloseShortReceiptRequest `json:"input"`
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
		Operation:   "receipt_close_short",
		RequestKey:  key,
		Fingerprint: hash,
		Reason:      input.Reason,
	})
	if err != nil {
		return Receipt{}, err
	}

	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation:  "receipt_close_short",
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

	if receiptRow.Status != StatusPartiallyReceived {
		return Receipt{}, fmt.Errorf("%w: cannot close short receipt in status %s (only PARTIALLY_RECEIVED receipts can be closed short)", ErrInvalidStatus, receiptRow.Status)
	}

	if input.ExpectedVersion != nil && *input.ExpectedVersion != receiptRow.Version {
		return Receipt{}, fmt.Errorf("%w: receipt version mismatch (expected %d, current %d)", ErrStaleReceipt, *input.ExpectedVersion, receiptRow.Version)
	}

	existingItems, err := q.ListReceiptItemsForUpdate(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	type shortItemSummary struct {
		SKU              string `json:"sku"`
		ExpectedQuantity int32  `json:"expected_quantity"`
		ReceivedQuantity int32  `json:"received_quantity"`
		ShortQuantity    int32  `json:"short_quantity"`
	}
	var shortItems []shortItemSummary
	for _, it := range existingItems {
		shortQty := it.ExpectedQuantity - it.ReceivedQuantity
		if shortQty > 0 {
			shortItems = append(shortItems, shortItemSummary{
				SKU:              it.SKU,
				ExpectedQuantity: it.ExpectedQuantity,
				ReceivedQuantity: it.ReceivedQuantity,
				ShortQuantity:    shortQty,
			})
		}
	}
	if len(shortItems) == 0 {
		return Receipt{}, fmt.Errorf("%w: cannot close short a receipt that has already received all items", ErrInvalidStatus)
	}

	var actorUserID pgtype.UUID
	var actorEmail string
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		_ = actorUserID.Scan(principal.ID)
		actorEmail = principal.Email
	}

	var expVer pgtype.Int8
	if input.ExpectedVersion != nil {
		_ = expVer.Scan(*input.ExpectedVersion)
	}

	if _, err := q.CloseShortReceipt(ctx, dbgen.CloseShortReceiptParams{
		ReceiptID:           id,
		ClosedShortReason:   input.Reason,
		ClosedShortByUserID: actorUserID,
		ClosedShortByEmail:  actorEmail,
		ExpectedVersion:     expVer,
	}); err != nil {
		return Receipt{}, err
	}

	auditChanges, _ := json.Marshal(map[string]any{
		"action":      "close_short",
		"reason":      input.Reason,
		"short_items": shortItems,
	})
	if _, err := q.InsertReceiptAudit(ctx, dbgen.InsertReceiptAuditParams{
		ReceiptID:   id,
		Action:      "close_short",
		ActorUserID: actorUserID,
		ActorEmail:  actorEmail,
		Changes:     auditChanges,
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
		Operation:  "receipt_close_short",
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

func (s *Service) HandleRejectionAction(ctx context.Context, receiptID string, rejectionID string, key string, input RejectionActionRequest) (ReceiptRejection, error) {
	if s == nil || s.pool == nil {
		return ReceiptRejection{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(receiptID) || !uuidPattern.MatchString(rejectionID) {
		return ReceiptRejection{}, ErrNotFound
	}
	if !receiptNumberPattern.MatchString(key) {
		return ReceiptRejection{}, fmt.Errorf("%w: invalid idempotency key format", ErrValidation)
	}
	input, err := input.normalized()
	if err != nil {
		return ReceiptRejection{}, err
	}
	hash, err := fingerprint(struct {
		ReceiptID   string                 `json:"receipt_id"`
		RejectionID string                 `json:"rejection_id"`
		Input       RejectionActionRequest `json:"input"`
	}{
		ReceiptID:   strings.ToLower(receiptID),
		RejectionID: strings.ToLower(rejectionID),
		Input:       input,
	})
	if err != nil {
		return ReceiptRejection{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ReceiptRejection{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation:   "receipt_rejection_action",
		RequestKey:  key,
		Fingerprint: hash,
		Reason:      input.Note,
	})
	if err != nil {
		return ReceiptRejection{}, err
	}

	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation:  "receipt_rejection_action",
			RequestKey: key,
		})
		if err != nil {
			return ReceiptRejection{}, err
		}
		if saved.Fingerprint != hash {
			return ReceiptRejection{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return ReceiptRejection{}, ErrInconsistent
		}
		var replayed ReceiptRejection
		if err := json.Unmarshal(saved.Response, &replayed); err != nil {
			return ReceiptRejection{}, ErrInconsistent
		}
		return replayed, nil
	}

	receiptRow, err := q.GetReceiptForUpdate(ctx, receiptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReceiptRejection{}, ErrNotFound
	}
	if err != nil {
		return ReceiptRejection{}, err
	}
	if receiptRow.Status == StatusDraft || receiptRow.Status == StatusCancelled {
		return ReceiptRejection{}, fmt.Errorf("%w: cannot process rejections on receipt in status %s", ErrInvalidStatus, receiptRow.Status)
	}

	rj, err := q.GetReceiptRejectionForUpdate(ctx, rejectionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReceiptRejection{}, ErrNotFound
	}
	if err != nil {
		return ReceiptRejection{}, err
	}
	if rj.ReceiptID != receiptID {
		return ReceiptRejection{}, fmt.Errorf("%w: rejection does not belong to receipt", ErrValidation)
	}

	unresolved := rj.RejectedQuantity - (rj.ReplacementRequestedQuantity + rj.ReturnedQuantity + rj.ClosedQuantity)
	if unresolved < 0 {
		unresolved = 0
	}

	var actorUserID pgtype.UUID
	var actorEmail string
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		_ = actorUserID.Scan(principal.ID)
		actorEmail = principal.Email
	}

	newStatus := rj.Status
	newReplacementReq := rj.ReplacementRequestedQuantity
	newReplacementAcc := rj.ReplacementAcceptedQuantity
	newReplacementRej := rj.ReplacementRejectedQuantity
	newReturned := rj.ReturnedQuantity
	newClosed := rj.ClosedQuantity

	switch input.ActionType {
	case RejectionActionRequestReplacement:
		if input.Quantity > unresolved {
			return ReceiptRejection{}, fmt.Errorf("%w: requested replacement quantity (%d) exceeds unresolved quantity (%d)", ErrValidation, input.Quantity, unresolved)
		}
		newReplacementReq += input.Quantity
		if newReplacementReq+newReturned+newClosed == rj.RejectedQuantity {
			newStatus = RejectionStatusReplacementRequested
		}

	case RejectionActionReceiveReplacement:
		pendingReplacement := rj.ReplacementRequestedQuantity - (rj.ReplacementAcceptedQuantity + rj.ReplacementRejectedQuantity)
		totalToReceive := input.AcceptedQuantity + input.RejectedQuantity
		if totalToReceive > pendingReplacement {
			return ReceiptRejection{}, fmt.Errorf("%w: received replacement quantity (%d) exceeds pending replacement quantity (%d)", ErrValidation, totalToReceive, pendingReplacement)
		}

		if input.AcceptedQuantity > 0 {
			bal, err := q.GetBalanceForUpdate(ctx, rj.VariantID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ReceiptRejection{}, fmt.Errorf("%w: variant balance not found for %s", ErrNotFound, rj.SKU)
			}
			if err != nil {
				return ReceiptRejection{}, err
			}
			if input.ExpectedInventoryVersion != nil && *input.ExpectedInventoryVersion != bal.Version {
				return ReceiptRejection{}, fmt.Errorf("%w: inventory balance version mismatch for SKU %s (expected %d, current %d)", ErrStaleInventory, rj.SKU, *input.ExpectedInventoryVersion, bal.Version)
			}

			variantBalanceBefore := outbox.Snapshot{
				OnHand:          bal.OnHand,
				Reserved:        bal.Reserved,
				SafetyBuffer:    bal.SafetyBuffer,
				AvailableToSell: bal.AvailableToSell,
			}

			updatedBal, err := q.IncreaseOnHand(ctx, dbgen.IncreaseOnHandParams{
				VariantID:        rj.VariantID,
				AcceptedQuantity: int64(input.AcceptedQuantity),
			})
			if err != nil {
				return ReceiptRejection{}, err
			}

			variantBalanceAfter := outbox.Snapshot{
				OnHand:          updatedBal.OnHand,
				Reserved:        updatedBal.Reserved,
				SafetyBuffer:    updatedBal.SafetyBuffer,
				AvailableToSell: updatedBal.AvailableToSell,
			}

			var recorder outbox.Recorder = outbox.NewSQLRecorder(q)
			if s.events != nil {
				recorder = s.events(q)
			}
			event := outbox.Event{
				VariantID:     rj.VariantID,
				SKU:           rj.SKU,
				Operation:     outbox.OpReceived,
				Source:        outbox.SourceReceiving,
				Before:        variantBalanceBefore,
				After:         variantBalanceAfter,
				Version:       updatedBal.Version,
				CorrelationID: strings.ToLower(receiptID),
			}
			if err := recorder.Record(ctx, event); err != nil {
				return ReceiptRejection{}, err
			}
		}

		newReplacementAcc += input.AcceptedQuantity
		newReplacementRej += input.RejectedQuantity

		if newReplacementAcc+newReplacementRej == newReplacementReq && (newReplacementReq+newReturned+newClosed == rj.RejectedQuantity) {
			newStatus = RejectionStatusResolved
		} else {
			newStatus = RejectionStatusPartiallyReplaced
		}

	case RejectionActionReturnSupplier:
		if input.Quantity > unresolved {
			return ReceiptRejection{}, fmt.Errorf("%w: return quantity (%d) exceeds unresolved quantity (%d)", ErrValidation, input.Quantity, unresolved)
		}
		newReturned += input.Quantity
		if newReplacementReq+newReturned+newClosed == rj.RejectedQuantity {
			if newReplacementReq == 0 {
				newStatus = RejectionStatusReturned
			} else if newReplacementAcc+newReplacementRej == newReplacementReq {
				newStatus = RejectionStatusResolved
			} else {
				newStatus = RejectionStatusPartiallyReplaced
			}
		}

	case RejectionActionCloseWithoutReplacement:
		if input.Quantity > unresolved {
			return ReceiptRejection{}, fmt.Errorf("%w: closed quantity (%d) exceeds unresolved quantity (%d)", ErrValidation, input.Quantity, unresolved)
		}
		newClosed += input.Quantity
		if newReplacementReq+newReturned+newClosed == rj.RejectedQuantity {
			if newReplacementReq == 0 {
				newStatus = RejectionStatusClosed
			} else if newReplacementAcc+newReplacementRej == newReplacementReq {
				newStatus = RejectionStatusResolved
			} else {
				newStatus = RejectionStatusPartiallyReplaced
			}
		}
	}

	_, err = q.UpdateReceiptRejection(ctx, dbgen.UpdateReceiptRejectionParams{
		RejectionID:                  rejectionID,
		Status:                       newStatus,
		ReplacementRequestedQuantity: newReplacementReq,
		ReplacementAcceptedQuantity:  newReplacementAcc,
		ReplacementRejectedQuantity:  newReplacementRej,
		ReturnedQuantity:             newReturned,
		ClosedQuantity:               newClosed,
	})
	if err != nil {
		return ReceiptRejection{}, err
	}

	var reqAccepted, reqRejected int32
	if input.ActionType == RejectionActionReceiveReplacement {
		reqAccepted = input.AcceptedQuantity
		reqRejected = input.RejectedQuantity
	}

	_, err = q.InsertReceiptRejectionAction(ctx, dbgen.InsertReceiptRejectionActionParams{
		RejectionID:      rejectionID,
		ReceiptID:        receiptID,
		ActionType:       input.ActionType,
		Quantity:         input.Quantity,
		AcceptedQuantity: reqAccepted,
		RejectedQuantity: reqRejected,
		RejectionReason:  input.RejectionReason,
		Note:             input.Note,
		ActorUserID:      actorUserID,
		ActorEmail:       actorEmail,
	})
	if err != nil {
		return ReceiptRejection{}, err
	}

	auditChanges, _ := json.Marshal(map[string]any{
		"action_type":       input.ActionType,
		"rejection_id":      rejectionID,
		"sku":               rj.SKU,
		"quantity":          input.Quantity,
		"accepted_quantity": reqAccepted,
		"rejected_quantity": reqRejected,
		"note":              input.Note,
		"new_status":        newStatus,
	})
	if _, err := q.InsertReceiptAudit(ctx, dbgen.InsertReceiptAuditParams{
		ReceiptID:   receiptID,
		Action:      "rejection_action",
		ActorUserID: actorUserID,
		ActorEmail:  actorEmail,
		Changes:     auditChanges,
	}); err != nil {
		return ReceiptRejection{}, err
	}

	allRejections, err := s.fetchRejections(ctx, q, receiptID)
	if err != nil {
		return ReceiptRejection{}, err
	}
	var resultRj ReceiptRejection
	found := false
	for _, it := range allRejections {
		if it.ID == rejectionID {
			resultRj = it
			found = true
			break
		}
	}
	if !found {
		return ReceiptRejection{}, ErrNotFound
	}

	body, err := json.Marshal(resultRj)
	if err != nil {
		return ReceiptRejection{}, err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation:  "receipt_rejection_action",
		RequestKey: key,
		HttpStatus: 200,
		Response:   body,
	})
	if err != nil {
		return ReceiptRejection{}, err
	}
	if changed != 1 {
		return ReceiptRejection{}, ErrInconsistent
	}

	if err := tx.Commit(ctx); err != nil {
		return ReceiptRejection{}, err
	}
	return resultRj, nil
}

func (s *Service) ListRejections(ctx context.Context, receiptID string) ([]ReceiptRejection, error) {
	if s == nil || s.pool == nil {
		return nil, ErrUnavailable
	}
	if !uuidPattern.MatchString(receiptID) {
		return nil, ErrNotFound
	}
	q := dbgen.New(s.pool)
	return s.fetchRejections(ctx, q, receiptID)
}

func (s *Service) fetchRejections(ctx context.Context, q *dbgen.Queries, receiptID string) ([]ReceiptRejection, error) {
	rows, err := q.ListReceiptRejections(ctx, receiptID)
	if err != nil {
		return nil, err
	}
	result := make([]ReceiptRejection, len(rows))
	for i, rj := range rows {
		var rawActions []rawRejectionAction
		if rj.Actions != nil {
			encoded, err := json.Marshal(rj.Actions)
			if err == nil {
				_ = json.Unmarshal(encoded, &rawActions)
			}
		}
		actions := make([]ReceiptRejectionAction, len(rawActions))
		for j, act := range rawActions {
			aAt, _ := time.Parse(time.RFC3339Nano, act.CreatedAt)
			if aAt.IsZero() {
				aAt, _ = time.Parse(time.RFC3339, act.CreatedAt)
			}
			actorID := ""
			if act.ActorUserID != nil {
				actorID = *act.ActorUserID
			}
			actions[j] = ReceiptRejectionAction{
				ID:               act.ID,
				RejectionID:      act.RejectionID,
				ReceiptID:        act.ReceiptID,
				ActionType:       act.ActionType,
				Quantity:         act.Quantity,
				AcceptedQuantity: act.AcceptedQuantity,
				RejectedQuantity: act.RejectedQuantity,
				RejectionReason:  act.RejectionReason,
				Note:             act.Note,
				ActorUserID:      actorID,
				ActorEmail:       act.ActorEmail,
				CreatedAt:        aAt,
			}
		}
		createdUserID := rj.CreatedByUserID
		unresolved := rj.RejectedQuantity - (rj.ReplacementRequestedQuantity + rj.ReturnedQuantity + rj.ClosedQuantity)
		if unresolved < 0 {
			unresolved = 0
		}
		result[i] = ReceiptRejection{
			ID:                           rj.ID,
			ReceiptID:                    rj.ReceiptID,
			ReceiptItemID:                rj.ReceiptItemID,
			EventID:                      rj.EventID,
			VariantID:                    rj.VariantID,
			SKU:                          rj.SKU,
			ProductName:                  rj.ProductName,
			RejectedQuantity:             rj.RejectedQuantity,
			RejectionReason:              rj.RejectionReason,
			Status:                       rj.Status,
			ReplacementRequestedQuantity: rj.ReplacementRequestedQuantity,
			ReplacementAcceptedQuantity:  rj.ReplacementAcceptedQuantity,
			ReplacementRejectedQuantity:  rj.ReplacementRejectedQuantity,
			ReturnedQuantity:             rj.ReturnedQuantity,
			ClosedQuantity:               rj.ClosedQuantity,
			UnresolvedQuantity:           unresolved,
			CreatedByUserID:              createdUserID,
			CreatedByEmail:               rj.CreatedByEmail,
			CreatedAt:                    rj.CreatedAt.Time.UTC(),
			UpdatedAt:                    rj.UpdatedAt.Time.UTC(),
			Actions:                      actions,
		}
	}
	return result, nil
}

func detectMimeType(data []byte) (string, error) {
	if len(data) < 4 {
		return "", ErrUnsupportedMedia
	}
	if data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "image/jpeg", nil
	}
	if len(data) >= 8 &&
		data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' &&
		data[4] == 0x0D && data[5] == 0x0A && data[6] == 0x1A && data[7] == 0x0A {
		return "image/png", nil
	}
	if len(data) >= 5 && string(data[:5]) == "%PDF-" {
		return "application/pdf", nil
	}
	return "", ErrUnsupportedMedia
}

func sanitizeFileName(name string) string {
	base := filepath.Base(name)
	base = strings.ReplaceAll(base, "\\", "_")
	base = strings.ReplaceAll(base, "/", "_")
	base = strings.TrimSpace(base)
	if utf8.RuneCountInString(base) > 255 {
		runes := []rune(base)
		base = string(runes[:255])
	}
	if base == "" || base == "." {
		base = "attachment"
	}
	return base
}

func (s *Service) UploadAttachment(ctx context.Context, receiptID string, fileName string, description string, data []byte) (ReceiptAttachment, error) {
	if s == nil || s.pool == nil {
		return ReceiptAttachment{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(receiptID) {
		return ReceiptAttachment{}, ErrNotFound
	}
	if len(data) == 0 {
		return ReceiptAttachment{}, fmt.Errorf("%w: attachment data cannot be empty", ErrValidation)
	}
	if len(data) > MaxAttachmentBytes {
		return ReceiptAttachment{}, ErrFileTooLarge
	}
	mimeType, err := detectMimeType(data)
	if err != nil {
		return ReceiptAttachment{}, err
	}

	cleanedFileName := sanitizeFileName(fileName)
	cleanedDescription := text(description, maxNoteLength)

	hasher := sha256.New()
	hasher.Write(data)
	shaHex := hex.EncodeToString(hasher.Sum(nil))

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ReceiptAttachment{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	q := dbgen.New(tx)
	receiptRow, err := q.GetReceiptForUpdate(ctx, receiptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReceiptAttachment{}, ErrNotFound
	}
	if err != nil {
		return ReceiptAttachment{}, err
	}
	if receiptRow.Status == StatusCancelled {
		return ReceiptAttachment{}, fmt.Errorf("%w: cannot attach documents to a cancelled receipt", ErrInvalidStatus)
	}

	currentCount, err := q.CountReceiptAttachments(ctx, receiptID)
	if err != nil {
		return ReceiptAttachment{}, err
	}
	if currentCount >= MaxAttachmentsReceipt {
		return ReceiptAttachment{}, ErrAttachmentLimit
	}

	var actorUserID pgtype.UUID
	var actorEmail string
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		_ = actorUserID.Scan(principal.ID)
		actorEmail = principal.Email
	}

	row, err := q.InsertReceiptAttachment(ctx, dbgen.InsertReceiptAttachmentParams{
		ReceiptID:        receiptID,
		FileName:         cleanedFileName,
		MimeType:         mimeType,
		ByteSize:         int32(len(data)),
		Sha256:           shaHex,
		FileData:         data,
		Description:      cleanedDescription,
		UploadedByUserID: actorUserID,
		UploadedByEmail:  actorEmail,
	})
	if err != nil {
		return ReceiptAttachment{}, err
	}

	auditChanges, _ := json.Marshal(map[string]any{
		"attachment_id": row.ID,
		"file_name":     cleanedFileName,
		"mime_type":     mimeType,
		"byte_size":     len(data),
		"description":   cleanedDescription,
	})
	if _, err := q.InsertReceiptAudit(ctx, dbgen.InsertReceiptAuditParams{
		ReceiptID:   receiptID,
		Action:      "attachment_upload",
		ActorUserID: actorUserID,
		ActorEmail:  actorEmail,
		Changes:     auditChanges,
	}); err != nil {
		return ReceiptAttachment{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ReceiptAttachment{}, err
	}

	upUserID := row.UploadedByUserID
	return ReceiptAttachment{
		ID:               row.ID,
		ReceiptID:        row.ReceiptID,
		FileName:         row.FileName,
		MimeType:         row.MimeType,
		ByteSize:         row.ByteSize,
		SHA256:           row.Sha256,
		Description:      row.Description,
		UploadedByUserID: upUserID,
		UploadedByEmail:  row.UploadedByEmail,
		CreatedAt:        row.CreatedAt.Time.UTC(),
	}, nil
}

func (s *Service) ListAttachments(ctx context.Context, receiptID string) ([]ReceiptAttachment, error) {
	if s == nil || s.pool == nil {
		return nil, ErrUnavailable
	}
	if !uuidPattern.MatchString(receiptID) {
		return nil, ErrNotFound
	}
	q := dbgen.New(s.pool)
	rows, err := q.ListReceiptAttachments(ctx, receiptID)
	if err != nil {
		return nil, err
	}
	result := make([]ReceiptAttachment, len(rows))
	for i, row := range rows {
		upUserID := row.UploadedByUserID
		result[i] = ReceiptAttachment{
			ID:               row.ID,
			ReceiptID:        row.ReceiptID,
			FileName:         row.FileName,
			MimeType:         row.MimeType,
			ByteSize:         row.ByteSize,
			SHA256:           row.Sha256,
			Description:      row.Description,
			UploadedByUserID: upUserID,
			UploadedByEmail:  row.UploadedByEmail,
			CreatedAt:        row.CreatedAt.Time.UTC(),
		}
	}
	return result, nil
}

func (s *Service) GetAttachmentContent(ctx context.Context, receiptID string, attachmentID string) (ReceiptAttachmentContent, error) {
	if s == nil || s.pool == nil {
		return ReceiptAttachmentContent{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(receiptID) || !uuidPattern.MatchString(attachmentID) {
		return ReceiptAttachmentContent{}, ErrNotFound
	}
	q := dbgen.New(s.pool)
	row, err := q.GetReceiptAttachmentContent(ctx, dbgen.GetReceiptAttachmentContentParams{
		AttachmentID: attachmentID,
		ReceiptID:    receiptID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ReceiptAttachmentContent{}, ErrNotFound
	}
	if err != nil {
		return ReceiptAttachmentContent{}, err
	}
	upUserID := row.UploadedByUserID
	return ReceiptAttachmentContent{
		ReceiptAttachment: ReceiptAttachment{
			ID:               row.ID,
			ReceiptID:        row.ReceiptID,
			FileName:         row.FileName,
			MimeType:         row.MimeType,
			ByteSize:         row.ByteSize,
			SHA256:           row.Sha256,
			Description:      row.Description,
			UploadedByUserID: upUserID,
			UploadedByEmail:  row.UploadedByEmail,
			CreatedAt:        row.CreatedAt.Time.UTC(),
		},
		Bytes: row.FileData,
	}, nil
}

func (s *Service) DeleteAttachment(ctx context.Context, receiptID string, attachmentID string) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	if !uuidPattern.MatchString(receiptID) || !uuidPattern.MatchString(attachmentID) {
		return ErrNotFound
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	q := dbgen.New(tx)
	row, err := q.SoftDeleteReceiptAttachment(ctx, dbgen.SoftDeleteReceiptAttachmentParams{
		AttachmentID: attachmentID,
		ReceiptID:    receiptID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	var actorUserID pgtype.UUID
	var actorEmail string
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		_ = actorUserID.Scan(principal.ID)
		actorEmail = principal.Email
	}

	auditChanges, _ := json.Marshal(map[string]any{
		"attachment_id": row.ID,
		"file_name":     row.FileName,
	})
	if _, err := q.InsertReceiptAudit(ctx, dbgen.InsertReceiptAuditParams{
		ReceiptID:   receiptID,
		Action:      "attachment_delete",
		ActorUserID: actorUserID,
		ActorEmail:  actorEmail,
		Changes:     auditChanges,
	}); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (s *Service) ExportCSV(ctx context.Context, id string) ([]byte, error) {
	receipt, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM
	w := csv.NewWriter(&buf)

	safe := func(val string) string {
		trimmed := strings.TrimSpace(val)
		if len(trimmed) > 0 {
			first := trimmed[0]
			if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' {
				return "'" + trimmed
			}
		}
		return trimmed
	}

	statusLabel := receipt.Status
	switch receipt.Status {
	case StatusDraft:
		statusLabel = "Bản nháp"
	case StatusPartiallyReceived:
		statusLabel = "Đã nhận một phần"
	case StatusReceived:
		statusLabel = "Đã nhận đủ"
	case StatusClosedShort:
		statusLabel = "Đã đóng thiếu"
	case StatusCancelled:
		statusLabel = "Đã hủy"
	}

	_ = w.Write([]string{"PHIẾU NHẬP HÀNG", safe(receipt.ReceiptNumber)})
	_ = w.Write([]string{"Trạng thái", safe(statusLabel)})
	_ = w.Write([]string{"Nhà cung cấp", safe(receipt.SupplierName)})
	_ = w.Write([]string{"Mã tham chiếu", safe(receipt.ReferenceNumber)})
	_ = w.Write([]string{"Ngày tạo", receipt.CreatedAt.Format("02/01/2006 15:04:05")})
	if receipt.ReceivedAt != nil {
		_ = w.Write([]string{"Ngày nhận", receipt.ReceivedAt.Format("02/01/2006 15:04:05")})
	}
	_ = w.Write([]string{"Người tạo", safe(receipt.CreatedByEmail)})
	if receipt.CancelledReason != "" {
		_ = w.Write([]string{"Lý do hủy", safe(receipt.CancelledReason)})
	}
	if receipt.ClosedShortReason != "" {
		_ = w.Write([]string{"Lý do đóng thiếu", safe(receipt.ClosedShortReason)})
	}
	if receipt.Note != "" {
		_ = w.Write([]string{"Ghi chú", safe(receipt.Note)})
	}
	_ = w.Write([]string{""})

	_ = w.Write([]string{
		"STT",
		"Mã SKU",
		"Tên sản phẩm",
		"Đơn giá nhập (VND)",
		"Số lượng dự kiến",
		"Đã kiểm nhận",
		"Được chấp nhận (Nhập kho)",
		"Bị từ chối",
		"Đã nhận thay thế",
		"Còn chờ / Đóng thiếu",
		"Thành tiền dự kiến (VND)",
	})

	var totalExpected, totalInspected, totalAccepted, totalRejected, totalReplaced, totalShort int64
	var totalExpectedCost int64
	hasAllCosts := true

	for i, item := range receipt.Items {
		var costStr, amountStr string
		if item.UnitCostMinor != nil {
			costStr = strconv.FormatInt(*item.UnitCostMinor, 10)
			itemAmount := int64(item.ExpectedQuantity) * (*item.UnitCostMinor)
			amountStr = strconv.FormatInt(itemAmount, 10)
			totalExpectedCost += itemAmount
		} else {
			costStr = "-"
			amountStr = "-"
			hasAllCosts = false
		}

		shortOrRemaining := int64(item.RemainingQuantity)
		if receipt.Status == StatusClosedShort {
			shortOrRemaining = int64(item.ShortQuantity)
		}

		totalExpected += int64(item.ExpectedQuantity)
		totalInspected += int64(item.InspectedQuantity)
		totalAccepted += int64(item.AcceptedQuantity)
		totalRejected += int64(item.RejectedQuantity)
		totalReplaced += int64(item.ReplacedQuantity)
		totalShort += shortOrRemaining

		_ = w.Write([]string{
			strconv.Itoa(i + 1),
			safe(item.SKU),
			safe(item.ProductName),
			costStr,
			strconv.Itoa(int(item.ExpectedQuantity)),
			strconv.Itoa(int(item.InspectedQuantity)),
			strconv.Itoa(int(item.AcceptedQuantity)),
			strconv.Itoa(int(item.RejectedQuantity)),
			strconv.Itoa(int(item.ReplacedQuantity)),
			strconv.FormatInt(shortOrRemaining, 10),
			amountStr,
		})
	}

	totalAmountStr := "-"
	if hasAllCosts && len(receipt.Items) > 0 {
		totalAmountStr = strconv.FormatInt(totalExpectedCost, 10)
	}

	_ = w.Write([]string{
		"Tổng cộng",
		"",
		"",
		"",
		strconv.FormatInt(totalExpected, 10),
		strconv.FormatInt(totalInspected, 10),
		strconv.FormatInt(totalAccepted, 10),
		strconv.FormatInt(totalRejected, 10),
		strconv.FormatInt(totalReplaced, 10),
		strconv.FormatInt(totalShort, 10),
		totalAmountStr,
	})

	if len(receipt.Rejections) > 0 {
		_ = w.Write([]string{""})
		_ = w.Write([]string{"HỒ SƠ HÀNG TỪ CHỐI & XỬ LÝ VỚI NHÀ CUNG CẤP"})
		_ = w.Write([]string{
			"Mã SKU",
			"Tên sản phẩm",
			"Số lượng từ chối",
			"Lý do",
			"Trạng thái xử lý",
			"Yêu cầu đổi",
			"Đã nhận thay thế",
			"Đã trả nhà cung cấp",
			"Đóng không đổi",
		})
		for _, rj := range receipt.Rejections {
			rjStatus := rj.Status
			switch rj.Status {
			case RejectionStatusPending:
				rjStatus = "Chờ xử lý"
			case RejectionStatusReplacementRequested:
				rjStatus = "Đã yêu cầu đổi"
			case RejectionStatusPartiallyReplaced:
				rjStatus = "Đang nhận hàng thay thế"
			case RejectionStatusResolved:
				rjStatus = "Đã xử lý hoàn tất"
			case RejectionStatusReturned:
				rjStatus = "Đã trả nhà cung cấp"
			case RejectionStatusClosed:
				rjStatus = "Đóng không nhận thay thế"
			}
			_ = w.Write([]string{
				safe(rj.SKU),
				safe(rj.ProductName),
				strconv.Itoa(int(rj.RejectedQuantity)),
				safe(rj.RejectionReason),
				safe(rjStatus),
				strconv.Itoa(int(rj.ReplacementRequestedQuantity)),
				strconv.Itoa(int(rj.ReplacementAcceptedQuantity)),
				strconv.Itoa(int(rj.ReturnedQuantity)),
				strconv.Itoa(int(rj.ClosedQuantity)),
			})
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Service) ListAudit(ctx context.Context, id string) ([]ReceiptAuditEntry, error) {
	if s == nil || s.pool == nil {
		return nil, ErrUnavailable
	}
	if !uuidPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	q := dbgen.New(s.pool)
	rows, err := q.ListReceiptAudit(ctx, id)
	if err != nil {
		return nil, err
	}
	entries := make([]ReceiptAuditEntry, len(rows))
	for i, r := range rows {
		entries[i] = ReceiptAuditEntry{
			ID:          r.ID,
			ReceiptID:   r.ReceiptID,
			Action:      r.Action,
			ActorUserID: r.ActorUserID,
			ActorEmail:  r.ActorEmail,
			Changes:     r.Changes,
			CreatedAt:   r.CreatedAt.Time.UTC(),
		}
	}
	return entries, nil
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

type rawRejectionAction struct {
	ID               string  `json:"id"`
	RejectionID      string  `json:"rejection_id"`
	ReceiptID        string  `json:"receipt_id"`
	ActionType       string  `json:"action_type"`
	Quantity         int32   `json:"quantity"`
	AcceptedQuantity int32   `json:"accepted_quantity"`
	RejectedQuantity int32   `json:"rejected_quantity"`
	RejectionReason  string  `json:"rejection_reason"`
	Note             string  `json:"note"`
	ActorUserID      *string `json:"actor_user_id"`
	ActorEmail       string  `json:"actor_email"`
	CreatedAt        string  `json:"created_at"`
}

type rawRejection struct {
	ID                           string               `json:"id"`
	ReceiptID                    string               `json:"receipt_id"`
	ReceiptItemID                string               `json:"receipt_item_id"`
	EventID                      string               `json:"event_id"`
	VariantID                    string               `json:"variant_id"`
	SKU                          string               `json:"sku"`
	ProductName                  string               `json:"product_name"`
	RejectedQuantity             int32                `json:"rejected_quantity"`
	RejectionReason              string               `json:"rejection_reason"`
	Status                       string               `json:"status"`
	ReplacementRequestedQuantity int32                `json:"replacement_requested_quantity"`
	ReplacementAcceptedQuantity  int32                `json:"replacement_accepted_quantity"`
	ReplacementRejectedQuantity  int32                `json:"replacement_rejected_quantity"`
	ReturnedQuantity             int32                `json:"returned_quantity"`
	ClosedQuantity               int32                `json:"closed_quantity"`
	CreatedByUserID              *string              `json:"created_by_user_id"`
	CreatedByEmail               string               `json:"created_by_email"`
	CreatedAt                    string               `json:"created_at"`
	UpdatedAt                    string               `json:"updated_at"`
	Actions                      []rawRejectionAction `json:"actions"`
}

type rawAttachment struct {
	ID               string  `json:"id"`
	ReceiptID        string  `json:"receipt_id"`
	FileName         string  `json:"file_name"`
	MimeType         string  `json:"mime_type"`
	ByteSize         int32   `json:"byte_size"`
	SHA256           string  `json:"sha256"`
	Description      string  `json:"description"`
	UploadedByUserID *string `json:"uploaded_by_user_id"`
	UploadedByEmail  string  `json:"uploaded_by_email"`
	CreatedAt        string  `json:"created_at"`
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

	var rawRejections []rawRejection
	if row.Rejections != nil {
		encoded, err := json.Marshal(row.Rejections)
		if err == nil {
			_ = json.Unmarshal(encoded, &rawRejections)
		}
	}

	rejections := make([]ReceiptRejection, len(rawRejections))
	replacedByVariant := make(map[string]int32)
	for i, rj := range rawRejections {
		cAt, _ := time.Parse(time.RFC3339Nano, rj.CreatedAt)
		if cAt.IsZero() {
			cAt, _ = time.Parse(time.RFC3339, rj.CreatedAt)
		}
		uAt, _ := time.Parse(time.RFC3339Nano, rj.UpdatedAt)
		if uAt.IsZero() {
			uAt, _ = time.Parse(time.RFC3339, rj.UpdatedAt)
		}
		actions := make([]ReceiptRejectionAction, len(rj.Actions))
		for j, act := range rj.Actions {
			aAt, _ := time.Parse(time.RFC3339Nano, act.CreatedAt)
			if aAt.IsZero() {
				aAt, _ = time.Parse(time.RFC3339, act.CreatedAt)
			}
			actorID := ""
			if act.ActorUserID != nil {
				actorID = *act.ActorUserID
			}
			actions[j] = ReceiptRejectionAction{
				ID:               act.ID,
				RejectionID:      act.RejectionID,
				ReceiptID:        act.ReceiptID,
				ActionType:       act.ActionType,
				Quantity:         act.Quantity,
				AcceptedQuantity: act.AcceptedQuantity,
				RejectedQuantity: act.RejectedQuantity,
				RejectionReason:  act.RejectionReason,
				Note:             act.Note,
				ActorUserID:      actorID,
				ActorEmail:       act.ActorEmail,
				CreatedAt:        aAt,
			}
		}
		createdUserID := ""
		if rj.CreatedByUserID != nil {
			createdUserID = *rj.CreatedByUserID
		}
		unresolved := rj.RejectedQuantity - (rj.ReplacementRequestedQuantity + rj.ReturnedQuantity + rj.ClosedQuantity)
		if unresolved < 0 {
			unresolved = 0
		}
		rejections[i] = ReceiptRejection{
			ID:                           rj.ID,
			ReceiptID:                    rj.ReceiptID,
			ReceiptItemID:                rj.ReceiptItemID,
			EventID:                      rj.EventID,
			VariantID:                    rj.VariantID,
			SKU:                          rj.SKU,
			ProductName:                  rj.ProductName,
			RejectedQuantity:             rj.RejectedQuantity,
			RejectionReason:              rj.RejectionReason,
			Status:                       rj.Status,
			ReplacementRequestedQuantity: rj.ReplacementRequestedQuantity,
			ReplacementAcceptedQuantity:  rj.ReplacementAcceptedQuantity,
			ReplacementRejectedQuantity:  rj.ReplacementRejectedQuantity,
			ReturnedQuantity:             rj.ReturnedQuantity,
			ClosedQuantity:               rj.ClosedQuantity,
			UnresolvedQuantity:           unresolved,
			CreatedByUserID:              createdUserID,
			CreatedByEmail:               rj.CreatedByEmail,
			CreatedAt:                    cAt,
			UpdatedAt:                    uAt,
			Actions:                      actions,
		}
		replacedByVariant[rj.VariantID] += rj.ReplacementAcceptedQuantity
	}

	var rawAttachments []rawAttachment
	if row.Attachments != nil {
		encoded, err := json.Marshal(row.Attachments)
		if err == nil {
			_ = json.Unmarshal(encoded, &rawAttachments)
		}
	}
	attachments := make([]ReceiptAttachment, len(rawAttachments))
	for i, att := range rawAttachments {
		cAt, _ := time.Parse(time.RFC3339Nano, att.CreatedAt)
		if cAt.IsZero() {
			cAt, _ = time.Parse(time.RFC3339, att.CreatedAt)
		}
		upUserID := ""
		if att.UploadedByUserID != nil {
			upUserID = *att.UploadedByUserID
		}
		attachments[i] = ReceiptAttachment{
			ID:               att.ID,
			ReceiptID:        att.ReceiptID,
			FileName:         att.FileName,
			MimeType:         att.MimeType,
			ByteSize:         att.ByteSize,
			SHA256:           att.SHA256,
			Description:      att.Description,
			UploadedByUserID: upUserID,
			UploadedByEmail:  att.UploadedByEmail,
			CreatedAt:        cAt,
		}
	}

	items := make([]ReceiptItem, len(rawItems))
	var totalExpected, totalReceived, totalAccepted, totalRejected, totalRemaining int32
	for i, ri := range rawItems {
		createdAt, _ := time.Parse(time.RFC3339Nano, ri.CreatedAt)
		if createdAt.IsZero() {
			createdAt, _ = time.Parse(time.RFC3339, ri.CreatedAt)
		}
		replaced := replacedByVariant[ri.VariantID]
		remaining := ri.ExpectedQuantity - ri.ReceivedQuantity
		if remaining < 0 {
			remaining = 0
		}
		shortQty := int32(0)
		if row.Status == StatusClosedShort {
			shortQty = remaining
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
			InspectedQuantity: ri.ReceivedQuantity,
			AcceptedQuantity:  ri.AcceptedQuantity,
			RejectedQuantity:  ri.RejectedQuantity,
			RemainingQuantity: remaining,
			ReplacedQuantity:  replaced,
			ShortQuantity:     shortQty,
			CreatedAt:         createdAt,
		}
		totalExpected += ri.ExpectedQuantity
		totalReceived += ri.ReceivedQuantity
		totalAccepted += ri.AcceptedQuantity
		totalRejected += ri.RejectedQuantity
		totalRemaining += remaining
	}

	return Receipt{
		ID:                  row.ID,
		ReceiptNumber:       row.ReceiptNumber,
		SupplierName:        row.SupplierName,
		ReferenceNumber:     row.ReferenceNumber,
		Status:              row.Status,
		Note:                row.Note,
		CreatedByUserID:     row.CreatedByUserID,
		CreatedByEmail:      row.CreatedByEmail,
		CancelledReason:     row.CancelledReason,
		ClosedShortReason:   row.ClosedShortReason,
		ClosedShortByUserID: row.ClosedShortByUserID,
		ClosedShortByEmail:  row.ClosedShortByEmail,
		ClosedShortAt:       timeFromNullable(row.ClosedShortAt),
		Version:             row.Version,
		CreatedAt:           row.CreatedAt.Time.UTC(),
		UpdatedAt:           row.UpdatedAt.Time.UTC(),
		ReceivedAt:          timeFromNullable(row.ReceivedAt),
		ItemCount:           int32(len(items)),
		TotalExpected:       totalExpected,
		TotalReceived:       totalReceived,
		TotalInspected:      totalReceived,
		TotalAccepted:       totalAccepted,
		TotalRejected:       totalRejected,
		TotalRemaining:      totalRemaining,
		Items:               items,
		Events:              events,
		Rejections:          rejections,
		Attachments:         attachments,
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
