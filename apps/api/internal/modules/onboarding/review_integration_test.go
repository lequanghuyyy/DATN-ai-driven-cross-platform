//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type reviewFixture struct {
	f       *sessionFixture
	service *ReviewService
	session Session
	ids     []string
	core    string
	before  string
}

func newReviewFixture(t *testing.T, withCore bool) *reviewFixture {
	t.Helper()
	f := newSessionFixture(t)
	session := f.create(t, f.woo, f.lazadaA, f.lazadaB)
	r := &reviewFixture{f: f, session: session, service: NewReviewService(f.db.Pool, nil)}
	p := f.db.Pool
	for i, scope := range session.Scopes {
		var generation int64
		var hash string
		if e := p.QueryRow(context.Background(), `SELECT connection_generation,identity_hash FROM onboarding_scopes WHERE id=$1::uuid`, scope.ID).Scan(&generation, &hash); e != nil {
			t.Fatal(e)
		}
		run := newSessionID()
		mustSessionSQL(t, p, `INSERT INTO onboarding_source_runs(id,session_id,scope_id,session_revision,connection_generation,identity_hash,capabilities,catalog_complete,status) VALUES($1::uuid,$2::uuid,$3::uuid,1,$4,$5,'{}',true,'PARTIAL')`, run, session.ID, scope.ID, generation, hash)
		mustSessionSQL(t, p, `UPDATE onboarding_scopes SET current_source_run_id=$2::uuid WHERE id=$1::uuid`, scope.ID, run)
		v := VariantSnapshot{ProductID: fmt.Sprint(100 + i), VariantID: fmt.Sprint(200 + i), SKU: "SAME", Title: "Authored Black shirt", Currency: "VND", Status: "active", Attributes: map[string]string{"Color": "BLACK", "Size": "M", "Pack": "1"}, RawAllowed: map[string]json.RawMessage{}, ImageURLs: []string{}, Images: []ImageObservation{}, ReasonCodes: []string{}, SourceAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
		id := newSessionID()
		b, _ := json.Marshal(v)
		mustSessionSQL(t, p, `INSERT INTO onboarding_variant_snapshots(id,run_id,external_product_id,external_variant_id,original_sku,listing_status,raw_allowed,normalized,images,source_at,fingerprint) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'{}',$7,'[]',$8,$9)`, id, run, v.ProductID, v.VariantID, v.SKU, v.Status, b, v.SourceAt, sessionHash(v))
		r.ids = append(r.ids, id)
	}
	if withCore {
		r.core = reviewCore(t, r, "SAME", "M")
	}
	r.before = sessionBusinessFingerprint(t, p)
	return r
}
func reviewCore(t *testing.T, r *reviewFixture, sku, size string) string {
	t.Helper()
	ctx := context.Background()
	p := r.f.db.Pool
	product, id := newSessionID(), newSessionID()
	mustSessionSQL(t, p, `INSERT INTO products(id,name,status,currency) VALUES($1::uuid,'Core existing','active','VND')`, product)
	mustSessionSQL(t, p, `INSERT INTO product_variants(id,product_id,sku,color,size) VALUES($1::uuid,$2::uuid,$3,'BLACK',$4)`, id, product, sku, size)
	mustSessionSQL(t, p, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,0,0,0)`, id)
	_ = ctx
	return id
}
func (r *reviewFixture) scope(rev string) ReviewScopeInput {
	return ReviewScopeInput{ShopID: r.f.shop, SessionRevision: "1", ReviewRevision: rev}
}
func (r *reviewFixture) choice(ids ...string) ReviewChoice {
	return ReviewChoice{Kind: "create", Members: ids, MetadataSourceID: ids[0], UnitListingConfirmed: true, Verifications: []ReviewVerification{}, NewFamilyKey: "authored-family"}
}
func (r *reviewFixture) unchanged(t *testing.T) {
	t.Helper()
	if sessionBusinessFingerprint(t, r.f.db.Pool) != r.before {
		t.Fatal("review wrote Core, balance, native receipt or outbox")
	}
}
func reviewApprove(t *testing.T, r *reviewFixture, rev string, ids ...string) ReviewReceipt {
	t.Helper()
	ctx := context.Background()
	preview, e := r.service.Preview(ctx, r.f.admin, r.session.ID, newSessionID(), ReviewPreviewInput{ReviewScopeInput: r.scope(rev), DecisionIDs: ids})
	if e != nil {
		t.Fatal(e)
	}
	receipt, e := r.service.Approve(ctx, r.f.admin, r.session.ID, newSessionID(), ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope(rev), DecisionIDs: ids}, PreviewID: preview.ID, Digest: preview.Digest, ConfirmCatalogOnly: true})
	if e != nil {
		t.Fatal(e)
	}
	return receipt
}

func TestReviewEmptyExistingAndAddedChannel(t *testing.T) {
	for _, withCore := range []bool{false, true} {
		t.Run(strconv.FormatBool(withCore), func(t *testing.T) {
			r := newReviewFixture(t, withCore)
			ctx := context.Background()
			var nodes []reviewNode
			r.service.matcher = matcherFunc(func(ctx context.Context, q MatcherRequest) (MatcherResponse, error) {
				tx, e := r.f.db.Pool.Begin(ctx)
				if e != nil {
					return MatcherResponse{}, e
				}
				defer tx.Rollback(context.Background())
				if _, e = tx.Exec(ctx, `LOCK TABLE shops IN ACCESS EXCLUSIVE MODE NOWAIT`); e != nil {
					t.Fatal("DB transaction spans matcher", e)
				}
				return goodMatcherResponse(q, false), nil
			})
			build, e := r.service.Build(ctx, r.f.admin, r.session.ID, "build", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: []string{r.ids[0]}})
			if e != nil {
				t.Fatal(e)
			}
			if build.ReviewRevision != "2" || build.CandidateCount == 0 || len(build.Groups) != 1 {
				t.Fatalf("unexpected grouping %#v", build)
			}
			if withCore && (build.Groups[0].Target == nil || build.Groups[0].Target.ID != r.core) {
				t.Fatal("Core not prioritized")
			}
			page, e := r.service.Candidates(ctx, r.f.admin, r.f.shop, r.session.ID, "", "", "", 1)
			if e != nil || len(page.Items) != 1 || page.NextAfter == "" {
				t.Fatal("paging", e)
			}
			page2, e := r.service.Candidates(ctx, r.f.staff, r.f.shop, r.session.ID, page.NextAfter, "", "", 100)
			if e != nil || len(page2.Items) == 0 {
				t.Fatal("staff paging", e)
			}
			foundCore := false
			for _, candidate := range append(page.Items, page2.Items...) {
				if candidate.Target != nil && (candidate.TargetProduct == nil || candidate.TargetProduct.Title == "" || candidate.TargetProduct.SKU == "") {
					t.Fatal("verified candidate lacks seller product information")
				}
				if candidate.Target != nil && candidate.Target.Kind == "core" {
					foundCore = true
					if candidate.TargetProduct.Title != "Core existing" || candidate.TargetProduct.Color != "BLACK" {
						t.Fatalf("wrong Core product presentation: %#v", candidate.TargetProduct)
					}
				}
			}
			if withCore && !foundCore {
				t.Fatal("Core product presentation not exercised")
			}
			choice := r.choice(r.ids[0])
			if withCore {
				choice.Kind = "match"
				choice.Target = &ReviewTarget{"core", r.core}
				choice.MetadataSourceID = r.core
			} else {
				choice.Kind = "match"
				choice.Target = &ReviewTarget{"snapshot", r.ids[1]}
			}
			d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "choice", ReviewDecisionInput{ReviewScopeInput: r.scope("2"), Action: "match", Choices: []ReviewChoice{choice}, SupersedesIDs: []string{}})
			if e != nil {
				t.Fatal(e)
			}
			receipt := reviewApprove(t, r, d.ReviewRevision, d.ID)
			if receipt.ReviewRevision != "4" || !receipt.CatalogOnly {
				t.Fatal("approval revision")
			}
			feed, e := r.service.Feedback(ctx, r.f.admin, r.f.shop, r.session.ID, "", 20)
			if e != nil || len(feed.Items) != 0 {
				t.Fatal("uncurated feedback exported", e)
			}
			_, e = r.service.Curate(ctx, r.f.admin, r.session.ID, "curate", ReviewCurateInput{ReviewScopeInput: r.scope("4"), DecisionIDs: []string{d.ID}})
			if e != nil {
				t.Fatal(e)
			}
			feed, e = r.service.Feedback(ctx, r.f.admin, r.f.shop, r.session.ID, "", 20)
			if e != nil || len(feed.Items) != 1 || feed.Items[0].Label != "positive" {
				t.Fatal("curated export", e)
			}
			// Same approved identity/evidence collapses; changed option evidence requires review.
			again, e := r.service.Build(ctx, r.f.admin, r.session.ID, "recheck", ReviewBuildInput{ReviewScopeInput: r.scope("5"), SourceIDs: []string{r.ids[0]}})
			if e != nil {
				t.Fatal(e)
			}
			if again.Status != "EXISTING_LINKS_RECHECKED/EXISTING_LINKS_RECHECKED" {
				t.Fatal("unchanged reviewed link was reranked", again.Status)
			}
			c, e := r.service.Candidates(ctx, r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "VERIFIED_EXISTING", 20)
			if e != nil || len(c.Items) != 1 || c.Items[0].RequiresReview {
				t.Fatal("approved identity not rechecked", e)
			}
			changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) { v.Attributes["Size"] = "L" })
			_, e = r.service.Build(ctx, r.f.admin, r.session.ID, "changed", ReviewBuildInput{ReviewScopeInput: r.scope(again.ReviewRevision), SourceIDs: []string{r.ids[0]}})
			if e != nil {
				t.Fatal(e)
			}
			c, e = r.service.Candidates(ctx, r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "", 100)
			if e != nil {
				t.Fatal(e)
			}
			for _, row := range c.Items {
				if row.Outcome == "VERIFIED_EXISTING" {
					t.Fatal("changed evidence reused")
				}
			}
			_ = nodes
			r.unchanged(t)
		})
	}
}
func changeReviewSnapshot(t *testing.T, r *reviewFixture, id string, change func(*VariantSnapshot)) {
	t.Helper()
	var b []byte
	if e := r.f.db.Pool.QueryRow(context.Background(), `SELECT normalized FROM onboarding_variant_snapshots WHERE id=$1::uuid`, id).Scan(&b); e != nil {
		t.Fatal(e)
	}
	var v VariantSnapshot
	json.Unmarshal(b, &v)
	change(&v)
	b, _ = json.Marshal(v)
	mustSessionSQL(t, r.f.db.Pool, `UPDATE onboarding_variant_snapshots SET normalized=$2,fingerprint=$3,original_sku=$4 WHERE id=$1::uuid`, id, b, sessionHash(v), v.SKU)
}

func TestReviewTwoApproversStaleTabsAndReplay(t *testing.T) {
	r := newReviewFixture(t, false)
	ctx := context.Background()
	p := r.f.db.Pool
	second := newSessionID()
	mustSessionSQL(t, p, `INSERT INTO users(id,email,password_hash,role) VALUES($1::uuid,$2,repeat('x',60),'ADMIN')`, second, second+"@fixture.invalid")
	mustSessionSQL(t, p, `INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage) VALUES($1::uuid,$2::uuid,true)`, r.f.shop, second)
	r.before = sessionBusinessFingerprint(t, p)
	d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "draft", ReviewDecisionInput{ReviewScopeInput: r.scope("1"), Action: "create", Choices: []ReviewChoice{r.choice(r.ids[0])}, SupersedesIDs: []string{}})
	if e != nil {
		t.Fatal(e)
	}
	previews := []ReviewPreview{}
	for _, actor := range []string{r.f.admin, second} {
		v, e := r.service.Preview(ctx, actor, r.session.ID, newSessionID(), ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}})
		if e != nil {
			t.Fatal(e)
		}
		previews = append(previews, v)
	}
	start := make(chan struct{})
	type result struct {
		receipt    ReviewReceipt
		err        error
		in         ReviewApproveInput
		actor, key string
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i, actor := range []string{r.f.admin, second} {
		wg.Add(1)
		go func(i int, actor string) {
			defer wg.Done()
			<-start
			in := ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope("2"), DecisionIDs: []string{d.ID}}, PreviewID: previews[i].ID, Digest: previews[i].Digest, ConfirmCatalogOnly: true}
			key := newSessionID()
			v, e := r.service.Approve(ctx, actor, r.session.ID, key, in)
			results <- result{v, e, in, actor, key}
		}(i, actor)
	}
	close(start)
	wg.Wait()
	close(results)
	passed, stale := 0, 0
	for result := range results {
		if result.err == nil {
			passed++
			v, e := r.service.Approve(ctx, result.actor, r.session.ID, result.key, result.in)
			if e != nil || !v.Repeated {
				t.Fatal("approval replay", e)
			}
			result.in.Digest = strings.Repeat("f", 64)
			if _, e = r.service.Approve(ctx, result.actor, r.session.ID, result.key, result.in); !errors.Is(e, ErrSessionConflict) {
				t.Fatal("key collision", e)
			}
		} else if errors.Is(result.err, ErrSessionStale) {
			stale++
		} else {
			t.Fatal(result.err)
		}
	}
	if passed != 1 || stale != 1 {
		t.Fatal("lost update", passed, stale)
	}
	if _, e = r.service.Decide(ctx, r.f.admin, r.session.ID, "stale", ReviewDecisionInput{ReviewScopeInput: r.scope("2"), Action: "skip", Choices: []ReviewChoice{{Kind: "skip", Members: []string{r.ids[1]}}}}); !errors.Is(e, ErrSessionStale) {
		t.Fatal("old tab overwrote", e)
	}
	r.unchanged(t)
}

func TestReviewScopeAndConflicts(t *testing.T) {
	for _, mode := range []string{"outsider", "staff_write", "wrong_shop", "generation", "changed_snapshot", "hard_size", "duplicate_channel", "draft_target", "foreign_candidate", "duplicate_core_create", "preview_changed"} {
		t.Run(mode, func(t *testing.T) {
			r := newReviewFixture(t, mode == "duplicate_core_create")
			ctx := context.Background()
			actor := r.f.admin
			scope := r.scope("1")
			choice := r.choice(r.ids[0])
			choice.Kind = "match"
			choice.Target = &ReviewTarget{"snapshot", r.ids[1]}
			action := "match"
			switch mode {
			case "outsider":
				actor = r.f.outsider
			case "staff_write":
				actor = r.f.staff
			case "wrong_shop":
				scope.ShopID = newSessionID()
			case "generation":
				channel := r.session.Scopes[0].ChannelID
				if channel == r.f.woo {
					mustSessionSQL(t, r.f.db.Pool, `UPDATE woocommerce_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, channel)
				} else {
					mustSessionSQL(t, r.f.db.Pool, `UPDATE lazada_connections SET generation=generation+1 WHERE channel_id=$1::uuid`, channel)
				}
			case "hard_size":
				changeReviewSnapshot(t, r, r.ids[1], func(v *VariantSnapshot) { v.Attributes["Size"] = "L" })
			case "duplicate_channel":
				choice.Target = &ReviewTarget{"snapshot", r.ids[0]}
			case "draft_target":
				changeReviewSnapshot(t, r, r.ids[1], func(v *VariantSnapshot) {
					v.RawAllowed["source_metadata"] = json.RawMessage(`{"source_platform":"tiki","identity_kind":"request"}`)
				})
			case "foreign_candidate":
				id, batch := newSessionID(), newSessionID()
				choice.CandidateID = &id
				choice.BatchID = &batch
			case "duplicate_core_create":
				choice = r.choice(r.ids[0])
				action = "create"
			}
			d, e := r.service.Decide(ctx, actor, r.session.ID, "decision", ReviewDecisionInput{ReviewScopeInput: scope, Action: action, Choices: []ReviewChoice{choice}})
			if mode == "changed_snapshot" || mode == "preview_changed" {
				if e != nil {
					t.Fatal(e)
				}
				var preview ReviewPreview
				preview, e = r.service.Preview(ctx, r.f.admin, r.session.ID, "preview", ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}})
				if e != nil {
					t.Fatal(e)
				}
				changeReviewSnapshot(t, r, r.ids[1], func(v *VariantSnapshot) { v.Title = "Changed after draft" })
				_, e = r.service.Approve(ctx, r.f.admin, r.session.ID, "approve", ReviewApproveInput{ReviewPreviewInput: ReviewPreviewInput{ReviewScopeInput: r.scope(d.ReviewRevision), DecisionIDs: []string{d.ID}}, PreviewID: preview.ID, Digest: preview.Digest, ConfirmCatalogOnly: true})
			}
			if e == nil {
				t.Fatal("invalid scope/group accepted")
			}
			if mode != "generation" {
				r.unchanged(t)
			}
		})
	}
}

