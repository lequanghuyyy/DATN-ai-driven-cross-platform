//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/products"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCatalogFamilyAndLegacyCreateService(t *testing.T) {
	f := newCatalogFixtureMembers(t, false, 2)
	r := f.r
	for _, id := range r.ids[2:] {
		changeReviewSnapshot(t, r, id, func(v *VariantSnapshot) { v.Attributes["Size"] = "L" })
	}
	for k, v := range f.n.values {
		for _, sc := range r.session.Scopes[2:] {
			if strings.HasPrefix(k, sc.ChannelID+":") {
				attrs := map[string]string{}
				for a, b := range v.Attributes {
					attrs[a] = b
				}
				attrs["Size"] = "L"
				v.Attributes = attrs
				f.n.values[k] = v
			}
		}
	}
	c := r.choice(r.ids[2:]...)
	sku, name := "CORE-L", "Reviewed shirt"
	c.MetadataOverride = &ReviewMetadataOverride{SKU: &sku, Name: &name}
	d, e := r.service.Decide(context.Background(), r.f.admin, r.session.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(f.rev), Action: "create", Choices: []ReviewChoice{c}})
	if e != nil {
		t.Fatal(e)
	}
	f.rev = reviewApprove(t, r, d.ReviewRevision, d.ID).ReviewRevision
	input := CatalogPreviewInput{ReviewScopeInput: r.scope(f.rev), DecisionIDs: []string{f.decision.ID, d.ID}}
	p, e := f.s.CatalogPreview(context.Background(), r.f.admin, r.session.ID, newSessionID(), input)
	if e != nil {
		t.Fatal(e)
	}
	for _, change := range p.Changes {
		if change.Blocked {
			t.Fatal("family blocked", change.ReasonCodes)
		}
	}
	out, e := f.s.CatalogCommit(context.Background(), r.f.admin, r.session.ID, newSessionID(), CatalogCommitInput{CatalogPreviewInput: input, PreviewID: p.ID, Digest: p.Digest, ConfirmCatalogOnly: true})
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Changes) != 2 || out.Changes[0].ProductID != out.Changes[1].ProductID || out.Changes[0].VariantID == out.Changes[1].VariantID {
		t.Fatal("family/variant identity lost", out)
	}
	// The common row writer must also preserve the existing Create service's
	// audit, zero-balance and idempotency behavior.
	price := int64(99000)
	legacy := products.CreateProductRequest{Name: "Legacy authored", MasterSKU: "LEGACY", Category: "Clothing", Currency: "VND", Variants: []products.CreateVariantRequest{{SKU: "LEGACY-M", Color: "NAVY", Size: "M", PriceMinor: &price}}}
	key := newSessionID()
	s := products.NewService(r.f.db.Pool)
	first, e := s.Create(context.Background(), key, legacy)
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.Create(context.Background(), key, legacy)
	if e != nil || first.Product.ID != again.Product.ID {
		t.Fatal("legacy create replay", e)
	}
	var count int
	_ = r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&count)
	if count != 3 {
		t.Fatal(count)
	}
}

func TestCatalogGTINCanonicalDuplicate(t *testing.T) {
	f := newCatalogFixtureMembers(t, false, 1)
	r := f.r
	id := r.ids[2]
	changeReviewSnapshot(t, r, id, func(v *VariantSnapshot) {
		m, _ := json.Marshal(map[string]string{"barcode": "5901234123457"})
		v.RawAllowed["source_metadata"] = m
	})
	for k, v := range f.n.values {
		if strings.HasPrefix(k, r.session.Scopes[2].ChannelID+":") {
			m, _ := json.Marshal(map[string]string{"barcode": "5901234123457"})
			v.RawAllowed["source_metadata"] = m
			f.n.values[k] = v
		}
	}
	core := reviewCore(t, r, "OLD-GTIN", "M")
	mustSessionSQL(t, r.f.db.Pool, `UPDATE product_variants SET barcode='5901234123457' WHERE id=$1::uuid`, core)
	c := r.choice(id)
	sku := "NEW-GTIN"
	c.MetadataOverride = &ReviewMetadataOverride{SKU: &sku}
	c.NewFamilyKey = "another-family"
	d, e := r.service.Decide(context.Background(), r.f.admin, r.session.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(f.rev), Action: "create", Choices: []ReviewChoice{c}})
	if e != nil {
		t.Fatal(e)
	}
	f.rev = reviewApprove(t, r, d.ReviewRevision, d.ID).ReviewRevision
	f.decision = d
	p := f.preview(t)
	if !p.Changes[0].Blocked || !contains(p.Changes[0].ReasonCodes, "CORE_GTIN_ALREADY_EXISTS") {
		t.Fatal("equivalent GTIN cloned", p.Changes)
	}
	before := sessionBusinessFingerprint(t, r.f.db.Pool)
	authorityBefore := acceptance26AuthorityHash(t, r.f)
	if _, e = f.s.CatalogCommit(context.Background(), r.f.admin, r.session.ID, newSessionID(), f.input(p)); e != nil {
		t.Fatal(e)
	}
	if before != sessionBusinessFingerprint(t, r.f.db.Pool) || authorityBefore != acceptance26AuthorityHash(t, r.f) {
		t.Fatal("blocked GTIN wrote Core")
	}
}

