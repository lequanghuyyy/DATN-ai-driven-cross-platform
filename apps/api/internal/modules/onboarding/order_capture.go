package onboarding

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

func captureOrderScope(ctx context.Context, tx pgx.Tx, actor, session, scope string) (OrderDelivery, error) {
	var d OrderDelivery
	var capturedHash string
	var generation int64
	var status string
	e := tx.QueryRow(ctx, `SELECT s.shop_id::text,c.channel_id::text,c.environment,c.connection_generation,c.identity_hash,s.status
 FROM onboarding_sessions s JOIN onboarding_scopes c ON c.session_id=s.id WHERE s.id=$1::uuid AND c.id=$2::uuid AND c.released_at IS NULL AND s.expires_at>clock_timestamp()`, session, scope).Scan(&d.ShopID, &d.ChannelID, &d.Environment, &generation, &capturedHash, &status)
	if errors.Is(e, pgx.ErrNoRows) {
		return d, ErrSessionNotFound
	}
	if e != nil {
		return d, e
	}
	if e = authorizeSession(ctx, tx, actor, d.ShopID, true); e != nil {
		return d, e
	}
	// Session lock fences cancel/retry while the page or capture boundary commits.
	var currentStatus string
	if e = tx.QueryRow(ctx, `SELECT status FROM onboarding_sessions WHERE id=$1::uuid FOR SHARE`, session).Scan(&currentStatus); e != nil {
		return d, e
	}
	if currentStatus == "CANCELLED" || currentStatus != status {
		return d, ErrSessionStale
	}
	c, e := captureConnection(ctx, tx, d.ShopID, d.ChannelID)
	if e != nil {
		return d, e
	}
	key, e := stableOrderKey(ctx, tx, c)
	if e != nil {
		return d, e
	}
	if generation != c.Generation || capturedHash != c.Hash {
		return d, ErrConnectionChanged
	}
	d.AccountKey, d.Generation = key, c.Generation
	return d, nil
}