func TestReviewSkipSplitReselectAndNoMatch(t *testing.T) {
	r := newReviewFixture(t, false)
	ctx := context.Background()
	r.service.matcher = matcherFunc(func(ctx context.Context, q MatcherRequest) (MatcherResponse, error) {
		out := goodMatcherResponse(q, false)
		for i, scope := range q.Scopes {
			result := &out.Results[i]
			result.Candidates = []MatcherCandidate{}
			result.Blocked = []MatcherBlocked{}
			for _, id := range scope.IDs {
				for _, node := range q.Snapshots {
					if node.ID == id {
						result.Blocked = append(result.Blocked, MatcherBlocked{ID: id, Digest: node.Digest, Reasons: []string{"ATTRIBUTE_UNVERIFIED"}})
					}
				}
			}
			result.Outcome = "NO_CANDIDATES"
			result.ReviewState = "MANUAL_REQUIRED"
			if len(scope.IDs) > 0 {
				result.Reasons = []string{"ALL_CANDIDATES_BLOCKED"}
			}
		}
		return out, nil
	})
	build, e := r.service.Build(ctx, r.f.admin, r.session.ID, "no-match", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: []string{r.ids[0]}})
	if e != nil {
		t.Fatal(e)
	}
	page, e := r.service.Candidates(ctx, r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "", 100)
	if e != nil || len(page.Items) != 1 || page.Items[0].Outcome != "NO_CANDIDATES" {
		t.Fatal("no-match treated as create", e)
	}
	choice := r.choice(r.ids[0], r.ids[1])
	d, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "create", ReviewDecisionInput{ReviewScopeInput: r.scope(build.ReviewRevision), Action: "create", Choices: []ReviewChoice{choice}})
	if e != nil {
		t.Fatal(e)
	}
	receipt := reviewApprove(t, r, d.ReviewRevision, d.ID)
	splitA, splitB := r.choice(r.ids[0]), r.choice(r.ids[1])
	skuA, skuB := "SPLIT-A", "SPLIT-B"
	splitA.MetadataOverride = &ReviewMetadataOverride{SKU: &skuA}
	splitB.MetadataOverride = &ReviewMetadataOverride{SKU: &skuB}
	split, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "split", ReviewDecisionInput{ReviewScopeInput: r.scope(receipt.ReviewRevision), Action: "split", Choices: []ReviewChoice{splitA, splitB}, SupersedesIDs: []string{d.ID}})
	if e != nil {
		t.Fatal(e)
	}
	receipt = reviewApprove(t, r, split.ReviewRevision, split.ID)
	reselect := r.choice(r.ids[0], r.ids[1])
	d, e = r.service.Decide(ctx, r.f.admin, r.session.ID, "reselect", ReviewDecisionInput{ReviewScopeInput: r.scope(receipt.ReviewRevision), Action: "reselect", Choices: []ReviewChoice{reselect}, SupersedesIDs: []string{split.ID}})
	if e != nil {
		t.Fatal(e)
	}
	receipt = reviewApprove(t, r, d.ReviewRevision, d.ID)
	skip, e := r.service.Decide(ctx, r.f.admin, r.session.ID, "skip", ReviewDecisionInput{ReviewScopeInput: r.scope(receipt.ReviewRevision), Action: "skip", Choices: []ReviewChoice{{Kind: "skip", Members: []string{r.ids[2]}, Verifications: []ReviewVerification{}}}})
	if e != nil {
		t.Fatal(e)
	}
	receipt = reviewApprove(t, r, skip.ReviewRevision, skip.ID)
	_, e = r.service.Curate(ctx, r.f.admin, r.session.ID, "curate-skip", ReviewCurateInput{ReviewScopeInput: r.scope(receipt.ReviewRevision), DecisionIDs: []string{skip.ID}})
	if e != nil {
		t.Fatal(e)
	}
	feed, e := r.service.Feedback(ctx, r.f.admin, r.f.shop, r.session.ID, "", 20)
	if e != nil || len(feed.Items) != 0 {
		t.Fatal("skip became training negative")
	}
	r.unchanged(t)
}

