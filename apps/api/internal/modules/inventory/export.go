package inventory

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

const maxInventoryExportRows = 20000
const maxInventoryExportSelection = 100

type Exporter interface {
	Export(context.Context, []string) ([]dbgen.ExportInventoryRowsRow, error)
}

type ExportService struct{ pool *pgxpool.Pool }

func NewExportService(pool *pgxpool.Pool) *ExportService { return &ExportService{pool: pool} }

func (s *ExportService) Export(ctx context.Context, ids []string) ([]dbgen.ExportInventoryRowsRow, error) {
	if s == nil || s.pool == nil {
		return nil, ErrUnavailable
	}
	var parsed []pgtype.UUID
	if ids != nil {
		if len(ids) == 0 || len(ids) > maxInventoryExportSelection {
			return nil, ErrAdjustValidation
		}
		parsed = make([]pgtype.UUID, 0, len(ids))
		seen := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			var value pgtype.UUID
			if err := value.Scan(id); err != nil {
				return nil, ErrAdjustValidation
			}
			canonical := value.String()
			if _, ok := seen[canonical]; ok {
				return nil, ErrAdjustValidation
			}
			seen[canonical] = struct{}{}
			parsed = append(parsed, value)
		}
	}
	rows, err := dbgen.New(s.pool).ExportInventoryRows(ctx, dbgen.ExportInventoryRowsParams{VariantIds: parsed, RowLimit: maxInventoryExportRows + 1})
	if err != nil {
		return nil, err
	}
	if ids != nil && len(rows) != len(parsed) {
		return nil, ErrNotFound
	}
	if len(rows) > maxInventoryExportRows {
		return nil, ErrExportTooLarge
	}
	for _, row := range rows {
		balance := Balance{OnHand: row.OnHand, Reserved: row.Reserved, SafetyBuffer: row.SafetyBuffer}
		ats, err := balance.AvailableToSell()
		if !row.HasBalance || row.Version < 1 || err != nil || ats != row.AvailableToSell {
			return nil, ErrInconsistent
		}
	}
	return rows, nil
}

var ErrExportTooLarge = errors.New("inventory export exceeds row limit")

type ExportHandler struct {
	Exporter Exporter
	Timeout  time.Duration
}

func (h ExportHandler) Export(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) { writeError(w, status, code, message) }
	if h.Exporter == nil {
		fail(http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
		return
	}
	query := r.URL.Query()
	if query.Get("scope") != "all" && query.Get("scope") != "selected" {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid export scope")
		return
	}
	var ids []string
	if query.Get("scope") == "selected" {
		ids = append(make([]string, 0), query["variant_id"]...)
	} else if len(query["variant_id"]) != 0 {
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "variant_id is only valid for selected export")
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	rows, err := h.Exporter.Export(ctx, ids)
	switch {
	case errors.Is(err, ErrAdjustValidation):
		fail(http.StatusBadRequest, "VALIDATION_ERROR", "Invalid or excessive selection")
		return
	case errors.Is(err, ErrExportTooLarge):
		fail(http.StatusRequestEntityTooLarge, "EXPORT_TOO_LARGE", "Export exceeds the 20000 row limit")
		return
	case errors.Is(err, ErrNotFound):
		fail(http.StatusNotFound, "SKU_NOT_FOUND", "One or more selected variants were not found")
		return
	case errors.Is(err, ErrInconsistent):
		fail(http.StatusServiceUnavailable, "INVENTORY_INCONSISTENT", "Inventory state needs reconciliation")
		return
	case err != nil:
		fail(http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "Inventory storage is unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="inventory.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // Excel opens UTF-8 Vietnamese text correctly.
	csvWriter := csv.NewWriter(w)
	_ = csvWriter.Write([]string{"variant_id", "sku", "product_name", "color", "size", "on_hand", "reserved", "safety_buffer", "available_to_sell", "version"})
	for _, row := range rows {
		_ = csvWriter.Write([]string{row.VariantID, csvText(row.SKU), csvText(row.ProductName), csvText(row.Color), csvText(row.Size), strconv.FormatInt(row.OnHand, 10), strconv.FormatInt(row.Reserved, 10), strconv.FormatInt(row.SafetyBuffer, 10), strconv.FormatInt(row.AvailableToSell, 10), strconv.FormatInt(row.Version, 10)})
	}
	csvWriter.Flush()
}

// Prefix text cells that could be interpreted as formulas by spreadsheet software.
func csvText(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed == "" {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + value
	default:
		return value
	}
}
