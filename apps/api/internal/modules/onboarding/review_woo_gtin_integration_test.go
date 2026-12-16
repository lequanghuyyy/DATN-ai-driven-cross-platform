//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const reviewR1CoreGTIN = "4006381333931"
const reviewR1OtherGTIN = "5901234123457"

func reviewR1Fixture(t *testing.T, value string, attributeGTIN, barcode string) (*reviewFixture, string) {
	t.Helper()
	r := newReviewFixture(t, true)
	p := r.f.db.Pool
	ctx := context.Background()
	var source string
	if e := p.QueryRow(ctx, `SELECT v.id::text FROM onboarding_variant_snapshots v JOIN onboarding_source_runs run ON run.id=v.run_id JOIN onboarding_scopes os ON os.id=run.scope_id WHERE os.session_id=$1::uuid AND os.platform='woocommerce'`, r.session.ID).Scan(&source); e != nil {
		t.Fatal(e)
	}
	mustSessionSQL(t, p, `UPDATE product_variants SET barcode=$2 WHERE id=$1::uuid`, r.core, reviewR1CoreGTIN)
	changeReviewSnapshot(t, r, source, func(v *VariantSnapshot) {
		m := map[string]string{"source_platform": "woocommerce", "brand": "Authored catalog brand", "model": "MODEL-01"}
		if value != "ABSENT" {
			m["global_unique_id"] = value
		}
		if barcode != "" {
			m["barcode"] = barcode
		}
		v.RawAllowed["source_metadata"], _ = json.Marshal(m)
		if attributeGTIN != "" {
			v.Attributes["GTIN"] = attributeGTIN
		}
	})
	// Preserve matching brand/model controls: only GTIN may cause the rejection.
	mustSessionSQL(t, p, `UPDATE products SET brand='Authored catalog brand',catalog_metadata='{"model":"MODEL-01"}' WHERE id=(SELECT product_id FROM product_variants WHERE id=$1::uuid)`, r.core)
	r.before = sessionBusinessFingerprint(t, p)
	return r, source
}
func reviewR1Nodes(t *testing.T, r *reviewFixture, source string) []reviewNode {
	t.Helper()
	ctx := context.Background()
	tx, epoch, e := r.service.tx(ctx, r.f.admin, r.session.ID, r.f.shop, true)
	if e != nil {
		t.Fatal(e)
	}
	defer rollbackSession(tx)
	nodes := []reviewNode{}
	for _, target := range []ReviewTarget{{"snapshot", source}, {"core", r.core}} {
		n, e := loadReviewNode(ctx, tx, r.session.ID, r.f.shop, epoch.session, target)
		if e != nil {
			t.Fatal(e)
		}
		nodes = append(nodes, n)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	return nodes
}
func reviewR1Candidate(t *testing.T, r *reviewFixture, nodes []reviewNode) ReviewCandidate {
	t.Helper()
	batch, id := newSessionID(), newSessionID()
	score := 0.99
	model, registry := MatcherModelVersion, MatcherRegistryDigest
	c := ReviewCandidate{ID: id, BatchID: batch, SourceID: nodes[0].ID, SourceFingerprint: nodes[0].Fingerprint, Target: &ReviewTarget{"core", r.core}, TargetFingerprint: nodes[1].Fingerprint, Method: "M2b", Score: &score, ScoreKind: "calibrated_sampled_pair_probability", ModelVersion: &model, RegistryDigest: &registry, Outcome: "CANDIDATES", Reasons: []string{"SELLER_CONFIRMATION_REQUIRED"}, RequiresReview: true}
	pool := reviewPool{SourceIDs: []string{nodes[0].ID}, Nodes: nodes}
	pb, _ := json.Marshal(pool)
	cb, _ := json.Marshal([]ReviewCandidate{c})
	b, _ := json.Marshal(c)
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_match_batches(id,session_id,session_revision,review_revision,actor_id,input_fingerprint,sources,candidates,groups,safe_status) VALUES($1::uuid,$2::uuid,1,1,$3::uuid,$4,$5,$6,'[]','AUTHORED_REGRESSION')`, batch, r.session.ID, r.f.admin, sessionHash(pool), pb, cb)
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_candidates(id,batch_id,source_id,session_id,payload) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5)`, id, batch, nodes[0].ID, r.session.ID, b)
	return c
}
func reviewR1Choice(r *reviewFixture, source string, candidate *ReviewCandidate) ReviewChoice {
	choice := r.choice(source)
	choice.Kind = "match"
	choice.Target = &ReviewTarget{"core", r.core}
	if candidate != nil {
		choice.CandidateID = &candidate.ID
		choice.BatchID = &candidate.BatchID
	}
	return choice
}

