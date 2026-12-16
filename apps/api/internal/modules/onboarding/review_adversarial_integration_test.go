//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReviewMatcherFailsClosedWithRealOutsidePool(t *testing.T) {
	r := newReviewFixture(t, true)
	p := r.f.db.Pool
	ctx := context.Background()
	// This UUID really exists in Core, but the Go-selected pool is capped at 128.
	mustSessionSQL(t, p, `INSERT INTO product_variants(product_id,sku,color,size) SELECT (SELECT product_id FROM product_variants WHERE id=$1::uuid),'EXTRA-'||g,'BLACK','X'||g FROM generate_series(1,129) g`, r.core)
	r.before = sessionBusinessFingerprint(t, p)
	r.service.matcher = matcherFunc(func(_ context.Context, q MatcherRequest) (MatcherResponse, error) {
		out := goodMatcherResponse(q, false)
		if q.Mode == "to_core" {
			if len(q.Scopes[0].IDs) != 128 {
				t.Fatal("pool cap")
			}
			ids := []string{}
			for _, n := range q.Snapshots {
				ids = append(ids, strings.TrimPrefix(n.ID, "core:"))
			}
			var outside string
			if e := p.QueryRow(ctx, `SELECT id::text FROM product_variants WHERE NOT(id::text=ANY($1::text[])) LIMIT 1`, ids).Scan(&outside); e != nil {
				t.Fatal(e)
			}
			out.Results[0].Candidates[0].ID = "core:" + outside
		}
		return out, nil
	})
	out, e := r.service.Build(ctx, r.f.admin, r.session.ID, "outside-real", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: []string{r.ids[0]}})
	if e != nil {
		t.Fatal(e)
	}
	if !strings.HasPrefix(out.Status, "EXACT_MANUAL_FALLBACK/") {
		t.Fatal("real UUID outside pool accepted")
	}
	r.unchanged(t)
}

func TestReviewMatcherFailureFallbacks(t *testing.T) {
	for _, mode := range []string{"NaN", "model", "digest", "timeout", "payload"} {
		t.Run(mode, func(t *testing.T) {
			r := newReviewFixture(t, true)
			if mode == "timeout" || mode == "payload" {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					if mode == "timeout" {
						select {
						case <-req.Context().Done():
						case <-time.After(100 * time.Millisecond):
						}
					} else {
						w.Write([]byte(`{"not":"a valid response"}`))
					}
				}))
				defer server.Close()
				client, e := NewHTTPMatcher(server.URL, strings.Repeat("k", 32))
				if e != nil {
					t.Fatal(e)
				}
				client.client.Timeout = 20 * time.Millisecond
				r.service.matcher = client
			} else {
				r.service.matcher = matcherFunc(func(ctx context.Context, q MatcherRequest) (MatcherResponse, error) {
					out := goodMatcherResponse(q, false)
					if len(out.Results[0].Candidates) > 0 {
						switch mode {
						case "NaN":
							out.Results[0].Candidates[0].Score = math.NaN()
						case "model":
							s := "unknown"
							out.Model = &s
						case "digest":
							out.Digest = strings.Repeat("f", 64)
						}
					}
					return out, nil
				})
			}
			start := time.Now()
			out, e := r.service.Build(context.Background(), r.f.admin, r.session.ID, "fallback", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: []string{r.ids[0]}})
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(out.Status, "FALLBACK") || time.Since(start) > 3*time.Second {
				t.Fatal("failed matcher blocked fallback", out.Status)
			}
			page, e := r.service.Candidates(context.Background(), r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "", 100)
			if e != nil {
				t.Fatal(e)
			}
			for _, c := range page.Items {
				if c.ModelVersion != nil || c.Method == "M2b" || !c.RequiresReview {
					t.Fatal("untrusted model output persisted")
				}
			}
			r.unchanged(t)
		})
	}
}

