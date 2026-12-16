package onboarding

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const MatcherRegistryDigest = "19f57df088f5045f2449103be0e21e89c798e5999ecb71c0f14e1a85643c3f7d"
const MatcherModelVersion = "M2b/1.0.0"

type matcherFeatures struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Brand       *string `json:"brand"`
	Category    *string `json:"category"`
	Color       *string `json:"color"`
	Size        *string `json:"size"`
	SizeState   *string `json:"size_state"`
	SizeSystem  *string `json:"size_system"`
	SKU         *string `json:"sku"`
	Model       *string `json:"model"`
	Pack        *int    `json:"pack"`
	GTIN        *string `json:"gtin"`
}
type matcherAttribute struct {
	Source   string `json:"source"`
	Verified bool   `json:"verified"`
}
type matcherImage struct {
	State      string  `json:"state"`
	Level      string  `json:"level"`
	ContentSHA *string `json:"content_sha256"`
}
type matcherSnapshot struct {
	ID           string                      `json:"snapshot_id"`
	Digest       string                      `json:"snapshot_digest"`
	ConnectionID string                      `json:"connection_id"`
	Generation   string                      `json:"connection_generation"`
	Channel      string                      `json:"channel"`
	Kind         string                      `json:"listing_kind"`
	Features     matcherFeatures             `json:"features"`
	Sources      map[string]matcherAttribute `json:"attribute_sources"`
	Image        matcherImage                `json:"image"`
}
type matcherConnection struct {
	ID         string `json:"connection_id"`
	Channel    string `json:"channel"`
	Generation string `json:"generation"`
}
type matcherScope struct {
	Source string   `json:"source_snapshot_id"`
	IDs    []string `json:"candidate_ids"`
}
type MatcherRequest struct {
	Schema      string              `json:"schema_version"`
	ID          string              `json:"request_id"`
	Shop        string              `json:"shop_id"`
	Session     string              `json:"session_id"`
	Revision    string              `json:"session_revision"`
	Mode        string              `json:"mode"`
	Connections []matcherConnection `json:"connections"`
	Snapshots   []matcherSnapshot   `json:"snapshots"`
	Scopes      []matcherScope      `json:"candidate_scopes"`
	Verified    []string            `json:"verified_snapshot_ids"`
	TopK        int                 `json:"top_k"`
}
type MatcherCandidate struct {
	ID        string   `json:"candidate_id"`
	Digest    string   `json:"candidate_snapshot_digest"`
	Rank      int      `json:"rank"`
	Method    string   `json:"method"`
	Score     float64  `json:"score"`
	ScoreKind string   `json:"score_kind"`
	Reasons   []string `json:"reason_codes"`
	Model     *string  `json:"model_version"`
	Review    *bool    `json:"requires_review"`
}
type MatcherBlocked struct {
	ID      string   `json:"candidate_id"`
	Digest  string   `json:"candidate_snapshot_digest"`
	Reasons []string `json:"reason_codes"`
}
type MatcherResult struct {
	Source      string             `json:"source_snapshot_id"`
	Digest      string             `json:"source_snapshot_digest"`
	ScopeDigest string             `json:"candidate_scope_digest"`
	Outcome     string             `json:"outcome"`
	ReviewState string             `json:"review_state"`
	Review      *bool              `json:"requires_review"`
	Candidates  []MatcherCandidate `json:"candidates"`
	Blocked     []MatcherBlocked   `json:"blocked_candidates"`
	Reasons     []string           `json:"reason_codes"`
}
type MatcherResponse struct {
	Schema    string          `json:"schema_version"`
	ID        string          `json:"request_id"`
	Digest    string          `json:"input_digest"`
	Status    string          `json:"status"`
	Model     *string         `json:"model_version"`
	Registry  *string         `json:"model_registry_sha256"`
	High      *bool           `json:"high_enabled"`
	Automatic *bool           `json:"automatic_approval"`
	Results   []MatcherResult `json:"results"`
}
type Matcher interface {
	Match(context.Context, MatcherRequest) (MatcherResponse, error)
}

