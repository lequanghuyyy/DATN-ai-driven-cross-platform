//go:build integration

package publicationworkflows

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	workflowTestProduct = "10000000-0000-4000-8000-000000000101"
	workflowTestVariant = "20000000-0000-4000-8000-000000000101"
	workflowTestChannel = "30000000-0000-4000-8000-000000000101"
	workflowTestShop    = "40000000-0000-4000-8000-000000000101"
	workflowTestActor   = "50000000-0000-4000-8000-000000000101"
	workflowTestID      = "60000000-0000-4000-8000-000000000101"
)

func TestCreateReplaySurvivesChangedProductVersion(t *testing.T) {
	db := testdb.New(t)
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: workflowTestActor, Role: auth.RoleAdmin}})
	seedWorkflowRetryFixture(t, db, "partial_failure")
	input := CreateInput{ExpectedProductVersion: 1, VariantIDs: []string{workflowTestVariant},
		Channels: []ChannelSelection{{ChannelID: workflowTestChannel}}, Confirm: true}
	fingerprint, err := workflowFingerprint(workflowTestProduct, canonicalCreateInput(input))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channel_publication_workflows SET fingerprint=$2 WHERE id=$1::uuid`, workflowTestID, fingerprint); err != nil {
		t.Fatal(err)
	}
	var actualVersion int64
	if err := db.Pool.QueryRow(ctx, `SELECT shopify_sync_version FROM products WHERE id=$1::uuid`, workflowTestProduct).Scan(&actualVersion); err != nil {
		t.Fatal(err)
	}
	if actualVersion == input.ExpectedProductVersion {
		t.Fatal("fixture must have changed since the original confirmed request")
	}
	service := NewService(db.Pool, nil, nil, nil, nil, nil, nil)
	result, err := service.Create(ctx, workflowTestProduct, "workflow-replay-1", input)
	if err != nil || result.ID != workflowTestID {
		t.Fatalf("replay result=%+v error=%v, want original workflow", result, err)
	}
}

func TestRetryRebasesPreviouslyVerifiedAllocation(t *testing.T) {
	db := testdb.New(t)
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{User: auth.User{ID: workflowTestActor, Role: auth.RoleAdmin}})
	seedWorkflowRetryFixture(t, db, "partial_failure")
	service := NewService(db.Pool, nil, nil, nil, nil, nil, nil)
	result, err := service.Retry(ctx, workflowTestProduct, workflowTestID, workflowTestChannel, "workflow-retry-1", RetryInput{Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "publishing" || len(result.Variants) != 1 || result.Variants[0].CoreVersion != 3 ||
		result.Variants[0].AllocationRevision != 2 || result.Variants[0].AvailableToSell != 5 ||
		result.Variants[0].AllocationState != "pending" || result.Variants[0].AllocationPlanID != "" {
		t.Fatalf("retry did not rebase on live Core and allocation state: %+v", result)
	}
	var generation int
	if err := db.Pool.QueryRow(ctx, `SELECT allocation_generation FROM channel_publication_workflow_variants
		WHERE workflow_id=$1::uuid AND variant_id=$2::uuid`, workflowTestID, workflowTestVariant).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	if generation != 2 {
		t.Fatalf("allocation generation=%d, want 2", generation)
	}
}

func TestPausedAllocationFinishesWorkflowAsBlocked(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	seedWorkflowRetryFixture(t, db, "partial_failure")
	const planID = "70000000-0000-4000-8000-000000000101"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO allocation_plans
		(id,variant_id,core_version,base_allocation_revision,allocation_revision,available_to_sell,
		 pos_revision,pos_remaining,online_budget,
		 policy_type,status,can_execute,execution_phase)
		VALUES ($1::uuid,$2::uuid,3,1,2,5,1,0,5,'equal','paused',true,'paused_data_changed')`, planID, workflowTestVariant); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`UPDATE channel_publication_workflows SET state='allocating' WHERE id='60000000-0000-4000-8000-000000000101'`,
		`UPDATE channel_publication_workflow_channels SET state='published' WHERE workflow_id='60000000-0000-4000-8000-000000000101'`,
		`UPDATE channel_publication_workflow_variants SET allocation_state='applying',allocation_plan_id='70000000-0000-4000-8000-000000000101'
			WHERE workflow_id='60000000-0000-4000-8000-000000000101'`,
	} {
		if _, err := db.Pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	runner := syncing.NewAllocationOrchestrator(db.Pool, nil, nil, nil, nil)
	service := NewService(db.Pool, nil, nil, nil, nil, nil, runner)
	if err := service.advanceAllocations(ctx, workflowRow{id: workflowTestID}, []channelRow{{id: workflowTestChannel, state: "published"}}); err != nil {
		t.Fatal(err)
	}
	detail, err := service.Get(ctx, workflowTestProduct, workflowTestID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.State != "blocked" || len(detail.Variants) != 1 || detail.Variants[0].AllocationState != "blocked" ||
		detail.Variants[0].LastErrorCode != "ALLOCATION_PAUSED" {
		t.Fatalf("paused plan did not become an actionable terminal workflow: %+v", detail)
	}
}

func seedWorkflowRetryFixture(t *testing.T, db *testdb.Database, state string) {
	t.Helper()
	ctx := context.Background()
	statements := []string{
		`INSERT INTO products(id,name) VALUES ('10000000-0000-4000-8000-000000000101','Workflow Test')`,
		`INSERT INTO product_variants(id,product_id,sku,color,size,price_minor)
			VALUES ('20000000-0000-4000-8000-000000000101','10000000-0000-4000-8000-000000000101','WF-SKU','BLACK','M',10000)`,
		`INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version)
			VALUES ('20000000-0000-4000-8000-000000000101',7,1,1,3)`,
		`INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version)
			VALUES ('20000000-0000-4000-8000-000000000101',2,3,3)`,
		`INSERT INTO shops(id,name,currency) VALUES ('40000000-0000-4000-8000-000000000101','Workflow Shop','VND')`,
		`INSERT INTO channels(id,shop_id,code,name,type,environment,status)
			VALUES ('30000000-0000-4000-8000-000000000101','40000000-0000-4000-8000-000000000101','ebay','eBay','marketplace','simulated','connected')`,
		`INSERT INTO users(id,email,password_hash,role)
			VALUES ('50000000-0000-4000-8000-000000000101','workflow-test@example.com',repeat('x',32),'ADMIN')`,
	}
	for _, statement := range statements {
		if _, err := db.Pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_publication_workflows
		(id,product_id,product_version,state,request_key,fingerprint,actor_user_id,selected_variant_ids)
		VALUES ($1::uuid,$2::uuid,1,$3,'workflow-replay-1',repeat('0',64),$4::uuid,$5::jsonb)`,
		workflowTestID, workflowTestProduct, state, workflowTestActor, `["`+workflowTestVariant+`"]`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_publication_workflow_channels
		(workflow_id,channel_id,channel_code,position,state) VALUES ($1::uuid,$2::uuid,'ebay',1,'failed')`,
		workflowTestID, workflowTestChannel); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO channel_publication_workflow_variants
		(workflow_id,variant_id,sku,on_hand,reserved,safety_buffer,available_to_sell,core_version,
		 allocation_revision,allocation_state)
		VALUES ($1::uuid,$2::uuid,'WF-SKU',7,0,0,7,1,1,'verified')`, workflowTestID, workflowTestVariant); err != nil {
		t.Fatal(err)
	}
}