func TestReviewCandidateBindingsAndEntireBatch(t *testing.T) {
	r := newReviewFixture(t, true)
	ctx := context.Background()
	build, e := r.service.Build(ctx, r.f.admin, r.session.ID, "build", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: []string{r.ids[0]}})
	if e != nil {
		t.Fatal(e)
	}
	page, e := r.service.Candidates(ctx, r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "", 100)
	if e != nil {
		t.Fatal(e)
	}
	var candidate ReviewCandidate
	for _, c := range page.Items {
		if c.Target != nil && c.Target.Kind == "core" {
			candidate = c
			break
		}
	}
	if candidate.ID == "" {
		t.Fatal("exact core candidate missing")
	}
	choice := r.choice(r.ids[1])
	choice.Kind = "match"
	choice.Target = candidate.Target
	choice.CandidateID = &candidate.ID
	choice.BatchID = &build.ID
	if _, e = r.service.Decide(ctx, r.f.admin, r.session.ID, "wrong-source", ReviewDecisionInput{ReviewScopeInput: r.scope("2"), Action: "match", Choices: []ReviewChoice{choice}}); !errors.Is(e, ErrReviewEvidence) {
		t.Fatal("candidate source replaced", e)
	}
	choice = r.choice(r.ids[0])
	choice.Kind = "match"
	choice.Target = candidate.Target
	choice.CandidateID = &candidate.ID
	choice.BatchID = &build.ID
	d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "candidate", ReviewDecisionInput{ReviewScopeInput: r.scope("2"), Action: "match", Choices: []ReviewChoice{choice}})
	if e != nil {
		t.Fatal(e)
	}
	preview, e := r.service.Preview(ctx, r.f.admin, r.session.ID, "preview", ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}})
	if e != nil {
		t.Fatal(e)
	}
	in := ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID, newSessionID()}}, PreviewID: preview.ID, Digest: preview.Digest, ConfirmCatalogOnly: true}
	if _, e = r.service.Approve(ctx, r.f.admin, r.session.ID, "wrong-list", in); e == nil {
		t.Fatal("preview approved different explicit IDs")
	}
	changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) { v.Attributes["Size"] = "L" })
	in.DecisionIDs = []string{d.ID}
	if _, e = r.service.Approve(ctx, r.f.admin, r.session.ID, "changed-candidate", in); e == nil {
		t.Fatal("candidate stale evidence approved")
	}
	r.unchanged(t)
}

func TestReviewGroupImageDoesNotOverrideSize(t *testing.T) {
	r := newReviewFixture(t, false)
	changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) {
		v.Images = []ImageObservation{{Status: "processed", ContentHash: strings.Repeat("f", 64)}}
	})
	changeReviewSnapshot(t, r, r.ids[1], func(v *VariantSnapshot) {
		v.Attributes["Size"] = "L"
		v.Images = []ImageObservation{{Status: "processed", ContentHash: strings.Repeat("f", 64)}}
	})
	choice := r.choice(r.ids[0])
	choice.Kind = "match"
	choice.Target = &ReviewTarget{"snapshot", r.ids[1]}
	if _, e := r.service.Decide(context.Background(), r.f.admin, r.session.ID, "same-image", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "match", Choices: []ReviewChoice{choice}}); !errors.Is(e, ErrReviewGroup) {
		t.Fatal("same image overrode size", e)
	}
	r.unchanged(t)
}

func TestReviewFeedbackSkipNeverNegative(t *testing.T) {
	r := newReviewFixture(t, false)
	ctx := context.Background()
	choice := ReviewChoice{Kind: "skip", Members: []string{r.ids[0]}, Verifications: []ReviewVerification{}}
	d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "skip", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "skip", Choices: []ReviewChoice{choice}, SupersedesIDs: []string{}})
	if e != nil {
		t.Fatal(e)
	}
	reviewApprove(t, r, d.ReviewRevision, d.ID)
	var label string
	var b []byte
	if e = r.f.db.Pool.QueryRow(ctx, `SELECT label,evidence FROM onboarding_review_feedback WHERE decision_id=$1::uuid`, d.ID).Scan(&label, &b); e != nil {
		t.Fatal(e)
	}
	if label != "unlabeled" || !json.Valid(b) {
		t.Fatal("skip labeled negative")
	}
	r.unchanged(t)
}

