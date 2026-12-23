package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

type SessionService struct {
	pool            *pgxpool.Pool
	leaseDuration   time.Duration
	protectNewScans bool
}

func NewSessionService(pool *pgxpool.Pool) *SessionService {
	return &SessionService{pool: pool, leaseDuration: 30 * time.Second}
}

// NewScanSessionService is the production AI03-10 assembly. The original
// constructor remains the lease-only AI03-08 service for legacy page readers.
// Scan requests install authority in their creation transaction, before ACK.
func NewScanSessionService(pool *pgxpool.Pool) *SessionService {
	s := NewSessionService(pool)
	s.protectNewScans = true
	return s
}
func sessionPGID(value string) pgtype.UUID { var id pgtype.UUID; _ = id.Scan(value); return id }
func sessionDBError(err error) error {
	var p *pgconn.PgError
	if errors.As(err, &p) && p.Code == "23505" {
		if p.ConstraintName == "onboarding_scope_active_channel" {
			return errors.Join(ErrSessionConflict, ErrSessionActive)
		}
		return ErrSessionConflict
	}
	return err
}

// Short transactions only. The table lock fences insertion of a second shop;
// row locks fence grant/user revocation until this staging operation commits.
func authorizeSession(ctx context.Context, tx pgx.Tx, actor, shop string, write bool) error {
	if !validActorShop(actor, shop) {
		return ErrSessionInvalid
	}
	if _, e := tx.Exec(ctx, `LOCK TABLE shops IN SHARE MODE`); e != nil {
		return e
	}
	var count int
	var found bool
	if e := tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(id=$1::uuid),false) FROM shops`, shop).Scan(&count, &found); e != nil {
		return e
	}
	if count != 1 {
		return ErrSingleShop
	}
	if !found {
		return ErrSessionForbidden
	}
	var role string
	var manage bool
	e := tx.QueryRow(ctx, `SELECT u.role,m.can_manage FROM users u JOIN onboarding_shop_memberships m ON m.user_id=u.id
   WHERE u.id=$1::uuid AND m.shop_id=$2::uuid AND u.is_active AND m.revoked_at IS NULL FOR SHARE OF u,m`, actor, shop).Scan(&role, &manage)
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrSessionForbidden
	}
	if e != nil {
		return e
	}
	if role != "ADMIN" && role != "STAFF" || write && (role != "ADMIN" || !manage) {
		return ErrSessionForbidden
	}
	return nil
}
func (s *SessionService) begin(ctx context.Context) (pgx.Tx, error) {
	if s == nil || s.pool == nil {
		return nil, ErrSessionUnavailable
	}
	return s.pool.BeginTx(ctx, pgx.TxOptions{})
}
func rollbackSession(tx pgx.Tx) { _ = tx.Rollback(context.Background()) }
func sessionDocument(ctx context.Context, tx pgx.Tx, shop, id string) (Session, error) {
	var result Session
	raw, e := dbgen.New(tx).GetOnboardingSessionDocument(ctx, dbgen.GetOnboardingSessionDocumentParams{SessionID: sessionPGID(id), ShopID: sessionPGID(shop)})
	if errors.Is(e, pgx.ErrNoRows) {
		return result, ErrSessionNotFound
	}
	if e != nil {
		return result, e
	}
	e = json.Unmarshal(raw, &result)
	return result, e
}
func sessionAudit(ctx context.Context, tx pgx.Tx, id, scope, actor, action string, rev int64, code string) error {
	_, e := tx.Exec(ctx, `INSERT INTO onboarding_session_events(session_id,scope_id,actor_id,action,session_revision,safe_error_code)
 VALUES($1::uuid,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,$5,NULLIF($6,''))`, id, scope, actor, action, rev, code)
	return e
}

type connectionSnapshot struct {
	ChannelID, Platform, Environment, Identity, Hash string
	Generation                                       int64
}

func captureConnection(ctx context.Context, tx pgx.Tx, shop, channel string) (connectionSnapshot, error) {
	c := connectionSnapshot{ChannelID: channel}
	var status, actualShop string
	// Discovery only: never hold a channel lock while waiting for its native row.
	// Existing disconnect/reconnect paths commonly lock the native row first.
	e := tx.QueryRow(ctx, `SELECT shop_id::text,code,environment,status FROM channels WHERE id=$1::uuid`, channel).Scan(&actualShop, &c.Platform, &c.Environment, &status)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrSessionForbidden
	}
	if e != nil {
		return c, e
	}
	if actualShop != shop {
		return c, ErrSessionForbidden
	}
	if status != "connected" {
		return c, ErrConnectionChanged
	}
	switch c.Platform {
	case "shopify":
		e = tx.QueryRow(ctx, `SELECT generation,shop_gid||'|'||shop_domain FROM shopify_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND uninstalled_at IS NULL FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	case "woocommerce":
		e = tx.QueryRow(ctx, `SELECT generation,store_origin||'|'||site_url FROM woocommerce_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND connection_status='connected' FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	case "lazada":
		e = tx.QueryRow(ctx, `SELECT generation,seller_id||'|'||country FROM lazada_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND status='connected' FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	case "tiki":
		e = tx.QueryRow(ctx, `SELECT generation,seller_id||'|'||sid||'|'||credential_fingerprint FROM tiki_connections WHERE channel_id=$1::uuid AND shop_id=$2::uuid AND status='connected' FOR SHARE NOWAIT`, channel, shop).Scan(&c.Generation, &c.Identity)
	default:
		return c, ErrSessionInvalid
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrConnectionChanged
	}
	if e != nil {
		return c, connectionLockError(e)
	}
	// Revalidate discovery under a lock. NOWAIT on both rows also avoids cycles
	// with legacy channel-first writers and multi-source captures. A busy result
	// rolls back the whole operation; it never blocks the session or stages data.
	var platform, environment string
	e = tx.QueryRow(ctx, `SELECT shop_id::text,code,environment,status FROM channels WHERE id=$1::uuid FOR SHARE NOWAIT`, channel).Scan(&actualShop, &platform, &environment, &status)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrConnectionChanged
	}
	if e != nil {
		return c, connectionLockError(e)
	}
	if actualShop != shop {
		return c, ErrSessionForbidden
	}
	if platform != c.Platform || environment != c.Environment || status != "connected" {
		return c, ErrConnectionChanged
	}
	c.Hash = sessionHash([]string{shop, channel, c.Platform, c.Environment, c.Identity})
	return c, nil
}