func decodeMatcherObject(b []byte, out any, keys ...string) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil || len(fields) != len(keys) {
		return ErrReviewEvidence
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			return ErrReviewEvidence
		}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(out)
}
func (c *MatcherCandidate) UnmarshalJSON(b []byte) error {
	type plain MatcherCandidate
	var p plain
	if e := decodeMatcherObject(b, &p, "candidate_id", "candidate_snapshot_digest", "rank", "method", "score", "score_kind", "reason_codes", "model_version", "requires_review"); e != nil {
		return e
	}
	var fields map[string]json.RawMessage
	json.Unmarshal(b, &fields)
	if bytes.Equal(fields["score"], []byte("null")) {
		return ErrReviewEvidence
	}
	*c = MatcherCandidate(p)
	return nil
}
func (r *MatcherResult) UnmarshalJSON(b []byte) error {
	type plain MatcherResult
	var p plain
	if e := decodeMatcherObject(b, &p, "source_snapshot_id", "source_snapshot_digest", "candidate_scope_digest", "outcome", "review_state", "requires_review", "candidates", "blocked_candidates", "reason_codes"); e != nil {
		return e
	}
	*r = MatcherResult(p)
	return nil
}
func (r *MatcherResponse) UnmarshalJSON(b []byte) error {
	type plain MatcherResponse
	var p plain
	if e := decodeMatcherObject(b, &p, "schema_version", "request_id", "input_digest", "status", "model_version", "model_registry_sha256", "high_enabled", "automatic_approval", "results"); e != nil {
		return e
	}
	*r = MatcherResponse(p)
	return nil
}

type HTTPMatcher struct {
	endpoint, key string
	client        *http.Client
}