func TestReviewR1WooGTINLoaderAndDecisions(t *testing.T) {
	cases := []struct {
		name, metadata, option, barcode, state string
		hard, approve                          bool
	}{
		{"same", reviewR1CoreGTIN, "", "", "known", false, true},
		{"different", reviewR1OtherGTIN, "", "", "known", true, false},
		{"attribute_conflict", reviewR1OtherGTIN, reviewR1CoreGTIN, "", "ambiguous", true, false},
		{"barcode_conflict", reviewR1OtherGTIN, "", reviewR1CoreGTIN, "ambiguous", true, false},
		{"missing", "ABSENT", "", "", "missing", false, true},
		{"empty", "", "", "", "missing", false, true},
		{"invalid_checksum", "5901234123458", "", "", "ambiguous", false, false},
	}
	for _, mode := range []string{"manual", "candidate"} {
		for _, tc := range cases {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				r, source := reviewR1Fixture(t, tc.metadata, tc.option, tc.barcode)
				ctx := context.Background()
				nodes := reviewR1Nodes(t, r, source)
				norm := NormalizeSnapshot(nodes[0].Rule)
				gtin := norm.Fields["gtin"]
				if gtin.State != tc.state || gtin.Trusted != (tc.state == "known") {
					t.Fatalf("GTIN source lost: %#v", gtin)
				}
				if tc.metadata != "ABSENT" && tc.metadata != "" {
					found := false
					for _, ev := range gtin.Evidence {
						if ev.Raw == tc.metadata && ev.Source == "catalog" && ev.Verified {
							found = true
						}
					}
					if !found {
						t.Fatal("native Woo evidence not retained")
					}
				}
				if tc.option != "" || tc.barcode != "" {
					if len(gtin.Evidence) != 2 {
						t.Fatal("one GTIN overwrote the other")
					}
				}
				if norm.Fields["color"].Value != "black" || norm.Fields["size"].Value != "alpha:m" || norm.Fields["brand"].Value != "authored catalog brand" || norm.Fields["model"].Value != "model-01" {
					t.Fatal("unrelated identity fields changed")
				}
				pair, e := ComparePair(nodes[0].Rule, nodes[1].Rule, nil)
				if e != nil || pair.HardConflict != tc.hard {
					t.Fatal("hard conflict mismatch", e, pair)
				}
				if tc.hard && !contains(pair.ReasonCodes, "GTIN_CONFLICT") {
					t.Fatal("wrong conflict reason", pair.ReasonCodes)
				}
				var candidate *ReviewCandidate
				if mode == "candidate" {
					c := reviewR1Candidate(t, r, nodes)
					candidate = &c
				}
				choice := reviewR1Choice(r, source, candidate)
				d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "decision", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "match", Choices: []ReviewChoice{choice}})
				if tc.hard {
					if !errors.Is(e, ErrReviewGroup) {
						t.Fatal("GTIN conflict draft accepted", e)
					}
					r.unchanged(t)
					return
				}
				if e != nil {
					t.Fatal(e)
				}
				preview, e := r.service.Preview(ctx, r.f.admin, r.session.ID, "preview", ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}})
				if !tc.approve {
					if !errors.Is(e, ErrReviewGroup) || !contains(pair.ReasonCodes, "INVALID_GTIN") {
						t.Fatal("invalid native GTIN bypassed review", e, pair.ReasonCodes)
					}
					r.unchanged(t)
					return
				}
				if e != nil {
					t.Fatal(e)
				}
				receipt, e := r.service.Approve(ctx, r.f.admin, r.session.ID, "approve", ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}}, PreviewID: preview.ID, Digest: preview.Digest, ConfirmCatalogOnly: true})
				if e != nil || !receipt.CatalogOnly {
					t.Fatal("valid control failed", e)
				}
				r.unchanged(t)
			})
		}
	}
}

