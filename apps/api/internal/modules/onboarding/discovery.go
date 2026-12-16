package onboarding

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type DiscoveryQuery struct {
	ShopID, After, Kind string
	DirectoryRevision   string
	Limit               int
	AsOf                time.Time
}
type InventoryListing struct {
	CutoverTarget
	ChannelName     string `json:"channel_name"`
	Listed          bool   `json:"listed"`
	AllocationState string `json:"allocation_state"`
	ListingStatus   string `json:"listing_status"`
}
type InventoryVariant struct {
	VariantID        string             `json:"variant_id"`
	ProductID        string             `json:"product_id"`
	SKU              string             `json:"sku"`
	Name             string             `json:"name"`
	Active           bool               `json:"active"`
	InventoryVersion string             `json:"inventory_version"`
	Issues           []string           `json:"issues"`
	Listings         []InventoryListing `json:"listings"`
}
type InventoryDirectory struct {
	SessionID         string             `json:"session_id"`
	SessionRevision   string             `json:"session_revision"`
	DirectoryRevision string             `json:"directory_revision"`
	SelectionOnly     bool               `json:"selection_only"`
	AsOf              time.Time          `json:"as_of"`
	Items             []InventoryVariant `json:"items"`
	NextAfter         string             `json:"next_after"`
}
type SessionCheckpoint struct {
	ID                    string     `json:"id"`
	SessionID             string     `json:"session_id"`
	Kind                  string     `json:"kind"`
	Status                string     `json:"status"`
	Revision              string     `json:"revision"`
	SourceSessionRevision string     `json:"source_session_revision"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
	ExpiresAt             *time.Time `json:"expires_at"`
	PageCount             int        `json:"page_count"`
	Stale                 bool       `json:"stale"`
	DetailURL             string     `json:"detail_url"`
	RequiresDetailRead    bool       `json:"requires_detail_read"`
}
type CheckpointDirectory struct {
	SessionID       string              `json:"session_id"`
	SessionRevision string              `json:"session_revision"`
	AsOf            time.Time           `json:"as_of"`
	Items           []SessionCheckpoint `json:"items"`
	NextAfter       string              `json:"next_after"`
}
type SessionDiscovery interface {
	Inventory(context.Context, string, string, DiscoveryQuery) (InventoryDirectory, error)
	Checkpoints(context.Context, string, string, DiscoveryQuery) (CheckpointDirectory, error)
}
type DiscoveryService struct{ pool *pgxpool.Pool }

func NewDiscoveryService(p *pgxpool.Pool) *DiscoveryService { return &DiscoveryService{p} }
func (s *DiscoveryService) read(ctx context.Context, actor, session string, q DiscoveryQuery, manage bool) (pgx.Tx, Session, time.Time, error) {
	var se Session
	var now time.Time
	if s == nil || s.pool == nil {
		return nil, se, now, ErrSessionUnavailable
	}
	if !validActorShop(actor, q.ShopID) || !sessionUUID.MatchString(session) || q.After != "" && !sessionUUID.MatchString(q.After) || q.Limit < 1 || q.Limit > 50 {
		return nil, se, now, ErrSessionInvalid
	}
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if e != nil {
		return nil, se, now, e
	}
	fail := func(e error) (pgx.Tx, Session, time.Time, error) { rollbackSession(tx); return nil, se, now, e }
	if e = authorizeSession(ctx, tx, actor, q.ShopID, manage); e != nil {
		return fail(e)
	}
	e = tx.QueryRow(ctx, `SELECT id::text,shop_id::text,status,revision::text,expires_at,clock_timestamp() FROM onboarding_sessions WHERE id=$1::uuid AND shop_id=$2::uuid`, session, q.ShopID).Scan(&se.ID, &se.ShopID, &se.Status, &se.Revision, &se.ExpiresAt, &now)
	if errors.Is(e, pgx.ErrNoRows) {
		return fail(ErrSessionNotFound)
	}
	if e != nil {
		return fail(e)
	}
	if q.AsOf.After(now) {
		return fail(ErrSessionInvalid)
	}
	return tx, se, now, nil
}
func (s *DiscoveryService) Inventory(ctx context.Context, actor, session string, q DiscoveryQuery) (InventoryDirectory, error) {
	out := InventoryDirectory{SelectionOnly: true, Items: []InventoryVariant{}}
	tx, se, now, e := s.read(ctx, actor, session, q, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	if se.Status == "CANCELLED" || !now.Before(se.ExpiresAt) {
		return out, ErrSessionExpired
	}
	if q.AsOf.IsZero() {
		q.AsOf = now
	}
	out.SessionID = session
	out.SessionRevision = se.Revision
	out.AsOf = q.AsOf
	if e = tx.QueryRow(ctx, `SELECT md5(COALESCE(string_agg(l.id::text||l.updated_at::text||v.updated_at::text||sc.id::text||sc.connection_generation::text||COALESCE(sc.current_source_run_id::text,''),',' ORDER BY l.id,sc.id),'')) FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN onboarding_scopes sc ON sc.channel_id=l.channel_id JOIN channels c ON c.id=l.channel_id WHERE sc.session_id=$1::uuid AND sc.shop_id=$2::uuid AND c.shop_id=$2::uuid AND sc.released_at IS NULL`, session, q.ShopID).Scan(&out.DirectoryRevision); e != nil {
		return out, e
	}
	if q.After != "" && q.DirectoryRevision == "" {
		return out, ErrSessionInvalid
	}
	if q.DirectoryRevision != "" && q.DirectoryRevision != out.DirectoryRevision {
		return out, ErrSessionStale
	}

	rows, e := tx.Query(ctx, `SELECT v.id::text,p.id::text,v.sku,p.name,v.is_active AND p.is_active AND p.status<>'archived',COALESCE(b.version,0)::text FROM product_variants v JOIN products p ON p.id=v.product_id LEFT JOIN inventory_balances b ON b.variant_id=v.id WHERE v.created_at<=$4 AND ($3='' OR v.id>NULLIF($3,'')::uuid) AND EXISTS(SELECT 1 FROM channel_listings l JOIN onboarding_scopes sc ON sc.channel_id=l.channel_id JOIN channels c ON c.id=l.channel_id WHERE l.variant_id=v.id AND sc.session_id=$1::uuid AND sc.released_at IS NULL AND sc.shop_id=$2::uuid AND c.shop_id=$2::uuid) ORDER BY v.id LIMIT $5`, session, q.ShopID, q.After, q.AsOf, q.Limit+1)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var v InventoryVariant
		v.Issues = []string{}
		v.Listings = []InventoryListing{}
		if e = rows.Scan(&v.VariantID, &v.ProductID, &v.SKU, &v.Name, &v.Active, &v.InventoryVersion); e != nil {
			rows.Close()
			return out, e
		}
		out.Items = append(out.Items, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	if len(out.Items) > q.Limit {
		out.Items = out.Items[:q.Limit]
		out.NextAfter = out.Items[len(out.Items)-1].VariantID
	}
	sources := map[string]cutoverSource{}
	for i := range out.Items {
		v := &out.Items[i]
		if !v.Active {
			v.Issues = append(v.Issues, "CORE_VARIANT_INACTIVE")
		}
		var shared bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE l.variant_id=$1::uuid AND c.shop_id<>$2::uuid)`, v.VariantID, q.ShopID).Scan(&shared); e != nil {
			return out, e
		}
		if shared {
			v.Issues = append(v.Issues, "SHARED_CORE_SCOPE_UNVERIFIED")
		}
		rs, e := tx.Query(ctx, `SELECT l.id::text,l.channel_id::text,c.code,c.name,COALESCE(l.external_product_id,''),l.external_variant_id,l.external_sku,l.listed,l.allocation_state,listing_identity_verified(l.id),l.target_quantity,l.updated_at FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE l.variant_id=$1::uuid AND c.shop_id=$2::uuid AND c.code<>'pos' ORDER BY l.id LIMIT 101`, v.VariantID, q.ShopID)
		if e != nil {
			return out, e
		}
		verified := map[string]bool{}
		revisions := map[string]time.Time{}
		for rs.Next() {
			l := InventoryListing{CutoverTarget: CutoverTarget{Issues: []string{}}}
			var ok bool
			var updated time.Time
			if e = rs.Scan(&l.ListingID, &l.ChannelID, &l.Platform, &l.ChannelName, &l.ProductID, &l.VariantID, &l.SKU, &l.Listed, &l.AllocationState, &ok, &l.Current, &updated); e != nil {
				rs.Close()
				return out, e
			}
			verified[l.ListingID] = ok
			revisions[l.ListingID] = updated
			v.Listings = append(v.Listings, l)
		}
		e = rs.Err()
		rs.Close()
		if e != nil {
			return out, e
		}
		if len(v.Listings) > 100 {
			return out, ErrSessionInvalid
		}
		for j := range v.Listings {
			l := &v.Listings[j]
			l.ListingStatus = "UNKNOWN"
			src, ok := sources[l.ChannelID]
			if !ok {
				src, e = cutoverSourceState(ctx, tx, session, q.ShopID, l.ChannelID, now)
				if e != nil {
					return out, e
				}
				sources[l.ChannelID] = src
			}
			var currentScope bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_scopes WHERE session_id=$1::uuid AND channel_id=$2::uuid AND released_at IS NULL AND connection_generation=$3 AND identity_hash=$4)`, session, l.ChannelID, src.Generation, src.IdentityHash).Scan(&currentScope); e != nil {
				return out, e
			}
			src.InWriteScope = src.InWriteScope && currentScope
			l.CutoverTarget, e = cutoverTargetState(ctx, tx, src, l.CutoverTarget, now)
			if e != nil {
				return out, e
			}
			l.MappingRevision = sessionHash([]any{l.ListingID, v.VariantID, l.ProductID, l.VariantID, l.SKU, revisions[l.ListingID], l.Generation, l.Fingerprint})
			if !verified[l.ListingID] {
				l.Issues = append(l.Issues, "LISTING_IDENTITY_UNVERIFIED")
			}
			if l.SnapshotID != "" {
				if e = tx.QueryRow(ctx, `SELECT listing_status FROM onboarding_variant_snapshots WHERE id=$1::uuid`, l.SnapshotID).Scan(&l.ListingStatus); e != nil {
					return out, e
				}
			}
		}
	}
	return out, tx.Commit(ctx)
}
func (s *DiscoveryService) Checkpoints(ctx context.Context, actor, session string, q DiscoveryQuery) (CheckpointDirectory, error) {
	out := CheckpointDirectory{Items: []SessionCheckpoint{}}
	if q.Kind != "backfill" && q.Kind != "preview" && q.Kind != "execution" {
		return out, ErrSessionInvalid
	}
	tx, se, now, e := s.read(ctx, actor, session, q, q.Kind != "backfill")
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	if q.AsOf.IsZero() {
		q.AsOf = now
	}
	out.SessionID = session
	out.SessionRevision = se.Revision
	out.AsOf = q.AsOf
	var scopeChanged bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_scopes sc JOIN channels c ON c.id=sc.channel_id WHERE sc.session_id=$1::uuid AND (sc.released_at IS NOT NULL OR sc.connection_generation<>onboarding_current_generation(c.id) OR c.status<>'connected' OR c.shop_id<>$2::uuid))`, session, q.ShopID).Scan(&scopeChanged); e != nil {
		return out, e
	}
	base := `SELECT id::text,status,revision::text,session_revision::text,created_at,COALESCE((SELECT max(recorded_at) FROM onboarding_history_pages p WHERE p.job_id=j.id),created_at),NULL::timestamptz,page_count FROM onboarding_history_jobs j WHERE session_id=$1::uuid`
	suffix := "/orders/backfills/"
	if q.Kind == "preview" {
		base = `SELECT id::text,'RECORDED','1',preview->>'session_revision',created_at,created_at,expires_at,0 FROM onboarding_cutover_previews WHERE session_id=$1::uuid AND actor_id=$5::uuid`
		suffix = "/cutover/previews/"
	}
	if q.Kind == "execution" {
		base = `SELECT id::text,status,revision::text,data->'preview_input'->>'expected_revision',created_at,updated_at,NULL::timestamptz,0 FROM onboarding_cutover_executions WHERE session_id=$1::uuid AND actor_id=$5::uuid`
		suffix = "/cutover/executions/"
	}
	args := []any{session, q.After, q.AsOf, q.Limit + 1}
	if q.Kind != "backfill" {
		args = append(args, actor)
	}
	rows, e := tx.Query(ctx, base+` AND ($2='' OR id>NULLIF($2,'')::uuid) AND created_at<=$3 ORDER BY id LIMIT $4`, args...)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		c := SessionCheckpoint{SessionID: session, Kind: q.Kind, RequiresDetailRead: true}
		if e = rows.Scan(&c.ID, &c.Status, &c.Revision, &c.SourceSessionRevision, &c.CreatedAt, &c.UpdatedAt, &c.ExpiresAt, &c.PageCount); e != nil {
			return out, e
		}
		c.Stale = scopeChanged || c.SourceSessionRevision != se.Revision || se.Status == "CANCELLED" || !now.Before(se.ExpiresAt) || c.ExpiresAt != nil && !now.Before(*c.ExpiresAt)
		c.DetailURL = fmt.Sprintf("/api/v1/onboarding/sessions/%s%s%s?shop_id=%s", session, suffix, c.ID, q.ShopID)
		out.Items = append(out.Items, c)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	rows.Close()
	if len(out.Items) > q.Limit {
		out.Items = out.Items[:q.Limit]
		out.NextAfter = out.Items[len(out.Items)-1].ID
	}
	return out, tx.Commit(ctx)
}