func NewHTTPMatcher(endpoint, key string) (*HTTPMatcher, error) {
	if endpoint == "" {
		return nil, nil
	}
	u, e := url.Parse(endpoint)
	if e != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || u.Scheme != "http" && u.Scheme != "https" || !contains([]string{"127.0.0.1", "localhost", "::1", "sku-matcher"}, u.Hostname()) || len(key) < 32 || len(key) > 256 || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("invalid internal matcher configuration")
	}
	return &HTTPMatcher{strings.TrimRight(endpoint, "/") + "/internal/sku-matching/match", key, &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{Proxy: nil, MaxConnsPerHost: 4, MaxIdleConnsPerHost: 4}}}, nil
}
func canonicalJSON(v any) ([]byte, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	var m any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if e = d.Decode(&m); e != nil {
		return nil, e
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if e = enc.Encode(m); e != nil {
		return nil, e
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
func matcherDigest(v any) string {
	b, e := canonicalJSON(v)
	if e != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (m *HTTPMatcher) Match(ctx context.Context, q MatcherRequest) (MatcherResponse, error) {
	var out MatcherResponse
	b, e := canonicalJSON(q)
	if e != nil || len(b) > 262144 {
		return out, ErrReviewEvidence
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(b))
	if e != nil {
		return out, ErrReviewEvidence
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Matcher-Key", m.key)
	res, e := m.client.Do(req)
	if e != nil {
		return out, ErrSessionUnavailable
	}
	defer res.Body.Close()
	b, e = io.ReadAll(io.LimitReader(res.Body, 2097153))
	if e != nil || len(b) > 2097152 || res.StatusCode != 200 {
		return out, ErrSessionUnavailable
	}
	if e = strictMatcherJSON(b, &out); e != nil {
		return out, ErrReviewEvidence
	}
	if e = validateMatcherResponse(q, out); e != nil {
		return MatcherResponse{}, e
	}
	return out, nil
}

// Reject duplicate keys and trailing JSON as well as unknown fields, before trust.
func strictMatcherJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 32 {
			return ErrReviewEvidence
		}
		t, e := d.Token()
		if e != nil {
			return e
		}
		delim, ok := t.(json.Delim)
		if !ok {
			return nil
		}
		if delim == '{' {
			seen := map[string]bool{}
			for d.More() {
				key, e := d.Token()
				if e != nil {
					return e
				}
				s, ok := key.(string)
				if !ok || seen[s] {
					return ErrReviewEvidence
				}
				seen[s] = true
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
		} else if delim == '[' {
			for d.More() {
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
		} else {
			return ErrReviewEvidence
		}
		_, e = d.Token()
		return e
	}
	if e := walk(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return ErrReviewEvidence
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	return nil
}
func boolIs(p *bool, v bool) bool { return p != nil && *p == v }
func validMatcherReasons(reasons []string) bool {
	if reasons == nil || len(reasons) > 32 {
		return false
	}
	for _, r := range reasons {
		if !sourceErrorCode.MatchString(r) {
			return false
		}
	}
	return true
}
func validateMatcherResponse(q MatcherRequest, r MatcherResponse) error {
	fail := ErrReviewEvidence
	if r.Schema != "1.0.0" || r.ID != q.ID || r.Digest != matcherDigest(q) || !boolIs(r.High, false) || !boolIs(r.Automatic, false) || r.Status != "ok" && r.Status != "degraded" || len(r.Results) != len(q.Scopes) {
		return fail
	}
	if r.Status == "ok" {
		if r.Model == nil || *r.Model != MatcherModelVersion || r.Registry == nil || *r.Registry != MatcherRegistryDigest {
			return fail
		}
	} else if r.Model != nil || r.Registry != nil {
		return fail
	}
	nodes := map[string]matcherSnapshot{}
	scopes := map[string][]string{}
	for _, s := range q.Snapshots {
		nodes[s.ID] = s
	}
	for _, s := range q.Scopes {
		scopes[s.Source] = s.IDs
	}
	seenSources := map[string]bool{}
	for _, result := range r.Results {
		ids, exists := scopes[result.Source]
		sorted := append([]string{}, ids...)
		sort.Strings(sorted)
		if !exists || seenSources[result.Source] || result.Digest != nodes[result.Source].Digest || result.ScopeDigest != matcherDigest(sorted) || !boolIs(result.Review, true) || !validMatcherReasons(result.Reasons) || result.Candidates == nil || result.Blocked == nil || len(result.Candidates) > q.TopK || len(result.Blocked) > len(ids) {
			return fail
		}
		seenSources[result.Source] = true
		seen := map[string]bool{}
		for i, c := range result.Candidates {
			n, ok := nodes[c.ID]
			if !ok || !contains(ids, c.ID) || seen[c.ID] || c.Digest != n.Digest || c.Rank != i+1 || math.IsNaN(c.Score) || math.IsInf(c.Score, 0) || c.Score < 0 || c.Score > 1 || !boolIs(c.Review, true) || !validMatcherReasons(c.Reasons) {
				return fail
			}
			seen[c.ID] = true
			if i > 0 {
				prev := result.Candidates[i-1]
				if prev.Score < c.Score || prev.Score == c.Score && prev.ID > c.ID {
					return fail
				}
			}
			if r.Status == "ok" {
				if c.Method != "M2b" || c.ScoreKind != "calibrated_sampled_pair_probability" || c.Model == nil || *c.Model != MatcherModelVersion {
					return fail
				}
			} else if c.Method != "EXACT_SKU_RULES" || c.ScoreKind != "similarity_not_probability" || c.Model != nil || nodes[result.Source].Features.SKU == nil || n.Features.SKU == nil || *nodes[result.Source].Features.SKU != *n.Features.SKU {
				return fail
			}
		}
		for _, c := range result.Blocked {
			if !contains(ids, c.ID) || seen[c.ID] || c.Digest != nodes[c.ID].Digest || len(c.Reasons) == 0 || !validMatcherReasons(c.Reasons) {
				return fail
			}
			seen[c.ID] = true
		}
		eligible := len(ids) - len(result.Blocked)
		expected := "NO_CANDIDATES"
		if len(result.Candidates) > 0 {
			expected = "CANDIDATES"
		} else if r.Status == "degraded" && eligible > 0 {
			expected = "AI_UNAVAILABLE"
		}
		if result.Outcome != expected || r.Status == "ok" && eligible > 0 && len(result.Candidates) == 0 || r.Status == "degraded" && result.ReviewState != "MANUAL_REQUIRED" || result.Outcome != "CANDIDATES" && result.ReviewState != "MANUAL_REQUIRED" || result.ReviewState != "MANUAL_REQUIRED" && result.ReviewState != "REVIEW_REQUIRED" {
			return fail
		}
		if contains(result.Reasons, "NO_ALLOWED_CANDIDATES") != (len(ids) == 0) || contains(result.Reasons, "ALL_CANDIDATES_BLOCKED") != (len(ids) > 0 && eligible == 0) {
			return fail
		}
	}
	return nil
}