// BeginCapture must commit before any catalog/order snapshot request is issued.
// The low watermark is the committed account inbox sequence, not a wall-clock
// guess. All page requests start at OverlapFrom and must read current detail.
func (s *OrderIntake) BeginCapture(ctx context.Context, actor, session, scope string) (OrderCapture, error) {
	var c OrderCapture
	if !sessionUUID.MatchString(actor) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(scope) {
		return c, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return c, e
	}
	defer rollbackSession(tx)
	d, e := captureOrderScope(ctx, tx, actor, session, scope)
	if e != nil {
		return c, e
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return c, e
	}
	var low int64
	if e = tx.QueryRow(ctx, `SELECT COALESCE(max(sequence),0) FROM external_order_deliveries WHERE account_id=$1::uuid`, account).Scan(&low); e != nil {
		return c, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_order_captures(session_id,scope_id,account_id,connection_generation,identity_hash,low_sequence,overlap_from,cycle_low_sequence,target_sequence,read_sequence,read_started_at)
 SELECT $1::uuid,$2::uuid,$3::uuid,$4,c.identity_hash,$5,s.orders_from-interval '5 minutes',$5,$5,$5,clock_timestamp()
 FROM onboarding_scopes c JOIN onboarding_sessions s ON s.id=c.session_id WHERE c.id=$2::uuid ON CONFLICT(scope_id) DO NOTHING`, session, scope, account, d.Generation, low)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, session, scope)
	if e != nil {
		return c, e
	}
	if c.PagesComplete {
		_, e = tx.Exec(ctx, `UPDATE onboarding_order_captures SET cycle=cycle+1,revision=revision+1,
 cycle_low_sequence=COALESCE(high_sequence,cycle_low_sequence),target_sequence=$2,
 read_sequence=COALESCE(high_sequence,cycle_low_sequence),read_started_at=clock_timestamp(),
 cursor_value='',pages_complete=false,latest_refetched=false,high_sequence=NULL,caught_up_to=NULL,safe_reason='READBACK_REQUIRED'
 WHERE id=$1::uuid`, c.ID, low)
		if e != nil {
			return c, e
		}
		c, e = readOrderCapture(ctx, tx, session, scope)
		if e != nil {
			return c, e
		}
	}
	return c, tx.Commit(ctx)
}
func readOrderCapture(ctx context.Context, tx pgx.Tx, session, scope string) (OrderCapture, error) {
	var c OrderCapture
	e := tx.QueryRow(ctx, `SELECT id::text,session_id::text,scope_id::text,account_id::text,cursor_value,revision,low_sequence,high_sequence,enabled_at,overlap_from,caught_up_to,pages_complete,latest_refetched,safe_reason,
 cycle,cycle_low_sequence,target_sequence,read_sequence,read_started_at
 FROM onboarding_order_captures WHERE session_id=$1::uuid AND scope_id=$2::uuid FOR UPDATE`, session, scope).Scan(&c.ID, &c.SessionID, &c.ScopeID, &c.AccountID, &c.Cursor, &c.Revision, &c.LowSequence, &c.HighSequence, &c.EnabledAt, &c.OverlapFrom, &c.CaughtUpTo, &c.PagesComplete, &c.LatestRefetched, &c.Reason, &c.Cycle, &c.CycleLowSequence, &c.TargetSequence, &c.ReadSequence, &c.ReadStartedAt)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, ErrSessionNotFound
	}
	return c, e
}

// CatchupPage commits inbox entries and cursor atomically. An unsuccessful
// transaction never advances the source cursor; retries dedup each delivery.
func (s *OrderIntake) CatchupPage(ctx context.Context, actor, session, scope string, p OrderCatchupPage) (OrderCapture, error) {
	var c OrderCapture
	if !sessionUUID.MatchString(actor) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(scope) || p.ExpectedRevision < 1 || len(p.Deliveries) > 100 || len(p.InputCursor) > 2048 || len(p.NextCursor) > 2048 || !p.Done && (p.NextCursor == "" || p.InputCursor == p.NextCursor) {
		return c, ErrSessionInvalid
	}
	all := make([]OrderDelivery, len(p.Deliveries))
	for i, d := range p.Deliveries {
		var e error
		all[i], e = normalizeOrder(d)
		if e != nil {
			return c, e
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Order.ExternalOrderID < all[j].Order.ExternalOrderID })
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return c, e
	}
	defer rollbackSession(tx)
	for _, v := range all {
		if e = lockOrder(ctx, tx, v); e != nil {
			return c, e
		}
	}
	d, e := captureOrderScope(ctx, tx, actor, session, scope)
	if e != nil {
		return c, e
	}
	for _, v := range all {
		if v.ShopID != d.ShopID || v.ChannelID != d.ChannelID || v.Environment != d.Environment || v.AccountKey != d.AccountKey || v.Generation != d.Generation || v.Source != "backfill" && v.Source != "polling" {
			return c, ErrOrderIdentity
		}
		if e = lockOrder(ctx, tx, v); e != nil {
			return c, e
		}
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, session, scope)
	if e != nil {
		return c, e
	}
	if c.AccountID != account || c.Revision != p.ExpectedRevision || c.Cursor != p.InputCursor || c.PagesComplete {
		return c, ErrSessionStale
	}
	if p.nativePage != nil {
		if len(p.nativePage.Orders) != len(all) {
			return c, ErrSessionInvalid
		}
		ids := map[string]bool{}
		for _, order := range all {
			ids[order.Order.ExternalOrderID] = true
		}
		for _, order := range p.nativePage.Orders {
			if !ids[order.Order.ExternalOrderID] {
				return c, ErrSessionInvalid
			}
		}
		if e = stageNativeOrderPage(ctx, tx, c, *p.nativePage); e != nil {
			return c, e
		}
	}
	for _, v := range all {
		r, err := s.receiveTx(ctx, tx, v)
		if err != nil {
			return c, err
		}
		if !r.Stale {
			_, e = tx.Exec(ctx, `INSERT INTO onboarding_order_capture_reads(capture_id,account_id,cycle,registry_id,observation_id)
 VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5::uuid) ON CONFLICT(capture_id,cycle,registry_id)
 DO UPDATE SET observation_id=excluded.observation_id,read_at=clock_timestamp()`, c.ID, account, c.Cycle, r.RegistryID, r.ObservationID)
		}
		if e != nil {
			return c, e
		}
	}
	var observedNow time.Time
	if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&observedNow); e != nil {
		return c, e
	}
	if p.ObservedAt.After(observedNow.Add(5*time.Minute)) || p.Done && (p.ObservedAt.IsZero() || p.ObservedAt.Before(c.ReadStartedAt)) {
		return c, ErrSessionInvalid
	}
	var readHigh int64
	if e = tx.QueryRow(ctx, `SELECT COALESCE(max(sequence),0) FROM external_order_deliveries WHERE account_id=$1::uuid`, account).Scan(&readHigh); e != nil {
		return c, e
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_order_captures SET cursor_value=$2,revision=revision+1,pages_complete=$3,caught_up_to=$4,latest_refetched=false,high_sequence=NULL,safe_reason='COVERAGE_INCOMPLETE',read_sequence=$5 WHERE id=$1::uuid`, c.ID, p.NextCursor, p.Done, optionalSourceTime(p.ObservedAt), readHigh)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, session, scope)
	if e != nil {
		return c, e
	}
	return c, tx.Commit(ctx)
}
func optionalSourceTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