func TestReviewMigrationUpgrade(t *testing.T) {
	r := newReviewFixture(t, true)
	if e := r.f.db.Migrate(r.f.db.MigrationDir, "down-to 130"); e != nil {
		t.Fatal(e)
	}
	before := sessionBusinessFingerprint(t, r.f.db.Pool)
	if e := r.f.db.Migrate(r.f.db.MigrationDir, "up"); e != nil {
		t.Fatal(e)
	}
	var old, current map[string]string
	if json.Unmarshal([]byte(before), &old) != nil || json.Unmarshal([]byte(sessionBusinessFingerprint(t, r.f.db.Pool)), &current) != nil {
		t.Fatal("invalid migration hashes")
	}
	delete(old, "goose_db_version")
	delete(current, "goose_db_version")
	for table, hash := range old {
		if current[table] != hash {
			t.Errorf("migration changed existing table %s", table)
		}
	}
	for table := range current {
		if _, exists := old[table]; !exists {
			if table == "unified_sku_aliases" {
				var correct bool
				if e := r.f.db.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM unified_sku_aliases)=(SELECT count(*) FROM product_variants) AND NOT EXISTS(SELECT 1 FROM unified_sku_aliases a LEFT JOIN product_variants v ON v.id=a.variant_id WHERE v.id IS NULL OR a.sku<>v.sku)`).Scan(&correct); e != nil || !correct {
					t.Fatal("upgrade SKU alias seed invalid", correct, e)
				}
			} else {
				var count int
				if e := r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&count); e != nil || count != 0 {
					t.Errorf("upgrade invented rows %s %d %v", table, count, e)
				}
			}
		}
	}
	var n int
	if e := r.f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM onboarding_reviews`).Scan(&n); e != nil || n != 0 {
		t.Fatal("migration enrolls review", e)
	}
}

func TestReviewRealPythonMatcher(t *testing.T) {
	endpoint := os.Getenv("AI03_TEST_MATCHER_URL")
	key := os.Getenv("AI03_TEST_MATCHER_KEY")
	if endpoint == "" {
		t.Skip("requires isolated loopback matcher")
	}
	r := newReviewFixture(t, true)
	changeReviewSnapshot(t, r, r.ids[0], func(v *VariantSnapshot) { v.Title = "Áo Đen & M" })
	client, e := NewHTTPMatcher(endpoint, key)
	if e != nil {
		t.Fatal(e)
	}
	r.service.matcher = client
	out, e := r.service.Build(context.Background(), r.f.admin, r.session.ID, "python", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: []string{r.ids[0]}})
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(out.Status, "FALLBACK") {
		t.Fatalf("Python wire response rejected: %s", out.Status)
	}
	page, e := r.service.Candidates(context.Background(), r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "", 100)
	if e != nil || len(page.Items) == 0 {
		t.Fatal(e)
	}
	t.Logf("actual Python HTTP status=%s method=%s score_kind=%s", out.Status, page.Items[0].Method, page.Items[0].ScoreKind)
	r.unchanged(t)
}

func reviewMigrationBusiness(t *testing.T, r *reviewFixture) string {
	t.Helper()
	var m map[string]string
	if e := json.Unmarshal([]byte(sessionBusinessFingerprint(t, r.f.db.Pool)), &m); e != nil {
		t.Fatal(e)
	}
	delete(m, "goose_db_version")
	return sessionHash(m)
}
