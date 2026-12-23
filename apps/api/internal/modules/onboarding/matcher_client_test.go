package onboarding

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func matcherFixtureNode(id, kind, channel, sku, size string) reviewNode {
	n := reviewNode{ID: id, Kind: kind, ChannelID: channel, Platform: channel, Generation: 1, Fingerprint: strings.Repeat("a", 64), SKU: sku, Title: "Áo Đen & M", EntityKind: "listing"}
	n.Rule = Snapshot{ConnectionID: channel, ListingID: n.wireID(), Channel: channel, ListingKind: "single", ExternalSKU: sku, Title: n.Title, Attributes: []Attribute{{Name: "Color", Raw: "BLACK", Source: "catalog", Verified: true}, {Name: "Size", Raw: size, Source: "catalog", Verified: true, SizeState: "verified"}, {Name: "Pack", Raw: "1", Source: "catalog", Verified: true}}}
	return n
}
func goodMatcherResponse(q MatcherRequest, degraded bool) MatcherResponse {
	f, t := false, true
	model, digest := MatcherModelVersion, MatcherRegistryDigest
	r := MatcherResponse{Schema: "1.0.0", ID: q.ID, Digest: matcherDigest(q), Status: "ok", Model: &model, Registry: &digest, High: &f, Automatic: &f, Results: []MatcherResult{}}
	nodes := map[string]matcherSnapshot{}
	for _, s := range q.Snapshots {
		nodes[s.ID] = s
	}
	if degraded {
		r.Status = "degraded"
		r.Model = nil
		r.Registry = nil
	}
	for _, scope := range q.Scopes {
		result := MatcherResult{Source: scope.Source, Digest: nodes[scope.Source].Digest, ScopeDigest: matcherDigest(scope.IDs), Outcome: "NO_CANDIDATES", ReviewState: "MANUAL_REQUIRED", Review: &t, Candidates: []MatcherCandidate{}, Blocked: []MatcherBlocked{}, Reasons: []string{}}
		if len(scope.IDs) == 0 {
			result.Reasons = append(result.Reasons, "NO_ALLOWED_CANDIDATES")
		}
		for i, id := range scope.IDs {
			if i == q.TopK {
				break
			}
			c := MatcherCandidate{ID: id, Digest: nodes[id].Digest, Rank: i + 1, Method: "M2b", Score: 0.5, ScoreKind: "calibrated_sampled_pair_probability", Reasons: []string{"SELLER_CONFIRMATION_REQUIRED"}, Model: &model, Review: &t}
			if degraded {
				c.Method = "EXACT_SKU_RULES"
				c.ScoreKind = "similarity_not_probability"
				c.Model = nil
			}
			result.Candidates = append(result.Candidates, c)
		}
		if len(result.Candidates) > 0 {
			result.Outcome = "CANDIDATES"
			if !degraded {
				result.ReviewState = "REVIEW_REQUIRED"
			}
		}
		r.Results = append(r.Results, result)
	}
	return r
}

type matcherFunc func(context.Context, MatcherRequest) (MatcherResponse, error)

