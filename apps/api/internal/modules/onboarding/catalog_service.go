package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/safeimage"
)

type CatalogService struct {
	*ReviewService
	Images     *safeimage.Fetcher
	Controller *CheckoutController
	readers    map[string]NativeReader
}

func NewCatalogService(pool *pgxpool.Pool, readers map[string]NativeReader) *CatalogService {
	copy := map[string]NativeReader{}
	for k, v := range readers {
		copy[k] = v
	}
	return &CatalogService{ReviewService: NewReviewService(pool, nil), readers: copy}
}

type catalogRead struct {
	Scope      ReadScope
	Snapshot   VariantSnapshot
	DecisionID string
}

func catalogReads(ctx context.Context, tx pgx.Tx, session, shop string, epoch reviewEpoch, plan catalogEvidence) ([]catalogRead, error) {
	out := []catalogRead{}
	seen := map[string]bool{}
	for i, p := range plan.Proof {
		for _, c := range p.Choices {
			for _, n := range c.Nodes {
				if n.Kind != "snapshot" || seen[n.ID] {
					continue
				}
				seen[n.ID] = true
				if len(out) >= 64 {
					return nil, ErrSessionInvalid
				}
				s := ReadScope{CatalogOnly: true, ShopID: shop, SessionID: session, ScopeID: n.ScopeID, ChannelID: n.ChannelID, Platform: n.Platform, Generation: n.Generation, SessionRevision: epoch.session}
				var raw []byte
				// Authenticate the same overlap scope as the scan worker; this
				// neither changes source coverage nor begins a capture cycle.
				if e := tx.QueryRow(ctx, `SELECT sc.environment,sc.identity_hash,COALESCE(s.orders_from-interval '5 minutes','0001-01-01'::timestamptz),COALESCE(s.orders_to,'0001-01-01'::timestamptz),v.normalized FROM onboarding_scopes sc JOIN onboarding_sessions s ON s.id=sc.session_id JOIN onboarding_variant_snapshots v ON v.id=$2::uuid WHERE sc.id=$1::uuid`, n.ScopeID, n.ID).Scan(&s.Environment, &s.IdentityHash, &s.From, &s.To, &raw); e != nil {
					return nil, e
				}
				connection, e := captureConnection(ctx, tx, shop, n.ChannelID)
				if e != nil {
					return nil, e
				}
				s.AccountKey, e = stableOrderKey(ctx, tx, connection)
				if e != nil {
					return nil, e
				}
				var v VariantSnapshot
				if json.Unmarshal(raw, &v) != nil {
					return nil, ErrReviewEvidence
				}
				out = append(out, catalogRead{s, v, plan.Decisions[i].ID})
			}
		}
	}
	return out, nil
}
func catalogSourceDigest(v VariantSnapshot) string {
	// Image download observations are local, and are not returned by native
	// detail readers. Native URLs, stock, prices, source revision and raw evidence
	// remain part of the comparison. No clock tolerance or invented coverage.
	v.Images = nil
	return matcherDigest(v)
}
func (s *CatalogService) refetch(ctx context.Context, reads []catalogRead) error {
	for _, r := range reads {
		reader := s.readers[r.Scope.Platform]
		if reader == nil {
			return &CatalogProblem{"CATALOG_READER_UNAVAILABLE", []string{r.DecisionID}}
		}
		caps, e := reader.Capabilities(ctx, r.Scope)
		if e != nil || caps.Version != "1.0.0" || !caps.Catalog || !caps.VariantDetail {
			return &CatalogProblem{"CATALOG_SOURCE_UNVERIFIED", []string{r.DecisionID}}
		}
		fresh, e := reader.ReadVariant(ctx, r.Scope, r.Snapshot.ProductID, r.Snapshot.VariantID)
		if e != nil {
			return &CatalogProblem{"CATALOG_SOURCE_CHANGED", []string{r.DecisionID}}
		}
		// Detail readers return raw snapshots; staging calls validateVariant before
		// storing them. Use that same validation and canonical representation here
		// (including DB timestamp precision and derived review reasons), without
		// tolerances or dropping native identity, stock, price or revision fields.
		fresh, e = validateVariant(fresh)
		if e != nil {
			return &CatalogProblem{"CATALOG_SOURCE_INVALID", []string{r.DecisionID}}
		}
		expected, e := validateVariant(r.Snapshot)
		if e != nil {
			return &CatalogProblem{"CATALOG_REVIEW_REQUIRED", []string{r.DecisionID}}
		}
		if catalogSourceDigest(fresh) != catalogSourceDigest(expected) {
			return &CatalogProblem{"CATALOG_SOURCE_CHANGED", []string{r.DecisionID}}
		}
	}
	return nil
}
func (s *CatalogService) CatalogPreview(ctx context.Context, actor, session, key string, in CatalogPreviewInput) (CatalogPreview, error) {
	var out CatalogPreview
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e := reviewReplay(ctx, tx, actor, session, key, "catalog_preview", in, &out)
	if e != nil {
		return out, e
	}
	if replay {
		out.Repeated = true
		return out, tx.Commit(ctx)
	}
	if e = checkReviewEpoch(epoch, in.ReviewScopeInput); e != nil {
		return out, e
	}
	plan, e := catalogPlan(ctx, tx, session, in.ShopID, epoch, in.DecisionIDs)
	if e != nil {
		return out, e
	}
	reads, e := catalogReads(ctx, tx, session, in.ShopID, epoch, plan)
	if e != nil {
		return out, e
	}
	rollbackSession(tx)
	if e = s.refetch(ctx, reads); e != nil {
		return out, e
	}
	tx, now, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	// A concurrent retry may already have completed while IO was in flight.
	replay, e = reviewReplay(ctx, tx, actor, session, key, "catalog_preview", in, &out)
	if e != nil {
		return out, e
	}
	if replay {
		out.Repeated = true
		return out, tx.Commit(ctx)
	}
	if now != epoch {
		return out, ErrSessionStale
	}
	fresh, e := catalogPlan(ctx, tx, session, in.ShopID, now, in.DecisionIDs)
	if e != nil {
		return out, e
	}
	if sessionHash(plan) != sessionHash(fresh) {
		return out, &CatalogProblem{"CATALOG_REVIEW_REQUIRED", in.DecisionIDs}
	}
	out = CatalogPreview{ID: newSessionID(), Digest: sessionHash([]any{session, epoch.session, epoch.review, plan}), SessionRevision: in.SessionRevision, ReviewRevision: in.ReviewRevision, DecisionIDs: in.DecisionIDs, Changes: plan.Changes}
	b, _ := json.Marshal(plan)
	if e = tx.QueryRow(ctx, `INSERT INTO onboarding_catalog_previews(id,session_id,actor_id,session_revision,review_revision,digest,evidence,document) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,'{}') RETURNING expires_at`, out.ID, session, actor, epoch.session, epoch.review, out.Digest, b).Scan(&out.ExpiresAt); e != nil {
		return out, e
	}
	doc, _ := json.Marshal(out)
	if _, e = tx.Exec(ctx, `UPDATE onboarding_catalog_previews SET document=$2 WHERE id=$1::uuid`, out.ID, doc); e != nil {
		return out, e
	}
	if e = saveReviewCommand(ctx, tx, actor, session, key, "catalog_preview", in, out); e != nil {
		return out, e
	}
	if e = reviewAudit(ctx, tx, actor, session, in.ReviewRevision, "CATALOG_COMMIT_PREVIEWED", in.DecisionIDs, plan); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}

