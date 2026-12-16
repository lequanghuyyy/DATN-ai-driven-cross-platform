package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CutoverService struct{ pool *pgxpool.Pool }

func NewCutoverService(p *pgxpool.Pool) *CutoverService { return &CutoverService{p} }

func validateCutover(in CutoverInput) (CutoverInput, error) {
	if !sessionUUID.MatchString(in.ShopID) || in.ExpectedRevision == "" || len(in.Counts) == 0 || len(in.Counts) > 100 || len(in.Targets) > 1000 {
		return in, ErrSessionInvalid
	}
	if _, e := revisionNumber(in.ExpectedRevision); e != nil {
		return in, ErrSessionInvalid
	}
	ids := map[string]bool{}
	for _, c := range in.Counts {
		if !sessionUUID.MatchString(c.VariantID) || ids[c.VariantID] || c.PhysicalCount != nil && (*c.PhysicalCount < 0 || *c.PhysicalCount > 2000000000) || c.UnavailableNonOrder < 0 || c.UnavailableNonOrder > 2000000000 || len(c.CountBasis) > 64 {
			return in, ErrSessionInvalid
		}
		ids[c.VariantID] = true
	}
	ids = map[string]bool{}
	for _, t := range in.Targets {
		if !sessionUUID.MatchString(t.ListingID) || ids[t.ListingID] || t.Quantity < 0 || t.Quantity > 2000000000 {
			return in, ErrSessionInvalid
		}
		ids[t.ListingID] = true
	}
	sort.Slice(in.Counts, func(i, j int) bool { return in.Counts[i].VariantID < in.Counts[j].VariantID })
	sort.Slice(in.Targets, func(i, j int) bool { return in.Targets[i].ListingID < in.Targets[j].ListingID })
	return in, nil
}
func (s *CutoverService) cutoverSession(ctx context.Context, tx pgx.Tx, actor, session, shop string) (Session, time.Time, error) {
	var now time.Time
	if e := authorizeSession(ctx, tx, actor, shop, true); e != nil {
		return Session{}, now, e
	}
	var status, revision, mode string
	var expiry time.Time
	e := tx.QueryRow(ctx, `SELECT status,revision::text,expires_at,clock_timestamp(),scan_mode FROM onboarding_sessions WHERE id=$1::uuid AND shop_id=$2::uuid FOR SHARE`, session, shop).Scan(&status, &revision, &expiry, &now, &mode)
	if errors.Is(e, pgx.ErrNoRows) {
		return Session{}, now, ErrSessionNotFound
	}
	if e != nil {
		return Session{}, now, e
	}
	if status == "CANCELLED" || !expiry.After(now) {
		return Session{}, now, ErrSessionExpired
	}
	if mode == "CATALOG_ONLY" {
		return Session{}, now, ErrOrderWorkflowRequired
	}
	return Session{ID: session, ShopID: shop, Status: status, Revision: revision, ExpiresAt: expiry}, now, nil
}

