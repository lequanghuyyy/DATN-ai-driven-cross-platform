package inventory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/outbox"
)

const maxBulkAdjustmentRows = 100

type BulkAdjustLine struct {
	SKU             string `json:"sku"`
	Delta           int32  `json:"delta"`
	ExpectedVersion int64  `json:"expected_version"`
}
type BulkAdjustRequest struct {
	Reason string           `json:"reason"`
	Items  []BulkAdjustLine `json:"items"`
}
type BulkPreviewItem struct {
	SKU             string   `json:"sku"`
	Delta           int32    `json:"delta"`
	CurrentOnHand   int64    `json:"current_on_hand"`
	ProjectedOnHand int64    `json:"projected_on_hand"`
	Version         int64    `json:"version"`
	Valid           bool     `json:"valid"`
	Errors          []string `json:"errors"`
}
type BulkPreview struct {
	Items []BulkPreviewItem `json:"items"`
	Valid bool              `json:"valid"`
}
type BulkAdjustResult struct {
	BatchID string       `json:"batch_id"`
	Items   []Adjustment `json:"items"`
}

type BulkAdjustService struct {
	pool   *pgxpool.Pool
	events func(*dbgen.Queries) outbox.Recorder
}

func NewBulkAdjustService(pool *pgxpool.Pool) *BulkAdjustService {
	return &BulkAdjustService{pool: pool}
}
func (s *BulkAdjustService) WithEvents(factory func(*dbgen.Queries) outbox.Recorder) *BulkAdjustService {
	if s == nil {
		return nil
	}
	copied := *s
	copied.events = factory
	return &copied
}

func normalizeBulk(input BulkAdjustRequest) (BulkAdjustRequest, error) {
	input.Reason = text(input.Reason, maxReasonLength)
	if input.Reason == "" || len(input.Items) == 0 || len(input.Items) > maxBulkAdjustmentRows {
		return input, ErrAdjustValidation
	}
	seen := make(map[string]struct{}, len(input.Items))
	for i := range input.Items {
		line := &input.Items[i]
		if err := ValidateSKU(line.SKU); err != nil || line.Delta == 0 || line.Delta > maxAbsDelta || line.Delta < -maxAbsDelta || line.ExpectedVersion < 1 {
			return input, ErrAdjustValidation
		}
		if _, exists := seen[line.SKU]; exists {
			return input, ErrAdjustValidation
		}
		seen[line.SKU] = struct{}{}
	}
	// Canonical order makes fingerprints independent of UI row order and lock order deterministic.
	sort.Slice(input.Items, func(i, j int) bool { return input.Items[i].SKU < input.Items[j].SKU })
	return input, nil
}

func (s *BulkAdjustService) Preview(ctx context.Context, raw BulkAdjustRequest) (BulkPreview, error) {
	if s == nil || s.pool == nil {
		return BulkPreview{}, ErrUnavailable
	}
	input, err := normalizeBulk(raw)
	if err != nil {
		return BulkPreview{}, err
	}
	skus := make([]string, len(input.Items))
	bySKU := make(map[string]BulkAdjustLine, len(input.Items))
	for i, line := range input.Items {
		skus[i] = line.SKU
		bySKU[line.SKU] = line
	}
	rows, err := dbgen.New(s.pool).InventoryVariantsBySKUs(ctx, skus)
	if err != nil {
		return BulkPreview{}, err
	}
	byFound := make(map[string]dbgen.InventoryVariantsBySKUsRow, len(rows))
	for _, row := range rows {
		byFound[row.SKU] = row
	}
	result := BulkPreview{Items: make([]BulkPreviewItem, 0, len(input.Items)), Valid: true}
	for _, line := range input.Items {
		item := BulkPreviewItem{SKU: line.SKU, Delta: line.Delta, Valid: true, Errors: []string{}}
		row, ok := byFound[line.SKU]
		if !ok {
			item.Valid = false
			item.Errors = append(item.Errors, "SKU không tồn tại")
		} else if !row.HasBalance || row.Version < 1 {
			item.Valid = false
			item.Errors = append(item.Errors, "Thiếu số dư tồn kho")
		} else {
			item.CurrentOnHand, item.Version = row.OnHand, row.Version
			item.ProjectedOnHand = row.OnHand + int64(line.Delta)
			if !row.IsActive.Bool {
				item.Valid = false
				item.Errors = append(item.Errors, "Sản phẩm và SKU phải đang hoạt động để điều chỉnh tồn")
			}
			if row.Version != line.ExpectedVersion {
				item.Valid = false
				item.Errors = append(item.Errors, "Tồn kho đã thay đổi, cần tải lại")
			}
			if item.ProjectedOnHand < row.Reserved+row.SafetyBuffer {
				item.Valid = false
				item.Errors = append(item.Errors, "Không thể thấp hơn số lượng đang giữ và tồn đệm")
			}
		}
		if !item.Valid {
			result.Valid = false
		}
		result.Items = append(result.Items, item)
	}
	return result, nil
}

