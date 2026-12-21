// Package writegate enforces onboarding permissions without depending on any
// marketplace adapter or onboarding service. No transaction spans remote IO.
package writegate

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrBlocked = errors.New("ONBOARDING_WRITE_BLOCKED")

func IsBlocked(err error) bool {
	var p *pgconn.PgError
	return errors.Is(err, ErrBlocked) || errors.As(err, &p) && p.Code == "P0001" && p.Message == ErrBlocked.Error()
}

type Queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}
type Target struct {
	ChannelID, VariantID, ProductID, ListingID string
	WholeProduct                               bool
}
type binding struct {
	db      Queryer
	target  Target
	blocked bool
	draft   string
	images  bool
}
type contextKey struct{}

// Bind attaches the exact Core target to every downstream native mutation,
// including retries performed inside a client. It does not authorize a write.
func Bind(ctx context.Context, db Queryer, target Target) context.Context {
	target.WholeProduct = target.WholeProduct || target.ProductID != "" && target.VariantID == "" && target.ListingID == ""
	var draft string
	blocked := false
	if previous, ok := ctx.Value(contextKey{}).(binding); ok {
		blocked = previous.blocked || previous.images
		draft = previous.draft
		db = previous.db
		pairs := [][2]*string{{&previous.target.ChannelID, &target.ChannelID}, {&previous.target.ProductID, &target.ProductID}, {&previous.target.VariantID, &target.VariantID}, {&previous.target.ListingID, &target.ListingID}}
		for _, pair := range pairs {
			old, next := pair[0], pair[1]
			if *old != "" && *next != "" && *old != *next {
				blocked = true
			}
			if *next == "" {
				*next = *old
			}
		}
		target.WholeProduct = target.WholeProduct || previous.target.WholeProduct
	}
	return context.WithValue(ctx, contextKey{}, binding{db: db, target: target, blocked: blocked, draft: draft})
}
func CheckContext(ctx context.Context) error {
	b, ok := ctx.Value(contextKey{}).(binding)
	if !ok {
		return nil
	} // callers outside onboarding retain their existing gates
	if b.blocked {
		return ErrBlocked
	}
	if b.draft != "" || b.images {
		return checkDraft(ctx, b)
	}
	return Check(ctx, b.db, b.target)
}
func Check(ctx context.Context, db Queryer, t Target) error {
	if db == nil {
		return ErrBlocked
	}
	var allowed bool
	var err error
	switch {
	case t.ListingID != "":
		err = db.QueryRow(ctx, `SELECT onboarding_variant_write_allowed(l.channel_id,l.variant_id) FROM channel_listings l
 JOIN product_variants v ON v.id=l.variant_id
 WHERE l.id=$1::uuid AND ($2='' OR l.channel_id=NULLIF($2,'')::uuid)
 AND ($3='' OR l.variant_id=NULLIF($3,'')::uuid) AND ($4='' OR v.product_id=NULLIF($4,'')::uuid)`, t.ListingID, t.ChannelID, t.VariantID, t.ProductID).Scan(&allowed)
	case t.VariantID != "" && t.ChannelID != "":
		err = db.QueryRow(ctx, `SELECT onboarding_variant_write_allowed(c.id,v.id) FROM channels c CROSS JOIN product_variants v
 WHERE c.id=$1::uuid AND v.id=$2::uuid AND ($3='' OR v.product_id=NULLIF($3,'')::uuid)`, t.ChannelID, t.VariantID, t.ProductID).Scan(&allowed)
	case t.ProductID != "" && t.ChannelID != "":
		err = db.QueryRow(ctx, `SELECT onboarding_product_write_allowed($1::uuid,$2::uuid)`, t.ChannelID, t.ProductID).Scan(&allowed)
	default:
		return ErrBlocked
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBlocked
		}
		return err
	}
	if !allowed {
		return ErrBlocked
	}
	// Re-evaluate alias evidence at every mutation attempt (including retries).
	// Exact legacy mappings retain their previous permission path. Identity
	// approval alone never grants a write; the check above remains mandatory.
	var invalidAlias bool
	err = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
 WHERE ($1='' OR l.channel_id=NULLIF($1,'')::uuid) AND ($2='' OR l.id=NULLIF($2,'')::uuid)
 AND ($3='' OR v.id=NULLIF($3,'')::uuid) AND ($4='' OR v.product_id=NULLIF($4,'')::uuid)
 AND l.external_sku<>v.sku AND NOT listing_identity_verified(l.id))`, t.ChannelID, t.ListingID, t.VariantID, t.ProductID).Scan(&invalidAlias)
	if err != nil {
		return err
	}
	if invalidAlias {
		return ErrBlocked
	}
	if t.WholeProduct && t.ProductID != "" && (t.ListingID != "" || t.VariantID != "") {
		if e := db.QueryRow(ctx, `SELECT onboarding_product_write_allowed($1::uuid,$2::uuid)`, t.ChannelID, t.ProductID).Scan(&allowed); e != nil {
			return e
		}
		if !allowed {
			return ErrBlocked
		}
	}
	return nil
}