// FinishCatchup records a trusted reader's latest-detail readback boundary.
// New deliveries invalidate the boundary on the next CaptureStatus call.
func (s *OrderIntake) FinishCatchup(ctx context.Context, actor, session, scope string, revision int64, latestRefetched bool) (OrderCapture, error) {
	var c OrderCapture
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return c, e
	}
	defer rollbackSession(tx)
	d, e := captureOrderScope(ctx, tx, actor, session, scope)
	if e != nil {
		return c, e
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, session, scope)
	if e != nil {
		return c, e
	}
	if c.AccountID != account || c.Revision != revision {
		return c, ErrSessionStale
	}
	var high int64
	if e = tx.QueryRow(ctx, `SELECT COALESCE(max(sequence),0) FROM external_order_deliveries WHERE account_id=$1::uuid`, account).Scan(&high); e != nil {
		return c, e
	}
	missing, e := missingCaptureReads(ctx, tx, c)
	if e != nil {
		return c, e
	}
	if latestRefetched && (!c.PagesComplete || high != c.ReadSequence || missing) {
		return c, ErrSessionStale
	}
	reason := "COVERAGE_INCOMPLETE"
	if c.PagesComplete && latestRefetched {
		reason = "AWAITING_CUTOVER"
	}
	unresolved, e := unresolvedOrderRegistries(ctx, tx, account)
	if e != nil {
		return c, e
	}
	if unresolved {
		reason = "ORDER_RECONCILIATION_REQUIRED"
	}
	pending, e := pendingOrderReceipts(ctx, tx, d.ChannelID)
	if e != nil {
		return c, e
	}
	if pending {
		reason = "PENDING_NATIVE_RECEIPTS"
	}
	ready := reason == "AWAITING_CUTOVER" && latestRefetched
	var sealed any
	if ready {
		sealed = c.ReadSequence
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_order_captures SET high_sequence=$2,revision=revision+1,latest_refetched=$3,safe_reason=$4 WHERE id=$1::uuid`, c.ID, sealed, ready, reason)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, session, scope)
	if e != nil {
		return c, e
	}
	return c, tx.Commit(ctx)
}
func (s *OrderIntake) CaptureStatus(ctx context.Context, actor, session, scope string) (OrderCapture, error) {
	var c OrderCapture
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return c, e
	}
	defer rollbackSession(tx)
	d, e := captureOrderScope(ctx, tx, actor, session, scope)
	if e != nil {
		return c, e
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, session, scope)
	if e != nil {
		return c, e
	}
	var high int64
	if e = tx.QueryRow(ctx, `SELECT COALESCE(max(sequence),0) FROM external_order_deliveries WHERE account_id=$1::uuid`, account).Scan(&high); e != nil {
		return c, e
	}
	if high > c.ReadSequence {
		c.Reason = "NEW_EVENTS_REQUIRE_CATCHUP"
		c.LatestRefetched = false
	}
	missing, e := missingCaptureReads(ctx, tx, c)
	if e != nil {
		return c, e
	}
	if missing && high <= c.ReadSequence {
		c.Reason = "READBACK_REQUIRED"
		c.LatestRefetched = false
	}
	unresolved, e := unresolvedOrderRegistries(ctx, tx, account)
	if e != nil {
		return c, e
	}
	if unresolved {
		c.Reason = "ORDER_RECONCILIATION_REQUIRED"
		c.LatestRefetched = false
		c.HighSequence = nil
	}
	pending, e := pendingOrderReceipts(ctx, tx, d.ChannelID)
	if e != nil {
		return c, e
	}
	if pending {
		c.Reason = "PENDING_NATIVE_RECEIPTS"
		c.LatestRefetched = false
	}
	return c, tx.Commit(ctx)
}

// A delivery-key conflict can commit a registry without a latest observation.
// Keep registry-level blockers independent of observation availability, and use
// the same predicate for boundary sealing and status projection.
func unresolvedOrderRegistries(ctx context.Context, tx pgx.Tx, account string) (bool, error) {
	var unresolved bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM external_order_registry r
 LEFT JOIN external_order_observations o ON o.id=r.latest_observation_id WHERE r.account_id=$1::uuid
 AND (r.disposition='RECONCILE' OR o.id IS NULL OR NOT o.complete OR o.payload->>'order_state'='unknown' OR EXISTS(
 SELECT 1 FROM external_order_history_lines l WHERE l.observation_id=o.id AND (l.line_key LIKE 'unknown:%' OR lower(btrim(COALESCE(l.payload->>'external_status',''))) IN ('','unknown')
 OR o.payload->>'order_state'='open' AND (l.payload->>'fulfilled_quantity' IS NULL OR l.payload->>'cancelled_quantity' IS NULL)))))`, account).Scan(&unresolved)
	return unresolved, e
}