func TestReviewR1GTINSourceScope(t *testing.T) {
	for _, mode := range []string{"foreign_platform", "wrong_metadata_tag"} {
		t.Run(mode, func(t *testing.T) {
			r, source := reviewR1Fixture(t, reviewR1CoreGTIN, "", "")
			if mode == "foreign_platform" {
				for i, scope := range r.session.Scopes {
					if scope.Platform == "lazada" {
						source = r.ids[i]
						break
					}
				}
				changeReviewSnapshot(t, r, source, func(v *VariantSnapshot) {
					v.RawAllowed["source_metadata"] = json.RawMessage(`{"source_platform":"woocommerce","global_unique_id":"4006381333931"}`)
				})
			} else {
				changeReviewSnapshot(t, r, source, func(v *VariantSnapshot) {
					v.RawAllowed["source_metadata"] = json.RawMessage(`{"source_platform":"lazada","global_unique_id":"4006381333931"}`)
				})
			}
			nodes := reviewR1Nodes(t, r, source)
			gtin := NormalizeSnapshot(nodes[0].Rule).Fields["gtin"]
			if gtin.State != "missing" || gtin.Trusted {
				t.Fatal("foreign metadata promoted to Woo GTIN", gtin)
			}
			r.unchanged(t)
		})
	}
}

