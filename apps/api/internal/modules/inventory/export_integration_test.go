//go:build integration

package inventory

import (
	"context"
	"fmt"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestExportIncludesTheWholeInventoryPastTheListPageSize(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		_, err := d.Pool.Exec(context.Background(), `INSERT INTO product_variants(product_id,sku,color,size) VALUES ($1::uuid,$2,$3,$4)`, "10000000-0000-4000-8000-000000000001", fmt.Sprintf("EXPORT-EXTRA-%02d", i), fmt.Sprintf("EXTRA-%02d", i), "ONE")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Pool.Exec(context.Background(), `INSERT INTO inventory_balances(variant_id) SELECT id FROM product_variants WHERE sku=$1`, fmt.Sprintf("EXPORT-EXTRA-%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	var expected int
	if err := d.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&expected); err != nil {
		t.Fatal(err)
	}
	rows, err := NewExportService(d.Pool).Export(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if expected <= 50 || len(rows) != expected {
		t.Fatalf("export rows=%d, inventory=%d; want every variant beyond 50", len(rows), expected)
	}
	selected, err := NewExportService(d.Pool).Export(context.Background(), []string{v42})
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 1 || selected[0].SKU != sku42 {
		t.Fatalf("selected export = %+v", selected)
	}
}