type DiscoveryHandler struct{ Service SessionDiscovery }

func (h DiscoveryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	if h.Service == nil {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	q := DiscoveryQuery{ShopID: r.URL.Query().Get("shop_id"), After: r.URL.Query().Get("after"), Kind: r.URL.Query().Get("kind"), DirectoryRevision: r.URL.Query().Get("directory_revision"), Limit: 25}
	var e error
	if value := r.URL.Query().Get("limit"); value != "" {
		q.Limit, e = strconv.Atoi(value)
		if e != nil {
			sessionHTTPError(w, ErrSessionInvalid)
			return
		}
	}
	if value := r.URL.Query().Get("as_of"); value != "" {
		q.AsOf, e = time.Parse(time.RFC3339Nano, value)
		if e != nil {
			sessionHTTPError(w, ErrSessionInvalid)
			return
		}
	}
	if (chi.URLParam(r, "directory") == "inventory" || q.Kind != "backfill") && p.Role != auth.RoleAdmin {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var out any
	if chi.URLParam(r, "directory") == "inventory" {
		out, e = h.Service.Inventory(ctx, p.ID, chi.URLParam(r, "sessionID"), q)
	} else {
		out, e = h.Service.Checkpoints(ctx, p.ID, chi.URLParam(r, "sessionID"), q)
	}
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, out)
}
