package onboarding

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

func blockSession(ctx context.Context, tx pgx.Tx, l Lease, code string) error {
	_, e := tx.Exec(ctx, `UPDATE onboarding_sessions SET status='BLOCKED',safe_error_code=$2,updated_at=clock_timestamp() WHERE id=$1::uuid`, l.SessionID, code)
	if e == nil {
		_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status='BLOCKED',lease_owner=NULL,lease_token=NULL,lease_until=NULL,
 safe_error_code=CASE WHEN scope_id=$2::uuid THEN $3 ELSE 'SESSION_BLOCKED' END,updated_at=clock_timestamp()
 WHERE session_id=$1::uuid AND status NOT IN ('DONE','CANCELLED')`, l.SessionID, l.ScopeID, code)
	}
	if e == nil {
		e = sessionAudit(ctx, tx, l.SessionID, l.ScopeID, "", "BLOCKED", l.Revision, code)
	}
	return e
}
func (s *SessionService) Claim(ctx context.Context, owner string) (Lease, error) {
	var empty Lease
	if s == nil || s.pool == nil {
		return empty, ErrSessionUnavailable
	}
	if !sessionUUID.MatchString(owner) {
		return empty, ErrSessionInvalid
	}
	candidates, e := dbgen.New(s.pool).ListOnboardingDueJobIDs(ctx)
	if e != nil {
		return empty, e
	}
	for _, candidate := range candidates {
		lease, err := s.claimOne(ctx, owner, candidate.ID, candidate.SessionID)
		if errors.Is(err, ErrNoJob) {
			continue
		}
		return lease, err
	}
	return empty, ErrNoJob
}
func (s *SessionService) claimOne(ctx context.Context, owner, job, session string) (Lease, error) {
	l := Lease{JobID: job, SessionID: session, Owner: owner}
	tx, e := s.begin(ctx)
	if e != nil {
		return l, e
	}
	defer rollbackSession(tx)
	e = tx.QueryRow(ctx, `SELECT shop_id::text,run_actor_id::text FROM onboarding_sessions WHERE id=$1::uuid`, session).Scan(&l.ShopID, &l.ActorID)
	if errors.Is(e, pgx.ErrNoRows) {
		return l, ErrNoJob
	}
	if e != nil {
		return l, e
	}
	permission := authorizeSession(ctx, tx, l.ActorID, l.ShopID, true)
	permissionActor := l.ActorID
	if permission != nil && !errors.Is(permission, ErrSessionForbidden) && !errors.Is(permission, ErrSingleShop) {
		return l, permission
	}
	var status string
	var expired bool
	e = tx.QueryRow(ctx, `SELECT run_actor_id::text,revision,status,expires_at<=clock_timestamp(),COALESCE(orders_from,'0001-01-01'::timestamptz),COALESCE(orders_to,'0001-01-01'::timestamptz),scan_mode FROM onboarding_sessions WHERE id=$1::uuid FOR UPDATE`, session).
		Scan(&l.ActorID, &l.Revision, &status, &expired, &l.OrdersFrom, &l.OrdersTo, &l.ScanMode)
	if e != nil {
		return l, e
	}
	if permissionActor != l.ActorID {
		return l, ErrNoJob
	}
	if status != "CREATED" && status != "SCANNING" {
		return l, ErrNoJob
	}
	var oldStatus string
	var leaseExpired bool
	e = tx.QueryRow(ctx, `SELECT j.scope_id::text,c.channel_id::text,c.platform,c.environment,c.connection_generation,c.identity_hash,c.shop_identity,
 j.cursor_value,j.attempt_count,j.retry_count,j.status,COALESCE(j.lease_until<=clock_timestamp(),false)
 FROM onboarding_jobs j JOIN onboarding_scopes c ON c.id=j.scope_id WHERE j.id=$1::uuid AND j.session_id=$2::uuid
 AND ((j.status='QUEUED' AND j.available_at<=clock_timestamp()) OR (j.status='RUNNING' AND j.lease_until<=clock_timestamp()))
 FOR UPDATE OF j SKIP LOCKED`, job, session).Scan(&l.ScopeID, &l.ChannelID, &l.Platform, &l.Environment, &l.Generation, &l.IdentityHash, &l.Identity, &l.Cursor, &l.Attempt, &l.Retries, &oldStatus, &leaseExpired)
	if errors.Is(e, pgx.ErrNoRows) {
		return l, ErrNoJob
	}
	if e != nil {
		return l, e
	}
	code := ""
	if permission != nil {
		code = "PERMISSION_DENIED"
	} else if expired {
		code = "SESSION_EXPIRED"
	} else {
		current, err := captureConnection(ctx, tx, l.ShopID, l.ChannelID)
		if err != nil {
			if errors.Is(err, ErrSessionForbidden) || errors.Is(err, ErrConnectionChanged) || errors.Is(err, ErrSessionInvalid) {
				code = "CONNECTION_CHANGED"
			} else {
				return l, err
			}
		} else if current.Generation != l.Generation || current.Hash != l.IdentityHash {
			code = "CONNECTION_CHANGED"
		}
	}
	if leaseExpired {
		l.Retries++
		if l.Retries > 3 {
			code = "RETRY_LIMIT_EXCEEDED"
		}
	}
	if code != "" {
		if e = blockSession(ctx, tx, l, code); e != nil {
			return l, e
		}
		if e = tx.Commit(ctx); e != nil {
			return l, e
		}
		return l, ErrNoJob
	}
	l.Token = newSessionID()
	l.Attempt++
	_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status='RUNNING',session_revision=$2,attempt_count=attempt_count+1,retry_count=$3,
 lease_owner=$4::uuid,lease_token=$5::uuid,lease_until=clock_timestamp()+$6::double precision*interval '1 second',heartbeat_at=clock_timestamp(),updated_at=clock_timestamp()
 WHERE id=$1::uuid`, job, l.Revision, l.Retries, owner, l.Token, s.leaseDuration.Seconds())
	if e != nil {
		return l, e
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status='SCANNING',updated_at=clock_timestamp() WHERE id=$1::uuid`, session)
	if e != nil {
		return l, e
	}
	action := "LEASE_CLAIMED"
	if oldStatus == "RUNNING" {
		action = "LEASE_RECOVERED"
	}
	if e = sessionAudit(ctx, tx, session, l.ScopeID, l.ActorID, action, l.Revision, ""); e != nil {
		return l, e
	}
	return l, tx.Commit(ctx)
}

func (s *SessionService) leaseTx(ctx context.Context, l Lease) (pgx.Tx, error) {
	if !validActorShop(l.ActorID, l.ShopID) || !sessionUUID.MatchString(l.JobID) || !sessionUUID.MatchString(l.SessionID) || !sessionUUID.MatchString(l.Owner) || !sessionUUID.MatchString(l.Token) {
		return nil, ErrLeaseLost
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return nil, e
	}
	fail := func(err error) (pgx.Tx, error) { rollbackSession(tx); return nil, err }
	permission := authorizeSession(ctx, tx, l.ActorID, l.ShopID, true)
	if permission != nil && !errors.Is(permission, ErrSessionForbidden) && !errors.Is(permission, ErrSingleShop) {
		return fail(permission)
	}
	var actor, status, mode string
	var revision int64
	var expired bool
	e = tx.QueryRow(ctx, `SELECT run_actor_id::text,revision,status,expires_at<=clock_timestamp(),scan_mode FROM onboarding_sessions WHERE id=$1::uuid AND shop_id=$2::uuid FOR UPDATE`, l.SessionID, l.ShopID).Scan(&actor, &revision, &status, &expired, &mode)
	if e != nil || actor != l.ActorID || revision != l.Revision || mode != l.ScanMode || (status != "SCANNING" && status != "CREATED") {
		return fail(ErrLeaseLost)
	}
	var scope, channel, cursor, identityHash, platform, environment string
	var generation int64
	e = tx.QueryRow(ctx, `SELECT j.scope_id::text,c.channel_id::text,c.connection_generation,j.cursor_value,c.identity_hash,c.platform,c.environment FROM onboarding_jobs j JOIN onboarding_scopes c ON c.id=j.scope_id
 WHERE j.id=$1::uuid AND j.session_id=$2::uuid AND j.status='RUNNING' AND j.session_revision=$3
		AND j.lease_owner=$4::uuid AND j.lease_token=$5::uuid AND j.lease_until>clock_timestamp() FOR UPDATE OF j`, l.JobID, l.SessionID, l.Revision, l.Owner, l.Token).Scan(&scope, &channel, &generation, &cursor, &identityHash, &platform, &environment)
	if e != nil || scope != l.ScopeID || channel != l.ChannelID || generation != l.Generation || cursor != l.Cursor || identityHash != l.IdentityHash || platform != l.Platform || environment != l.Environment {
		return fail(ErrLeaseLost)
	}
	code := ""
	var cause error
	if permission != nil {
		code = "PERMISSION_DENIED"
		cause = ErrSessionForbidden
	} else if expired {
		code = "SESSION_EXPIRED"
		cause = ErrSessionExpired
	} else {
		c, err := captureConnection(ctx, tx, l.ShopID, l.ChannelID)
		if err != nil && !errors.Is(err, ErrSessionForbidden) && !errors.Is(err, ErrConnectionChanged) && !errors.Is(err, ErrSessionInvalid) {
			return fail(err)
		}
		if err != nil || c.Generation != l.Generation || c.Hash != l.IdentityHash {
			code = "CONNECTION_CHANGED"
			cause = ErrConnectionChanged
		}
	}
	if code != "" {
		if e = blockSession(ctx, tx, l, code); e != nil {
			return fail(e)
		}
		if e = tx.Commit(ctx); e != nil {
			return nil, e
		}
		return nil, cause
	}
	return tx, nil
}
func (s *SessionService) Heartbeat(ctx context.Context, l Lease) error {
	tx, e := s.leaseTx(ctx, l)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET heartbeat_at=clock_timestamp(),lease_until=clock_timestamp()+$2::double precision*interval '1 second',updated_at=clock_timestamp() WHERE id=$1::uuid`, l.JobID, s.leaseDuration.Seconds())
	if e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *SessionService) CompletePage(ctx context.Context, l Lease, p ScanPage) error {
	if p.Count < 0 || p.Count > 10000 || !sessionDigest.MatchString(p.ContentDigest) || len(p.NextCursor) > 2048 || p.More && (p.NextCursor == "" || p.NextCursor == l.Cursor) {
		return ErrSessionInvalid
	}
	tx, e := s.leaseTx(ctx, l)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if p.SourceRunID != "" {
		if e = s.stageSourcePage(ctx, tx, l, p); e != nil {
			return e
		}
	}
	cursorHash := sessionHash(l.Cursor)
	if p.SourceRunID != "" {
		cursorHash = sessionHash([]string{p.SourceRunID, l.Cursor})
	}
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_staged_pages(session_id,scope_id,cursor_hash,content_digest,item_count) VALUES($1::uuid,$2::uuid,$3,$4,$5)`, l.SessionID, l.ScopeID, cursorHash, p.ContentDigest, p.Count)
	if e != nil {
		return sessionDBError(e)
	}
	next := "DONE"
	if p.More {
		next = "QUEUED"
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status=$2,cursor_value=$3,processed_count=processed_count+$4,page_count=page_count+1,
 lease_owner=NULL,lease_token=NULL,lease_until=NULL,safe_error_code=NULL,heartbeat_at=clock_timestamp(),available_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, l.JobID, next, p.NextCursor, p.Count)
	if e != nil {
		return e
	}
	if e = sessionAudit(ctx, tx, l.SessionID, l.ScopeID, l.ActorID, "PAGE_STAGED", l.Revision, ""); e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status=CASE WHEN NOT EXISTS(SELECT 1 FROM onboarding_jobs WHERE session_id=$1::uuid AND status<>'DONE') THEN 'REVIEW_READY'
 WHEN NOT EXISTS(SELECT 1 FROM onboarding_jobs WHERE session_id=$1::uuid AND status IN ('QUEUED','RUNNING')) AND EXISTS(SELECT 1 FROM onboarding_jobs WHERE session_id=$1::uuid AND status='BLOCKED') THEN 'BLOCKED' ELSE 'SCANNING' END,updated_at=clock_timestamp() WHERE id=$1::uuid`, l.SessionID)
	if e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *SessionService) FailLease(ctx context.Context, l Lease, code string, retryable bool) error {
	if code != "ADAPTER_NOT_READY" && code != "READ_FAILED" && code != "READ_PAUSED" {
		return ErrSessionInvalid
	}
	tx, e := s.leaseTx(ctx, l)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if code == "READ_PAUSED" {
		_, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status='PAUSED',safe_error_code=$2,updated_at=clock_timestamp() WHERE id=$1::uuid`, l.SessionID, code)
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status='PAUSED',lease_owner=NULL,lease_token=NULL,lease_until=NULL,safe_error_code=$2,updated_at=clock_timestamp() WHERE session_id=$1::uuid AND status NOT IN ('DONE','CANCELLED')`, l.SessionID, code)
		}
	} else if retryable && l.Retries < 3 {
		_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status='QUEUED',retry_count=retry_count+1,safe_error_code=$2,lease_owner=NULL,lease_token=NULL,lease_until=NULL,
   available_at=clock_timestamp()+interval '2 seconds'*(retry_count+1),updated_at=clock_timestamp() WHERE id=$1::uuid`, l.JobID, code)
	} else {
		if retryable {
			code = "RETRY_LIMIT_EXCEEDED"
		}
		e = blockSession(ctx, tx, l, code)
	}
	if e != nil {
		return e
	}
	if e = sessionAudit(ctx, tx, l.SessionID, l.ScopeID, l.ActorID, "PAGE_FAILED", l.Revision, code); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// Prune expires only onboarding state and page payload metadata. Audit/history and
// command tombstones remain; no order, product, balance, membership/outbox is touched.
func (s *SessionService) Prune(ctx context.Context) (int64, error) {
	tx, e := s.begin(ctx)
	if e != nil {
		return 0, e
	}
	defer rollbackSession(tx)
	rows, e := tx.Query(ctx, `SELECT id::text,revision FROM onboarding_sessions WHERE expires_at<=clock_timestamp() AND status<>'CANCELLED' ORDER BY expires_at LIMIT 25 FOR UPDATE SKIP LOCKED`)
	if e != nil {
		return 0, e
	}
	type old struct {
		id  string
		rev int64
	}
	var all []old
	for rows.Next() {
		var o old
		if e = rows.Scan(&o.id, &o.rev); e != nil {
			rows.Close()
			return 0, e
		}
		all = append(all, o)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return 0, e
	}
	for _, o := range all {
		if _, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status='CANCELLED',revision=revision+1,safe_error_code='SESSION_EXPIRED',updated_at=clock_timestamp() WHERE id=$1::uuid`, o.id); e != nil {
			return 0, e
		}
		if _, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status='CANCELLED',lease_owner=NULL,lease_token=NULL,lease_until=NULL,safe_error_code='SESSION_EXPIRED' WHERE session_id=$1::uuid`, o.id); e != nil {
			return 0, e
		}
		if _, e = tx.Exec(ctx, `UPDATE onboarding_scopes SET released_at=clock_timestamp() WHERE session_id=$1::uuid AND released_at IS NULL`, o.id); e != nil {
			return 0, e
		}
		if e = sessionAudit(ctx, tx, o.id, "", "", "EXPIRED", o.rev+1, "SESSION_EXPIRED"); e != nil {
			return 0, e
		}
	}
	tag, e := tx.Exec(ctx, `DELETE FROM onboarding_staged_pages WHERE id IN (SELECT p.id FROM onboarding_staged_pages p JOIN onboarding_sessions s ON s.id=p.session_id WHERE p.expires_at<=clock_timestamp() AND s.status='CANCELLED' LIMIT 1000)`)
	if e != nil {
		return 0, e
	}
	if _, e = tx.Exec(ctx, `UPDATE onboarding_commands SET response='{}'::jsonb WHERE (shop_id,actor_id,idempotency_key) IN
 (SELECT shop_id,actor_id,idempotency_key FROM onboarding_commands WHERE expires_at<=clock_timestamp() AND response<>'{}'::jsonb LIMIT 1000)`); e != nil {
		return 0, e
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

type SessionWorker struct {
	Service *SessionService
	Readers map[string]PageReader
	Owner   string
	Logger  *slog.Logger
}

func NewSessionWorker(service *SessionService, readers map[string]PageReader) *SessionWorker {
	return &SessionWorker{Service: service, Readers: readers, Owner: newSessionID()}
}
func (w *SessionWorker) RunOnce(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	l, e := w.Service.Claim(ctx, w.Owner)
	if e != nil {
		return e
	}
	reader := w.Readers[l.Platform]
	if reader == nil {
		return w.Service.FailLease(ctx, l, "ADAPTER_NOT_READY", false)
	}
	// Permission/generation checked again immediately before external work. Heartbeats
	// fence cancellation/revocation; no DB transaction is held while a reader runs.
	if e = w.Service.Heartbeat(ctx, l); e != nil {
		return e
	}
	pageCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-pageCtx.Done():
				return
			case <-ticker.C:
				if w.Service.Heartbeat(pageCtx, l) != nil {
					cancel()
					return
				}
			}
		}
	}()
	page, readErr := reader.ReadPage(pageCtx, l)
	cancel()
	<-heartbeatDone
	if readErr != nil {
		if _, staged := reader.(*ScanCoordinator); staged {
			f := sourceFailure(readErr)
			return w.Service.FailSourceLease(ctx, l, f.Code, f.Retryable)
		}
		return w.Service.FailLease(ctx, l, "READ_FAILED", true)
	}
	e = w.Service.CompletePage(ctx, l, page)
	if e != nil && page.SourceRunID != "" {
		f := sourceFailure(e)
		return w.Service.FailSourceLease(ctx, l, f.Code, f.Retryable)
	}
	if errors.Is(e, ErrSessionInvalid) || errors.Is(e, ErrSessionConflict) {
		return w.Service.FailLease(ctx, l, "READ_FAILED", false)
	}
	return e
}
func (w *SessionWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	maintenance := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e := w.RunOnce(ctx)
			if e != nil && !errors.Is(e, ErrNoJob) && ctx.Err() == nil && w.Logger != nil {
				w.Logger.Warn("onboarding worker pass failed", "code", "ONBOARDING_WORKER_FAILED")
			}
			maintenance++
			if maintenance%60 == 0 {
				maintenanceCtx, stop := context.WithTimeout(ctx, 5*time.Second)
				_, _ = w.Service.Prune(maintenanceCtx)
				stop()
			}
		}
	}
}
