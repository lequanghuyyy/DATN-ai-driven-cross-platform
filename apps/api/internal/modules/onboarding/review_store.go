package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ReviewService struct {
	pool    *pgxpool.Pool
	matcher Matcher
}

func NewReviewService(pool *pgxpool.Pool, matcher Matcher) *ReviewService {
	return &ReviewService{pool, matcher}
}

type reviewEpoch struct{ session, review int64 }

func (s *ReviewService) tx(ctx context.Context, actor, session, shop string, write bool) (pgx.Tx, reviewEpoch, error) {
	var epoch reviewEpoch
	if s == nil || s.pool == nil {
		return nil, epoch, ErrSessionUnavailable
	}
	if !sessionUUID.MatchString(session) {
		return nil, epoch, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, epoch, e
	}
	fail := func(e error) (pgx.Tx, reviewEpoch, error) { rollbackSession(tx); return nil, epoch, e }
	if e = authorizeSession(ctx, tx, actor, shop, write); e != nil {
		return fail(e)
	}
	var status string
	var expired bool
	e = tx.QueryRow(ctx, `SELECT revision,status,expires_at<=clock_timestamp() FROM onboarding_sessions WHERE id=$1::uuid AND shop_id=$2::uuid FOR UPDATE`, session, shop).Scan(&epoch.session, &status, &expired)
	if errors.Is(e, pgx.ErrNoRows) {
		return fail(ErrSessionNotFound)
	}
	if e != nil {
		return fail(e)
	}
	if expired {
		return fail(ErrSessionExpired)
	}
	if status == "CANCELLED" {
		return fail(ErrSessionStale)
	}
	if write {
		if _, e = tx.Exec(ctx, `INSERT INTO onboarding_reviews(session_id) VALUES($1::uuid) ON CONFLICT DO NOTHING`, session); e != nil {
			return fail(e)
		}
	}
	e = tx.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM onboarding_reviews WHERE session_id=$1::uuid),1)`, session).Scan(&epoch.review)
	if e != nil {
		return fail(e)
	}
	return tx, epoch, nil
}
func checkReviewEpoch(e reviewEpoch, in ReviewScopeInput) error {
	a, x := revisionNumber(in.SessionRevision)
	b, y := revisionNumber(in.ReviewRevision)
	if x != nil || y != nil {
		return ErrSessionInvalid
	}
	if a != e.session || b != e.review {
		return ErrSessionStale
	}
	return nil
}
func bumpReview(ctx context.Context, tx pgx.Tx, session string) (string, error) {
	var v int64
	e := tx.QueryRow(ctx, `UPDATE onboarding_reviews SET revision=revision+1 WHERE session_id=$1::uuid RETURNING revision`, session).Scan(&v)
	return strconv.FormatInt(v, 10), e
}
func reviewReplay(ctx context.Context, tx pgx.Tx, actor, session, key, command string, input, out any) (bool, error) {
	if !sessionKey.MatchString(key) {
		return false, ErrSessionInvalid
	}
	var fp string
	var b []byte
	e := tx.QueryRow(ctx, `SELECT fingerprint,result FROM onboarding_review_commands WHERE session_id=$1::uuid AND actor_id=$2::uuid AND command=$3 AND idempotency_key=$4`, session, actor, command, key).Scan(&fp, &b)
	if errors.Is(e, pgx.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if fp != sessionHash(input) {
		return false, ErrSessionConflict
	}
	if json.Unmarshal(b, out) != nil {
		return false, ErrSessionUnavailable
	}
	return true, nil
}
func saveReviewCommand(ctx context.Context, tx pgx.Tx, actor, session, key, command string, input, out any) error {
	b, e := json.Marshal(out)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_review_commands(session_id,actor_id,command,idempotency_key,fingerprint,result) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6)`, session, actor, command, key, sessionHash(input), b)
	return e
}
func reviewAudit(ctx context.Context, tx pgx.Tx, actor, session, rev, action string, ids []string, evidence any) error {
	a, _ := json.Marshal(ids)
	b, e := json.Marshal(evidence)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_review_audit(session_id,actor_id,revision,action,decision_ids,evidence) VALUES($1::uuid,$2::uuid,$3::bigint,$4,$5,$6)`, session, actor, rev, action, a, b)
	return e
}
func reviewIDs(ids []string, min, max int) bool {
	if len(ids) < min || len(ids) > max {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !sessionUUID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func loadReviewNode(ctx context.Context, tx pgx.Tx, session, shop string, epoch int64, target ReviewTarget) (reviewNode, error) {
	n := reviewNode{ID: target.ID, Kind: target.Kind}
	if !sessionUUID.MatchString(target.ID) {
		return n, ErrSessionInvalid
	}
	if target.Kind == "core" {
		var raw []byte
		var color, size, brand, barcode string
		var metadata map[string]json.RawMessage
		var meta []byte
		e := tx.QueryRow(ctx, `SELECT p.id::text,v.sku,p.name,v.color,v.size,p.brand,COALESCE(v.barcode,''),p.catalog_metadata,
 jsonb_build_object('product',to_jsonb(p),'variant',to_jsonb(v)),EXISTS(SELECT 1 FROM order_items oi WHERE oi.variant_id=v.id)
 FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.id=$1::uuid AND v.is_active AND (p.is_active OR EXISTS(SELECT 1 FROM onboarding_catalog_identities ci WHERE ci.variant_id=v.id)) AND p.status<>'archived' FOR SHARE OF p,v`, target.ID).Scan(&n.ProductID, &n.SKU, &n.Title, &color, &size, &brand, &barcode, &meta, &raw, &n.HasHistory)
		if errors.Is(e, pgx.ErrNoRows) {
			return n, ErrSessionNotFound
		}
		if e != nil {
			return n, e
		}
		n.Fingerprint = sessionHash(json.RawMessage(raw))
		n.Platform = "core"
		n.ChannelID = "core"
		n.Generation = 1
		n.EntityKind = "listing"
		n.VariantID = n.ID
		n.Rule = Snapshot{ConnectionID: n.ChannelID, ListingID: n.wireID(), Channel: "core", ListingKind: "single", ExternalSKU: n.SKU, Title: n.Title, Attributes: []Attribute{{Name: "Color", Raw: color, Source: "catalog", Verified: true}, {Name: "Size", Raw: size, Source: "catalog", Verified: true, SizeState: "verified"}, {Name: "Pack", Raw: "1", Source: "catalog", Verified: true}, {Name: "Brand", Raw: brand, Source: "catalog", Verified: true}, {Name: "GTIN", Raw: barcode, Source: "catalog", Verified: true}}}
		if json.Unmarshal(meta, &metadata) == nil {
			var model string
			json.Unmarshal(metadata["model"], &model)
			if model != "" {
				n.Rule.Attributes = append(n.Rule.Attributes, Attribute{Name: "Model", Raw: model, Source: "catalog", Verified: true})
			}
			var attributes map[string]string
			if json.Unmarshal(metadata["attributes"], &attributes) == nil {
				keys := make([]string, 0, len(attributes))
				for key := range attributes {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					if attributeAliases[normalizedText(key)] == "model" {
						n.Rule.Attributes = append(n.Rule.Attributes, Attribute{Name: "Model", Raw: attributes[key], Source: "catalog", Verified: true})
					}
				}
			}
		}
		return n, nil
	}
	if target.Kind != "snapshot" {
		return n, ErrSessionInvalid
	}
	var b []byte
	var generation int64
	var identityHash string
	var revision int64
	var complete bool
	e := tx.QueryRow(ctx, `SELECT v.normalized,v.fingerprint,os.id::text,os.channel_id::text,os.platform,os.shop_identity,os.connection_generation,os.identity_hash,r.session_revision,r.catalog_complete
 FROM onboarding_variant_snapshots v JOIN onboarding_source_runs r ON r.id=v.run_id JOIN onboarding_scopes os ON os.id=r.scope_id
 WHERE v.id=$1::uuid AND os.session_id=$2::uuid AND os.shop_id=$3::uuid AND os.released_at IS NULL AND os.current_source_run_id=r.id
 FOR SHARE OF v,r,os`, target.ID, session, shop).Scan(&b, &n.Fingerprint, &n.ScopeID, &n.ChannelID, &n.Platform, &n.AccountIdentity, &generation, &identityHash, &revision, &complete)
	if errors.Is(e, pgx.ErrNoRows) {
		return n, ErrSessionNotFound
	}
	if e != nil {
		return n, e
	}
	if revision != epoch || !complete {
		return n, ErrReviewEvidence
	}
	connection, e := captureConnection(ctx, tx, shop, n.ChannelID)
	if e != nil {
		return n, e
	}
	if connection.Generation != generation || connection.Hash != identityHash || connection.Identity != n.AccountIdentity {
		return n, ErrConnectionChanged
	}
	n.Generation = generation
	var v VariantSnapshot
	if json.Unmarshal(b, &v) != nil || !sessionDigest.MatchString(n.Fingerprint) {
		return n, ErrReviewEvidence
	}
	n = snapshotNode(n, v)
	// A previous live mapping is evidence only when its exact native tuple still agrees.
	var coreIDs []string
	rows, e := tx.Query(ctx, `SELECT l.variant_id::text FROM channel_listings l WHERE l.channel_id=$1::uuid AND l.external_product_id=$2 AND l.external_variant_id=$3 AND l.external_sku=$4 AND (l.listed OR EXISTS(SELECT 1 FROM onboarding_catalog_identities ci WHERE ci.listing_id=l.id AND ci.account_identity=$5 AND ci.connection_generation=$6)) AND l.external_verified_at IS NOT NULL`, n.ChannelID, n.ProductID, n.VariantID, n.SKU, n.AccountIdentity, n.Generation)
	if e != nil {
		return n, e
	}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return n, e
		}
		coreIDs = append(coreIDs, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return n, e
	}
	if len(coreIDs) > 1 {
		return n, ErrReviewEvidence
	}
	if len(coreIDs) == 1 {
		n.ExistingCoreID = coreIDs[0]
	}
	return n, nil
}
func reloadNodes(ctx context.Context, tx pgx.Tx, session, shop string, rev int64, nodes []reviewNode) error {
	for _, old := range nodes {
		now, e := loadReviewNode(ctx, tx, session, shop, rev, ReviewTarget{Kind: old.Kind, ID: old.ID})
		if e != nil {
			return e
		}
		if sessionHash(now) != sessionHash(old) {
			return ErrReviewEvidence
		}
	}
	return nil
}
func equalIDs(a, b []string) bool {
	x := append([]string{}, a...)
	y := append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	return strings.Join(x, ",") == strings.Join(y, ",")
}

func snapshotNode(n reviewNode, v VariantSnapshot) reviewNode {
	n.ContentDigest = matcherDigest(v)
	n.ProductID = v.ProductID
	n.VariantID = v.VariantID
	n.SKU = v.SKU
	n.Title = v.Title
	n.EntityKind = "listing"
	var m map[string]string
	json.Unmarshal(v.RawAllowed["source_metadata"], &m)
	if m["identity_kind"] == "request" {
		n.EntityKind = "draft_request"
	}
	n.Rule = Snapshot{ConnectionID: n.ChannelID, ListingID: n.wireID(), Channel: n.Platform, ListingKind: "unknown", ExternalSKU: v.SKU, ExternalProductID: v.ProductID, ExternalVariantID: v.VariantID, Title: v.Title, Attributes: []Attribute{}}
	keys := make([]string, 0, len(v.Attributes))
	for k := range v.Attributes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		n.Rule.Attributes = append(n.Rule.Attributes, Attribute{Name: k, Raw: v.Attributes[k], Source: "option", Verified: true, SizeState: "verified"})
	}
	for _, key := range []string{"brand", "model", "barcode"} {
		if m[key] != "" {
			name := key
			if key == "barcode" {
				name = "gtin"
			}
			n.Rule.Attributes = append(n.Rule.Attributes, Attribute{Name: name, Raw: m[key], Source: "catalog", Verified: true})
		}
	}
	// Woo's native GTIN lives in its catalog metadata, independently of options
	// and legacy barcode evidence. Append it so normalization retains conflicts.
	if n.Platform == "woocommerce" && m["source_platform"] == "woocommerce" && m["global_unique_id"] != "" {
		n.Rule.Attributes = append(n.Rule.Attributes, Attribute{Name: "gtin", Raw: m["global_unique_id"], Source: "catalog", Verified: true})
	}
	return n
}
