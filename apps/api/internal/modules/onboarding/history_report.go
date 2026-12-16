package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func historyClassify(o OrderEvidence, registryDisposition string, unresolved []string) (string, string) {
	if !o.LinesComplete || len(o.Lines) == 0 || o.State == "unknown" || registryDisposition == "RECONCILE" {
		return "QUARANTINED", "SOURCE_RECONCILIATION_REQUIRED"
	}
	if o.CreatedAt == nil {
		return "BLOCKED", "ORDER_CREATED_AT_UNVERIFIED"
	}
	closed, open := 0, 0
	unknown := false
	warehouse := o.SourceMetadata["warehouse_code"] != "" || o.SourceMetadata["fulfillment_type"] != "" && o.SourceMetadata["fulfillment_type"] != "seller"
	for _, l := range o.Lines {
		terminal := false
		if l.Fulfilled != nil && l.Cancelled != nil {
			terminal = *l.Fulfilled+*l.Cancelled == l.Quantity
		} else {
			switch strings.ToLower(strings.TrimSpace(l.Status)) {
			case "delivered", "cancelled", "canceled", "complete", "returned":
				terminal = true
			default:
				unknown = true
			}
		}
		if terminal {
			closed++
		} else {
			open++
		}
		if l.SourceMetadata["catalog_link_state"] == "UNVERIFIED" {
			unknown = true
		}
		if m := l.SourceMetadata; m["is_fbl"] == "true" || m["fulfillment_type"] != "" && m["fulfillment_type"] != "seller" || m["warehouse_code"] != "" || m["inventory_type"] != "" {
			warehouse = true
		}
	}
	if unknown {
		return "BLOCKED", "ITEM_EVIDENCE_REQUIRED"
	}
	if open == 0 && closed > 0 {
		return "OBSERVE_ONLY", ""
	}
	if o.State == "closed" {
		return "BLOCKED", "HEADER_ITEM_CONFLICT"
	}
	if closed > 0 {
		return "BLOCKED", "MIXED_OR_PARTIAL_FULFILLMENT"
	}
	for _, l := range o.Lines {
		if l.Fulfilled != nil && *l.Fulfilled > 0 {
			return "BLOCKED", "MIXED_OR_PARTIAL_FULFILLMENT"
		}
	}
	if warehouse {
		return "BLOCKED", "WAREHOUSE_RECONCILIATION_REQUIRED"
	}
	if len(unresolved) > 0 {
		return "BLOCKED", "HISTORICAL_LINE_UNRESOLVED"
	}
	return "AWAITING_RECONCILIATION", "OPEN_OBLIGATION_NOT_ADOPTED"
}