// Reconstruct old persisted rule projections WITHOUT changing native snapshots.
// This is an authored pre-patch decision/preview, not a source update race.
func reviewR1LegacyDecision(t *testing.T, r *reviewFixture, source string, backed bool) (string, ReviewPreview) {
	t.Helper()
	nodes := reviewR1Nodes(t, r, source)
	attributes := []Attribute{}
	for _, a := range nodes[0].Rule.Attributes {
		if !(a.Name == "gtin" && a.Source == "catalog" && a.Raw == reviewR1OtherGTIN) {
			attributes = append(attributes, a)
		}
	}
	nodes[0].Rule.Attributes = attributes
	var candidate *ReviewCandidate
	if backed {
		c := reviewR1Candidate(t, r, nodes)
		candidate = &c
	}
	choice := reviewR1Choice(r, source, candidate)
	rules, e := applyReviewProof(choice, nodes)
	if e != nil {
		t.Fatal(e)
	}
	group, e := CompareGroup(rules, nil)
	if e != nil || !group.Eligible {
		t.Fatal("legacy setup must be eligible", e, group)
	}
	input := ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "match", Choices: []ReviewChoice{choice}, SupersedesIDs: []string{}}
	ev := reviewDecisionEvidence{Choices: []reviewChoiceEvidence{{Nodes: nodes, Rules: group, Candidate: candidate}}, Superseded: []ReviewDecision{}}
	payload, _ := json.Marshal(input)
	b, _ := json.Marshal(ev)
	id := newSessionID()
	mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_reviews SET revision=2 WHERE session_id=$1::uuid`, r.session.ID)
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_review_decisions(id,session_id,session_revision,created_revision,actor_id,action,payload,evidence) VALUES($1::uuid,$2::uuid,1,2,$3::uuid,'match',$4,$5)`, id, r.session.ID, r.f.admin, payload, b)
	ctx := context.Background()
	tx, _, e := r.service.tx(ctx, r.f.admin, r.session.ID, r.f.shop, true)
	if e != nil {
		t.Fatal(e)
	}
	defer rollbackSession(tx)
	d, _, e := loadReviewDecision(ctx, tx, r.session.ID, id)
	if e != nil {
		t.Fatal(e)
	}
	proof := reviewPreviewEvidence{Decisions: []ReviewDecision{d}, Evidence: []reviewDecisionEvidence{ev}}
	preview := ReviewPreview{ID: newSessionID(), Digest: sessionHash([]any{r.session.ID, int64(1), int64(2), proof}), DecisionIDs: []string{id}, SessionRevision: "1", ReviewRevision: "2"}
	ids, _ := json.Marshal(preview.DecisionIDs)
	b, _ = json.Marshal(proof)
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_review_previews(id,session_id,actor_id,session_revision,review_revision,decision_ids,digest,evidence) VALUES($1::uuid,$2::uuid,$3::uuid,1,2,$4,$5,$6)`, preview.ID, r.session.ID, r.f.admin, ids, preview.Digest, b)
	if e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	return id, preview
}

func TestReviewR1LegacyDecisionAndPreviewRecheckGTIN(t *testing.T) {
	for _, backed := range []bool{false, true} {
		name := "manual"
		if backed {
			name = "candidate"
		}
		t.Run(name, func(t *testing.T) {
			r, source := reviewR1Fixture(t, reviewR1OtherGTIN, "", "")
			id, legacy := reviewR1LegacyDecision(t, r, source, backed)
			ctx := context.Background()
			expected := ErrReviewGroup
			if backed {
				expected = ErrReviewEvidence
			}
			if _, e := r.service.Preview(ctx, r.f.admin, r.session.ID, "new-preview", ReviewPreviewInput{ReviewScopeInput: r.scope("2"), DecisionIDs: []string{id}}); !errors.Is(e, expected) {
				t.Fatal("legacy decision bypassed GTIN", e)
			}
			if _, e := r.service.Approve(ctx, r.f.admin, r.session.ID, "old-preview", ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope("2"), DecisionIDs: []string{id}}, PreviewID: legacy.ID, Digest: legacy.Digest, ConfirmCatalogOnly: true}); !errors.Is(e, expected) {
				t.Fatal("legacy preview bypassed GTIN", e)
			}
			var status string
			var approved, used bool
			if e := r.f.db.Pool.QueryRow(ctx, `SELECT d.status,d.approved_by IS NOT NULL,p.used_at IS NOT NULL FROM onboarding_review_decisions d CROSS JOIN onboarding_review_previews p WHERE d.id=$1::uuid AND p.id=$2::uuid`, id, legacy.ID).Scan(&status, &approved, &used); e != nil || status != "DRAFT" || approved || used {
				t.Fatal("blocked approval mutated receipt", e)
			}
			var count int
			if e := r.f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_review_feedback`).Scan(&count); e != nil || count != 0 {
				t.Fatal("blocked decision produced feedback", e)
			}
			r.unchanged(t)
		})
	}
}

func TestReviewR1PreviouslyApprovedGTINConflictRequiresVerification(t *testing.T) {
	r, source := reviewR1Fixture(t, reviewR1OtherGTIN, "", "")
	id, _ := reviewR1LegacyDecision(t, r, source, false)
	mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_review_decisions SET status='APPROVED',approved_by=$2::uuid,approved_at=clock_timestamp() WHERE id=$1::uuid`, id, r.f.admin)
	build, e := r.service.Build(context.Background(), r.f.admin, r.session.ID, "recheck", ReviewBuildInput{ReviewScopeInput: r.scope("2"), SourceIDs: []string{source}})
	if e != nil {
		t.Fatal(e)
	}
	page, e := r.service.Candidates(context.Background(), r.f.admin, r.f.shop, r.session.ID, "", source, "", 100)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, c := range page.Items {
		if c.Outcome == "VERIFIED_EXISTING" || !c.RequiresReview {
			t.Fatal("legacy GTIN conflict collapsed")
		}
		found = found || contains(c.Reasons, "PRIOR_LINK_REQUIRES_VERIFICATION")
	}
	if !found || strings.Contains(build.Status, "EXISTING_LINKS_RECHECKED") {
		t.Fatal("legacy conflict was not rechecked")
	}
	r.unchanged(t)
}
