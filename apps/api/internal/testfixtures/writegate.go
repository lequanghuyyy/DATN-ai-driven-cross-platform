// Package testfixtures contains authored connector test doubles, never runtime
// authorization. Database identity/scope checks are tested against PostgreSQL.
package testfixtures

import (
	"context"
	"github.com/jackc/pgx/v5"
	"strings"
	"sync/atomic"
)

type PermissionDatabase struct {
	Allowed atomic.Bool
	Queries atomic.Int64
}
type permissionRow struct{ allowed bool }

func (r permissionRow) Scan(values ...any) error { *(values[0].(*bool)) = r.allowed; return nil }
func (d *PermissionDatabase) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	d.Queries.Add(1)
	if strings.Contains(query, "AND NOT listing_identity_verified(l.id)") {
		return permissionRow{false}
	}
	return permissionRow{d.Allowed.Load()}
}
