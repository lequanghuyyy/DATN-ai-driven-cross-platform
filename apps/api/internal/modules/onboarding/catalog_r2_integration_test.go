//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCatalogR2BlockedFamilyDoesNotDonateMasterSKU(t *testing.T) {
	for _, order := range []string{"blocked_first", "blocked_last"} {
		t.Run(order, func(t *testing.T) {
			f := newCatalogFixtureMembers(t, false, 2)
			r := f.r
			ctx := context.Background()
			for _, id := range r.ids[2:] {
				changeReviewSnapshot(t, r, id, func(v *VariantSnapshot) { v.Attributes["Size"] = "L" })
			}
			for key, v := range f.n.values {
				for _, scope := range r.session.Scopes[2:] {
					if strings.HasPrefix(key, scope.ChannelID+":") {
						attrs := map[string]string{}
						for k, x := range v.Attributes {
							attrs[k] = x
						}
						attrs["Size"] = "L"
						v.Attributes = attrs
						f.n.values[key] = v
					}
				}
			}
			choice := r.choice(r.ids[2:]...)
			sku, name := "CORE-L", "Reviewed shirt"
			choice.MetadataOverride = &ReviewMetadataOverride{SKU: &sku, Name: &name}
			d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(f.rev), Action: "create", Choices: []ReviewChoice{choice}})
			if e != nil {
				t.Fatal(e)
			}
			f.rev = reviewApprove(t, r, d.ReviewRevision, d.ID).ReviewRevision
			// Fix the authored UUID ordering, independently of input array ordering.
			// No catalog receipt exists yet. Feedback is irrelevant to this fixture;
			// review audit and old used previews remain immutable historical evidence.
			fixed := "ffffffff-ffff-4fff-8fff-ffffffffffff"
			if order == "blocked_last" {
				fixed = "00000000-0000-4000-8000-000000000001"
			}
			mustSessionSQL(t, r.f.db.Pool, `DELETE FROM onboarding_review_feedback WHERE decision_id=$1::uuid`, d.ID)
			mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_review_decisions SET id=$2::uuid WHERE id=$1::uuid`, d.ID, fixed)
			d.ID = fixed
			if (f.decision.ID < d.ID) != (order == "blocked_first") {
				t.Fatal("fixture ordering incorrect")
			}
			// The review SKU guard covers variants. This existing parent without a
			// variant reproduces catalogChange's parent-SKU refusal after approval.
			mustSessionSQL(t, r.f.db.Pool, `INSERT INTO products(name,master_sku,status,is_active,currency) VALUES('Existing reserved parent','CORE-NEW','draft',false,'VND')`)
			input := CatalogPreviewInput{ReviewScopeInput: r.scope(f.rev), DecisionIDs: []string{f.decision.ID, d.ID}}
			p, e := f.s.CatalogPreview(ctx, r.f.admin, r.session.ID, newSessionID(), input)
			if e != nil {
				t.Fatal(e)
			}
			for _, change := range p.Changes {
				if !change.Blocked || !contains(change.ReasonCodes, "FAMILY_MEMBER_BLOCKED") {
					t.Fatal("family not explicitly refused", change)
				}
				if change.DecisionID == d.ID && (change.Create.MasterSKU != "CORE-L" || change.Create.Variants[0].SKU != "CORE-L") {
					t.Fatal("blocked sibling donated master SKU", change.Create)
				}
			}
			reversed := input
			reversed.DecisionIDs = []string{d.ID, f.decision.ID}
			q, e := f.s.CatalogPreview(ctx, r.f.admin, r.session.ID, newSessionID(), reversed)
			if e != nil || q.Digest != p.Digest || sessionHash(q.Changes) != sessionHash(p.Changes) {
				t.Fatal("preview depends on input order", q, e)
			}
			before := sessionBusinessFingerprint(t, r.f.db.Pool)
			key := newSessionID()
			commit := CatalogCommitInput{CatalogPreviewInput: input, PreviewID: p.ID, Digest: p.Digest, ConfirmCatalogOnly: true}
			out, e := f.s.CatalogCommit(ctx, r.f.admin, r.session.ID, key, commit)
			if e != nil {
				t.Fatal("blocked family unexpectedly attempted Core write", e)
			}
			again, e := f.s.CatalogCommit(ctx, r.f.admin, r.session.ID, key, commit)
			if e != nil || !again.Repeated {
				t.Fatal(again, e)
			}
			if before != sessionBusinessFingerprint(t, r.f.db.Pool) {
				t.Fatal("blocked family wrote business")
			}
			// Explicitly selecting the valid subset prepares its own parent SKU.
			input = CatalogPreviewInput{ReviewScopeInput: r.scope(out.ReviewRevision), DecisionIDs: []string{d.ID}}
			p, e = f.s.CatalogPreview(ctx, r.f.admin, r.session.ID, newSessionID(), input)
			if e != nil {
				t.Fatal(e)
			}
			if len(p.Changes) != 1 || p.Changes[0].Blocked || p.Changes[0].Create.MasterSKU != "CORE-L" {
				t.Fatal("valid subset not executable", p)
			}
			mustSessionSQL(t, r.f.db.Pool, `CREATE FUNCTION catalog_r2_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'authored R2 fault'; END $$; CREATE TRIGGER catalog_r2_fail BEFORE INSERT ON onboarding_catalog_identity_history FOR EACH ROW EXECUTE FUNCTION catalog_r2_fail()`)
			key = newSessionID()
			commit = CatalogCommitInput{CatalogPreviewInput: input, PreviewID: p.ID, Digest: p.Digest, ConfirmCatalogOnly: true}
			if _, e = f.s.CatalogCommit(ctx, r.f.admin, r.session.ID, key, commit); e == nil {
				t.Fatal("fault did not roll back")
			}
			if before != sessionBusinessFingerprint(t, r.f.db.Pool) {
				t.Fatal("partial family commit")
			}
			mustSessionSQL(t, r.f.db.Pool, `DROP TRIGGER catalog_r2_fail ON onboarding_catalog_identity_history; DROP FUNCTION catalog_r2_fail()`)
			out, e = f.s.CatalogCommit(ctx, r.f.admin, r.session.ID, key, commit)
			if e != nil {
				t.Fatal(e)
			}
			var master string
			var variants, products int
			if e = r.f.db.Pool.QueryRow(ctx, `SELECT master_sku,(SELECT count(*) FROM product_variants),(SELECT count(*) FROM products) FROM products WHERE id=$1::uuid`, out.Changes[0].ProductID).Scan(&master, &variants, &products); e != nil || master != "CORE-L" || variants != 1 || products != 2 {
				t.Fatal(master, variants, products, e)
			}
			again, e = f.s.CatalogCommit(ctx, r.f.admin, r.session.ID, key, commit)
			if e != nil || !again.Repeated || again.Changes[0].VariantID != out.Changes[0].VariantID {
				t.Fatal("retry duplicated valid subset", again, e)
			}
			var rows []byte
			if e = r.f.db.Pool.QueryRow(ctx, `SELECT jsonb_agg(sku) FROM product_variants`).Scan(&rows); e != nil {
				t.Fatal(e)
			}
			var skus []string
			_ = json.Unmarshal(rows, &skus)
			if len(skus) != 1 || skus[0] != "CORE-L" {
				t.Fatal(skus)
			}
		})
	}
}
