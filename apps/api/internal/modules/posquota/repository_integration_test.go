//go:build integration

package posquota

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestPOSQuotaMigrationDefaultsAndConstraints(t *testing.T) {
	if os.Getenv("APP_ENV") != "test" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("set APP_ENV=test and DATABASE_URL to verify the POS quota migration in an isolated PostgreSQL schema")
	}
	db := testdb.New(t)
	ctx := context.Background()
	var productID, variantID string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name) VALUES('POS quota migration test') RETURNING id::text`).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku,color,size)
		VALUES($1::uuid,'POS-QUOTA-TEST','BLACK','M') RETURNING id::text`, productID).Scan(&variantID); err != nil {
		t.Fatal(err)
	}
	var mode, desiredMode, transition string
	var revision, active, remaining, desired int64
	if err := db.Pool.QueryRow(ctx, `SELECT mode,desired_mode,transition_state,revision,active_quota,remaining_quota,desired_quota
		FROM variant_pos_allocations WHERE variant_id=$1::uuid`, variantID).
		Scan(&mode, &desiredMode, &transition, &revision, &active, &remaining, &desired); err != nil {
		t.Fatal(err)
	}
	if mode != "shared" || desiredMode != "shared" || transition != "stable" || revision != 1 || active != 0 || remaining != 0 || desired != 0 {
		t.Fatalf("new variant POS allocation = %q/%q %q revision=%d active=%d remaining=%d desired=%d", mode, desiredMode, transition, revision, active, remaining, desired)
	}
	for name, query := range map[string]string{
		"negative revision":              `UPDATE variant_pos_allocations SET revision=0 WHERE variant_id='` + variantID + `'`,
		"shared mode with active quota":  `UPDATE variant_pos_allocations SET remaining_quota=1 WHERE variant_id='` + variantID + `'`,
		"shared desired mode with quota": `UPDATE variant_pos_allocations SET desired_quota=1 WHERE variant_id='` + variantID + `'`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := db.Pool.Exec(ctx, query)
			var pgErr *pgconn.PgError
			if err == nil || !errors.As(err, &pgErr) || pgErr.Code != "23514" {
				t.Fatalf("constraint error = %v, want SQLSTATE 23514", err)
			}
		})
	}
	_, err := db.Pool.Exec(ctx, `INSERT INTO variant_pos_allocations(variant_id) VALUES('ffffffff-ffff-4fff-8fff-ffffffffffff')`)
	var pgErr *pgconn.PgError
	if err == nil || !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("variant foreign key error = %v, want SQLSTATE 23503", err)
	}
	_, err = db.Pool.Exec(ctx, `INSERT INTO allocation_plans
		(variant_id,core_version,base_allocation_revision,allocation_revision,available_to_sell,pos_remaining,online_budget,
		 policy_type,policy_weights,can_execute,issues)
		VALUES($1::uuid,1,0,1,20,4,15,'equal','{}',true,'[]')`, variantID)
	if err == nil || !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("allocation budget constraint error = %v, want SQLSTATE 23514", err)
	}
	var expectedRevision, targetQuota int64
	var targetMode string
	var targetExplicit bool
	if err := db.Pool.QueryRow(ctx, `INSERT INTO allocation_plans
		(variant_id,core_version,base_allocation_revision,allocation_revision,available_to_sell,online_budget,
		 policy_type,policy_weights,can_execute,issues)
		VALUES($1::uuid,1,0,1,20,20,'equal','{}',true,'[]')
		RETURNING pos_expected_revision,pos_target_mode,pos_target_quota,pos_target_explicit`, variantID).
		Scan(&expectedRevision, &targetMode, &targetQuota, &targetExplicit); err != nil {
		t.Fatal(err)
	}
	if expectedRevision != 1 || targetMode != "shared" || targetQuota != 0 || targetExplicit {
		t.Fatalf("legacy allocation plan defaults = revision %d, mode %q, quota %d, explicit %t",
			expectedRevision, targetMode, targetQuota, targetExplicit)
	}
	_, err = db.Pool.Exec(ctx, `INSERT INTO allocation_plans
		(variant_id,core_version,base_allocation_revision,allocation_revision,available_to_sell,pos_remaining,online_budget,
		 pos_target_mode,pos_target_quota,policy_type,policy_weights,can_execute,issues)
		VALUES($1::uuid,1,1,2,20,0,20,'shared',1,'equal','{}',true,'[]')`, variantID)
	if err == nil || !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("shared POS target constraint error = %v, want SQLSTATE 23514", err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE variant_pos_allocations SET mode='dedicated',desired_mode='dedicated',
		desired_quota=4,active_quota=4,remaining_quota=2,revision=2,transition_state='pending',requested_at=clock_timestamp()
		WHERE variant_id=$1::uuid`, variantID); err != nil {
		t.Fatalf("explicit pending replenishment state was rejected: %v", err)
	}
}
