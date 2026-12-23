package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func (s *UnifiedOrderService) DetailUnified(ctx context.Context, actor, shop, id string) (UnifiedOrderDetail, error) {
	var out UnifiedOrderDetail
	if !sessionUUID.MatchString(id) {
		return out, ErrSessionInvalid
	}
	tx, manage, epoch, e := s.read(ctx, actor, shop)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	var canonical string
	e = tx.QueryRow(ctx, `SELECT id::text FROM unified_order_ids WHERE id=$1::uuid UNION ALL SELECT canonical_id::text FROM unified_order_redirects WHERE alias_id=$1::uuid`, id).Scan(&canonical)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionNotFound
	}
	if e != nil {
		return out, e
	}
	out.Order, e = scanUnified(tx.QueryRow(ctx, unifiedProjection+`SELECT `+unifiedSelect+` FROM rows WHERE id=$1::uuid AND shop_id=$2::uuid`, canonical, shop), manage)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionNotFound
	}
	if e != nil {
		return out, e
	}
	out.Revision = epoch
	out.Verification = UnifiedVerification{Lines: []UnifiedLinePermission{}, Reason: "NO_HISTORY"}
	if out.Order.CoreOrderID != "" {
		core, err := orders.ReadSnapshot(ctx, tx, out.Order.CoreOrderID)
		if err != nil {
			return out, err
		}
		out.Core = &core
	}
	if out.Order.RegistryID != "" {
		var commercial string
		var latest []byte
		e = tx.QueryRow(ctx, `SELECT COALESCE(commercial_observation_id::text,''),latest_payload FROM unified_order_rows WHERE id=$1::uuid`, canonical).Scan(&commercial, &latest)
		if e != nil {
			return out, e
		}
		if len(latest) > 0 {
			out.Latest = &OrderEvidence{}
			if e = json.Unmarshal(latest, out.Latest); e != nil {
				return out, e
			}
		}
		if commercial != "" {
			c, err := loadHistoricalObservation(ctx, tx, out.Order.RegistryID, commercial)
			if err != nil {
				return out, err
			}
			out.Commercial = &c
		}
		e = tx.QueryRow(ctx, `SELECT j.session_id::text FROM onboarding_history_job_orders jo JOIN onboarding_history_jobs j ON j.id=jo.job_id WHERE jo.registry_id=$1::uuid ORDER BY j.created_at,j.id LIMIT 1`, out.Order.RegistryID).Scan(&out.HistorySessionID)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return out, e
		}
		out.Verification, out.HistoryLinkURL, e = unifiedVerification(ctx, tx, actor, out.Order.RegistryID, out.Order.ChannelID)
		if e != nil {
			return out, e
		}
	}
	return out, tx.Commit(ctx)
}
func (s *UnifiedOrderService) ResolveUnified(ctx context.Context, actor, shop, core, registry string) (UnifiedOrder, error) {
	var out UnifiedOrder
	if (core == "") == (registry == "") || core != "" && !sessionUUID.MatchString(core) || registry != "" && !sessionUUID.MatchString(registry) {
		return out, ErrSessionInvalid
	}
	tx, manage, _, e := s.read(ctx, actor, shop)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	out, e = scanUnified(tx.QueryRow(ctx, unifiedProjection+`SELECT `+unifiedSelect+` FROM rows WHERE shop_id=$1::uuid AND (($2<>'' AND core_order_id=NULLIF($2,'')::uuid) OR ($3<>'' AND registry_id=NULLIF($3,'')::uuid))`, shop, core, registry), manage)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionNotFound
	}
	if e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}

func (s *UnifiedOrderService) AuthorizeOrderCommand(ctx context.Context, actor, kind, id string) error {
	if s == nil || s.pool == nil {
		return ErrSessionUnavailable
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollbackSession(tx)
	var shop string
	admin := strings.HasSuffix(kind, "_admin")
	kind = strings.TrimSuffix(kind, "_admin")
	switch kind {
	case "create":
		e = tx.QueryRow(ctx, `SELECT min(id::text) FROM shops HAVING count(*)=1`).Scan(&shop)
	case "order":
		if !sessionUUID.MatchString(id) {
			return ErrSessionInvalid
		}
		e = tx.QueryRow(ctx, `SELECT COALESCE(o.shop_id,(SELECT min(id::text)::uuid FROM shops HAVING count(*)=1))::text FROM orders o WHERE o.id=$1::uuid`, id).Scan(&shop)
	case "return":
		if !sessionUUID.MatchString(id) {
			return ErrSessionInvalid
		}
		e = tx.QueryRow(ctx, `SELECT COALESCE(o.shop_id,(SELECT min(id::text)::uuid FROM shops HAVING count(*)=1))::text FROM order_returns r JOIN orders o ON o.id=r.order_id WHERE r.id=$1::uuid`, id).Scan(&shop)
	case "channel":
		if !sessionUUID.MatchString(id) {
			return ErrSessionInvalid
		}
		e = tx.QueryRow(ctx, `SELECT shop_id::text FROM channels WHERE id=$1::uuid`, id).Scan(&shop)
	case "shopify_receipt":
		if !sessionUUID.MatchString(id) {
			return ErrSessionInvalid
		}
		// RequeueWebhook accepts either source. Resolve the exact receipt, never
		// infer its owner from the current connection or the sole shop. A UUID
		// present in both sources is ambiguous and must not reach the worker.
		e = tx.QueryRow(ctx, `SELECT min(shop_id::text) FROM (
 SELECT r.shop_id,c.id IS NOT NULL AND native.id IS NOT NULL AS valid FROM shopify_webhook_receipts r LEFT JOIN channels c ON c.id=r.channel_id AND c.shop_id=r.shop_id AND c.code='shopify'
 LEFT JOIN shopify_connections native ON native.channel_id=c.id AND native.shop_id=r.shop_id AND native.shop_domain=r.shop_domain WHERE r.id=$1::uuid
 UNION ALL
 SELECT c.shop_id,c.id IS NOT NULL AND native.id IS NOT NULL AS valid FROM shopify_order_poll_receipts r LEFT JOIN channels c ON c.id=r.channel_id AND c.code='shopify'
 LEFT JOIN shopify_connections native ON native.channel_id=c.id AND native.shop_id=c.shop_id WHERE r.id=$1::uuid
) receipts HAVING count(*)=1 AND bool_and(valid)`, id).Scan(&shop)
	case "inbound_event":
		if !sessionUUID.MatchString(id) {
			return ErrSessionInvalid
		}
		// The dev simulator retry alias must not reprocess a real channel's event.
		e = tx.QueryRow(ctx, `SELECT e.shop_id::text FROM inbound_order_events e JOIN channels c ON c.id=e.channel_id AND c.shop_id=e.shop_id WHERE e.id=$1::uuid AND c.environment='simulated'`, id).Scan(&shop)
	default:
		return ErrSessionInvalid
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrSessionNotFound
	}
	if e != nil {
		return e
	}
	// Authorization is also checked by command middleware on legacy Core IDs;
	// no read-only logical UUID can be used to reach a business writer.
	if e = authorizeSession(ctx, tx, actor, shop, false); e != nil {
		return e
	}
	if admin {
		var role string
		if e = tx.QueryRow(ctx, `SELECT role FROM users WHERE id=$1::uuid`, actor).Scan(&role); e != nil {
			return e
		}
		if role != "ADMIN" {
			return ErrSessionForbidden
		}
	}
	return tx.Commit(ctx)
}
