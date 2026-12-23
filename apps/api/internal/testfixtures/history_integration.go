//go:build integration

package testfixtures

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HistoryBusinessSnapshot includes stock/version/holds/movements/outbox and the
// operational order/commercial/return tables. History/checkpoints are separate.
func HistoryBusinessSnapshot(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	ctx := context.Background()
	rows, e := p.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname=current_schema() AND (tablename LIKE 'inventory_%' OR tablename LIKE 'reservation%' OR tablename LIKE 'stock_%' OR tablename LIKE 'sync_%' OR tablename LIKE 'order_%' OR tablename IN ('products','product_variants','orders','variant_allocation_state')) ORDER BY tablename`)
	if e != nil {
		t.Fatal(e)
	}
	names := []string{}
	for rows.Next() {
		var n string
		if e = rows.Scan(&n); e != nil {
			t.Fatal(e)
		}
		names = append(names, n)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		t.Fatal(e)
	}
	out := map[string]string{}
	for _, n := range names {
		var v string
		if e = p.QueryRow(ctx, `SELECT md5(COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text)::text,'[]')) FROM `+pgx.Identifier{n}.Sanitize()+` x`).Scan(&v); e != nil {
			t.Fatal(e)
		}
		out[n] = v
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}
