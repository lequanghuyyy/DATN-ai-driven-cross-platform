//go:build integration

package onboarding

import (
	"context"
	"testing"
)

func TestReviewCandidateLatestBatchPagination(t *testing.T) {
	r := newReviewFixture(t, true)
	ctx := context.Background()
	r.service.matcher = matcherFunc(func(_ context.Context, q MatcherRequest) (MatcherResponse, error) {
		return goodMatcherResponse(q, false), nil
	})
	first, e := r.service.Build(ctx, r.f.admin, r.session.ID, "first-two", ReviewBuildInput{ReviewScopeInput: r.scope("1"), SourceIDs: r.ids[:2]})
	if e != nil {
		t.Fatal(e)
	}
	second, e := r.service.Build(ctx, r.f.admin, r.session.ID, "replace-one", ReviewBuildInput{ReviewScopeInput: r.scope(first.ReviewRevision), SourceIDs: r.ids[:1]})
	if e != nil {
		t.Fatal(e)
	}
	// A later batch from another revision must not suppress current evidence.
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_match_batches(id,session_id,session_revision,review_revision,actor_id,input_fingerprint,sources,candidates,groups,safe_status)
 SELECT $1::uuid,session_id,2,review_revision,actor_id,input_fingerprint,sources,'[]','[]','TEST_OTHER_REVISION' FROM onboarding_match_batches WHERE id=$2::uuid`, newSessionID(), second.ID)
	seen := map[string]bool{}
	counts := map[string]int{}
	after := ""
	for pages := 0; pages < 100; pages++ {
		page, err := r.service.Candidates(ctx, r.f.staff, r.f.shop, r.session.ID, after, "", "", 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Items {
			want := first.ID
			if c.SourceID == r.ids[0] {
				want = second.ID
			}
			if seen[c.ID] || c.BatchID != want {
				t.Fatalf("duplicate or superseded candidate: %#v", c)
			}
			seen[c.ID] = true
			counts[c.SourceID]++
		}
		after = page.NextAfter
		if after == "" {
			break
		}
	}
	if after != "" || len(counts) != 2 || counts[r.ids[0]] == 0 || counts[r.ids[1]] == 0 {
		t.Fatalf("incomplete pagination: %#v", counts)
	}
	filtered, e := r.service.Candidates(ctx, r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "CANDIDATES", 100)
	if e != nil || len(filtered.Items) == 0 {
		t.Fatal("source/outcome filter lost latest evidence", e)
	}
	for _, c := range filtered.Items {
		if c.SourceID != r.ids[0] || c.BatchID != second.ID || c.Outcome != "CANDIDATES" {
			t.Fatal("filter leaked other evidence", c)
		}
	}
	// A new empty result supersedes older proposals even with an outcome filter.
	mustSessionSQL(t, r.f.db.Pool, `INSERT INTO onboarding_match_batches(id,session_id,session_revision,review_revision,actor_id,input_fingerprint,sources,candidates,groups,safe_status)
 SELECT $1::uuid,session_id,session_revision,review_revision,actor_id,input_fingerprint,sources,'[]','[]','TEST_EMPTY_RESULT' FROM onboarding_match_batches WHERE id=$2::uuid`, newSessionID(), second.ID)
	filtered, e = r.service.Candidates(ctx, r.f.admin, r.f.shop, r.session.ID, "", r.ids[0], "CANDIDATES", 100)
	if e != nil || len(filtered.Items) != 0 {
		t.Fatal("empty latest batch resurrected older candidates", e)
	}
	r.unchanged(t)
}