func (f matcherFunc) Match(ctx context.Context, q MatcherRequest) (MatcherResponse, error) {
	return f(ctx, q)
}
func TestReviewMatcherOutputValidation(t *testing.T) {
	source := matcherFixtureNode(newSessionID(), "snapshot", "woocommerce", "SAME", "M")
	target := matcherFixtureNode(newSessionID(), "core", "core", "SAME", "M")
	q := makeMatcherRequest(newSessionID(), newSessionID(), "1", "to_core", []reviewNode{source}, []reviewNode{target})
	cases := map[string]func(*MatcherResponse){"good": func(*MatcherResponse) {}, "real_uuid_outside_pool": func(r *MatcherResponse) { r.Results[0].Candidates[0].ID = "core:" + newSessionID() }, "NaN": func(r *MatcherResponse) { r.Results[0].Candidates[0].Score = math.NaN() }, "Inf": func(r *MatcherResponse) { r.Results[0].Candidates[0].Score = math.Inf(1) }, "model": func(r *MatcherResponse) { s := "M2b/9"; r.Model = &s }, "registry": func(r *MatcherResponse) { s := strings.Repeat("b", 64); r.Registry = &s }, "scope": func(r *MatcherResponse) { r.Results[0].ScopeDigest = strings.Repeat("b", 64) }, "source": func(r *MatcherResponse) { r.Results[0].Digest = strings.Repeat("b", 64) }, "target": func(r *MatcherResponse) { r.Results[0].Candidates[0].Digest = strings.Repeat("b", 64) }, "request": func(r *MatcherResponse) { r.Digest = strings.Repeat("b", 64) }, "probability_kind": func(r *MatcherResponse) { r.Results[0].Candidates[0].ScoreKind = "similarity_not_probability" }, "missing_source": func(r *MatcherResponse) { r.Results = nil }, "contradictory_no_match": func(r *MatcherResponse) { r.Results[0].Outcome = "NO_CANDIDATES" }, "high": func(r *MatcherResponse) { t := true; r.High = &t }, "rank": func(r *MatcherResponse) { r.Results[0].Candidates[0].Rank = 2 }}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r := goodMatcherResponse(q, false)
			mutate(&r)
			e := validateMatcherResponse(q, r)
			if (e == nil) != (name == "good") {
				t.Fatal(e)
			}
		})
	}
	if e := validateMatcherResponse(q, goodMatcherResponse(q, true)); e != nil {
		t.Fatal("degraded exact", e)
	}
}
func TestReviewMatcherHTTPAndStrictJSON(t *testing.T) {
	source := matcherFixtureNode(newSessionID(), "snapshot", "woocommerce", "SAME", "M")
	target := matcherFixtureNode(newSessionID(), "core", "core", "SAME", "M")
	q := makeMatcherRequest(newSessionID(), newSessionID(), "1", "to_core", []reviewNode{source}, []reviewNode{target})
	key := strings.Repeat("k", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/sku-matching/match" || r.Header.Get("X-Matcher-Key") != key {
			t.Error("wrong internal auth/path")
		}
		var got MatcherRequest
		if json.NewDecoder(r.Body).Decode(&got) != nil {
			t.Error("wire request")
		}
		json.NewEncoder(w).Encode(goodMatcherResponse(got, false))
	}))
	defer server.Close()
	client, e := NewHTTPMatcher(server.URL, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = client.Match(context.Background(), q); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{`{"schema_version":"1.0.0","schema_version":"1.0.0"}`, `{"results":[{"score":NaN}]}`, `{} {}`, `{"unknown":1}`} {
		var out MatcherResponse
		if strictMatcherJSON([]byte(s), &out) == nil {
			t.Fatal("invalid JSON accepted", s)
		}
	}
	for _, url := range []string{"http://example.com", "http://127.0.0.1/x", "http://user:pass@localhost", "file:///tmp/a"} {
		if _, e = NewHTTPMatcher(url, key); e == nil {
			t.Fatal("unsafe matcher destination")
		}
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(100 * time.Millisecond):
		}
	}))
	defer slow.Close()
	client, _ = NewHTTPMatcher(slow.URL, key)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, e = client.Match(ctx, q); e == nil || time.Since(start) > time.Second {
		t.Fatal("timeout ignored")
	}
}
func TestReviewAllPairsAndConnectionIdentity(t *testing.T) {
	a := matcherFixtureNode(newSessionID(), "snapshot", "woocommerce", "SAME", "M")
	b := matcherFixtureNode(newSessionID(), "snapshot", "shopify", "SAME", "M")
	c := matcherFixtureNode(newSessionID(), "snapshot", "tiki", "SAME", "L")
	b.Rule.Attributes = nil
	// A-B and B-C lack proof but are not hard conflicts; A-C is a trusted conflict.
	for _, pair := range [][2]Snapshot{{a.Rule, b.Rule}, {b.Rule, c.Rule}} {
		g, _ := ComparePair(pair[0], pair[1], nil)
		if g.HardConflict {
			t.Fatal("bridge setup")
		}
	}
	score := 1.
	candidates := []ReviewCandidate{{SourceID: a.ID, Target: &ReviewTarget{"snapshot", b.ID}, Score: &score}, {SourceID: c.ID, Target: &ReviewTarget{"snapshot", b.ID}, Score: &score}}
	for _, g := range suggestReviewGroups(candidates, []reviewNode{a, b, c}) {
		if len(g.Members) > 2 {
			t.Fatal("transitive merge")
		}
	}
	x := a.Rule
	y := a.Rule
	x.ListingID = "a"
	y.ListingID = "b"
	x.Channel = "lazada"
	y.Channel = "lazada"
	x.ConnectionID = "seller-A"
	y.ConnectionID = "seller-B"
	pair, _ := ComparePair(x, y, nil)
	if pair.HardConflict {
		t.Fatal("two scoped sellers confused")
	}
	y.ConnectionID = x.ConnectionID
	pair, _ = ComparePair(x, y, nil)
	if !pair.HardConflict {
		t.Fatal("same channel duplicated")
	}
}
func TestReviewMatcherPythonFixtures(t *testing.T) {
	b, e := os.ReadFile("../../../../../docs/ai/listing-allocation/ai03/matcher/request-good.json")
	if e != nil {
		t.Fatal(e)
	}
	var q MatcherRequest
	if e = json.Unmarshal(b, &q); e != nil {
		t.Fatal(e)
	}
	// Shared canonical hashing must agree with task-07's Python fixture.
	b, e = os.ReadFile("../../../../../docs/ai/listing-allocation/ai03/matcher/response-good.json")
	if e != nil {
		t.Fatal(e)
	}
	var r MatcherResponse
	if e = json.Unmarshal(b, &r); e != nil {
		t.Fatal(e)
	}
	if e = validateMatcherResponse(q, r); e != nil {
		t.Fatal(e)
	}
}