func loadHistoricalOrder(ctx context.Context, tx pgx.Tx, registry string) (HistoricalOrder, error) {
	return loadHistoricalObservation(ctx, tx, registry, "")
}
func loadHistoricalObservation(ctx context.Context, tx pgx.Tx, registry, observation string) (HistoricalOrder, error) {
	out := HistoricalOrder{RegistryID: registry, UnresolvedLines: []string{}, VerifiedLines: map[string]string{}}
	out.Order = &OrderEvidence{Lines: []OrderLineEvidence{}}
	var payload []byte
	var disposition string
	e := tx.QueryRow(ctx, `SELECT COALESCE(r.core_order_id::text,''),COALESCE(o.id::text,''),COALESCE(o.fingerprint,''),COALESCE(o.payload,'{}'::jsonb),r.disposition FROM external_order_registry r LEFT JOIN external_order_observations o ON o.registry_id=r.id AND o.id=COALESCE(NULLIF($2,'')::uuid,r.latest_observation_id) WHERE r.id=$1::uuid`, registry, observation).Scan(&out.CoreOrderID, &out.ObservationID, &out.Fingerprint, &payload, &disposition)
	if e != nil {
		return out, e
	}
	if e = json.Unmarshal(payload, out.Order); e != nil {
		return out, e
	}
	if out.Order.Lines == nil {
		out.Order.Lines = []OrderLineEvidence{}
	}
	if out.ObservationID == "" {
		out.Order = nil
		out.Classification, out.Reason = "QUARANTINED", "LATEST_OBSERVATION_MISSING"
		return out, nil
	}
	rows, e := tx.Query(ctx, `SELECT h.line_key,COALESCE(manual.variant_id::text,''),COALESCE((SELECT CASE WHEN count(*)=1 THEN min(l.variant_id::text) END FROM external_order_registry r JOIN external_order_accounts a ON a.id=r.account_id JOIN channel_listings l ON l.channel_id=a.channel_id JOIN product_variants v ON v.id=l.variant_id LEFT JOIN tiki_listing_metadata tm ON tm.listing_id=l.id
 WHERE r.id=$1::uuid AND listing_identity_verified(l.id)
 AND COALESCE(h.payload->'source_metadata'->>'catalog_link_state','')<>'UNVERIFIED'
 AND ((COALESCE(h.payload->>'external_variant_id','')<>'' AND l.external_variant_id=h.payload->>'external_variant_id' AND (COALESCE(h.payload->>'external_product_id','')='' OR l.external_product_id=h.payload->>'external_product_id'))
 OR (COALESCE(h.payload->>'external_variant_id','')='' AND l.external_sku=v.sku AND l.external_sku=h.payload->>'external_sku'))
 AND (COALESCE(h.payload->>'external_sku','')='' OR CASE WHEN a.platform='tiki' THEN tm.tiki_sku ELSE l.external_sku END=h.payload->>'external_sku')
),'') FROM external_order_history_lines h LEFT JOIN historical_order_line_links manual ON manual.observation_id=h.observation_id AND manual.line_key=h.line_key WHERE h.observation_id=$2::uuid ORDER BY h.line_key`, registry, out.ObservationID)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var line, manual, mapped string
		if e = rows.Scan(&line, &manual, &mapped); e != nil {
			return out, e
		}
		if manual != "" {
			mapped = manual
		}
		if mapped == "" {
			out.UnresolvedLines = append(out.UnresolvedLines, line)
		} else {
			out.VerifiedLines[line] = mapped
		}
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	out.Classification, out.Reason = historyClassify(*out.Order, disposition, out.UnresolvedLines)
	return out, nil
}

func (s *HistoricalOrderImportService) HistoryReport(ctx context.Context, actor, session, job, shop, after string, limit int) (HistoricalReport, error) {
	out := HistoricalReport{Coverage: []HistoricalCoverage{}, Orders: []HistoricalOrder{}}
	if !validActorShop(actor, shop) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(job) || after != "" && !sessionUUID.MatchString(after) || limit < 1 || limit > 100 {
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
	if e = authorizeSession(ctx, tx, actor, shop, false); e != nil {
		return out, e
	}
	var exists bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_sessions WHERE id=$1::uuid AND shop_id=$2::uuid)`, session, shop).Scan(&exists); e != nil {
		return out, e
	}
	if !exists {
		return out, ErrSessionNotFound
	}
	out.Job, e = historyJob(ctx, tx, session, job)
	if e != nil {
		return out, e
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM onboarding_history_job_orders WHERE job_id=$1::uuid`, job).Scan(&out.TotalOrders); e != nil {
		return out, e
	}
	rows, e := tx.Query(ctx, `SELECT covered_from,covered_to,source_complete,safe_reason,order_count FROM onboarding_history_pages WHERE job_id=$1::uuid ORDER BY recorded_at,input_cursor_hash`, job)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var c HistoricalCoverage
		if e = rows.Scan(&c.From, &c.To, &c.Complete, &c.Reason, &c.Count); e != nil {
			rows.Close()
			return out, e
		}
		out.Coverage = append(out.Coverage, c)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	rows, e = tx.Query(ctx, `SELECT registry_id::text FROM onboarding_history_job_orders WHERE job_id=$1::uuid AND ($2='' OR registry_id>NULLIF($2,'')::uuid) ORDER BY registry_id LIMIT $3`, job, after, limit+1)
	if e != nil {
		return out, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return out, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	if len(ids) > limit {
		out.NextAfter = ids[limit-1]
		ids = ids[:limit]
	}
	for _, id := range ids {
		o, err := loadHistoricalOrder(ctx, tx, id)
		if err != nil {
			return out, err
		}
		out.Orders = append(out.Orders, o)
	}
	return out, tx.Commit(ctx)
}