func connectionLockError(e error) error {
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "55P03" {
		return ErrSessionBusy
	}
	return e
}
func sessionCommandReplay(ctx context.Context, tx pgx.Tx, shop, actor, key, hash string) (Session, bool, error) {
	var result Session
	if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "onboarding:"+shop+":"+actor+":"+key); e != nil {
		return result, false, e
	}
	var previous string
	var raw []byte
	var expired bool
	e := tx.QueryRow(ctx, `SELECT payload_hash,response,expires_at<=clock_timestamp() FROM onboarding_commands WHERE shop_id=$1::uuid AND actor_id=$2::uuid AND idempotency_key=$3`, shop, actor, key).Scan(&previous, &raw, &expired)
	if errors.Is(e, pgx.ErrNoRows) {
		return result, false, nil
	}
	if e != nil {
		return result, false, e
	}
	if previous != hash {
		return result, false, ErrSessionConflict
	}
	if expired {
		return result, false, ErrSessionExpired
	}
	if e = json.Unmarshal(raw, &result); e != nil {
		return result, false, e
	}
	// Responses saved before migration 142 belong to the combined workflow.
	if result.ScanMode == "" {
		result.ScanMode = "CATALOG_AND_ORDERS"
	}
	result.Repeated = true
	return result, true, nil
}
func saveSessionCommand(ctx context.Context, tx pgx.Tx, actor, key, hash, operation string, session Session) error {
	raw, e := json.Marshal(session)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_commands(shop_id,actor_id,idempotency_key,payload_hash,operation,session_id,response) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6::uuid,$7)`, session.ShopID, actor, key, hash, operation, session.ID, raw)
	return e
}
func (s *SessionService) Create(ctx context.Context, actor, key string, in CreateSession) (Session, error) {
	var empty Session
	var e error
	in, e = normalizeSessionInput(in)
	if e != nil || !validActorShop(actor, in.ShopID) || !sessionKey.MatchString(key) {
		return empty, ErrSessionInvalid
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return empty, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, in.ShopID, true); e != nil {
		return empty, e
	}
	hash := sessionHash(struct {
		Operation string
		Request   CreateSession
	}{"create", in})
	previous, repeated, e := sessionCommandReplay(ctx, tx, in.ShopID, actor, key, hash)
	if e != nil {
		return empty, e
	}
	if repeated {
		return previous, tx.Commit(ctx)
	}
	connections := make([]connectionSnapshot, 0, len(in.ChannelIDs))
	for _, id := range in.ChannelIDs {
		c, err := captureConnection(ctx, tx, in.ShopID, id)
		if err != nil {
			return empty, err
		}
		connections = append(connections, c)
	}
	id := newSessionID()
	mode := "CATALOG_AND_ORDERS"
	var from, to any = in.OrdersFrom, in.OrdersTo
	if in.OrdersFrom.IsZero() && in.OrdersTo.IsZero() {
		mode, from, to = "CATALOG_ONLY", nil, nil
	}
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_sessions(id,shop_id,created_by,run_actor_id,status,orders_from,orders_to,scan_mode) VALUES($1::uuid,$2::uuid,$3::uuid,$3::uuid,'CREATED',$4,$5,$6)`, id, in.ShopID, actor, from, to, mode)
	if e != nil {
		return empty, e
	}
	for _, c := range connections {
		scope := newSessionID()
		_, e = tx.Exec(ctx, `INSERT INTO onboarding_scopes(id,session_id,shop_id,channel_id,platform,environment,connection_generation,identity_hash,shop_identity) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9)`, scope, id, in.ShopID, c.ChannelID, c.Platform, c.Environment, c.Generation, c.Hash, c.Identity)
		if e != nil {
			return empty, sessionDBError(e)
		}
		if s.protectNewScans {
			accountKey, err := stableOrderKey(ctx, tx, c)
			if err != nil {
				return empty, err
			}
			if err = installScanControlTx(ctx, tx, in.ShopID, scope, c, accountKey); err != nil {
				if errors.Is(err, ErrOrderIdentity) {
					return empty, ErrConnectionChanged
				}
				return empty, err
			}
		}
		_, e = tx.Exec(ctx, `INSERT INTO onboarding_jobs(session_id,scope_id,session_revision) VALUES($1::uuid,$2::uuid,1)`, id, scope)
		if e != nil {
			return empty, e
		}
	}
	if in.AutoGroup {
		if !in.OrdersFrom.IsZero() {
			return empty, ErrSessionInvalid
		}
		if _, e = tx.Exec(ctx, `INSERT INTO onboarding_grouping_runs(session_id,actor_id,revision) VALUES($1,$2,1)`, id, actor); e != nil {
			return empty, e
		}
	}
	if e = sessionAudit(ctx, tx, id, "", actor, "CREATED", 1, ""); e != nil {
		return empty, e
	}
	result, e := sessionDocument(ctx, tx, in.ShopID, id)
	if e != nil {
		return empty, e
	}
	if e = saveSessionCommand(ctx, tx, actor, key, hash, "create", result); e != nil {
		return empty, e
	}
	return result, tx.Commit(ctx)
}
func (s *SessionService) Get(ctx context.Context, actor, shop, id string) (Session, error) {
	var empty Session
	if !validActorShop(actor, shop) || !sessionUUID.MatchString(id) {
		return empty, ErrSessionInvalid
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return empty, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, shop, false); e != nil {
		return empty, e
	}
	result, e := sessionDocument(ctx, tx, shop, id)
	if e != nil {
		return empty, e
	}
	return result, tx.Commit(ctx)
}
func (s *SessionService) List(ctx context.Context, actor, shop, after string, limit int) (SessionPage, error) {
	result := SessionPage{Sessions: []Session{}}
	if !validActorShop(actor, shop) || after != "" && !sessionUUID.MatchString(after) || limit < 1 || limit > 50 {
		return result, ErrSessionInvalid
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return result, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, shop, false); e != nil {
		return result, e
	}
	ids, e := dbgen.New(tx).ListOnboardingSessionIDs(ctx, dbgen.ListOnboardingSessionIDsParams{ShopID: sessionPGID(shop), AfterID: after, PageLimit: int32(limit + 1)})
	if e != nil {
		return result, e
	}
	if len(ids) > limit {
		ids = ids[:limit]
		result.NextAfter = ids[len(ids)-1]
	}
	for _, id := range ids {
		doc, err := sessionDocument(ctx, tx, shop, id)
		if err != nil {
			return result, err
		}
		result.Sessions = append(result.Sessions, doc)
	}
	return result, tx.Commit(ctx)
}
func (s *SessionService) Command(ctx context.Context, actor, id, key, operation string, in SessionCommand) (Session, error) {
	var empty Session
	rev, e := revisionNumber(in.ExpectedRevision)
	if e != nil || !validActorShop(actor, in.ShopID) || !sessionUUID.MatchString(id) || !sessionKey.MatchString(key) || (operation != "resume" && operation != "retry" && operation != "cancel" && operation != "remove") {
		return empty, ErrSessionInvalid
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return empty, e
	}
	defer rollbackSession(tx)
	if e = authorizeSession(ctx, tx, actor, in.ShopID, true); e != nil {
		return empty, e
	}
	hash := sessionHash([]string{operation, id, in.ShopID, in.ExpectedRevision})
	previous, repeated, e := sessionCommandReplay(ctx, tx, in.ShopID, actor, key, hash)
	if e != nil {
		return empty, e
	}
	if repeated {
		return previous, tx.Commit(ctx)
	}
	var current int64
	var status string
	var expired bool
	e = tx.QueryRow(ctx, `SELECT revision,status,expires_at<=clock_timestamp() FROM onboarding_sessions WHERE id=$1::uuid AND shop_id=$2::uuid FOR UPDATE`, id, in.ShopID).Scan(&current, &status, &expired)
	if errors.Is(e, pgx.ErrNoRows) {
		return empty, ErrSessionNotFound
	}
	if e != nil {
		return empty, e
	}
	if rev != current {
		return empty, ErrSessionStale
	}
	if operation == "remove" {
		var protected bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_history_jobs WHERE session_id=$1 AND status<>'COMPLETE')
		 OR EXISTS(SELECT 1 FROM onboarding_cutover_executions WHERE session_id=$1 AND status<>'VERIFIED')
		 OR EXISTS(SELECT 1 FROM onboarding_session_events WHERE session_id=$1 AND action='HISTORY_REMOVED')`, id).Scan(&protected)
		if e != nil {
			return empty, e
		}
		if protected {
			return empty, ErrHistoryProtected
		}
	}
	if operation == "cancel" || operation == "remove" {
		if status == "CANCELLED" && operation == "cancel" {
			return empty, ErrSessionConflict
		}
		_, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status='CANCELLED',revision=revision+1,updated_at=clock_timestamp(),safe_error_code=NULL WHERE id=$1::uuid`, id)
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status='CANCELLED',lease_owner=NULL,lease_token=NULL,lease_until=NULL,updated_at=clock_timestamp() WHERE session_id=$1::uuid`, id)
		}
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE onboarding_scopes SET released_at=clock_timestamp() WHERE session_id=$1::uuid AND released_at IS NULL`, id)
		}
	} else {
		if expired {
			return empty, ErrSessionExpired
		}
		if operation == "resume" && status != "PAUSED" || operation == "retry" && (status != "BLOCKED" && status != "PAUSED") {
			return empty, ErrSessionConflict
		}
		rows, err := tx.Query(ctx, `SELECT channel_id::text,connection_generation,identity_hash FROM onboarding_scopes WHERE session_id=$1::uuid ORDER BY channel_id`, id)
		if err != nil {
			return empty, err
		}
		type saved struct {
			id, hash string
			gen      int64
		}
		var all []saved
		for rows.Next() {
			var v saved
			if err = rows.Scan(&v.id, &v.gen, &v.hash); err != nil {
				rows.Close()
				return empty, err
			}
			all = append(all, v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return empty, err
		}
		for _, v := range all {
			c, err := captureConnection(ctx, tx, in.ShopID, v.id)
			if err != nil {
				return empty, err
			}
			if c.Generation != v.gen || c.Hash != v.hash {
				return empty, ErrConnectionChanged
			}
		}
		_, e = tx.Exec(ctx, `UPDATE onboarding_sessions SET status='SCANNING',run_actor_id=$2::uuid,revision=revision+1,safe_error_code=NULL,updated_at=clock_timestamp() WHERE id=$1::uuid`, id, actor)
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE onboarding_jobs SET status=CASE WHEN status='DONE' THEN 'DONE' ELSE 'QUEUED' END,session_revision=$2,retry_count=CASE WHEN $3='retry' THEN 0 ELSE retry_count END,lease_owner=NULL,lease_token=NULL,lease_until=NULL,safe_error_code=NULL,available_at=clock_timestamp(),updated_at=clock_timestamp() WHERE session_id=$1::uuid`, id, current+1, operation)
		}
		if e == nil {
			e = restartStagingForRevision(ctx, tx, id)
			if e == nil {
				_, e = tx.Exec(ctx, `UPDATE onboarding_grouping_runs SET revision=$2,actor_id=$3,state='waiting',token=NULL,lease_until=NULL,progress=0,total=0,result=NULL,checkpoint='{}' WHERE session_id=$1 AND state<>'cancelled'`, id, current+1, actor)
			}
		}
	}
	if e != nil {
		return empty, e
	}
	action := map[string]string{"cancel": "COMMAND_CANCEL", "retry": "COMMAND_RETRY", "resume": "COMMAND_RESUME", "remove": "HISTORY_REMOVED"}[operation]
	if e = sessionAudit(ctx, tx, id, "", actor, action, current+1, ""); e != nil {
		return empty, e
	}
	result, e := sessionDocument(ctx, tx, in.ShopID, id)
	if e != nil {
		return empty, e
	}
	// Removal is a cancellation with a durable history marker. The replay hash
	// includes the original operation, so a cancel key cannot remove a session.
	if operation == "remove" {
		operation = "cancel"
	}
	if e = saveSessionCommand(ctx, tx, actor, key, hash, operation, result); e != nil {
		return empty, e
	}
	return result, tx.Commit(ctx)
}

func sessionRevisionString(n int64) string { return strconv.FormatInt(n, 10) }
