package inventory

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/cursor"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

// maxQuery caps a search term so a wildcard-heavy LIKE cannot be used to make the
// database scan the whole catalogue per request.
//
// Counted in CHARACTERS, not bytes, because the OpenAPI description promises "at most 64
// characters" and this project's users search Vietnamese product names. A byte count would
// refuse a 30-character name at roughly 21 characters, so the two would disagree about the
// same input — and the search box is exactly where someone pastes a name off a receipt.
const maxQuery = 64

// Row is one variant on the inventory screen: identity plus its live balance.
type Row struct {
	VariantID string `json:"variant_id"`
	ProductID string `json:"product_id"`
	SKU       string `json:"sku"`
	// CreatedAt orders the list newest-first. It is deliberately not serialized: the
	// contract orders the rows and the cursor is opaque, so a client that sorts by a field
	// the API never promised would be inventing a rule of its own.
	CreatedAt   time.Time `json:"-"`
	ProductName string    `json:"product_name,omitempty"`
	Category    string    `json:"category,omitempty"`
	// PrimaryMediaID is the authenticated image the catalogue already shows for the product,
	// so the inventory ledger can render the same picture without a second product request.
	PrimaryMediaID string `json:"primary_media_id,omitempty"`
	Color          string `json:"color,omitempty"`
	Size           string `json:"size,omitempty"`
	PriceMinor     *int64 `json:"price_minor"`
	Currency       string `json:"currency"`
	Balance
	AvailableToSell int64  `json:"available_to_sell"`
	Version         int64  `json:"version"`
	POSMode         string `json:"pos_mode"`
	DesiredPOSMode  string `json:"desired_pos_mode"`
	DesiredPOSQuota int64  `json:"desired_pos_quota"`
	ActivePOSQuota  int64  `json:"active_pos_quota"`
	POSRemaining    int64  `json:"pos_remaining"`
	POSRevision     int64  `json:"pos_revision"`
	POSTransition   string `json:"pos_transition_state"`
	OnlineBudget    int64  `json:"online_budget"`
	POSSellable     int64  `json:"pos_sellable"`
}

type ListParams struct {
	Cursor string
	Limit  int
	Query  string
}

type InventoryList struct {
	Rows []Row `json:"items"`
	// NextCursor is empty when the page was not full, i.e. there is nothing more to walk.
	NextCursor string `json:"next_cursor,omitempty"`
}

// Lister serves GET /api/v1/inventory. It is separate from Reader so the single-SKU
// route keeps its existing 404 semantics unchanged.
type Lister interface {
	List(context.Context, ListParams) (InventoryList, error)
}

func (r *Repository) List(ctx context.Context, page ListParams) (InventoryList, error) {
	if !r.ready() {
		return InventoryList{}, ErrUnavailable
	}
	limit := page.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	args := dbgen.ListInventoryRowsParams{PageLimit: int32(limit)}
	// An absent cursor means "start at the beginning", which for a newest-first keyset is a
	// timestamp after every real row. A zero UUID guarantees the id tiebreaker cannot exclude
	// a row that happens to share the sentinel instant.
	if page.Cursor == "" {
		args.CursorCreatedAt = pgtype.Timestamptz{Time: time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC), Valid: true}
		args.CursorID = "00000000-0000-0000-0000-000000000000"
	} else {
		createdAt, id, err := cursor.DecodeTime(page.Cursor)
		if err != nil {
			return InventoryList{}, err
		}
		args.CursorCreatedAt = pgtype.Timestamptz{Time: createdAt, Valid: true}
		args.CursorID = id
	}
	if query := strings.TrimSpace(page.Query); query != "" {
		if utf8.RuneCountInString(query) > maxQuery {
			return InventoryList{}, ErrAdjustValidation
		}
		args.Query = pgtype.Text{String: query, Valid: true}
	}
	rows, err := r.queries.ListInventoryRows(ctx, args)
	if err != nil {
		return InventoryList{}, err
	}
	list := InventoryList{Rows: make([]Row, 0, len(rows))}
	for _, row := range rows {
		// A missing balance row is an integrity gap, not zero stock. The whole page fails
		// rather than dropping the row — a client that silently lost one variant would
		// still show it as sellable. See TestMissingBalanceIsNotFakeZeroStock.
		if !row.HasBalance || !row.HasPosAllocation || !row.CreatedAt.Valid {
			return InventoryList{}, ErrInconsistent
		}
		b := Balance{OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer}
		ats, err := b.AvailableToSell()
		if err != nil || row.Version < 1 || ats != row.AvailableToSell {
			return InventoryList{}, ErrInconsistent
		}
		item := Row{
			VariantID: row.VariantID, ProductID: row.ProductID, SKU: row.SKU,
			CreatedAt:   row.CreatedAt.Time.UTC(),
			ProductName: row.ProductName, Category: row.Category, PrimaryMediaID: row.PrimaryMediaID,
			Color: row.Color, Size: row.Size, Currency: row.Currency, Balance: b,
			AvailableToSell: ats, Version: row.Version,
			POSMode: row.PosMode, DesiredPOSMode: row.DesiredPosMode, DesiredPOSQuota: row.DesiredPosQuota,
			ActivePOSQuota: row.ActivePosQuota, POSRemaining: row.PosRemaining, POSRevision: row.PosRevision,
			POSTransition: row.PosTransitionState, OnlineBudget: row.OnlineBudget, POSSellable: row.PosSellable,
		}
		if row.PriceMinor.Valid {
			price := row.PriceMinor.Int64
			item.PriceMinor = &price
		}
		list.Rows = append(list.Rows, item)
	}
	// A full page means there may be more. The cursor resumes strictly after the LAST
	// row returned, which is why the keyset order must be total.
	if len(rows) == limit {
		last := rows[len(rows)-1]
		list.NextCursor = cursor.Encode(last.CreatedAt.Time.UTC().Format(time.RFC3339Nano), last.VariantID)
	}
	return list, nil
}

type ListHandler struct {
	Lister  Lister
	Timeout time.Duration
}

func (h ListHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { writeError(w, status, code, message) }
	if h.Lister == nil {
		fail(503, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
		return
	}
	page, err := listParams(r)
	if err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid limit or cursor")
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	list, err := h.Lister.List(ctx, page)
	switch {
	case errors.Is(err, ErrAdjustValidation), errors.Is(err, cursor.ErrInvalid):
		// cursor.ErrInvalid is a client error, and is answered as one everywhere a list route
		// exists. An unreadable cursor used to fall through to the 503 arm here, so the same
		// bad cursor was a 400 on the reservations list and a 503 on this one — and a 5xx is
		// what a client retries, so a permanently malformed cursor became a retry loop.
		fail(400, "VALIDATION_ERROR", "Invalid limit, cursor or query")
	case errors.Is(err, ErrInconsistent):
		fail(503, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
	case err != nil:
		// Never return the DB driver error, SQL, or connection string to the client.
		fail(503, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
	default:
		_ = httpjson.Encode(w, list)
	}
}

// listParams reads the query string. An unparseable limit is a client error, not a
// silently-applied default — a caller asking for 1000 rows and receiving 25 would
// conclude the catalogue has 25 rows.
func listParams(r *http.Request) (ListParams, error) {
	query := r.URL.Query()
	page := ListParams{Query: query.Get("q"), Cursor: query.Get("cursor")}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return page, ErrAdjustValidation
		}
		page.Limit = limit
	}
	return page, nil
}
