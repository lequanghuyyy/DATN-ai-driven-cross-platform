package inventory

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type exportStub struct {
	rows []dbgen.ExportInventoryRowsRow
	err  error
}

func (s exportStub) Export(context.Context, []string) ([]dbgen.ExportInventoryRowsRow, error) {
	return s.rows, s.err
}

func TestExportHandlerProducesExcelUTF8CSVAndEscapesFormulaCells(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/v1/inventory/export?scope=all", nil)
	response := httptest.NewRecorder()
	rows := []dbgen.ExportInventoryRowsRow{{VariantID: "20000000-0000-4000-8000-000000000001", SKU: "=SUM(1,1)", ProductName: "Áo, \"đẹp\"", Color: "+red", Size: "42", HasBalance: true, OnHand: 5, AvailableToSell: 5, Version: 1}}
	ExportHandler{Exporter: exportStub{rows: rows}}.Export(response, request)
	if response.Code != 200 {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	if !strings.HasPrefix(response.Body.String(), "\xef\xbb\xbf") {
		t.Fatal("CSV is missing UTF-8 BOM")
	}
	if response.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("content type = %q", response.Header().Get("Content-Type"))
	}
	if !strings.Contains(response.Body.String(), "'=SUM(1,1)") || !strings.Contains(response.Body.String(), "'+red") || !strings.Contains(response.Body.String(), `"Áo, ""đẹp"""`) {
		t.Fatalf("CSV escaping/formula protection failed: %q", response.Body.String())
	}
}

func TestCSVTextProtectsLeadingWhitespaceFormula(t *testing.T) {
	if got := csvText(" \t@SUM(A1)"); got != "' \t@SUM(A1)" {
		t.Fatalf("csvText = %q", got)
	}
}