// readCatalogPreview verifies the actor and original request even on a completed
// receipt. Retrying after success needs no remote IO and never repeats mutations.
func readCatalogPreview(ctx context.Context, tx pgx.Tx, actor, session string, in CatalogCommitInput) (catalogEvidence, *CatalogReceipt, error) {
	var p catalogEvidence
	var b, doc, result []byte
	var owner, digest string
	var sr, rr int64
	var expired bool
	e := tx.QueryRow(ctx, `SELECT actor_id::text,digest,session_revision,review_revision,evidence,document,result,expires_at<=clock_timestamp() FROM onboarding_catalog_previews WHERE id=$1::uuid AND session_id=$2::uuid FOR UPDATE`, in.PreviewID, session).Scan(&owner, &digest, &sr, &rr, &b, &doc, &result, &expired)
	if errors.Is(e, pgx.ErrNoRows) {
		return p, nil, ErrSessionNotFound
	}
	if e != nil {
		return p, nil, e
	}
	var preview CatalogPreview
	if json.Unmarshal(b, &p) != nil || json.Unmarshal(doc, &preview) != nil {
		return p, nil, ErrReviewEvidence
	}
	if owner != actor || digest != in.Digest || strconv.FormatInt(sr, 10) != in.SessionRevision || strconv.FormatInt(rr, 10) != in.ReviewRevision || !equalIDs(preview.DecisionIDs, in.DecisionIDs) {
		return p, nil, ErrSessionStale
	}
	if sessionHash([]any{session, sr, rr, p}) != digest {
		return p, nil, ErrReviewEvidence
	}
	if result != nil {
		var receipt CatalogReceipt
		if json.Unmarshal(result, &receipt) != nil {
			return p, nil, ErrReviewEvidence
		}
		receipt.Repeated = true
		return p, &receipt, nil
	}
	if expired {
		return p, nil, ErrSessionStale
	}
	return p, nil, nil
}
func (s *CatalogService) CatalogCommit(ctx context.Context, actor, session, key string, in CatalogCommitInput) (CatalogReceipt, error) {
	var out CatalogReceipt
	if !in.ConfirmCatalogOnly || !sessionUUID.MatchString(in.PreviewID) || !sessionDigest.MatchString(in.Digest) || !reviewIDs(in.DecisionIDs, 1, 32) {
		return out, ErrSessionInvalid
	}
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e := reviewReplay(ctx, tx, actor, session, key, "catalog_commit", in, &out)
	if e != nil {
		return out, e
	}
	if replay {
		out.Repeated = true
		return out, tx.Commit(ctx)
	}
	plan, receipt, e := readCatalogPreview(ctx, tx, actor, session, in)
	if e != nil {
		return out, e
	}
	if receipt != nil {
		if e = saveReviewCommand(ctx, tx, actor, session, key, "catalog_commit", in, *receipt); e != nil {
			return out, e
		}
		return *receipt, tx.Commit(ctx)
	}
	if e = checkReviewEpoch(epoch, in.ReviewScopeInput); e != nil {
		return out, e
	}
	fresh, e := catalogPlan(ctx, tx, session, in.ShopID, epoch, in.DecisionIDs)
	if e != nil {
		return out, e
	}
	if sessionHash(plan) != sessionHash(fresh) {
		return out, &CatalogProblem{"CATALOG_REVIEW_REQUIRED", in.DecisionIDs}
	}
	reads, e := catalogReads(ctx, tx, session, in.ShopID, epoch, plan)
	if e != nil {
		return out, e
	}
	rollbackSession(tx)
	if e = s.refetch(ctx, reads); e != nil {
		return out, e
	}
	tx, now, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e = reviewReplay(ctx, tx, actor, session, key, "catalog_commit", in, &out)
	if e != nil {
		return out, e
	}
	if replay {
		out.Repeated = true
		return out, tx.Commit(ctx)
	}
	_, receipt, e = readCatalogPreview(ctx, tx, actor, session, in)
	if e != nil {
		return out, e
	}
	if receipt != nil {
		if e = saveReviewCommand(ctx, tx, actor, session, key, "catalog_commit", in, *receipt); e != nil {
			return out, e
		}
		return *receipt, tx.Commit(ctx)
	}
	if now != epoch {
		return out, ErrSessionStale
	}
	// Serialize catalog commits across sessions. Global Core SKU indexes also
	// arbitrate with normal product creation/import, which uses its own service.
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('onboarding-catalog:'||$1,0))`, in.ShopID); e != nil {
		return out, e
	}
	fresh, e = catalogPlan(ctx, tx, session, in.ShopID, now, in.DecisionIDs)
	if e != nil {
		return out, e
	}
	if sessionHash(plan) != sessionHash(fresh) {
		return out, &CatalogProblem{"CATALOG_REVIEW_REQUIRED", in.DecisionIDs}
	}
	out = CatalogReceipt{PreviewID: in.PreviewID, Digest: in.Digest, Changes: append([]CatalogChange{}, plan.Changes...), CatalogOnly: true}
	if e = applyCatalog(ctx, tx, actor, in.PreviewID, &out); e != nil {
		var pg *pgconn.PgError
		if errors.As(e, &pg) && pg.Code == "23505" {
			return out, &CatalogProblem{"CATALOG_CONCURRENT_CONFLICT", in.DecisionIDs}
		}
		return out, e
	}
	out.ReviewRevision, e = bumpReview(ctx, tx, session)
	if e != nil {
		return out, e
	}
	b, _ := json.Marshal(out)
	if _, e = tx.Exec(ctx, `UPDATE onboarding_catalog_previews SET committed_at=clock_timestamp(),result=$2 WHERE id=$1::uuid AND committed_at IS NULL`, in.PreviewID, b); e != nil {
		return out, e
	}
	if e = saveReviewCommand(ctx, tx, actor, session, key, "catalog_commit", in, out); e != nil {
		return out, e
	}
	if e = reviewAudit(ctx, tx, actor, session, out.ReviewRevision, "CATALOG_COMMITTED_NOT_ACTIVATED", in.DecisionIDs, out); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}

func applyCatalog(ctx context.Context, tx pgx.Tx, actor, preview string, out *CatalogReceipt) error {
	families := map[string][]int{}
	order := []string{}
	for i, r := range out.Changes {
		if !r.Blocked && r.Create != nil {
			if _, ok := families[r.FamilyKey]; !ok {
				order = append(order, r.FamilyKey)
			}
			families[r.FamilyKey] = append(families[r.FamilyKey], i)
		}
	}
	for _, family := range order {
		indices := families[family]
		input := *out.Changes[indices[0]].Create
		input.Variants = nil
		for _, i := range indices {
			input.Variants = append(input.Variants, out.Changes[i].Create.Variants...)
		}
		pid, ids, e := products.CreateCatalogTx(ctx, tx, input, "onboarding:"+preview+":"+strconv.Itoa(indices[0]))
		if e != nil {
			return e
		}
		for j, i := range indices {
			out.Changes[i].ProductID = pid
			out.Changes[i].VariantID = ids[j]
		}
	}
	for i := range out.Changes {
		r := &out.Changes[i]
		if !r.Blocked && r.Create != nil {
			var raw json.RawMessage
			if e := tx.QueryRow(ctx, `SELECT jsonb_build_object('product',to_jsonb(p),'variant',to_jsonb(v)) FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.id=$1::uuid`, r.VariantID).Scan(&raw); e != nil {
				return e
			}
			r.CoreFingerprint = sessionHash(raw)
		}
	}
	for i := range out.Changes {
		r := &out.Changes[i]
		if r.Blocked {
			continue
		}
		for j := range r.Links {
			l := &r.Links[j]
			newMapping := l.ListingID == ""
			if l.ListingID == "" {
				// Membership remains excluded; no pushed/reported/target quantities.
				e := tx.QueryRow(ctx, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state,quantity_basis,external_verified_at) VALUES($1::uuid,$2::uuid,$3,$4,$5,false,'excluded','ats',clock_timestamp()) RETURNING id::text`, l.ChannelID, r.VariantID, l.SKU, l.ProductID, l.VariantID).Scan(&l.ListingID)
				if e != nil {
					return e
				}
				if e = catalogNativeColumns(ctx, tx, *l); e != nil {
					return e
				}
			}
			// Only new inactive mappings receive a nonoperational identity grant.
			// Do not change permissions or membership of an existing live listing.
			if !l.Active {
				var controlled bool
				if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_channel_controls WHERE channel_id=$1::uuid)`, l.ChannelID).Scan(&controlled); e != nil {
					return e
				}
				if !controlled {
					return ErrReviewEvidence
				}
				if _, e := tx.Exec(ctx, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state,identity_approved_at) VALUES($1::uuid,$2::uuid,$3::bigint,'IDENTITY_APPROVED',clock_timestamp()) ON CONFLICT(channel_id,variant_id) DO NOTHING`, l.ChannelID, r.VariantID, l.Generation); e != nil {
					return e
				}
				if newMapping {
					var state string
					if e := tx.QueryRow(ctx, `SELECT state FROM onboarding_write_permissions WHERE channel_id=$1::uuid AND variant_id=$2::uuid FOR UPDATE`, l.ChannelID, r.VariantID).Scan(&state); e != nil {
						return e
					}
					if state == "ACTIVE" {
						return &CatalogProblem{"CATALOG_CONCURRENT_CONFLICT", []string{r.DecisionID}}
					}
				}
			}
			var old json.RawMessage
			e := tx.QueryRow(ctx, `SELECT to_jsonb(i) FROM onboarding_catalog_identities i WHERE channel_id=$1::uuid AND account_identity=$2 AND external_product_id=$3 AND external_variant_id=$4`, l.ChannelID, l.AccountIdentity, l.ProductID, l.VariantID).Scan(&old)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO onboarding_catalog_identities(channel_id,account_identity,external_product_id,external_variant_id,external_sku,connection_generation,listing_id,variant_id,snapshot_id,fingerprint,preview_id) VALUES($1::uuid,$2,$3,$4,$5,$6::bigint,$7::uuid,$8::uuid,$9::uuid,$10,$11::uuid) ON CONFLICT(channel_id,account_identity,external_product_id,external_variant_id) DO UPDATE SET connection_generation=EXCLUDED.connection_generation,snapshot_id=EXCLUDED.snapshot_id,fingerprint=EXCLUDED.fingerprint,preview_id=EXCLUDED.preview_id WHERE onboarding_catalog_identities.variant_id=EXCLUDED.variant_id AND onboarding_catalog_identities.listing_id=EXCLUDED.listing_id AND onboarding_catalog_identities.external_sku=EXCLUDED.external_sku`, l.ChannelID, l.AccountIdentity, l.ProductID, l.VariantID, l.SKU, l.Generation, l.ListingID, r.VariantID, l.SnapshotID, l.Fingerprint, preview); e != nil {
				return e
			}
			b, _ := json.Marshal(map[string]any{"link": l, "product_id": r.ProductID, "variant_id": r.VariantID})
			if _, e = tx.Exec(ctx, `INSERT INTO onboarding_catalog_identity_history(preview_id,actor_id,decision_id,choice_index,old_identity,new_identity) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6)`, preview, actor, r.DecisionID, r.ChoiceIndex, old, b); e != nil {
				return e
			}
		}
		b, _ := json.Marshal(r)
		if _, e := tx.Exec(ctx, `INSERT INTO onboarding_catalog_choices(decision_id,choice_index,preview_id,result) VALUES($1::uuid,$2,$3::uuid,$4)`, r.DecisionID, r.ChoiceIndex, preview, b); e != nil {
			return e
		}
	}
	return nil
}

// The HTTP deadline bounds all refetches as well as lock/transaction work.
const catalogDeadline = 30 * time.Second

func (s *CatalogService) CatalogBatches(ctx context.Context, actor, shop, session, after string, limit int) (CatalogBatchPage, error) {
	out := CatalogBatchPage{Items: []CatalogBatch{}}
	if limit < 1 || limit > 100 || after != "" && !sessionUUID.MatchString(after) {
		return out, ErrSessionInvalid
	}
	tx, epoch, e := s.tx(ctx, actor, session, shop, false)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	out.SessionRevision = strconv.FormatInt(epoch.session, 10)
	out.ReviewRevision = strconv.FormatInt(epoch.review, 10)
	rows, e := tx.Query(ctx, `SELECT result,committed_at FROM onboarding_catalog_previews WHERE session_id=$1::uuid AND result IS NOT NULL AND ($2='' OR id>NULLIF($2,'')::uuid) ORDER BY id LIMIT $3`, session, after, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		var item CatalogBatch
		if e = rows.Scan(&b, &item.CommittedAt); e != nil {
			return out, e
		}
		if json.Unmarshal(b, &item.Receipt) != nil {
			return out, ErrReviewEvidence
		}
		if len(out.Items) == limit {
			out.NextAfter = out.Items[len(out.Items)-1].Receipt.PreviewID
			break
		}
		out.Items = append(out.Items, item)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	rows.Close()
	return out, tx.Commit(ctx)
}