func TestCatalogDuplicateExternalSKUWithinBatch(t *testing.T) {
	f := newCatalogFixtureMembers(t, false, 1)
	r := f.r
	original := r.ids[0]
	id := newSessionID()
	var raw []byte
	var run string
	if e := r.f.db.Pool.QueryRow(context.Background(), `SELECT normalized,run_id::text FROM onboarding_variant_snapshots WHERE id=$1::uuid`, original).Scan(&raw, &run); e != nil {
		t.Fatal(e)
	}
	var v VariantSnapshot
	_ = json.Unmarshal(raw, &v)
	v.ProductID = "another-parent"
	v.VariantID = "another-variant"
	v.Attributes["Size"] = "L"
	b, _ := json.Marshal(v)
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_variant_snapshots(id,run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'{}',$7,'[]',$8,$9)`, id, run, v.ProductID, v.VariantID, v.SKU, v.Status, b, v.SourceAt, sessionHash(v))
	f.n.values[r.session.Scopes[0].ChannelID+":"+v.ProductID+":"+v.VariantID] = v
	c := r.choice(id)
	sku, name := "CORE-OTHER", "Reviewed shirt"
	c.MetadataOverride = &ReviewMetadataOverride{SKU: &sku, Name: &name}
	c.NewFamilyKey = "different-parent"
	d, e := r.service.Decide(context.Background(), r.f.admin, r.session.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(f.rev), Action: "create", Choices: []ReviewChoice{c}})
	if e != nil {
		t.Fatal(e)
	}
	f.rev = reviewApprove(t, r, d.ReviewRevision, d.ID).ReviewRevision
	input := CatalogPreviewInput{ReviewScopeInput: r.scope(f.rev), DecisionIDs: []string{f.decision.ID, d.ID}}
	p, e := f.s.CatalogPreview(context.Background(), r.f.admin, r.session.ID, newSessionID(), input)
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range p.Changes {
		if !c.Blocked || !contains(c.ReasonCodes, "DUPLICATE_EXTERNAL_IDENTITY_IN_BATCH") {
			t.Fatal(c)
		}
	}
	before := sessionBusinessFingerprint(t, r.f.db.Pool)
	authorityBefore := acceptance26AuthorityHash(t, r.f)
	if _, e = f.s.CatalogCommit(context.Background(), r.f.admin, r.session.ID, newSessionID(), CatalogCommitInput{CatalogPreviewInput: input, PreviewID: p.ID, Digest: p.Digest, ConfirmCatalogOnly: true}); e != nil {
		t.Fatal(e)
	}
	if before != sessionBusinessFingerprint(t, r.f.db.Pool) || authorityBefore != acceptance26AuthorityHash(t, r.f) {
		t.Fatal("duplicate native SKU wrote Core")
	}
}

func TestCatalogNewMappingCannotInheritActivePermission(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(map[bool]string{false: "before_preview", true: "during_refetch"}[late], func(t *testing.T) {
			f := newCatalogFixture(t, true)
			r := f.r
			sc := r.session.Scopes[0]
			grant := func() {
				approval := newSessionID()
				mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_write_approvals(id,channel_id,variant_id,connection_generation,scope_id,actor_id,preview_sha256) VALUES($1::uuid,$2::uuid,$3::uuid,$4::bigint,$5::uuid,$6::uuid,repeat('a',64))`, approval, sc.ChannelID, r.core, sc.Generation, sc.ID, r.f.admin)
				mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_write_permissions(channel_id,variant_id,connection_generation,state,identity_approved_at,activation_approval_id) VALUES($1::uuid,$2::uuid,$3::bigint,'ACTIVE',clock_timestamp(),$4::uuid)`, sc.ChannelID, r.core, sc.Generation, approval)
			}
			if !late {
				grant()
			}
			p := f.preview(t)
			if !late && (!p.Changes[0].Blocked || !contains(p.Changes[0].ReasonCodes, "EXISTING_OPERATIONAL_PERMISSION_REQUIRES_REVIEW")) {
				t.Fatal(p.Changes)
			}
			if late {
				var once sync.Once
				f.n.hook = func() { once.Do(grant) }
			}
			before := sessionBusinessFingerprint(t, r.f.db.Pool)
			_, e := f.s.CatalogCommit(context.Background(), r.f.admin, r.session.ID, newSessionID(), f.input(p))
			if late && e == nil {
				t.Fatal("late operational permission accepted")
			}
			if !late && e != nil {
				t.Fatal(e)
			}
			if before != sessionBusinessFingerprint(t, r.f.db.Pool) {
				t.Fatal("permission conflict wrote catalog")
			}
		})
	}
}

func TestCatalogExistingNativeMetadataIsNotOverwritten(t *testing.T) {
	f := newCatalogFixture(t, true)
	r := f.r
	for _, sc := range r.session.Scopes {
		if sc.Platform != "shopify" {
			continue
		}
		for key, v := range f.n.values {
			if !strings.HasPrefix(key, sc.ChannelID+":") {
				continue
			}
			mustSessionSQL(t, r.f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_product_id,external_variant_id,external_sku,listed,allocation_state,external_verified_at,external_inventory_item_id,external_location_id) VALUES($1::uuid,$2::uuid,$3,$4,$5,false,'excluded',clock_timestamp(),'gid://shopify/InventoryItem/999','gid://shopify/Location/400')`, sc.ChannelID, r.core, v.ProductID, v.VariantID, v.SKU)
		}
	}
	p := f.preview(t)
	if !p.Changes[0].Blocked || !contains(p.Changes[0].ReasonCodes, "EXISTING_NATIVE_METADATA_REQUIRES_REVIEW") {
		t.Fatal(p.Changes)
	}
	before := sessionBusinessFingerprint(t, r.f.db.Pool)
	authorityBefore := acceptance26AuthorityHash(t, r.f)
	if _, e := f.s.CatalogCommit(context.Background(), r.f.admin, r.session.ID, newSessionID(), f.input(p)); e != nil {
		t.Fatal(e)
	}
	if before != sessionBusinessFingerprint(t, r.f.db.Pool) || authorityBefore != acceptance26AuthorityHash(t, r.f) {
		t.Fatal("rewrote native operational identity")
	}
}