func (s *BulkAdjustService) Commit(ctx context.Context, key string, raw BulkAdjustRequest) (BulkAdjustResult, error) {
	if s == nil || s.pool == nil {
		return BulkAdjustResult{}, ErrUnavailable
	}
	if !keyPattern.MatchString(key) {
		return BulkAdjustResult{}, ErrAdjustValidation
	}
	input, err := normalizeBulk(raw)
	if err != nil {
		return BulkAdjustResult{}, err
	}
	hash, err := fingerprint(input)
	if err != nil {
		return BulkAdjustResult{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return BulkAdjustResult{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{Operation: "adjust_bulk", RequestKey: key, Fingerprint: hash, Reason: input.Reason})
	if err != nil {
		return BulkAdjustResult{}, err
	}
	var result BulkAdjustResult
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{Operation: "adjust_bulk", RequestKey: key})
		if err != nil {
			return BulkAdjustResult{}, err
		}
		if saved.Fingerprint != hash {
			return BulkAdjustResult{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return BulkAdjustResult{}, ErrInconsistent
		}
		if err := json.Unmarshal(saved.Response, &result); err != nil {
			return BulkAdjustResult{}, ErrInconsistent
		}
	} else {
		batchID, batchUUID, err := newBatchID()
		if err != nil {
			return BulkAdjustResult{}, err
		}
		skus := make([]string, len(input.Items))
		lines := make(map[string]BulkAdjustLine, len(input.Items))
		for i, line := range input.Items {
			skus[i] = line.SKU
			lines[line.SKU] = line
		}
		variants, err := q.InventoryVariantsBySKUs(ctx, skus)
		if err != nil {
			return BulkAdjustResult{}, err
		}
		if len(variants) != len(input.Items) {
			return BulkAdjustResult{}, ErrNotFound
		}
		variantIDs := make([]pgtype.UUID, 0, len(variants))
		skuByVariantID := make(map[string]string, len(variants))
		for _, row := range variants {
			if !row.HasBalance || row.Version < 1 {
				return BulkAdjustResult{}, ErrInconsistent
			}
			if !row.IsActive.Bool {
				return BulkAdjustResult{}, ErrInactiveSKU
			}
			var variantID pgtype.UUID
			if err := variantID.Scan(row.VariantID); err != nil {
				return BulkAdjustResult{}, ErrInconsistent
			}
			variantIDs = append(variantIDs, variantID)
			skuByVariantID[row.VariantID] = row.SKU
		}
		locked, err := q.LockInventoryBalancesByIDs(ctx, variantIDs)
		if err != nil {
			return BulkAdjustResult{}, err
		}
		if len(locked) != len(input.Items) {
			return BulkAdjustResult{}, ErrInconsistent
		}
		for _, row := range locked {
			line := lines[skuByVariantID[row.VariantID]]
			if row.Version != line.ExpectedVersion {
				return BulkAdjustResult{}, ErrStaleInventory
			}
			if row.OnHand+int64(line.Delta) < row.Reserved+row.SafetyBuffer {
				return BulkAdjustResult{}, ErrInsufficientBuffer
			}
		}
		result = BulkAdjustResult{BatchID: batchID, Items: make([]Adjustment, 0, len(input.Items))}
		var actorID pgtype.UUID
		if principal, ok := auth.PrincipalFromContext(ctx); ok {
			_ = actorID.Scan(principal.ID)
		}
		for _, line := range input.Items {
			outcome, err := apply(ctx, q, AdjustRequest{SKU: line.SKU, Delta: line.Delta, Reason: input.Reason})
			if err != nil {
				return BulkAdjustResult{}, err
			}
			if _, err := q.InsertInventoryAdjustment(ctx, dbgen.InsertInventoryAdjustmentParams{VariantID: outcome.adjustment.VariantID, RequestKey: batchID + ":" + outcome.adjustment.VariantID, Delta: line.Delta, OnHandBefore: outcome.before.OnHand, OnHandAfter: outcome.adjustment.OnHand, Reserved: outcome.adjustment.Reserved, SafetyBuffer: outcome.adjustment.SafetyBuffer, AvailableToSell: outcome.adjustment.AvailableToSell, Reason: input.Reason, ActorUserID: actorID, BatchID: batchUUID}); err != nil {
				return BulkAdjustResult{}, err
			}
			if s.events != nil {
				if err := s.events(q).Record(ctx, outbox.Event{VariantID: outcome.adjustment.VariantID, SKU: line.SKU, Operation: outbox.OpAdjusted, Source: outbox.SourceAdjust, Before: outbox.Snapshot{OnHand: outcome.before.OnHand, Reserved: outcome.before.Reserved, SafetyBuffer: outcome.before.SafetyBuffer, AvailableToSell: outcome.beforeATS}, After: outbox.Snapshot{OnHand: outcome.adjustment.OnHand, Reserved: outcome.adjustment.Reserved, SafetyBuffer: outcome.adjustment.SafetyBuffer, AvailableToSell: outcome.adjustment.AvailableToSell}, Version: outcome.adjustment.Version, CorrelationID: batchID}); err != nil {
					return BulkAdjustResult{}, err
				}
			}
			result.Items = append(result.Items, outcome.adjustment)
		}
		body, err := json.Marshal(result)
		if err != nil {
			return BulkAdjustResult{}, err
		}
		changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{Operation: "adjust_bulk", RequestKey: key, HttpStatus: 200, Response: body})
		if err != nil || changed != 1 {
			if err != nil {
				return BulkAdjustResult{}, err
			}
			return BulkAdjustResult{}, ErrInconsistent
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return BulkAdjustResult{}, err
	}
	return result, nil
}

func newBatchID() (string, pgtype.UUID, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", pgtype.UUID{}, err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	textID := fmt.Sprintf("%s-%s-%s-%s-%s", hex.EncodeToString(raw[0:4]), hex.EncodeToString(raw[4:6]), hex.EncodeToString(raw[6:8]), hex.EncodeToString(raw[8:10]), hex.EncodeToString(raw[10:16]))
	var parsed pgtype.UUID
	err := parsed.Scan(textID)
	return textID, parsed, err
}

var ErrStaleInventory = errors.New("inventory version changed")

type BulkAdjuster interface {
	Preview(context.Context, BulkAdjustRequest) (BulkPreview, error)
	Commit(context.Context, string, BulkAdjustRequest) (BulkAdjustResult, error)
}

type BulkAdjustHandler struct {
	Service BulkAdjuster
	Timeout time.Duration
}

func (h BulkAdjustHandler) Preview(w http.ResponseWriter, r *http.Request) { h.handle(w, r, false) }
func (h BulkAdjustHandler) Commit(w http.ResponseWriter, r *http.Request)  { h.handle(w, r, true) }
func (h BulkAdjustHandler) handle(w http.ResponseWriter, r *http.Request, commit bool) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	key := ""
	if commit {
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
			fail(400, "VALIDATION_ERROR", "Supply one valid Idempotency-Key")
			return
		}
		key = keys[0]
	}
	var input BulkAdjustRequest
	if !httpjson.Object(w, r, &input, map[string]bool{"reason": true, "items": true}, func(status int, code, message string) { writeError(w, status, code, message) }) {
		return
	}
	if h.Service == nil {
		fail(503, "INVENTORY_UNAVAILABLE", "Bulk adjustment is not enabled")
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	var value any
	var err error
	if commit {
		value, err = h.Service.Commit(ctx, key, input)
	} else {
		value, err = h.Service.Preview(ctx, input)
	}
	switch {
	case errors.Is(err, ErrAdjustValidation):
		fail(400, "VALIDATION_ERROR", "Invalid reason or items; provide 1-100 unique SKUs with non-zero deltas and current versions")
	case errors.Is(err, ErrNotFound):
		fail(404, "SKU_NOT_FOUND", "One or more SKUs were not found")
	case errors.Is(err, ErrInactiveSKU):
		fail(409, "INACTIVE_SKU", "Activate the product and SKU before adjusting stock")
	case errors.Is(err, ErrStaleInventory):
		fail(409, "STALE_INVENTORY", "Inventory changed; refresh and preview again")
	case errors.Is(err, ErrInsufficientBuffer):
		fail(409, "INSUFFICIENT_BUFFER", "At least one adjustment would push stock below reserved plus safety buffer")
	case errors.Is(err, ErrIdempotencyConflict):
		fail(409, "IDEMPOTENCY_CONFLICT", "This key was used with a different command")
	case errors.Is(err, ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		fail(503, "INVENTORY_UNAVAILABLE", "Storage unavailable; retry only with the same idempotency key")
	default:
		_ = httpjson.Encode(w, value)
	}
}
