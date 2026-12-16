package onboarding

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UnifiedOrderService struct{ pool *pgxpool.Pool }

func NewUnifiedOrderService(pool *pgxpool.Pool) *UnifiedOrderService {
	return &UnifiedOrderService{pool}
}

func unifiedFilter(f UnifiedFilter) (UnifiedFilter, error) {
	if !sessionUUID.MatchString(f.ShopID) || f.ChannelID != "" && !sessionUUID.MatchString(f.ChannelID) || f.SessionID != "" && !sessionUUID.MatchString(f.SessionID) || len(f.Status) > 64 || len(f.ChannelCode) > 32 || len(f.SKU) > 128 || len(f.Query) > 128 || len(f.Cursor) > 2048 {
		return f, ErrSessionInvalid
	}
	if f.State != "" && f.State != "open" && f.State != "closed" && f.State != "unknown" {
		return f, ErrSessionInvalid
	}
	if f.Kind != "" && f.Kind != "history" && f.Kind != "core_with_history" && f.Kind != "live" && f.Kind != "pos" {
		return f, ErrSessionInvalid
	}
	if f.From != nil && f.To != nil && !f.To.After(*f.From) {
		return f, ErrSessionInvalid
	}
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.Limit < 1 || f.Limit > 100 {
		return f, ErrSessionInvalid
	}
	f.SKU = strings.TrimSpace(f.SKU)
	f.Query = strings.TrimSpace(f.Query)
	return f, nil
}
func unifiedAuthorize(ctx context.Context, tx pgx.Tx, actor, shop string, write bool) (bool, error) {
	if !validActorShop(actor, shop) {
		return false, ErrSessionInvalid
	}
	var count int
	var matches bool
	if e := tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(id=$1::uuid),false) FROM shops`, shop).Scan(&count, &matches); e != nil {
		return false, e
	}
	if count != 1 {
		return false, ErrSingleShop
	}
	if !matches {
		return false, ErrSessionForbidden
	}
	var role string
	var manage bool
	e := tx.QueryRow(ctx, `SELECT u.role,m.can_manage FROM users u JOIN onboarding_shop_memberships m ON m.user_id=u.id WHERE u.id=$1::uuid AND u.is_active AND m.shop_id=$2::uuid AND m.revoked_at IS NULL`, actor, shop).Scan(&role, &manage)
	if errors.Is(e, pgx.ErrNoRows) {
		return false, ErrSessionForbidden
	}
	if e != nil {
		return false, e
	}
	allowed := role == "ADMIN" && manage
	if role != "ADMIN" && role != "STAFF" || write && !allowed {
		return false, ErrSessionForbidden
	}
	// Core operation roles remain ADMIN/STAFF as on the existing Orders APIs.
	// can_manage is reserved for onboarding verification, not POS sales rights.
	return true, nil
}
func (s *UnifiedOrderService) read(ctx context.Context, actor, shop string) (pgx.Tx, bool, string, error) {
	if s == nil || s.pool == nil {
		return nil, false, "", ErrSessionUnavailable
	}
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return nil, false, "", e
	}
	manage, e := unifiedAuthorize(ctx, tx, actor, shop, false)
	if e != nil {
		rollbackSession(tx)
		return nil, false, "", e
	}
	var epoch string
	e = tx.QueryRow(ctx, `SELECT count(*)::text FROM unified_order_changes`).Scan(&epoch)
	if e != nil {
		rollbackSession(tx)
		return nil, false, "", e
	}
	return tx, manage, epoch, nil
}

const unifiedProjection = `WITH rows AS(SELECT u.*,
 CASE WHEN has_history AND owned THEN 'core_with_history' WHEN has_history THEN 'history' WHEN channel_code='pos' THEN 'pos' ELSE 'live' END AS kind,
 CASE WHEN owned THEN CASE WHEN status IN ('delivered','cancelled') THEN 'closed' ELSE 'open' END ELSE COALESCE(latest_payload->>'order_state','unknown') END AS order_state
 FROM unified_order_rows u WHERE owned OR has_history) `

func unifiedWhere(f UnifiedFilter) (string, []any) {
	args := []any{f.ShopID}
	clauses := []string{`shop_id=$1::uuid`}
	add := func(clause string, v any) {
		args = append(args, v)
		clauses = append(clauses, fmt.Sprintf(clause, len(args)))
	}
	if f.ChannelID != "" {
		add(`channel_id=$%d::uuid`, f.ChannelID)
	}
	if f.ChannelCode != "" {
		add(`channel_code=$%d`, f.ChannelCode)
	}
	if f.SessionID != "" {
		add(`EXISTS(SELECT 1 FROM onboarding_history_job_orders jo JOIN onboarding_history_jobs j ON j.id=jo.job_id WHERE jo.registry_id=rows.registry_id AND j.session_id=$%d::uuid)`, f.SessionID)
	}
	if f.Status != "" {
		add(`status=$%d`, f.Status)
	}
	if f.State != "" {
		add(`order_state=$%d`, f.State)
	}
	if f.Kind != "" {
		add(`kind=$%d`, f.Kind)
	}
	if f.From != nil {
		add(`source_date >= $%d`, *f.From)
	}
	if f.To != nil {
		add(`source_date < $%d`, *f.To)
	}
	if f.Query != "" {
		add(`(position(lower($%[1]d) in lower(reference))>0 OR position(lower($%[1]d) in lower(external_order_id))>0)`, f.Query)
	}
	if f.SKU != "" {
		add(`(
 EXISTS(SELECT 1 FROM order_items oi JOIN unified_sku_aliases sa ON sa.variant_id=oi.variant_id WHERE oi.order_id=rows.core_order_id AND position(lower($%[1]d) in lower(sa.sku))>0)
 OR EXISTS(SELECT 1 FROM external_order_history_lines l WHERE l.observation_id IN(rows.commercial_observation_id,rows.latest_observation_id) AND (position(lower($%[1]d) in lower(COALESCE(l.payload->>'external_sku','')))>0 OR position(lower($%[1]d) in lower(COALESCE(l.payload->>'external_listing_id','')))>0))
 OR EXISTS(SELECT 1 FROM historical_order_line_links link JOIN unified_sku_aliases sa ON sa.variant_id=link.variant_id WHERE link.observation_id=rows.commercial_observation_id AND position(lower($%[1]d) in lower(sa.sku))>0)
 OR EXISTS(SELECT 1 FROM external_order_history_lines l JOIN channel_listings cl ON cl.channel_id=rows.channel_id AND cl.external_variant_id=l.payload->>'external_variant_id' JOIN unified_sku_aliases sa ON sa.variant_id=cl.variant_id WHERE l.observation_id=rows.commercial_observation_id AND (COALESCE(l.payload->>'external_product_id','')='' OR cl.external_product_id=l.payload->>'external_product_id') AND COALESCE(l.payload->'source_metadata'->>'catalog_link_state','')<>'UNVERIFIED' AND (COALESCE(l.payload->>'external_sku','')='' OR CASE WHEN rows.channel_code='tiki' THEN (SELECT tiki_sku FROM tiki_listing_metadata tm WHERE tm.listing_id=cl.id) ELSE cl.external_sku END=l.payload->>'external_sku') AND listing_identity_verified(cl.id) AND position(lower($%[1]d) in lower(sa.sku))>0)
)`, f.SKU)
	}
	return strings.Join(clauses, " AND "), args
}

const unifiedSelect = `id::text,COALESCE(core_order_id::text,''),COALESCE(registry_id::text,''),shop_id::text,COALESCE(channel_id::text,''),channel_code,external_order_id,reference,source_date,kind,order_state,status,payment_status,fulfillment_status,currency,total_amount::text,amount_source,source_reason,owned`

type unifiedScanner interface{ Scan(...any) error }

func scanUnified(row unifiedScanner, manage bool) (UnifiedOrder, error) {
	var o UnifiedOrder
	var owned bool
	e := row.Scan(&o.ID, &o.CoreOrderID, &o.RegistryID, &o.ShopID, &o.ChannelID, &o.ChannelCode, &o.ExternalOrderID, &o.Reference, &o.SourceDate, &o.Kind, &o.State, &o.Status, &o.PaymentStatus, &o.FulfillmentStatus, &o.Currency, &o.TotalAmount, &o.AmountSource, &o.SourceReason, &owned)
	o.Href = "/orders/" + o.ID
	o.CanOperate = owned && manage
	if o.CanOperate {
		o.CommandOrderID = o.CoreOrderID
	}
	return o, e
}

type unifiedCursor struct {
	Epoch, Scope, ID string
	At               time.Time
}

func unifiedScope(actor string, f UnifiedFilter) string {
	f.Cursor = ""
	f.Revision = ""
	f.Limit = 0
	return sessionHash([]any{actor, f})
}

func unifiedSummary(ctx context.Context, tx pgx.Tx, f UnifiedFilter, epoch string) (UnifiedSummary, error) {
	out := UnifiedSummary{Revision: epoch, Money: []UnifiedMoney{}, Coverage: []UnifiedCoverage{}}
	where, args := unifiedWhere(f)
	// Closed observed orders do not become errors merely because they have no
	// Core owner. Open historical obligations still require task23 reconciliation.
	e := tx.QueryRow(ctx, unifiedProjection+`SELECT count(*),count(*) FILTER(WHERE has_history),count(*) FILTER(WHERE owned),count(*) FILTER(WHERE order_state='open'),count(*) FILTER(WHERE disposition='RECONCILE' OR NOT owned AND (
 order_state<>'closed' OR latest_observation_id IS NULL OR COALESCE((latest_payload->>'lines_complete')::boolean,false)=false OR latest_payload->>'external_created_at' IS NULL
 OR jsonb_array_length(COALESCE(latest_payload->'lines','[]'::jsonb))=0
 OR EXISTS(SELECT 1 FROM jsonb_array_elements(COALESCE(latest_payload->'lines','[]'::jsonb)) item WHERE
 COALESCE(item->'source_metadata'->>'catalog_link_state','')='UNVERIFIED' OR
 CASE WHEN item->>'fulfilled_quantity' IS NOT NULL AND item->>'cancelled_quantity' IS NOT NULL
 THEN (item->>'fulfilled_quantity')::numeric+(item->>'cancelled_quantity')::numeric<>(item->>'quantity')::numeric
 ELSE lower(btrim(COALESCE(item->>'external_status',''))) NOT IN ('delivered','cancelled','canceled','complete','returned') END)
 )) FROM rows WHERE `+where, args...).Scan(&out.TotalCount, &out.HistoryCount, &out.CoreCount, &out.OpenCount, &out.BlockedCount)
	if e != nil {
		return out, e
	}
	rows, e := tx.Query(ctx, unifiedProjection+`SELECT currency,COALESCE(sum(total_amount),0)::text,count(total_amount),count(*) FILTER(WHERE total_amount IS NULL) FROM rows WHERE `+where+` GROUP BY currency ORDER BY currency`, args...)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var b UnifiedMoney
		if e = rows.Scan(&b.Currency, &b.TotalAmount, &b.KnownCount, &b.UnknownCount); e != nil {
			rows.Close()
			return out, e
		}
		out.Money = append(out.Money, b)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	// Coverage is scoped by shop/channel/session/date. SKU/status filters do not
	// manufacture narrower API coverage, and requested windows remain visible.
	rows, e = tx.Query(ctx, `SELECT j.id::text,j.session_id::text,j.scope_id::text,sc.channel_id::text,j.status,j.safe_reason,j.orders_from,j.orders_to,j.source_capabilities FROM onboarding_history_jobs j JOIN onboarding_sessions s ON s.id=j.session_id JOIN onboarding_scopes sc ON sc.id=j.scope_id JOIN channels ch ON ch.id=sc.channel_id WHERE s.shop_id=$1::uuid AND ($2='' OR sc.channel_id=NULLIF($2,'')::uuid) AND ($3='' OR j.session_id=NULLIF($3,'')::uuid) AND ($4='' OR ch.code=$4) AND ($5::timestamptz IS NULL OR j.orders_to>$5) AND ($6::timestamptz IS NULL OR j.orders_from<$6) ORDER BY j.created_at,j.id LIMIT 201`, f.ShopID, f.ChannelID, f.SessionID, f.ChannelCode, f.From, f.To)
	if e != nil {
		return out, e
	}
	jobs := []UnifiedCoverage{}
	for rows.Next() {
		var c UnifiedCoverage
		c.Observed = []HistoricalCoverage{}
		if e = rows.Scan(&c.JobID, &c.SessionID, &c.ScopeID, &c.ChannelID, &c.Status, &c.Reason, &c.RequestedFrom, &c.RequestedTo, &c.Capabilities); e != nil {
			rows.Close()
			return out, e
		}
		jobs = append(jobs, c)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	if len(jobs) > 200 {
		return out, ErrSessionInvalid
	}
	for _, j := range jobs {
		rs, err := tx.Query(ctx, `SELECT covered_from,covered_to,source_complete,safe_reason,order_count FROM onboarding_history_pages WHERE job_id=$1::uuid ORDER BY recorded_at,input_cursor_hash`, j.JobID)
		if err != nil {
			return out, err
		}
		for rs.Next() {
			var c HistoricalCoverage
			if e = rs.Scan(&c.From, &c.To, &c.Complete, &c.Reason, &c.Count); e != nil {
				rs.Close()
				return out, e
			}
			j.Observed = append(j.Observed, c)
		}
		e = rs.Err()
		rs.Close()
		if e != nil {
			return out, e
		}
		out.Coverage = append(out.Coverage, j)
	}
	return out, nil
}

func (s *UnifiedOrderService) ListUnified(ctx context.Context, actor string, f UnifiedFilter) (UnifiedOrderPage, error) {
	out := UnifiedOrderPage{Orders: []UnifiedOrder{}}
	f, e := unifiedFilter(f)
	if e != nil {
		return out, e
	}
	tx, manage, epoch, e := s.read(ctx, actor, f.ShopID)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	if f.Revision != "" && f.Revision != epoch {
		return out, ErrSessionStale
	}
	where, args := unifiedWhere(f)
	if f.Cursor != "" {
		var c unifiedCursor
		b, err := base64.RawURLEncoding.DecodeString(f.Cursor)
		if err != nil || json.Unmarshal(b, &c) != nil || !sessionUUID.MatchString(c.ID) || c.At.IsZero() || c.Scope != unifiedScope(actor, f) {
			return out, ErrSessionInvalid
		}
		if c.Epoch != epoch {
			return out, ErrSessionStale
		}
		args = append(args, c.At, c.ID)
		where += fmt.Sprintf(` AND (source_date,id)<($%d::timestamptz,$%d::uuid)`, len(args)-1, len(args))
	}
	args = append(args, f.Limit+1)
	rows, e := tx.Query(ctx, unifiedProjection+`SELECT `+unifiedSelect+` FROM rows WHERE `+where+fmt.Sprintf(` ORDER BY source_date DESC,id DESC LIMIT $%d`, len(args)), args...)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		o, err := scanUnified(rows, manage)
		if err != nil {
			rows.Close()
			return out, err
		}
		out.Orders = append(out.Orders, o)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	if len(out.Orders) > f.Limit {
		out.Orders = out.Orders[:f.Limit]
		last := out.Orders[len(out.Orders)-1]
		raw, _ := json.Marshal(unifiedCursor{epoch, unifiedScope(actor, f), last.ID, last.SourceDate})
		out.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	out.Summary, e = unifiedSummary(ctx, tx, f, epoch)
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
func (s *UnifiedOrderService) SummaryUnified(ctx context.Context, actor string, f UnifiedFilter) (UnifiedSummary, error) {
	f, e := unifiedFilter(f)
	if e != nil {
		return UnifiedSummary{}, e
	}
	tx, _, epoch, e := s.read(ctx, actor, f.ShopID)
	if e != nil {
		return UnifiedSummary{}, e
	}
	defer rollbackSession(tx)
	if f.Revision != "" && f.Revision != epoch {
		return UnifiedSummary{}, ErrSessionStale
	}
	out, e := unifiedSummary(ctx, tx, f, epoch)
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}

func (s *UnifiedOrderService) ExportUnified(ctx context.Context, actor string, f UnifiedFilter, w io.Writer) error {
	f, e := unifiedFilter(f)
	if e != nil {
		return e
	}
	tx, manage, epoch, e := s.read(ctx, actor, f.ShopID)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	if f.Revision != "" && f.Revision != epoch {
		return ErrSessionStale
	}
	where, args := unifiedWhere(f)
	var count int64
	if e = tx.QueryRow(ctx, unifiedProjection+`SELECT count(*) FROM rows WHERE `+where, args...).Scan(&count); e != nil {
		return e
	}
	if count > 10000 {
		return ErrSessionInvalid
	}
	rows, e := tx.Query(ctx, unifiedProjection+`SELECT `+unifiedSelect+` FROM rows WHERE `+where+` ORDER BY source_date DESC,id DESC`, args...)
	if e != nil {
		return e
	}
	defer rows.Close()
	writer := csv.NewWriter(w)
	if e = writer.Write([]string{"logical_id", "reference", "external_order_id", "channel", "source_date", "kind", "state", "status", "currency", "total_amount", "amount_source", "dataset_revision"}); e != nil {
		return e
	}
	for rows.Next() {
		o, err := scanUnified(rows, manage)
		if err != nil {
			return err
		}
		amount := ""
		if o.TotalAmount != nil {
			amount = *o.TotalAmount
		}
		record := []string{o.ID, o.Reference, o.ExternalOrderID, o.ChannelCode, o.SourceDate.UTC().Format(time.RFC3339Nano), o.Kind, o.State, o.Status, o.Currency, amount, o.AmountSource, epoch}
		for i, v := range record {
			if strings.HasPrefix(v, "=") || strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "@") || strings.HasPrefix(v, "\t") || strings.HasPrefix(v, "\r") {
				record[i] = "'" + v
			}
		}
		if e = writer.Write(record); e != nil {
			return e
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	writer.Flush()
	if e = writer.Error(); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

var _ UnifiedOrders = (*UnifiedOrderService)(nil)