func TestCatalogCrossSessionUniqueSKU(t *testing.T) {
	f := newCatalogFixture(t, false)
	a := f.preview(t)
	r := f.r
	otherSession := r.f.create(t, r.f.lazadaB)
	scope := otherSession.Scopes[0]
	run, id := newSessionID(), newSessionID()
	var v VariantSnapshot
	for _, value := range f.n.values {
		v = value
		break
	}
	v.ProductID = "901"
	v.VariantID = "902"
	v.SKU = "DIFFERENT-NATIVE"
	b, _ := json.Marshal(v)
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_source_runs(id,session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities,catalog_complete,status) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4::bigint,$5,'{}',true,'PARTIAL')`, run, otherSession.ID, scope.ID, scope.Generation, scope.IdentityHash)
	mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_scopes SET current_source_run_id=$2::uuid WHERE id=$1::uuid`, scope.ID, run)
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_variant_snapshots(id,run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'{}',$7,'[]',$8,$9)`, id, run, v.ProductID, v.VariantID, v.SKU, v.Status, b, v.SourceAt, sessionHash(v))
	f.n.values[scope.ChannelID+":"+v.ProductID+":"+v.VariantID] = v
	other := &reviewFixture{f: r.f, session: otherSession, service: r.service, ids: []string{id}}
	c := other.choice(id)
	c.MetadataOverride = f.decision.Choices[0].MetadataOverride
	d, e := other.service.Decide(context.Background(), r.f.admin, otherSession.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: other.scope("1"), Action: "create", Choices: []ReviewChoice{c}, SupersedesIDs: []string{}})
	if e != nil {
		t.Fatal(e)
	}
	ap := reviewApprove(t, other, d.ReviewRevision, d.ID)
	g := &catalogFixture{r: other, s: f.s, n: f.n, decision: d, rev: ap.ReviewRevision}
	bPreview := g.preview(t)
	var wg sync.WaitGroup
	var successes atomic.Int32
	for _, job := range []struct {
		f *catalogFixture
		p CatalogPreview
	}{{f, a}, {g, bPreview}} {
		wg.Add(1)
		go func(job struct {
			f *catalogFixture
			p CatalogPreview
		}) {
			defer wg.Done()
			if _, e := job.f.s.CatalogCommit(context.Background(), r.f.admin, job.f.r.session.ID, newSessionID(), job.f.input(job.p)); e == nil {
				successes.Add(1)
			}
		}(job)
	}
	wg.Wait()
	var count int
	_ = r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM product_variants`).Scan(&count)
	if successes.Load() != 1 || count != 1 {
		t.Fatal("cross-session duplicate", successes.Load(), count)
	}
}