func TestReviewExistingCoreHistoryNeverMerged(t *testing.T) {
	r := newReviewFixture(t, true)
	p := r.f.db.Pool
	ctx := context.Background()
	other := reviewCore(t, r, "OTHER", "M")
	for i, core := range []string{r.core, other} {
		order := newSessionID()
		mustSessionSQL(t, p, `INSERT INTO orders(id,reference,status) VALUES($1::uuid,$2,'delivered')`, order, "historic-"+strconv.Itoa(i))
		mustSessionSQL(t, p, `INSERT INTO order_items(order_id,variant_id,reservation_id,sku,name,quantity,unit_price_minor) VALUES($1::uuid,$2::uuid,$3::uuid,$4,'Historical unit',1,99000)`, order, core, newSessionID(), "HISTORY-"+strconv.Itoa(i))
		var product, variant, channel string
		if e := p.QueryRow(ctx, `SELECT v.external_product_id,v.external_variant_id,os.channel_id::text FROM onboarding_variant_snapshots v JOIN onboarding_source_runs run ON run.id=v.run_id JOIN onboarding_scopes os ON os.id=run.scope_id WHERE v.id=$1::uuid`, r.ids[i]).Scan(&product, &variant, &channel); e != nil {
			t.Fatal(e)
		}
		mustSessionSQL(t, p, `INSERT INTO channel_listings(channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,external_verified_at) VALUES($1::uuid,$2::uuid,'SAME',$3,$4,true,clock_timestamp())`, channel, core, product, variant)
	}
	r.before = sessionBusinessFingerprint(t, p)
	tx, epoch, e := r.service.tx(ctx, r.f.admin, r.session.ID, r.f.shop, true)
	if e != nil {
		t.Fatal(e)
	}
	node, e := loadReviewNode(ctx, tx, r.session.ID, r.f.shop, epoch.session, ReviewTarget{"core", r.core})
	rollbackSession(tx)
	if e != nil || !node.HasHistory {
		t.Fatal("history evidence missing", e)
	}
	choice := r.choice(r.ids[0], r.ids[1])
	choice.Kind = "match"
	choice.Target = &ReviewTarget{"core", r.core}
	if _, e = r.service.Decide(ctx, r.f.admin, r.session.ID, "merge-historical", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "match", Choices: []ReviewChoice{choice}}); !errors.Is(e, ErrReviewGroup) {
		t.Fatal("existing Core histories merged", e)
	}
	choice = r.choice(r.ids[0])
	choice.Kind = "match"
	choice.Target = &ReviewTarget{"snapshot", r.ids[2]}
	if _, e = r.service.Decide(ctx, r.f.admin, r.session.ID, "indirect-history", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "match", Choices: []ReviewChoice{choice}}); !errors.Is(e, ErrReviewGroup) {
		t.Fatal("Core bypassed through external target", e)
	}
	r.unchanged(t)
}

func TestReviewSameCoreBatchChecksCrossDecisionChannel(t *testing.T) {
	r := newReviewFixture(t, true)
	ctx := context.Background()
	var run string
	if e := r.f.db.Pool.QueryRow(ctx, `SELECT run_id::text FROM onboarding_variant_snapshots WHERE id=$1::uuid`, r.ids[0]).Scan(&run); e != nil {
		t.Fatal(e)
	}
	second := newSessionID()
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_variant_snapshots(id,run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) SELECT $2::uuid,run_id,external_product_id||'2',external_variant_id||'2',original_sku,listing_status,raw_allowed,normalized||jsonb_build_object('external_product_id',external_product_id||'2','external_variant_id',external_variant_id||'2'),images,source_at,repeat('c',64) FROM onboarding_variant_snapshots WHERE id=$1::uuid`, r.ids[0], second)
	decisions := []string{}
	rev := "1"
	for _, id := range []string{r.ids[0], second} {
		choice := r.choice(id)
		choice.Kind = "match"
		choice.Target = &ReviewTarget{"core", r.core}
		d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, newSessionID(), ReviewDecisionInput{ReviewScopeInput: r.scope(rev), Action: "match", Choices: []ReviewChoice{choice}})
		if e != nil {
			t.Fatal(e)
		}
		rev = d.ReviewRevision
		decisions = append(decisions, d.ID)
	}
	if _, e := r.service.Preview(ctx, r.f.admin, r.session.ID, "cross-channel", ReviewPreviewInput{ReviewScopeInput: r.scope(rev), DecisionIDs: decisions}); !errors.Is(e, ErrReviewGroup) {
		t.Fatal("same Core separate decisions escaped group check", e)
	}
	r.unchanged(t)
}

func TestReviewConnectionChangeDuringMatcher(t *testing.T) {
	r := newReviewFixture(t, true)
	ctx := context.Background()
	changed := false
	r.service.matcher = matcherFunc(func(_ context.Context, q MatcherRequest) (MatcherResponse, error) {
		if !changed {
			changed = true
			channel := r.session.Scopes[0].ChannelID
			if channel == r.f.woo {
				mustSessionSQL(t, r.f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, channel)
			} else {
				mustSessionSQL(t, r.f.db.Pool, `UPDATE lazada_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, channel)
			}
		}
		return goodMatcherResponse(q, false), nil
	})
	if _, e := r.service.Build(ctx, r.f.admin, r.session.ID, "drift", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: []string{r.ids[0]}}); !errors.Is(e, ErrConnectionChanged) {
		t.Fatal("connection changed during inference accepted", e)
	}
	var batches int
	if e := r.f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM onboarding_match_batches WHERE session_id=$1::uuid`, r.session.ID).Scan(&batches); e != nil || batches != 0 {
		t.Fatal("stale matcher result persisted", e)
	}
}