func (s *HistoricalOrderImportService) LinkHistoricalLine(ctx context.Context, actor, session, registry string, in HistoricalLineLinkInput) (HistoricalOrder, error) {
	var zero HistoricalOrder
	in.Reason = strings.TrimSpace(in.Reason)
	if !validActorShop(actor, in.ShopID) || !sessionUUID.MatchString(session) || !sessionUUID.MatchString(registry) || !sessionUUID.MatchString(in.ObservationID) || !sessionUUID.MatchString(in.VariantID) || !sessionDigest.MatchString(in.EvidenceFingerprint) || !in.Confirmed || utf8.RuneCountInString(in.Reason) < 1 || utf8.RuneCountInString(in.Reason) > 500 || len(in.LineKey) < 1 || len(in.LineKey) > 150 {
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
	if e = authorizeSession(ctx, tx, actor, in.ShopID, true); e != nil {
		return zero, e
	}
	var scope string
	e = tx.QueryRow(ctx, `SELECT j.scope_id::text FROM onboarding_history_job_orders jo JOIN onboarding_history_jobs j ON j.id=jo.job_id JOIN onboarding_sessions se ON se.id=j.session_id JOIN external_order_registry r ON r.id=jo.registry_id JOIN external_order_accounts a ON a.id=r.account_id JOIN onboarding_scopes sc ON sc.id=j.scope_id WHERE j.session_id=$1::uuid AND jo.registry_id=$2::uuid AND se.shop_id=$3::uuid AND a.shop_id=se.shop_id AND a.channel_id=sc.channel_id LIMIT 1`, session, registry, in.ShopID).Scan(&scope)
	if errors.Is(e, pgx.ErrNoRows) {
		return zero, ErrSessionNotFound
	}
	if e != nil {
		return zero, e
	}
	if _, e = captureOrderScope(ctx, tx, actor, session, scope); e != nil {
		return zero, e
	}
	var observation, fp string
	if e = tx.QueryRow(ctx, `SELECT COALESCE(r.latest_observation_id::text,''),COALESCE(o.fingerprint,'') FROM external_order_registry r LEFT JOIN external_order_observations o ON o.id=r.latest_observation_id WHERE r.id=$1::uuid FOR UPDATE OF r`, registry).Scan(&observation, &fp); e != nil {
		return zero, e
	}
	if observation != in.ObservationID || fp != in.EvidenceFingerprint {
		return zero, ErrSessionStale
	}
	var lineExists, targetExists bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM external_order_history_lines l WHERE observation_id=$1::uuid AND line_key=$2 AND external_line_id IS NOT NULL AND line_key LIKE 'native:%' AND (SELECT count(*) FROM external_order_history_lines other WHERE other.observation_id=l.observation_id AND other.external_line_id=l.external_line_id)=1),EXISTS(SELECT 1 FROM product_variants WHERE id=$3::uuid AND is_active)`, observation, in.LineKey, in.VariantID).Scan(&lineExists, &targetExists); e != nil {
		return zero, e
	}
	if !lineExists || !targetExists {
		return zero, ErrSessionInvalid
	}
	inserted, e := tx.Exec(ctx, `INSERT INTO historical_order_line_links(registry_id,observation_id,line_key,variant_id,actor_id,reason,evidence_fingerprint) VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5::uuid,$6,$7) ON CONFLICT(observation_id,line_key) DO NOTHING`, registry, observation, in.LineKey, in.VariantID, actor, in.Reason, fp)
	if e != nil {
		return zero, e
	}
	var variant, reason string
	if e = tx.QueryRow(ctx, `SELECT variant_id::text,reason FROM historical_order_line_links WHERE observation_id=$1::uuid AND line_key=$2`, observation, in.LineKey).Scan(&variant, &reason); e != nil {
		return zero, e
	}
	if variant != in.VariantID || reason != in.Reason {
		return zero, ErrSessionConflict
	}
	// This reviewed label does not mutate live mapping, clear a registry conflict,
	// infer stock obligations or enable activation/takeover.
	var revision int64
	if e = tx.QueryRow(ctx, `SELECT revision FROM onboarding_sessions WHERE id=$1::uuid`, session).Scan(&revision); e != nil {
		return zero, e
	}
	if inserted.RowsAffected() == 1 {
		if e = sessionAudit(ctx, tx, session, scope, actor, "HISTORICAL_LINE_VERIFIED", revision, ""); e != nil {
			return zero, e
		}
	}
	out, e := loadHistoricalOrder(ctx, tx, registry)
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
