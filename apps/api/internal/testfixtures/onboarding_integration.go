//go:build integration

package testfixtures

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func SQL(t *testing.T, p *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	if _, e := p.Exec(context.Background(), q, args...); e != nil {
		t.Fatal(e)
	}
}
func ID(t *testing.T, p *pgxpool.Pool, q string, args ...any) string {
	t.Helper()
	var id string
	if e := p.QueryRow(context.Background(), q, args...).Scan(&id); e != nil {
		t.Fatal(e)
	}
	return id
}

func OnboardingScope(t *testing.T, p *pgxpool.Pool, shop, actor, channel, platform, environment string) string {
	t.Helper()
	session := ID(t, p, `INSERT INTO onboarding_sessions(shop_id,created_by,run_actor_id,status,orders_from,orders_to) VALUES($1::uuid,$2::uuid,$2::uuid,'CREATED',clock_timestamp()-interval '1 day',clock_timestamp()) RETURNING id::text`, shop, actor)
	scope := ID(t, p, `INSERT INTO onboarding_scopes(session_id,shop_id,channel_id,platform,environment,connection_generation,identity_hash,shop_identity) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,onboarding_current_generation($3::uuid),repeat('a',64),'authored') RETURNING id::text`, session, shop, channel, platform, environment)
	SQL(t, p, `INSERT INTO onboarding_channel_controls(channel_id,scope_id,shop_id,environment,connection_generation,identity_hash,account_key) VALUES($1::uuid,$2::uuid,$3::uuid,$4,onboarding_current_generation($1::uuid),repeat('a',64),onboarding_current_account($1::uuid))`, channel, scope, shop, environment)
	return scope
}
func Activate(t *testing.T, p *pgxpool.Pool, actor, scope, channel, variant string) {
	t.Helper()
	approval := ID(t, p, `INSERT INTO onboarding_write_approvals(channel_id,variant_id,connection_generation,scope_id,actor_id,preview_sha256) VALUES($1::uuid,$2::uuid,onboarding_current_generation($1::uuid),$3::uuid,$4::uuid,repeat('b',64)) RETURNING id::text`, channel, variant, scope, actor)
	SQL(t, p, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state,identity_approved_at,activation_approval_id) VALUES($1::uuid,$2::uuid,onboarding_current_generation($1::uuid),'ACTIVE',clock_timestamp(),$3::uuid)`, channel, variant, approval)
}