// A repeatable-read transaction may wait behind the same key using an older
// snapshot. Retry that race in a fresh transaction, never overwrite a plan.
func (s *CutoverService) CutoverPreview(ctx context.Context, actor, session, key string, input CutoverInput) (CutoverPreview, error) {
	for attempt := 0; attempt < 3; attempt++ {
		out, e := s.cutoverPreviewAttempt(ctx, actor, session, key, input)
		var pgerr *pgconn.PgError
		if errors.As(e, &pgerr) && (pgerr.Code == "40001" || pgerr.Code == "23505") {
			continue
		}
		return out, e
	}
	return CutoverPreview{}, ErrSessionBusy
}
func (s *CutoverService) cutoverPreviewAttempt(ctx context.Context, actor, session, key string, input CutoverInput) (CutoverPreview, error) {
	out := CutoverPreview{}
	if s == nil || s.pool == nil {
		return out, ErrSessionUnavailable
	}
	if !sessionUUID.MatchString(actor) || !sessionUUID.MatchString(session) || !sessionKey.MatchString(key) {
		return out, ErrSessionInvalid
	}
	in, e := validateCutover(input)
	if e != nil {
		return out, e
	}
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	se, now, e := s.cutoverSession(ctx, tx, actor, session, in.ShopID)
	if e != nil {
		return out, e
	}
	if se.Revision != in.ExpectedRevision {
		return out, ErrSessionStale
	}
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "cutover:"+session+":"+actor+":"+key); e != nil {
		return out, e
	}
	var body []byte
	var requestHash string
	e = tx.QueryRow(ctx, `SELECT request_digest,preview FROM onboarding_cutover_previews WHERE session_id=$1::uuid AND actor_id=$2::uuid AND idempotency_key=$3`, session, actor, key).Scan(&requestHash, &body)
	if e == nil {
		if requestHash != sessionHash(in) {
			return out, ErrSessionConflict
		}
		if e = json.Unmarshal(body, &out); e != nil {
			return out, e
		}
		out.Repeated = true
		out, e = s.refreshCutover(ctx, tx, in, out, se, now)
		if e != nil {
			return out, e
		}
		return out, tx.Commit(ctx)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	loaded, e := loadCutover(ctx, tx, session, in, now)
	if e != nil {
		return out, e
	}
	out = CutoverPreview{ID: newSessionID(), Version: "cutover-preview/1", ShopID: in.ShopID, SessionID: session, ActorID: actor, SessionRevision: se.Revision, ProofDigest: loaded.Proof, CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute), Rows: loaded.Rows, Coverage: []CutoverCoverage{}, Issues: []string{}, PreviewOnly: true, CanActivate: false, Reviewable: true}
	for _, src := range loaded.Sources {
		coverage := src.Coverage
		if coverage.ChannelID == "" {
			coverage = CutoverCoverage{ChannelID: src.ChannelID, ScopeID: src.ScopeID, RunID: src.RunID, AccountKey: src.AccountKey, Environment: src.Environment, Reason: src.Issue}
		}
		out.Coverage = append(out.Coverage, coverage)
	}
	if se.ExpiresAt.Before(out.ExpiresAt) {
		out.ExpiresAt = se.ExpiresAt
	}
	for _, r := range out.Rows {
		out.Reviewable = out.Reviewable && r.Reviewable
	}
	out.Digest = sessionHash([]any{in, out})
	b, e := json.Marshal(out)
	if e != nil {
		return out, e
	}
	data, e := json.Marshal(in)
	if e != nil {
		return out, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_cutover_previews(id,session_id,shop_id,actor_id,idempotency_key,request_digest,proof_digest,digest,input,preview,created_at,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,$12)`, out.ID, session, in.ShopID, actor, key, sessionHash(in), out.ProofDigest, out.Digest, data, b, out.CreatedAt, out.ExpiresAt)
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
func (s *CutoverService) refreshCutover(ctx context.Context, tx pgx.Tx, in CutoverInput, out CutoverPreview, se Session, now time.Time) (CutoverPreview, error) {
	if !now.Before(out.ExpiresAt) || se.Revision != out.SessionRevision {
		out.Stale = true
	} else {
		state, e := loadCutover(ctx, tx, out.SessionID, in, now)
		if errors.Is(e, ErrSessionForbidden) || errors.Is(e, ErrSessionNotFound) {
			out.Stale = true
		} else if e != nil {
			return out, e
		} else {
			out.Stale = state.Proof != out.ProofDigest
		}
	}
	if out.Stale {
		out.Reviewable = false
		out.CanActivate = false
		out.Issues = append(out.Issues, "PREVIEW_STALE_REBUILD_REQUIRED")
		for i := range out.Rows {
			out.Rows[i].Reviewable = false
		}
	}
	return out, nil
}
func (s *CutoverService) CutoverRead(ctx context.Context, actor, session, id, shop string) (CutoverPreview, error) {
	var out CutoverPreview
	if s == nil || s.pool == nil {
		return out, ErrSessionUnavailable
	}
	if !sessionUUID.MatchString(id) || !sessionUUID.MatchString(session) {
		return out, ErrSessionInvalid
	}
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	se, now, e := s.cutoverSession(ctx, tx, actor, session, shop)
	if e != nil {
		return out, e
	}
	var body, input []byte
	e = tx.QueryRow(ctx, `SELECT preview,input FROM onboarding_cutover_previews WHERE id=$1::uuid AND session_id=$2::uuid AND shop_id=$3::uuid AND actor_id=$4::uuid`, id, session, shop, actor).Scan(&body, &input)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionNotFound
	}
	if e != nil {
		return out, e
	}
	if e = json.Unmarshal(body, &out); e != nil {
		return out, e
	}
	var in CutoverInput
	if e = json.Unmarshal(input, &in); e != nil {
		return out, e
	}
	out, e = s.refreshCutover(ctx, tx, in, out, se, now)
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
