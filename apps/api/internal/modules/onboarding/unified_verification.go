package onboarding

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func unifiedVerification(ctx context.Context, tx pgx.Tx, actor, registry, channel string) (UnifiedVerification, string, error) {
	out := UnifiedVerification{RegistryID: registry, Lines: []UnifiedLinePermission{}, Reason: "NO_HISTORY"}
	if registry == "" {
		return out, "", nil
	}
	var eligibleActor bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users u JOIN onboarding_shop_memberships m ON m.user_id=u.id JOIN external_order_accounts a ON a.shop_id=m.shop_id JOIN external_order_registry r ON r.account_id=a.id WHERE u.id=$1::uuid AND u.is_active AND u.role='ADMIN' AND m.can_manage AND m.revoked_at IS NULL AND r.id=$2::uuid)`, actor, registry).Scan(&eligibleActor); e != nil {
		return out, "", e
	}
	var session string
	e := tx.QueryRow(ctx, `SELECT j.session_id::text FROM onboarding_history_job_orders jo JOIN onboarding_history_jobs j ON j.id=jo.job_id JOIN onboarding_sessions se ON se.id=j.session_id JOIN onboarding_scopes sc ON sc.id=j.scope_id JOIN channels ch ON ch.id=sc.channel_id
 WHERE jo.registry_id=$1::uuid AND ch.id=$2::uuid AND ch.status='connected' AND se.status<>'CANCELLED' AND se.expires_at>clock_timestamp() AND sc.released_at IS NULL
 AND sc.connection_generation=onboarding_current_generation(ch.id) AND sc.environment=ch.environment AND sc.shop_identity=CASE ch.code
 WHEN 'shopify' THEN (SELECT shop_gid||'|'||shop_domain FROM shopify_connections WHERE channel_id=ch.id AND uninstalled_at IS NULL)
 WHEN 'woocommerce' THEN (SELECT store_origin||'|'||site_url FROM woocommerce_connections WHERE channel_id=ch.id AND connection_status='connected')
 WHEN 'lazada' THEN (SELECT seller_id||'|'||country FROM lazada_connections WHERE channel_id=ch.id AND status='connected')
 WHEN 'tiki' THEN (SELECT seller_id||'|'||sid||'|'||credential_fingerprint FROM tiki_connections WHERE channel_id=ch.id AND status='connected') END
 ORDER BY j.created_at DESC,j.id DESC LIMIT 1`, registry, channel).Scan(&session)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return out, "", e
	}
	if !eligibleActor {
		out.Reason = "HISTORY_VERIFY_FORBIDDEN"
	} else if session == "" {
		out.Reason = "SOURCE_RESCAN_REQUIRED"
	} else {
		out.Reason = ""
		out.SessionID = session
	}
	var observation, fingerprint string
	if e = tx.QueryRow(ctx, `SELECT COALESCE(o.id::text,''),COALESCE(o.fingerprint,'') FROM external_order_registry r LEFT JOIN external_order_observations o ON o.id=r.latest_observation_id WHERE r.id=$1::uuid`, registry).Scan(&observation, &fingerprint); e != nil {
		return out, "", e
	}
	out.ObservationID, out.Fingerprint = observation, fingerprint
	if observation == "" {
		out.Reason = "LATEST_OBSERVATION_MISSING"
		return out, "", nil
	}
	rows, e := tx.Query(ctx, `SELECT l.line_key,l.external_line_id IS NOT NULL AND l.line_key LIKE 'native:%' AND count(*) OVER(PARTITION BY l.external_line_id)=1,COALESCE(link.variant_id::text,'') FROM external_order_history_lines l LEFT JOIN historical_order_line_links link ON link.observation_id=l.observation_id AND link.line_key=l.line_key WHERE l.observation_id=$1::uuid ORDER BY l.line_key`, observation)
	if e != nil {
		return out, "", e
	}
	defer rows.Close()
	for rows.Next() {
		var p UnifiedLinePermission
		var known bool
		if e = rows.Scan(&p.LineKey, &known, &p.VerifiedVariantID); e != nil {
			return out, "", e
		}
		p.Reason = out.Reason
		if p.Reason == "" && !known {
			p.Reason = "LINE_ID_UNVERIFIED"
		}
		if p.Reason == "" && p.VerifiedVariantID != "" {
			p.Reason = "ALREADY_VERIFIED"
		}
		p.CanVerify = p.Reason == ""
		out.CanVerify = out.CanVerify || p.CanVerify
		out.Lines = append(out.Lines, p)
	}
	if e = rows.Err(); e != nil {
		return out, "", e
	}
	url := ""
	if out.CanVerify {
		url = "/api/v1/onboarding/sessions/" + out.SessionID + "/orders/history/" + registry + "/links"
	} else if out.Reason == "" {
		out.Reason = "NO_VERIFIABLE_LINE"
	}
	return out, url, nil
}