func TestCatalogUnrepresentableAndSkipStayStaging(t *testing.T) {
	for _, kind := range []string{"long_external_sku", "legacy_conflict", "skip", "core_duplicate_during_io"} {
		t.Run(kind, func(t *testing.T) {
			f := newCatalogFixture(t, false)
			r := f.r
			if kind == "long_external_sku" || kind == "skip" {
				// Return the approved record to draft only to author a new, fully
				// reviewed fixture. The runtime never edits an approved record this way.
				mustSessionSQL(t, r.f.db.Pool, `DELETE FROM onboarding_review_feedback WHERE decision_id=$1::uuid`, f.decision.ID)
				mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_review_decisions SET status='DRAFT' WHERE id=$1::uuid`, f.decision.ID)
				if kind == "long_external_sku" {
					changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) { v.SKU = strings.Repeat("X", 129) })
					for k, v := range f.n.values {
						if k == r.session.Scopes[0].ChannelID+":"+v.ProductID+":"+v.VariantID {
							v.SKU = strings.Repeat("X", 129)
							f.n.values[k] = v
						}
					}
				}
				c := r.choice(r.ids...)
				c.MetadataOverride = f.decision.Choices[0].MetadataOverride
				if kind == "skip" {
					c.Kind = "skip"
					c.MetadataOverride = nil
					c.MetadataSourceID = ""
					c.NewFamilyKey = ""
				}
				// Recompute persisted draft evidence through the actual validation path.
				tx, epoch, e := r.service.tx(context.Background(), r.f.admin, r.session.ID, r.f.shop, true)
				if e != nil {
					t.Fatal(e)
				}
				input := ReviewDecisionInput{ReviewScopeInput: r.scope(f.rev), Action: c.Kind, Choices: []ReviewChoice{c}, SupersedesIDs: []string{}}
				ev, e := validateReviewDecision(context.Background(), tx, r.session.ID, r.f.shop, epoch, input, false)
				if e != nil {
					t.Fatal(e)
				}
				payload, _ := json.Marshal(input)
				proof, _ := json.Marshal(ev)
				_, e = tx.Exec(context.Background(), `UPDATE onboarding_review_decisions SET action=$2,payload=$3,evidence=$4 WHERE id=$1::uuid`, f.decision.ID, c.Kind, payload, proof)
				if e != nil {
					t.Fatal(e)
				}
				if e = tx.Commit(context.Background()); e != nil {
					t.Fatal(e)
				}
				f.rev = reviewApprove(t, r, f.rev, f.decision.ID).ReviewRevision
			}
			if kind == "legacy_conflict" {
				core := reviewCore(t, r, "UNRELATED", "M")
				sc := r.session.Scopes[0]
				var v VariantSnapshot
				for k, value := range f.n.values {
					if strings.HasPrefix(k, sc.ChannelID+":") {
						v = value
					}
				}
				mustSessionSQL(t, r.f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state) VALUES($1::uuid,$2::uuid,$3,'other-product','other-variant',false,'excluded')`, sc.ChannelID, core, v.SKU)
			}
			if kind == "long_external_sku" {
				before := sessionBusinessFingerprint(t, r.f.db.Pool)
				_, e := f.s.CatalogPreview(context.Background(), r.f.admin, r.session.ID, newSessionID(), CatalogPreviewInput{ReviewScopeInput: r.scope(f.rev), DecisionIDs: []string{f.decision.ID}})
				var problem *CatalogProblem
				if !errors.As(e, &problem) || problem.Code != "CATALOG_SOURCE_INVALID" {
					t.Fatal("invalid raw SKU passed shared staging validation", e)
				}
				if before != sessionBusinessFingerprint(t, r.f.db.Pool) {
					t.Fatal("invalid source wrote business")
				}
				return
			}
			p := f.preview(t)
			if kind == "legacy_conflict" {
				if !p.Changes[0].Blocked {
					t.Fatal("unrepresentable not visible", p.Changes)
				}
			}
			before := sessionBusinessFingerprint(t, r.f.db.Pool)
			if kind == "core_duplicate_during_io" {
				var once sync.Once
				f.n.hook = func() { once.Do(func() { reviewCore(t, r, "CORE-NEW", "M") }) }
			}
			out, e := f.s.CatalogCommit(context.Background(), r.f.admin, r.session.ID, newSessionID(), f.input(p))
			if kind == "core_duplicate_during_io" {
				if e == nil {
					t.Fatal("concurrent Core insert bypassed")
				}
				return
			}
			if e != nil || !out.CatalogOnly {
				t.Fatal(out, e)
			}
			if before != sessionBusinessFingerprint(t, r.f.db.Pool) {
				t.Fatal("blocked/skip mutated Core")
			}
		})
	}
}
