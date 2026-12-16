package products

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

var (
	ErrUnavailable         = errors.New("product storage unavailable")
	ErrStateConflict       = errors.New("product state conflict")
	ErrWithheld            = errors.New("product still has sellable stock")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different input")
	ErrVariantSold         = errors.New("variant has sales history and cannot be deactivated")
	ErrVariantConflict     = errors.New("variant attributes collide with an existing variant")
	ErrProductConflict     = errors.New("product or variant identity already exists")
	ErrReasonRequired      = errors.New("a reason is required for this change")
)

type liveChannelsError string

func (e liveChannelsError) Error() string {
	return "Hãy chờ xử lý xong và ẩn sản phẩm trên các kênh sau trước khi dừng bán: " + string(e)
}

// Service owns the only writer of products.status and products.is_active.
//
// Until this existed, both columns were set by whoever inserted the row and by nobody since:
// is_active was a boolean with no writer anywhere in the repo, and status had a four-value
// CHECK with no transition guard. Nothing in the catalogue could be taken down without
// editing the database by hand — and doing that by hand is what let is_active drift out of
// step with status in the first place.
type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Transition moves one product along its lifecycle.
//
// Lock only the product before checking channel state. Balances are read without locks.
//
// The nil UUID is rejected by validUUID rather than reaching the database, because this is
// the path where a caller's string becomes a UUID written into product_status_audit.
func (s *Service) Transition(ctx context.Context, productID, key string, input TransitionProductRequest) (Detail, error) {
	if s == nil || s.pool == nil {
		return Detail{}, ErrUnavailable
	}
	if !validUUID(productID) || !keyPattern.MatchString(key) {
		return Detail{}, ErrValidation
	}
	input, err := input.normalized()
	if err != nil {
		return Detail{}, err
	}
	id := strings.ToLower(productID)
	hash, err := fingerprint(struct {
		ProductID string
		Status    string
	}{ProductID: id, Status: input.Status})
	if err != nil {
		return Detail{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Detail{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	q := dbgen.New(tx)
	// The claim goes in FIRST, exactly as every other writer in this API does. A unique
	// conflict waits for the winning transaction, so a committed status change can never
	// exist without its history row, or a history row without its change.
	claimed, err := q.ClaimInventoryCommand(ctx, dbgen.ClaimInventoryCommandParams{
		Operation: "product_status", RequestKey: key, Fingerprint: hash,
		// See the order_cancel note in orders/service.go: a status change records itself on
		// the product row, so the replay ledger deliberately holds no copy of it.
		Reason: "",
	})
	if err != nil {
		return Detail{}, err
	}
	if claimed == 0 {
		saved, err := q.GetInventoryCommand(ctx, dbgen.GetInventoryCommandParams{
			Operation: "product_status", RequestKey: key,
		})
		if err != nil {
			return Detail{}, err
		}
		if saved.Fingerprint != hash {
			return Detail{}, ErrIdempotencyConflict
		}
		if saved.HttpStatus != 200 {
			return Detail{}, ErrInconsistent
		}
		return decodeDetail(saved.Response)
	}

	current, err := q.GetProductStatus(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	if _, allowed := targetStatus(current.Status, input.Status); !allowed {
		// The product exists and this is not a move the lifecycle allows. 409, not 404:
		// the caller asked a real question about a real product. The sentence names what the
		// product is actually doing, which is the half of the answer the SQL guard cannot give.
		return Detail{}, ErrStateConflict
	}

	if input.Status == StatusPaused || input.Status == StatusArchived {
		// Keep the product sellable while connectors drain quota and verify withdrawal.
		// GetProductStatus holds the product row lock throughout this check.
		var channels string
		err := tx.QueryRow(ctx, `SELECT COALESCE(string_agg(c.name, ', ' ORDER BY c.name), '')
			FROM channels c WHERE c.id IN (
				SELECT l.channel_id FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
				WHERE v.product_id=$1::uuid AND l.listed
				UNION ALL SELECT channel_id FROM channel_product_publications WHERE product_id=$1 AND publication_state='published'
				UNION ALL SELECT channel_id FROM channel_publication_requests WHERE product_id=$1 AND operation='publish'
					AND state IN ('queued','publishing','sync_pending','verification_pending')
				UNION ALL SELECT channel_id FROM woocommerce_product_publications WHERE product_id=$1 AND publication_state='published'
				UNION ALL SELECT channel_id FROM ebay_product_publications WHERE product_id=$1 AND publication_state='published'
				UNION ALL SELECT channel_id FROM woocommerce_product_sync_jobs WHERE product_id=$1 AND operation='publish' AND state IN ('pending','processing','retrying')
				UNION ALL SELECT channel_id FROM ebay_product_sync_jobs WHERE product_id=$1 AND operation='publish' AND state IN ('pending','processing','retrying')
				UNION ALL SELECT channel_id FROM lazada_product_publications WHERE product_id=$1
					AND state IN ('live','queued','creating','create_submitted','mapping_verification_pending','qc_pending','qc_approved','needs_reconciliation')
				UNION ALL SELECT wc.channel_id FROM channel_publication_workflows w JOIN channel_publication_workflow_channels wc ON wc.workflow_id=w.id
					WHERE w.product_id=$1 AND w.state IN ('queued','preparing','publishing','allocating')
			)`, id).Scan(&channels)
		if err != nil {
			return Detail{}, err
		}
		if channels != "" {
			return Detail{}, liveChannelsError(channels)
		}
	}

	moved, err := q.WriteProductStatus(ctx, dbgen.WriteProductStatusParams{
		ProductID: id, ToStatus: input.Status,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Two ways to get here, and they need different answers.
		//
		// The obvious one is a concurrent writer having moved the product between the read
		// above and this UPDATE: its decision was made against a state that no longer exists.
		//
		// The subtle one is the stock check inside the same WHERE clause. Marking a
		// well-stocked product 'out_of_stock' is refused by the SQL, and that refusal must NOT
		// surface as "cannot move to that status from where it is now" — which would send an
		// operator to look at a status column that is perfectly fine. So ask the balances.
		withheld, err := q.ProductWithheld(ctx, id)
		if err != nil {
			return Detail{}, err
		}
		if withheld {
			return Detail{}, ErrWithheld
		}
		return Detail{}, ErrStateConflict
	}
	if err != nil {
		return Detail{}, err
	}

	// The history row, written in this transaction rather than after the commit. A record
	// written outside the transaction that changed the status could outlive a rollback and
	// describe a move that never happened — an audit trail that lies about the one thing it
	// exists to record.
	if _, err := q.RecordProductStatusChange(ctx, dbgen.RecordProductStatusChangeParams{
		ProductID: id, FromStatus: current.Status, ToStatus: moved.Status,
	}); err != nil {
		return Detail{}, err
	}

	detail, err := s.hydrate(ctx, q, moved.ID)
	if err != nil {
		return Detail{}, err
	}
	// Stored and returned as the SAME bytes, so a replay reproduces the original response
	// exactly. decodeDetail re-checks the invariants on the way back out.
	body, err := json.Marshal(detail)
	if err != nil {
		return Detail{}, err
	}
	replayed, err := decodeDetail(body)
	if err != nil {
		return Detail{}, err
	}
	changed, err := q.CompleteInventoryCommand(ctx, dbgen.CompleteInventoryCommandParams{
		Operation: "product_status", RequestKey: key, HttpStatus: 200, Response: body,
	})
	if err != nil {
		return Detail{}, err
	}
	if changed != 1 {
		return Detail{}, ErrInconsistent
	}
	// A commit failure is ambiguous. The caller must retry with the SAME key only.
	if err := tx.Commit(ctx); err != nil {
		return Detail{}, err
	}
	return replayed, nil
}

// hydrate re-reads the product with its variants inside the caller's transaction, so the
// response reflects the write this transaction just made.
func (s *Service) hydrate(ctx context.Context, q *dbgen.Queries, id string) (Detail, error) {
	row, err := q.GetProduct(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	detail := Detail{Product: toProduct(dbgen.ListProductsRow{
		ID: row.ID, Name: row.Name, Category: row.Category, Brand: row.Brand,
		Description: row.Description, MasterSKU: row.MasterSKU, Currency: row.Currency,
		Status: row.Status, VariantCount: row.VariantCount, TotalOnHand: row.TotalOnHand,
		TotalReserved: row.TotalReserved, TotalSafetyBuffer: row.TotalSafetyBuffer,
		TotalAvailableToSell: row.TotalAvailableToSell,
	}), ProductVersion: row.ProductVersion}
	fields, err := decodeCatalogFields(row.CatalogMetadata)
	if err != nil {
		return Detail{}, err
	}
	detail.Product.ProductCatalogFields = fields
	variants, err := q.ListProductVariants(ctx, row.ID)
	if err != nil {
		return Detail{}, err
	}
	detail.Variants = make([]Variant, 0, len(variants))
	for _, v := range variants {
		if !v.HasBalance {
			// Same rule as the read path: a missing balance row is corruption, not zero
			// stock. See TestMissingBalanceIsNotFakeZeroStock.
			return Detail{}, ErrInconsistent
		}
		detail.Variants = append(detail.Variants, toVariant(v))
	}
	return detail, nil
}

func fingerprint(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// decodeDetail is the replay path's only defence against a stored body it cannot honour. A
// truncated or hand-edited response row would otherwise be handed to a caller as though it
// were this API's own output.
func decodeDetail(raw []byte) (Detail, error) {
	var d Detail
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, ErrInconsistent
	}
	if !validUUID(d.ID) || !statusValues[d.Status] || d.Currency == "" {
		return d, ErrInconsistent
	}
	if d.Variants == nil {
		return d, ErrInconsistent
	}
	for _, v := range d.Variants {
		// AvailableToSell is computed, never stored. A replayed body carrying a different
		// one means the stored bytes did not come from WriteProductStatus's arithmetic.
		if v.AvailableToSell != v.OnHand-v.Reserved-v.SafetyBuffer {
			return d, ErrInconsistent
		}
		if v.AvailableToSell < 0 {
			return d, ErrInconsistent
		}
	}
	return d, nil
}