// Native raw receipts can be ACKed before canonical normalization. They remain
// durable, and no catch-up boundary is complete while any requires processing.
func pendingOrderReceipts(ctx context.Context, tx pgx.Tx, channel string) (bool, error) {
	var pending bool
	e := tx.QueryRow(ctx, `SELECT
 EXISTS(SELECT 1 FROM shopify_webhook_receipts WHERE channel_id=$1::uuid AND state<>'processed') OR
 EXISTS(SELECT 1 FROM shopify_order_poll_receipts WHERE channel_id=$1::uuid AND ingestion_status<>'imported') OR
 EXISTS(SELECT 1 FROM woocommerce_webhook_receipts WHERE channel_id=$1::uuid AND state<>'processed') OR
 EXISTS(SELECT 1 FROM woocommerce_order_poll_receipts WHERE channel_id=$1::uuid AND ingestion_status NOT IN ('imported','observed','ignored')) OR
 EXISTS(SELECT 1 FROM lazada_order_receipts WHERE channel_id=$1::uuid AND ingestion_status NOT IN ('processed','imported')) OR
 EXISTS(SELECT 1 FROM lazada_push_orders p JOIN lazada_connections l ON l.seller_id=p.seller_id
        WHERE l.channel_id=$1::uuid AND l.country='vn') OR
 EXISTS(SELECT 1 FROM tiki_order_receipts WHERE channel_id=$1::uuid AND state<>'processed')`, channel).Scan(&pending)
	return pending, e
}

func missingCaptureReads(ctx context.Context, tx pgx.Tx, c OrderCapture) (bool, error) {
	var missing bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM external_order_deliveries d JOIN external_order_registry r ON r.id=d.registry_id
 WHERE d.account_id=$1::uuid AND d.sequence>$2 AND d.sequence<=$3 AND NOT EXISTS(
 SELECT 1 FROM onboarding_order_capture_reads x WHERE x.capture_id=$4::uuid AND x.cycle=$5 AND x.registry_id=d.registry_id AND x.observation_id=r.latest_observation_id))`, c.AccountID, c.CycleLowSequence, c.ReadSequence, c.ID, c.Cycle).Scan(&missing)
	return missing, e
}

// Return exact IDs to refetch outside the transaction for the current cycle.
func (s *OrderIntake) PendingReadbacks(ctx context.Context, actor, session, scope, after string, limit int) ([]string, error) {
	if limit < 1 || limit > 200 || after != "" && !externalOrderID(after) {
		return nil, ErrSessionInvalid
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer rollbackSession(tx)
	d, e := captureOrderScope(ctx, tx, actor, session, scope)
	if e != nil {
		return nil, e
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return nil, e
	}
	c, e := readOrderCapture(ctx, tx, session, scope)
	if e != nil {
		return nil, e
	}
	rows, e := tx.Query(ctx, `SELECT DISTINCT r.external_order_id FROM external_order_deliveries d JOIN external_order_registry r ON r.id=d.registry_id
 WHERE d.account_id=$1::uuid AND d.sequence>$2 AND d.sequence<=$3 AND r.external_order_id>$4
 ORDER BY r.external_order_id LIMIT $5`, account, c.CycleLowSequence, c.TargetSequence, after, limit)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	return ids, tx.Commit(ctx)
}

// ObservationTime uses the same database clock as capture read_started_at.
// It attests when local reading finished, never the native history coverage.
func (s *OrderIntake) ObservationTime(ctx context.Context) (time.Time, error) {
	var at time.Time
	err := s.pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&at)
	return at, err
}
