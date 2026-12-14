// Package testfixtures contains authored connector test doubles, never runtime
// authorization. Database identity/scope checks are tested against PostgreSQL.
package testfixtures

import (
	"context"
	"github.com/jackc/pgx/v5"
	"sync/atomic"
)

type PermissionDatabase struct {
	Allowed atomic.Bool
	Queries atomic.Int64
}
type permissionRow struct{ allowed bool }

func (r permissionRow) Scan(values ...any) error { *(values[0].(*bool)) = r.allowed; return nil }
func (d *PermissionDatabase) QueryRow(context.Context, string, ...any) pgx.Row {
	d.Queries.Add(1)
	return permissionRow{d.Allowed.Load()}
}
