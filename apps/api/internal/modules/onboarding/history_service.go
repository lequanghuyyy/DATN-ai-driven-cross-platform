package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HistoricalOrderImportService writes observations/checkpoints only. It never
// holds a transaction across native HTTP or calls the sales/returns services.
type HistoricalOrderImportService struct {
	pool    *pgxpool.Pool
	readers map[string]NativeReader
	intake  *OrderIntake
}

func NewHistoricalOrderImportService(pool *pgxpool.Pool, readers map[string]NativeReader) *HistoricalOrderImportService {
	copy := map[string]NativeReader{}
	for k, v := range readers {
		copy[k] = v
	}
	return &HistoricalOrderImportService{pool, copy, NewOrderIntake(pool)}
}

const historyColumns = `id::text,session_id::text,scope_id::text,revision::text,status,safe_reason,page_count,orders_from,orders_to,source_capabilities`

func historyJob(ctx context.Context, tx pgx.Tx, session, id string) (HistoricalJob, error) {
	var j HistoricalJob
	e := tx.QueryRow(ctx, `SELECT `+historyColumns+` FROM onboarding_history_jobs WHERE id=$1::uuid AND session_id=$2::uuid`, id, session).Scan(&j.ID, &j.SessionID, &j.ScopeID, &j.Revision, &j.Status, &j.Reason, &j.Pages, &j.From, &j.To, &j.Capabilities)
	if errors.Is(e, pgx.ErrNoRows) {
		e = ErrSessionNotFound
	}
	return j, e
}
func (s *HistoricalOrderImportService) Backfill(ctx context.Context, actor, session, key string, in HistoricalBackfillInput) (HistoricalJob, error) {
	var zero HistoricalJob
	rev, e := revisionNumber(in.ExpectedRevision)
	if e != nil || !validActorShop(actor, in.ShopID) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(in.ScopeID) || !sessionKey.MatchString(key) || in.From.IsZero() || in.To.Before(in.From) || in.From.Year() < 2000 || in.To.Sub(in.From) > 3660*24*time.Hour {
		return zero, ErrSessionInvalid
	}
	if s == nil || s.pool == nil {
		return zero, ErrSessionUnavailable
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return zero, e
	}
	defer rollbackSession(tx)
	d, e := captureOrderScope(ctx, tx, actor, session, in.ScopeID)
	if e != nil {
		return zero, e
	}
	if d.ShopID != in.ShopID {
		return zero, ErrSessionForbidden
	}
	var current int64
	var from, to time.Time
	if e = tx.QueryRow(ctx, `SELECT revision,COALESCE(orders_from,'0001-01-01'::timestamptz),COALESCE(orders_to,'0001-01-01'::timestamptz) FROM onboarding_sessions WHERE id=$1::uuid`, session).Scan(&current, &from, &to); e != nil {
		return zero, e
	}
	if from.IsZero() || to.IsZero() {
		return zero, ErrOrderWorkflowRequired
	}
	if current != rev {
		return zero, ErrSessionStale
	}
	if in.From.Before(from) || in.To.After(to) {
		return zero, ErrSessionInvalid
	}
	digest := sessionHash(in)
	var id, stored string
	e = tx.QueryRow(ctx, `INSERT INTO onboarding_history_jobs(session_id,scope_id,actor_id,request_key,request_digest,session_revision,orders_from,orders_to) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8) ON CONFLICT(session_id,request_key) DO NOTHING RETURNING id::text`, session, in.ScopeID, actor, key, digest, rev, in.From, in.To).Scan(&id)
	replay := errors.Is(e, pgx.ErrNoRows)
	if e != nil && !replay {
		return zero, e
	}
	if replay {
		e = tx.QueryRow(ctx, `SELECT id::text,request_digest FROM onboarding_history_jobs WHERE session_id=$1::uuid AND request_key=$2`, session, key).Scan(&id, &stored)
		if e != nil {
			return zero, e
		}
		if stored != digest {
			return zero, ErrSessionConflict
		}
	}
	j, e := historyJob(ctx, tx, session, id)
	if e != nil {
		return zero, e
	}
	if !replay {
		if e = sessionAudit(ctx, tx, session, in.ScopeID, actor, "HISTORY_BACKFILL_REQUESTED", rev, ""); e != nil {
			return zero, e
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return zero, e
	}
	// First request performs one bounded native page. Replays only return state.
	if replay {
		return j, nil
	}
	return s.ResumeHistory(ctx, actor, session, id, HistoricalResumeInput{ShopID: in.ShopID, ExpectedRevision: j.Revision})
}

type historyRead struct {
	Caps            ReaderCapabilities
	Job             HistoricalJob
	Scope           ReadScope
	Token, Cursor   string
	SessionRevision int64
}

func (s *HistoricalOrderImportService) claim(ctx context.Context, actor, session, id string, in HistoricalResumeInput) (historyRead, error) {
	var out historyRead
	rev, e := revisionNumber(in.ExpectedRevision)
	if e != nil || !validActorShop(actor, in.ShopID) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(id) {
		return out, ErrSessionInvalid
	}
	if s == nil || s.pool == nil {
		return out, ErrSessionUnavailable
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	j, e := historyJob(ctx, tx, session, id)
	if e != nil {
		return out, e
	}
	d, e := captureOrderScope(ctx, tx, actor, session, j.ScopeID)
	if e != nil {
		return out, e
	}
	if d.ShopID != in.ShopID {
		return out, ErrSessionForbidden
	}
	var jobRev, savedRevision, current int64
	var busy bool
	e = tx.QueryRow(ctx, `SELECT revision,session_revision,cursor_value,COALESCE(lease_until>clock_timestamp(),false) FROM onboarding_history_jobs WHERE id=$1::uuid FOR UPDATE`, id).Scan(&jobRev, &savedRevision, &out.Cursor, &busy)
	if e != nil {
		return out, e
	}
	if e = tx.QueryRow(ctx, `SELECT revision FROM onboarding_sessions WHERE id=$1::uuid`, session).Scan(&current); e != nil {
		return out, e
	}
	if savedRevision != current || jobRev != rev {
		return out, ErrSessionStale
	}
	if busy {
		return out, ErrSessionBusy
	}
	// Reload after locking: another page may have committed since initial read.
	j, e = historyJob(ctx, tx, session, id)
	if e != nil {
		return out, e
	}
	out.Job = j
	out.SessionRevision = current
	if j.Status == "COMPLETE" {
		return out, tx.Commit(ctx)
	}
	if j.Pages >= 2000 {
		return out, ErrSessionInvalid
	}
	out.Scope = ReadScope{ShopID: d.ShopID, SessionID: session, ScopeID: j.ScopeID, ChannelID: d.ChannelID, Environment: d.Environment, AccountKey: d.AccountKey, Generation: d.Generation, SessionRevision: current, From: j.From, To: j.To}
	if e = tx.QueryRow(ctx, `SELECT platform,identity_hash FROM onboarding_scopes WHERE id=$1::uuid`, j.ScopeID).Scan(&out.Scope.Platform, &out.Scope.IdentityHash); e != nil {
		return out, e
	}
	out.Token = newSessionID()
	out.Scope.HistoryJobID = id
	out.Scope.HistoryLeaseToken = out.Token
	_, e = tx.Exec(ctx, `UPDATE onboarding_history_jobs SET status='READING',lease_token=$2::uuid,lease_until=clock_timestamp()+interval '90 seconds',actor_id=$3::uuid WHERE id=$1::uuid`, id, out.Token, actor)
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}

func (s *HistoricalOrderImportService) ResumeHistory(ctx context.Context, actor, session, id string, in HistoricalResumeInput) (HistoricalJob, error) {
	r, e := s.claim(ctx, actor, session, id, in)
	if e != nil {
		return HistoricalJob{}, e
	}
	if r.Job.Status == "COMPLETE" {
		return r.Job, nil
	}
	reader := s.readers[r.Scope.Platform]
	var page OrderReadPage
	if reader == nil {
		e = &ReadFailure{Code: "ADAPTER_NOT_READY"}
	} else {
		caps, err := reader.Capabilities(ctx, r.Scope)
		r.Caps = caps
		e = err
		if e == nil && (!caps.Orders || !caps.OrderDetail) {
			e = &ReadFailure{Code: "SOURCE_PERMISSION_LIMITED"}
		}
		if e == nil {
			page, e = reader.ReadOrders(ctx, r.Scope, PageRequest{Cursor: r.Cursor, Limit: 50})
		}
	}
	reason := ""
	if e != nil {
		failure := sourceFailure(e)
		reason = failure.Code
		if failure.HTTPStatus == 401 || failure.HTTPStatus == 403 {
			reason = "SOURCE_PERMISSION_DENIED"
		}
		if failure.HTTPStatus == 429 {
			reason = "SOURCE_THROTTLED"
		}
		if reason == "SHOPIFY_ORDER_HISTORY_PERMISSION_REQUIRED" {
			reason = "SOURCE_PERMISSION_LIMITED"
		}
		if reason == "" {
			reason = "SOURCE_READ_FAILED"
		}
	}
	// Never put a raw connector error, URL or body into the job/report.
	if reason != "" {
		return s.finishHistory(ctx, actor, r, nil, reason)
	}
	j, err := s.finishHistory(ctx, actor, r, &page, "")
	if errors.Is(err, ErrSessionInvalid) || errors.Is(err, ErrOrderIdentity) {
		// Release an owned lease on a rejected source page without advancing it.
		return s.finishHistory(ctx, actor, r, nil, "INVALID_SOURCE_PAGE")
	}
	return j, err
}

func (s *HistoricalOrderImportService) finishHistory(ctx context.Context, actor string, r historyRead, page *OrderReadPage, reason string) (HistoricalJob, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return HistoricalJob{}, e
	}
	defer rollbackSession(tx)
	d, e := captureOrderScope(ctx, tx, actor, r.Job.SessionID, r.Job.ScopeID)
	if e != nil {
		return HistoricalJob{}, e
	}
	if d.ChannelID != r.Scope.ChannelID || d.AccountKey != r.Scope.AccountKey || d.Generation != r.Scope.Generation || d.Environment != r.Scope.Environment {
		return HistoricalJob{}, ErrConnectionChanged
	}
	var current int64
	if e = tx.QueryRow(ctx, `SELECT revision FROM onboarding_sessions WHERE id=$1::uuid`, r.Job.SessionID).Scan(&current); e != nil {
		return HistoricalJob{}, e
	}
	if current != r.SessionRevision {
		return HistoricalJob{}, ErrSessionStale
	}
	var token, cursor string
	var live bool
	e = tx.QueryRow(ctx, `SELECT COALESCE(lease_token::text,''),cursor_value,COALESCE(lease_until>clock_timestamp(),false) FROM onboarding_history_jobs WHERE id=$1::uuid FOR UPDATE`, r.Job.ID).Scan(&token, &cursor, &live)
	if e != nil {
		return HistoricalJob{}, e
	}
	if token != r.Token || !live || cursor != r.Cursor {
		return HistoricalJob{}, ErrLeaseLost
	}
	capsJSON, _ := json.Marshal(r.Caps)
	if _, e = tx.Exec(ctx, `UPDATE onboarding_history_jobs SET source_capabilities=$2 WHERE id=$1::uuid`, r.Job.ID, capsJSON); e != nil {
		return HistoricalJob{}, e
	}
	if page != nil {
		if !page.PaginationVerified || page.InputCursor != r.Cursor || len(page.Orders) > 50 || len(page.NextCursor) > 2048 || page.More && (page.NextCursor == "" || page.NextCursor == r.Cursor) || !page.More && page.NextCursor != "" || page.CoveredFrom.IsZero() || page.CoveredTo.Before(page.CoveredFrom) || page.CoveredFrom.Before(r.Scope.From) || page.CoveredTo.After(r.Scope.To) {
			return HistoricalJob{}, ErrSessionInvalid
		}
		// Normalize every delivery before inserting any observation.
		seen := map[string]bool{}
		for i, delivery := range page.Orders {
			if delivery.ShopID != d.ShopID || delivery.ChannelID != d.ChannelID || delivery.Environment != d.Environment || delivery.AccountKey != d.AccountKey || delivery.Generation != d.Generation || seen[delivery.Order.ExternalOrderID] {
				return HistoricalJob{}, ErrOrderIdentity
			}
			seen[delivery.Order.ExternalOrderID] = true
			delivery.Source = "backfill"
			delivery.DeliveryKey = "history:" + sessionHash([]string{r.Job.ID, r.Cursor, delivery.Order.ExternalOrderID, sessionHash(delivery.Order)})
			v, err := normalizeOrder(delivery)
			if err != nil {
				return HistoricalJob{}, err
			}
			if v.Order.CreatedAt != nil && (v.Order.CreatedAt.Before(r.Scope.From) || v.Order.CreatedAt.After(r.Scope.To)) {
				return HistoricalJob{}, ErrSessionInvalid
			}
			page.Orders[i] = v
		}
		complete := true
		// Lock all native order identities before the shared account row. A live
		// single-order delivery cannot hold a later order lock while waiting for
		// an account lock already held by this multi-order page.
		sort.Slice(page.Orders, func(i, j int) bool {
			return page.Orders[i].Order.ExternalOrderID < page.Orders[j].Order.ExternalOrderID
		})
		for _, delivery := range page.Orders {
			if e = lockOrder(ctx, tx, delivery); e != nil {
				return HistoricalJob{}, e
			}
		}
		for _, delivery := range page.Orders {
			receipt, err := s.intake.receiveTx(ctx, tx, delivery)
			if err != nil {
				return HistoricalJob{}, err
			}
			if !historicalLinesComplete(delivery.Order) {
				complete = false
				reason = "LINES_INCOMPLETE"
			}
			// A stale complete page cannot seal history while the shared registry
			// already has a newer incomplete observation (or no latest at all).
			var latestComplete bool
			var latestPayload []byte
			if e = tx.QueryRow(ctx, `SELECT COALESCE(o.complete,false),COALESCE(o.payload,'{}'::jsonb) FROM external_order_registry r LEFT JOIN external_order_observations o ON o.id=r.latest_observation_id WHERE r.id=$1::uuid`, receipt.RegistryID).Scan(&latestComplete, &latestPayload); e != nil {
				return HistoricalJob{}, e
			}
			var latest OrderEvidence
			if e = json.Unmarshal(latestPayload, &latest); e != nil {
				return HistoricalJob{}, e
			}
			if !latestComplete || !historicalLinesComplete(latest) {
				complete = false
				reason = "LINES_INCOMPLETE"
			}
			if latest.CreatedAt == nil {
				complete = false
				reason = "SOURCE_DATE_UNVERIFIED"
			}
			if delivery.Order.CreatedAt == nil {
				complete = false
				reason = "SOURCE_DATE_UNVERIFIED"
			}
			_, e = tx.Exec(ctx, `INSERT INTO historical_order_imports(registry_id) VALUES($1::uuid) ON CONFLICT DO NOTHING`, receipt.RegistryID)
			if e != nil {
				return HistoricalJob{}, e
			}
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_history_job_orders(job_id,registry_id) VALUES($1::uuid,$2::uuid) ON CONFLICT DO NOTHING`, r.Job.ID, receipt.RegistryID)
			if e != nil {
				return HistoricalJob{}, e
			}
		}
		if !page.CoveredFrom.Equal(r.Scope.From) || !page.CoveredTo.Equal(r.Scope.To) {
			complete = false
			reason = "SOURCE_COVERAGE_LIMITED"
		}
		// A loop into any previously completed cursor is not another page.
		if page.More {
			var loop bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_history_pages WHERE job_id=$1::uuid AND input_cursor_hash=$2 AND source_complete)`, r.Job.ID, sessionHash(page.NextCursor)).Scan(&loop); e != nil {
				return HistoricalJob{}, e
			}
			if loop {
				return HistoricalJob{}, ErrSessionInvalid
			}
		}
		_, e = tx.Exec(ctx, `INSERT INTO onboarding_history_pages(job_id,input_cursor_hash,next_cursor_hash,covered_from,covered_to,source_complete,order_count,safe_reason) VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(job_id,input_cursor_hash) DO UPDATE SET next_cursor_hash=EXCLUDED.next_cursor_hash,covered_from=EXCLUDED.covered_from,covered_to=EXCLUDED.covered_to,source_complete=EXCLUDED.source_complete,order_count=EXCLUDED.order_count,safe_reason=EXCLUDED.safe_reason,recorded_at=clock_timestamp()`, r.Job.ID, sessionHash(r.Cursor), sessionHash(page.NextCursor), page.CoveredFrom, page.CoveredTo, complete, len(page.Orders), reason)
		if e != nil {
			return HistoricalJob{}, e
		}
		if complete {
			status := "PENDING"
			if !page.More {
				status = "COMPLETE"
			}
			_, e = tx.Exec(ctx, `UPDATE onboarding_history_jobs SET cursor_value=$2,page_count=page_count+1,status=$3,revision=revision+1,safe_reason='',lease_token=NULL,lease_until=NULL WHERE id=$1::uuid`, r.Job.ID, page.NextCursor, status)
		}
	}
	if page == nil || reason != "" {
		_, e = tx.Exec(ctx, `UPDATE onboarding_history_jobs SET status='PARTIAL',revision=revision+1,safe_reason=$2,lease_token=NULL,lease_until=NULL WHERE id=$1::uuid`, r.Job.ID, historySafeReason(reason))
	}
	if e != nil {
		return HistoricalJob{}, e
	}
	if e = sessionAudit(ctx, tx, r.Job.SessionID, r.Job.ScopeID, actor, "HISTORY_PAGE_OBSERVED", r.SessionRevision, historySafeReason(reason)); e != nil {
		return HistoricalJob{}, e
	}
	j, e := historyJob(ctx, tx, r.Job.SessionID, r.Job.ID)
	if e != nil {
		return j, e
	}
	return j, tx.Commit(ctx)
}
func historySafeReason(reason string) string {
	if reason == "" {
		return ""
	}
	// Connector-specific messages are intentionally collapsed to an allowlist.
	switch reason {
	case "LINES_INCOMPLETE", "SOURCE_COVERAGE_LIMITED", "SOURCE_PERMISSION_LIMITED", "ADAPTER_NOT_READY", "INVALID_SOURCE_PAGE", "SOURCE_THROTTLED", "SOURCE_DATE_UNVERIFIED":
		return reason
	case "SOURCE_PERMISSION_DENIED":
		return reason
	}
	return "SOURCE_READ_FAILED"
}

var _ HistoricalImports = (*HistoricalOrderImportService)(nil)

func historicalLinesComplete(o OrderEvidence) bool {
	if !o.LinesComplete || o.ExpectedLineCount != len(o.Lines) || len(o.Lines) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, line := range o.Lines {
		if line.ID == "" || seen[line.ID] {
			return false
		}
		seen[line.ID] = true
	}
	return true
}
