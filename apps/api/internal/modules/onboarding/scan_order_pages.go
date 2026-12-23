package onboarding

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Native pagination evidence commits in the SAME transaction as the durable
// inbox/capture cursor. A resumed worker cannot lose a page marker on a crash.
func stageNativeOrderPage(ctx context.Context, tx pgx.Tx, c OrderCapture, p OrderReadPage) error {
	if !p.PaginationVerified || len(p.Orders) > 100 || len(p.InputCursor) > 1024 || len(p.NextCursor) > 1024 || len(p.SnapshotToken) > 1024 || p.More && (p.NextCursor == "" || p.NextCursor == p.InputCursor || len(p.Orders) == 0) || p.Total != nil && *p.Total < 0 {
		return &ReadFailure{Code: "ORDERS_COVERAGE_INCOMPLETE"}
	}
	var repeated bool
	if p.More {
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_order_reader_pages WHERE capture_id=$1::uuid AND cycle=$2 AND input_cursor_hash=$3)`, c.ID, c.Cycle, sessionHash(p.NextCursor)).Scan(&repeated); e != nil {
			return e
		}
		if repeated {
			return &ReadFailure{Code: "ORDERS_CURSOR_REPEATED"}
		}
	}
	var expected *int64
	var token string
	e := tx.QueryRow(ctx, `SELECT expected_total,snapshot_token FROM onboarding_order_reader_pages WHERE capture_id=$1::uuid AND cycle=$2 ORDER BY created_at LIMIT 1`, c.ID, c.Cycle).Scan(&expected, &token)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if e == nil {
		if token != p.SnapshotToken {
			return &ReadFailure{Code: "ORDERS_TOKEN_CHANGED"}
		}
		if expected == nil && p.Total != nil || expected != nil && (p.Total == nil || *expected != *p.Total) {
			return &ReadFailure{Code: "ORDERS_TOTAL_CHANGED"}
		}
	}
	ids := make([]string, 0, len(p.Orders))
	seen := map[string]bool{}
	for _, order := range p.Orders {
		id := order.Order.ExternalOrderID
		if !externalOrderID(id) || seen[id] {
			return &ReadFailure{Code: "ORDERS_DUPLICATE_ID"}
		}
		seen[id] = true
		var duplicate bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_order_reader_pages WHERE capture_id=$1::uuid AND cycle=$2 AND external_ids ? $3)`, c.ID, c.Cycle, id).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate {
			return &ReadFailure{Code: "ORDERS_DUPLICATE_ID"}
		}
		ids = append(ids, id)
	}
	var count int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(jsonb_array_length(external_ids)),0)::bigint FROM onboarding_order_reader_pages WHERE capture_id=$1::uuid AND cycle=$2`, c.ID, c.Cycle).Scan(&count); err != nil {
		return err
	}
	count += int64(len(ids))
	if p.Total != nil && (count > *p.Total || !p.More && count != *p.Total) {
		return &ReadFailure{Code: "ORDERS_PAGE_MISSING"}
	}
	raw, _ := json.Marshal(ids)
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_order_reader_pages(capture_id,cycle,input_cursor_hash,next_cursor_hash,external_ids,expected_total,snapshot_token,covered_from,covered_to,terminal,fingerprint)
 VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, c.ID, c.Cycle, sessionHash(p.InputCursor), sessionHash(p.NextCursor), raw, p.Total, p.SnapshotToken, p.CoveredFrom, p.CoveredTo, !p.More, sessionHash(p))
	return e
}
