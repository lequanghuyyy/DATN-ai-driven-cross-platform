package onboarding

import (
	"context"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/listingidentity"
)

// ReaderWindowMatches preserves the original scan window. Historical subwindows
// require a live DB lease, current managing actor and exact persisted job scope;
// a caller-provided date or job UUID alone is never read authority.
func ReaderWindowMatches(ctx context.Context, db listingidentity.Queryer, s ReadScope, scanFrom, scanTo time.Time) bool {
	if s.CatalogOnly {
		if s.HistoryJobID != "" || s.HistoryLeaseToken != "" || s.CutoverID != "" || s.CutoverLeaseToken != "" || s.OrderCheckID != "" || s.OrderCheckToken != "" {
			return false
		}
		var allowed bool
		e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_scopes sc JOIN onboarding_sessions se ON se.id=sc.session_id
 WHERE sc.id=$1::uuid AND se.id=$2::uuid AND se.shop_id=$3::uuid AND sc.channel_id=$4::uuid AND se.revision=$5
 AND sc.connection_generation=$6 AND sc.identity_hash=$7 AND sc.released_at IS NULL AND se.status<>'CANCELLED' AND se.expires_at>clock_timestamp())`, s.ScopeID, s.SessionID, s.ShopID, s.ChannelID, s.SessionRevision, s.Generation, s.IdentityHash).Scan(&allowed)
		return e == nil && allowed
	}
	if s.OrderCheckID != "" || s.OrderCheckToken != "" {
		if !sessionUUID.MatchString(s.OrderCheckID) || !sessionUUID.MatchString(s.OrderCheckToken) || s.HistoryJobID != "" || s.HistoryLeaseToken != "" || s.CutoverID != "" || s.CutoverLeaseToken != "" {
			return false
		}
		var allowed bool
		e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_order_checks j JOIN onboarding_sessions se ON se.id=j.session_id
 JOIN onboarding_scopes sc ON sc.session_id=se.id AND sc.id=$4::uuid JOIN users u ON u.id=j.actor_id JOIN onboarding_shop_memberships m ON m.user_id=u.id AND m.shop_id=se.shop_id
 WHERE j.id=$1::uuid AND j.lease_token=$2::uuid AND j.lease_until>clock_timestamp() AND j.result IS NULL
 AND se.id=$3::uuid AND se.shop_id=$5::uuid AND sc.channel_id=$6::uuid AND se.revision=$9
 AND (j.request->>'orders_from')::timestamptz=$7 AND (j.request->>'orders_to')::timestamptz=$8
 AND sc.connection_generation=$10 AND sc.identity_hash=$11 AND sc.released_at IS NULL AND se.status<>'CANCELLED' AND se.expires_at>clock_timestamp()
 AND u.is_active AND u.role='ADMIN' AND m.can_manage AND m.revoked_at IS NULL)`, s.OrderCheckID, s.OrderCheckToken, s.SessionID, s.ScopeID, s.ShopID, s.ChannelID, s.From, s.To, s.SessionRevision, s.Generation, s.IdentityHash).Scan(&allowed)
		return e == nil && allowed
	}
	if s.CutoverID != "" || s.CutoverLeaseToken != "" {
		if !sessionUUID.MatchString(s.CutoverID) || !sessionUUID.MatchString(s.CutoverLeaseToken) || s.HistoryJobID != "" || s.HistoryLeaseToken != "" || !s.From.Equal(scanFrom) {
			return false
		}
		var allowed bool
		e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_cutover_executions e JOIN onboarding_scopes sc ON sc.id=$4::uuid JOIN onboarding_sessions se ON se.id=sc.session_id JOIN users u ON u.id=e.actor_id JOIN onboarding_shop_memberships m ON m.user_id=u.id AND m.shop_id=e.shop_id
 WHERE e.id=$1::uuid AND e.lease_token=$2::uuid AND e.lease_until>clock_timestamp() AND e.status='RUNNING' AND e.phase='REFRESH'
 AND se.id=$3::uuid AND e.shop_id=$5::uuid AND sc.channel_id=$6::uuid AND sc.shop_id=e.shop_id AND se.revision=$9 AND sc.released_at IS NULL AND se.expires_at>clock_timestamp() AND se.status<>'CANCELLED'
 AND e.refresh_to=$8 AND $7=se.orders_from-interval '5 minutes' AND e.data->'sources' @> jsonb_build_array(jsonb_build_object('ScopeID',$4::text))
 AND sc.connection_generation=$10 AND sc.identity_hash=$11 AND u.is_active AND u.role='ADMIN' AND m.can_manage AND m.revoked_at IS NULL)`, s.CutoverID, s.CutoverLeaseToken, s.SessionID, s.ScopeID, s.ShopID, s.ChannelID, s.From, s.To, s.SessionRevision, s.Generation, s.IdentityHash).Scan(&allowed)
		return e == nil && allowed
	}

	if s.HistoryJobID == "" && s.HistoryLeaseToken == "" {
		return s.From.Equal(scanFrom) && s.To.Equal(scanTo)
	}
	if !sessionUUID.MatchString(s.HistoryJobID) || !sessionUUID.MatchString(s.HistoryLeaseToken) || s.From.Before(scanFrom.Add(5*time.Minute)) || s.To.After(scanTo) {
		return false
	}
	var allowed bool
	e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_history_jobs j JOIN onboarding_scopes sc ON sc.id=j.scope_id JOIN onboarding_sessions se ON se.id=j.session_id JOIN users u ON u.id=j.actor_id JOIN onboarding_shop_memberships m ON m.user_id=u.id AND m.shop_id=se.shop_id
 WHERE j.id=$1::uuid AND j.lease_token=$2::uuid AND j.lease_until>clock_timestamp() AND j.status='READING'
 AND j.session_id=$3::uuid AND j.scope_id=$4::uuid AND se.shop_id=$5::uuid AND sc.channel_id=$6::uuid
 AND j.orders_from=$7 AND j.orders_to=$8 AND j.session_revision=$9 AND se.revision=$9
 AND sc.connection_generation=$10 AND sc.identity_hash=$11 AND u.is_active AND u.role='ADMIN' AND m.can_manage AND m.revoked_at IS NULL)`, s.HistoryJobID, s.HistoryLeaseToken, s.SessionID, s.ScopeID, s.ShopID, s.ChannelID, s.From, s.To, s.SessionRevision, s.Generation, s.IdentityHash).Scan(&allowed)
	return e == nil && allowed
}