func TestReviewMatcherRequiredScoreAndFallbackCap(t *testing.T) {
	source := matcherFixtureNode(newSessionID(), "snapshot", "woocommerce", "SAME", "M")
	target := matcherFixtureNode(newSessionID(), "core", "core", "SAME", "M")
	q := makeMatcherRequest(newSessionID(), newSessionID(), "1", "to_core", []reviewNode{source}, []reviewNode{target})
	b, _ := json.Marshal(goodMatcherResponse(q, false))
	var fields map[string]any
	json.Unmarshal(b, &fields)
	candidate := fields["results"].([]any)[0].(map[string]any)["candidates"].([]any)[0].(map[string]any)
	delete(candidate, "score")
	b, _ = json.Marshal(fields)
	var r MatcherResponse
	if strictMatcherJSON(b, &r) == nil {
		t.Fatal("missing score became zero")
	}
	candidate["score"] = nil
	b, _ = json.Marshal(fields)
	if strictMatcherJSON(b, &r) == nil {
		t.Fatal("null score became zero")
	}
	targets := []reviewNode{}
	for i := 0; i < 200; i++ {
		targets = append(targets, matcherFixtureNode(newSessionID(), "core", "core", "SAME", "M"))
	}
	if len(localCandidates(newSessionID(), []reviewNode{source}, targets)) != 5 {
		t.Fatal("fallback top-k exceeded")
	}
}

func TestReviewManualProofBounds(t *testing.T) {
	n := matcherFixtureNode(newSessionID(), "snapshot", "woocommerce", "SAME", "M")
	for _, v := range []ReviewVerification{{SnapshotID: n.ID, Name: "size", Raw: strings.Repeat("x", 129)}, {SnapshotID: newSessionID(), Name: "size", Raw: "M"}, {SnapshotID: n.ID, Name: "unsupported", Raw: "M"}, {SnapshotID: n.ID, Name: "size", Raw: "M", System: strings.Repeat("x", 33)}} {
		if _, e := applyReviewProof(ReviewChoice{Kind: "skip", Members: []string{n.ID}, Verifications: []ReviewVerification{v}}, []reviewNode{n}); e == nil {
			t.Fatal("invalid evidence field accepted")
		}
	}
}
