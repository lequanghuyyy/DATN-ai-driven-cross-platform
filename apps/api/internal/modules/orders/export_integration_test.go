//go:build integration

package orders

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"testing"
)

func TestExportStreamsAllFilteredRowsAndSelectedRowsAsSafeCSV(t *testing.T) {
	d, s := fixture(t)
	ctx := context.Background()
	_, err := d.Pool.Exec(ctx, `INSERT INTO orders(reference,channel_code,status,payment_status,fulfillment_status,customer_name,currency,placed_at,updated_at,cancelled_reason)
SELECT 'CSV-'||lpad(n::text,3,'0'),'pos',CASE WHEN n=1 THEN 'cancelled' ELSE 'placed' END,'pending','pending',
CASE WHEN n=2 THEN '=HYPERLINK("https://bad.invalid")' ELSE 'Buyer '||n END,'VND',clock_timestamp(),clock_timestamp(),
CASE WHEN n=1 THEN 'test cancellation' ELSE NULL END
FROM generate_series(1,52) n`)
	if err != nil {
		t.Fatal(err)
	}
	var all bytes.Buffer
	if err := s.Export(ctx, ListParams{}, nil, &all); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(all.Bytes(), []byte{0xef, 0xbb, 0xbf}) {
		t.Fatal("CSV export lacks Excel UTF-8 BOM")
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(all.String(), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 53 {
		t.Fatalf("CSV rows=%d, want header + all 52 orders", len(rows))
	}
	foundSafeFormula := false
	for _, row := range rows[1:] {
		if row[0] == "CSV-002" {
			foundSafeFormula = strings.HasPrefix(row[3], "'=")
		}
	}
	if !foundSafeFormula {
		t.Fatal("formula-like customer value was not prefixed as inert CSV text")
	}
	var filtered bytes.Buffer
	if err := s.Export(ctx, ListParams{Status: "cancelled"}, nil, &filtered); err != nil {
		t.Fatal(err)
	}
	filteredRows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(filtered.String(), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(filteredRows) != 2 || filteredRows[1][0] != "CSV-001" {
		t.Fatalf("filtered export rows=%v", filteredRows)
	}
	var selectedIDs []string
	if err := d.Pool.QueryRow(ctx, `SELECT array_agg(id::text ORDER BY reference) FROM orders WHERE reference IN ('CSV-003','CSV-004')`).Scan(&selectedIDs); err != nil {
		t.Fatal(err)
	}
	var selected bytes.Buffer
	if err := s.Export(ctx, ListParams{}, selectedIDs, &selected); err != nil {
		t.Fatal(err)
	}
	selectedRows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(selected.String(), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(selectedRows) != 3 {
		t.Fatalf("selected export rows=%d, want header + 2", len(selectedRows))
	}
}

func TestCSVSafeProtectsLeadingWhitespaceAndFormulaMarkers(t *testing.T) {
	for _, value := range []string{"=SUM(A1)", "  +cmd", "-1+2", "@SUM(A1)"} {
		if !strings.HasPrefix(csvSafe(value), "'") {
			t.Errorf("csvSafe(%q)=%q", value, csvSafe(value))
		}
	}
}
