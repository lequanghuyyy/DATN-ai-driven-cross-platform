package dbgen

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Missing reports whether db carries no usable storage.
//
// A typed nil pointer boxed into the DBTX interface — a (*pgxpool.Pool)(nil) reaching New
// — compares != nil, so a plain `db == nil` check cannot see it. The generated queries
// then call a method on that nil pool and panic instead of returning an error, which is
// exactly the failure a repository is supposed to turn into a typed one.
//
// cmd/server cannot produce this: database.Open returns before any repository is built.
// It only fires for a miswired call site, which is why this is a cheap explicit switch
// over the two storage types actually used here rather than a reflection probe.
func Missing(db DBTX) bool {
	switch value := db.(type) {
	case nil:
		return true
	case *pgxpool.Pool:
		return value == nil
	case pgx.Tx:
		return value == nil
	default:
		return false
	}
}
