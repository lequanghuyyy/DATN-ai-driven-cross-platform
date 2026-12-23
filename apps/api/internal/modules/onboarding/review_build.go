package onboarding

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type reviewPool struct {
	SourceIDs []string     `json:"source_ids"`
	Nodes     []reviewNode `json:"nodes"`
}

func matcherText(s string, max int) *string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\u2028", " "), "\u2029", " ")
	low := strings.ToLower(s)
	for _, bad := range []string{"://", "@", "bearer ", "access_token", "refresh_token", "password", "api_key", "file:", "data:", "/users/", "/home/", "/etc/", "\\", "phone:", "email:", "sđt:"} {
		if strings.Contains(low, bad) {
			return nil
		}
	}
	if len(s) > max {
		s = s[:max]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}
func wireSnapshot(n reviewNode) matcherSnapshot {
	out := matcherSnapshot{ID: n.wireID(), Digest: n.Fingerprint, ConnectionID: n.ChannelID, Generation: strconv.FormatInt(n.Generation, 10), Channel: n.Platform, Kind: n.Rule.ListingKind, Sources: map[string]matcherAttribute{}, Image: matcherImage{State: "missing", Level: "unknown"}}
	out.Features.Title = matcherText(n.Title, 256)
	out.Features.SKU = matcherText(n.SKU, 128)
	for _, a := range n.Rule.Attributes {
		key := attributeAliases[normalizedText(a.Name)]
		v := matcherText(a.Raw, 128)
		switch key {
		case "color":
			out.Features.Color = v
		case "size":
			out.Features.Size = v
			out.Features.SizeState = matcherText(a.SizeState, 128)
			out.Features.SizeSystem = matcherText(a.System, 128)
		case "brand":
			out.Features.Brand = v
		case "model":
			out.Features.Model = v
		case "gtin":
			out.Features.GTIN = v
		case "pack":
			if value, state := scalar("pack", a); state == "known" {
				p, _ := strconv.Atoi(value)
				out.Features.Pack = &p
			}
		}
		if key != "" {
			out.Sources[key] = matcherAttribute{a.Source, a.Verified}
		}
	}
	return out
}
func makeMatcherRequest(shop, session, revision, mode string, sources, targets []reviewNode) MatcherRequest {
	q := MatcherRequest{Schema: "1.0.0", ID: newSessionID(), Shop: shop, Session: session, Revision: revision, Mode: mode, Connections: []matcherConnection{}, Snapshots: []matcherSnapshot{}, Scopes: []matcherScope{}, Verified: []string{}, TopK: 5}
	nodes := map[string]reviewNode{}
	for _, s := range sources {
		nodes[s.wireID()] = s
	}
	for _, t := range targets {
		nodes[t.wireID()] = t
	}
	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	conns := map[string]bool{}
	for _, id := range ids {
		n := nodes[id]
		q.Snapshots = append(q.Snapshots, wireSnapshot(n))
		if !conns[n.ChannelID] {
			conns[n.ChannelID] = true
			q.Connections = append(q.Connections, matcherConnection{n.ChannelID, n.Platform, strconv.FormatInt(n.Generation, 10)})
		}
	}
	for _, s := range sources {
		ids := []string{}
		for _, t := range targets {
			if s.wireID() != t.wireID() && s.ChannelID != t.ChannelID {
				ids = append(ids, t.wireID())
			}
		}
		sort.Strings(ids)
		if len(ids) > 128 {
			ids = ids[:128]
		}
		q.Scopes = append(q.Scopes, matcherScope{s.wireID(), ids})
	}
	return q
}
func localCandidates(batch string, sources, targets []reviewNode) []ReviewCandidate {
	out := []ReviewCandidate{}
	ordered := append([]reviewNode{}, targets...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].wireID() < ordered[j].wireID() })
	for _, s := range sources {
		allowed, matches := 0, 0
		for _, t := range ordered {
			if s.ID == t.ID && s.Kind == t.Kind || s.ChannelID == t.ChannelID {
				continue
			}
			allowed++
			if allowed > 128 || matches >= 5 {
				break
			}
			if s.SKU == "" || s.SKU != t.SKU {
				continue
			}
			pair, _ := ComparePair(s.Rule, t.Rule, nil)
			if pair.HardConflict {
				continue
			}
			score := 1.
			out = append(out, ReviewCandidate{ID: newSessionID(), BatchID: batch, SourceID: s.ID, SourceFingerprint: s.Fingerprint, Target: &ReviewTarget{t.Kind, t.ID}, TargetFingerprint: t.Fingerprint, Method: "EXACT_SKU_RULES", Score: &score, ScoreKind: "similarity_not_probability", Outcome: "CANDIDATES", Reasons: append(pair.ReasonCodes, "SELLER_CONFIRMATION_REQUIRED", "AI_UNAVAILABLE"), RequiresReview: true})
			matches++
		}
	}
	return out
}
func (s *ReviewService) rank(ctx context.Context, batch, shop, session, rev string, sources, targets []reviewNode, mode string) ([]ReviewCandidate, string) {
	if len(sources) == 0 {
		return []ReviewCandidate{}, "EXISTING_LINKS_RECHECKED"
	}
	q := makeMatcherRequest(shop, session, rev, mode, sources, targets)
	fallback := func() ([]ReviewCandidate, string) {
		return localCandidates(batch, sources, targets), "EXACT_MANUAL_FALLBACK"
	}
	if s.matcher == nil || len(q.Connections) > 8 || len(q.Snapshots) > 256 {
		return fallback()
	}
	res, e := s.matcher.Match(ctx, q)
	if e != nil || validateMatcherResponse(q, res) != nil {
		return fallback()
	}
	byID := map[string]reviewNode{}
	for _, n := range append(append([]reviewNode{}, sources...), targets...) {
		byID[n.wireID()] = n
	}
	out := []ReviewCandidate{}
	for _, r := range res.Results {
		source := byID[r.Source]
		for _, c := range r.Candidates {
			target := byID[c.ID]
			pair, _ := ComparePair(source.Rule, target.Rule, nil)
			if pair.HardConflict {
				continue
			}
			out = append(out, ReviewCandidate{ID: newSessionID(), BatchID: batch, SourceID: source.ID, SourceFingerprint: source.Fingerprint, Target: &ReviewTarget{target.Kind, target.ID}, TargetFingerprint: target.Fingerprint, Method: c.Method, Score: &c.Score, ScoreKind: c.ScoreKind, ModelVersion: c.Model, RegistryDigest: res.Registry, Outcome: "CANDIDATES", Reasons: append(pair.ReasonCodes, c.Reasons...), RequiresReview: true})
		}
	}
	return out, "MATCHER_" + strings.ToUpper(res.Status)
}
func newProductListing(n reviewNode) bool {
	return n.Kind == "snapshot" && n.EntityKind == "listing" && n.ProductID != "" && n.VariantID != "" && strings.TrimSpace(n.SKU) != "" && n.ExistingCoreID == ""
}

// Ranking always returns neighbours, even for an unrelated catalog. Only
// propose a pair with corroborating identity. Alternatives remain visible.
func newProductSuggestions(candidates []ReviewCandidate, nodes []reviewNode) []ReviewCandidate {
	eligible := map[string]reviewNode{}
	for _, n := range nodes {
		if newProductListing(n) {
			eligible[n.ID] = n
		}
	}
	result := []ReviewCandidate{}
	for _, c := range candidates {
		if c.Target == nil || c.Target.Kind != "snapshot" || c.Outcome != "CANDIDATES" || contains(c.Reasons, "PRIOR_LINK_REQUIRES_VERIFICATION") {
			continue
		}
		a, ok := eligible[c.SourceID]
		b, found := eligible[c.Target.ID]
		if !ok || !found {
			continue
		}
		x, y := NormalizeSnapshot(a.Rule), NormalizeSnapshot(b.Rule)
		match := func(field string) bool {
			l, r := x.Fields[field], y.Fields[field]
			return l.Trusted && r.Trusted && l.State == "known" && r.State == "known" && l.Value == r.Value
		}
		if match("gtin") || (match("size") && match("color") && (a.SKU == b.SKU || (literalText(a.Title) != "" && literalText(a.Title) == literalText(b.Title)))) {
			result = append(result, c)
		}
	}
	return result
}

func suggestReviewGroups(candidates []ReviewCandidate, nodes []reviewNode) []ReviewGroup {
	byID := map[string]reviewNode{}
	for _, n := range nodes {
		byID[n.Kind+":"+n.ID] = n
	}
	ordered := append([]ReviewCandidate{}, candidates...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.Target == nil {
			return false
		}
		if b.Target == nil {
			return true
		}
		if a.Target.Kind != b.Target.Kind {
			return a.Target.Kind == "core"
		}
		if a.Score != nil && b.Score != nil && *a.Score != *b.Score {
			return *a.Score > *b.Score
		}
		return a.SourceID+a.Target.ID < b.SourceID+b.Target.ID
	})
	groups := []ReviewGroup{}
	assigned := map[string]bool{}
	for _, c := range ordered {
		if c.Target == nil || assigned[c.SourceID] {
			continue
		}
		source, ok := byID["snapshot:"+c.SourceID]
		target, tk := byID[c.Target.Kind+":"+c.Target.ID]
		if !ok || !tk {
			continue
		}
		// A group accepts a new member only after checking EVERY pair, never an edge bridge.
		added := false
		attemptedGroup := false
		for i, g := range groups {
			same := g.Target != nil && g.Target.Kind == c.Target.Kind && g.Target.ID == c.Target.ID || contains(g.Members, c.Target.ID)
			if !same {
				continue
			}
			attemptedGroup = true
			rules := []Snapshot{source.Rule}
			for _, id := range g.Members {
				rules = append(rules, byID["snapshot:"+id].Rule)
			}
			if g.Target != nil && g.Target.Kind == "core" {
				rules = append(rules, byID["core:"+g.Target.ID].Rule)
			}
			if distinctReviewChannels(appendNodesForRules(rules, nodes)) {
				result, _ := CompareGroup(rules, nil)
				if !result.HardConflict {
					groups[i].Members = append(g.Members, source.ID)
					groups[i].Reasons = result.ReasonCodes
					assigned[source.ID] = true
					added = true
				}
			}
			break
		}
		if added || attemptedGroup || c.Target.Kind == "snapshot" && assigned[c.Target.ID] {
			continue
		}
		if source.ChannelID == target.ChannelID {
			continue
		}
		pair, _ := ComparePair(source.Rule, target.Rule, nil)
		if pair.HardConflict {
			continue
		}
		g := ReviewGroup{Members: []string{source.ID}, MetadataSourceID: source.ID, RequiresReview: true, Reasons: pair.ReasonCodes}
		if target.Kind == "core" {
			g.Target = c.Target
		} else {
			g.Members = append(g.Members, target.ID)
			assigned[target.ID] = true
		}
		groups = append(groups, g)
		assigned[source.ID] = true
	}
	return groups
}
func appendNodesForRules(rules []Snapshot, nodes []reviewNode) []reviewNode {
	out := []reviewNode{}
	for _, r := range rules {
		for _, n := range nodes {
			if n.wireID() == r.ListingID {
				out = append(out, n)
				break
			}
		}
	}
	return out
}
func distinctReviewChannels(nodes []reviewNode) bool {
	seen := map[string]bool{}
	for _, n := range nodes {
		if seen[n.ChannelID] {
			return false
		}
		seen[n.ChannelID] = true
	}
	return true
}

func (s *ReviewService) Build(ctx context.Context, actor, session, key string, in ReviewBuildInput) (ReviewBuild, error) {
	var out ReviewBuild
	if !reviewIDs(in.SourceIDs, 1, 16) {
		return out, ErrSessionInvalid
	}
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e := reviewReplay(ctx, tx, actor, session, key, "build", in, &out)
	if e != nil {
		return out, e
	}
	if replay {
		out.Repeated = true
		return out, tx.Commit(ctx)
	}
	if e = checkReviewEpoch(epoch, in.ReviewScopeInput); e != nil {
		return out, e
	}
	sources := []reviewNode{}
	all := []reviewNode{}
	for _, id := range in.SourceIDs {
		n, e := loadReviewNode(ctx, tx, session, in.ShopID, epoch.session, ReviewTarget{"snapshot", id})
		if e != nil {
			return out, e
		}
		sources = append(sources, n)
		all = append(all, n)
	}
	skus := []string{}
	titles := []string{}
	for _, n := range sources {
		if in.NewProduct && (len(sources) > 8 || !newProductListing(n) || n.ChannelID != sources[0].ChannelID || n.ProductID != sources[0].ProductID) {
			return out, ErrReviewGroup
		}
		skus = append(skus, n.SKU)
		titles = append(titles, strings.ToLower(strings.TrimSpace(n.Title)))
	}
	core := []reviewNode{}
	if !in.NewProduct {
		coreIDs := []string{}
		rows, e := tx.Query(ctx, `SELECT v.id::text FROM product_variants v JOIN products p ON p.id=v.product_id WHERE (p.is_active OR EXISTS(SELECT 1 FROM onboarding_catalog_identities ci WHERE ci.variant_id=v.id)) AND v.is_active AND p.status<>'archived' ORDER BY (v.sku=ANY($1::text[])) DESC,v.id LIMIT 128`, skus)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var id string
			rows.Scan(&id)
			coreIDs = append(coreIDs, id)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, e
		}
		for _, id := range coreIDs {
			n, e := loadReviewNode(ctx, tx, session, in.ShopID, epoch.session, ReviewTarget{"core", id})
			if e != nil {
				return out, e
			}
			core = append(core, n)
			all = append(all, n)
		}
	}
	extIDs := []string{}
	// Bound the cross-channel pool before the matcher sorts by UUID. A title
	// hit on a large account must not be lost to the 128-pair wire limit.
	excludedChannel := ""
	limit := 200
	if in.NewProduct {
		excludedChannel = sources[0].ChannelID
		// Keep multi-variant matching within the existing inference budget.
		// Rank catalog evidence before limiting, never just take the first UUIDs.
		limit = 32 / len(sources)
	}
	rows, e := tx.Query(ctx, `SELECT v.id::text FROM onboarding_variant_snapshots v JOIN onboarding_source_runs r ON r.id=v.run_id JOIN onboarding_scopes os ON os.current_source_run_id=r.id WHERE os.session_id=$1::uuid AND os.released_at IS NULL AND r.catalog_complete
    AND ($3='' OR (os.channel_id::text<>$3 AND btrim(v.original_sku)<>'' AND COALESCE(v.raw_allowed->'source_metadata'->>'identity_kind','')<>'request'))
    ORDER BY (v.original_sku=ANY($2::text[])) DESC,
      ($3<>'' AND lower(btrim(v.normalized->>'title'))=ANY($4::text[])) DESC NULLS LAST,
      CASE WHEN $3<>'' THEN (
        SELECT count(DISTINCT token) FROM regexp_split_to_table(lower(v.normalized->>'title'), '[^[:alnum:]]+') AS token
        WHERE length(token)>1 AND token=ANY(regexp_split_to_array(array_to_string($4::text[],' '),'[^[:alnum:]]+'))
      ) ELSE 0 END DESC,v.id LIMIT $5`, session, skus, excludedChannel, titles, limit)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var id string
		rows.Scan(&id)
		extIDs = append(extIDs, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	external := []reviewNode{}
	for _, id := range extIDs {
		n, e := loadReviewNode(ctx, tx, session, in.ShopID, epoch.session, ReviewTarget{"snapshot", id})
		if e != nil {
			return out, e
		}
		external = append(external, n)
		if !contains(in.SourceIDs, id) {
			all = append(all, n)
		}
	}
	// End the authorization/row-lock transaction before the bounded matcher calls.
	batch := newSessionID()
	prior, e := verifyPriorLinks(ctx, tx, session, in.ShopID, external, all, batch, []ReviewCandidate{})
	if e != nil {
		return out, e
	}
	verified := map[string]bool{}
	for _, c := range prior {
		if c.Outcome == "VERIFIED_EXISTING" {
			verified[c.SourceID] = true
		}
	}
	unresolved := []reviewNode{}
	rankTargets := []reviewNode{}
	for _, n := range sources {
		if !verified[n.ID] {
			unresolved = append(unresolved, n)
		}
	}
	for _, n := range external {
		if !verified[n.ID] && (!in.NewProduct || newProductListing(n)) {
			rankTargets = append(rankTargets, n)
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return out, e
	}
	rev := strconv.FormatInt(epoch.session, 10)
	var c1 []ReviewCandidate
	status1 := "NEW_PRODUCT"
	if !in.NewProduct {
		c1, status1 = s.rank(ctx, batch, in.ShopID, session, rev, unresolved, core, "to_core")
	}
	c2, status2 := s.rank(ctx, batch, in.ShopID, session, rev, unresolved, rankTargets, "cross_channel")
	candidates := append(c1, c2...)
	for _, source := range sources {
		found := false
		for _, c := range candidates {
			found = found || c.SourceID == source.ID
		}
		if !found {
			status := "NO_CANDIDATES"
			if status1 == "EXACT_MANUAL_FALLBACK" || status2 == "EXACT_MANUAL_FALLBACK" {
				status = "AI_UNAVAILABLE"
			}
			candidates = append(candidates, ReviewCandidate{ID: newSessionID(), BatchID: batch, SourceID: source.ID, SourceFingerprint: source.Fingerprint, Method: "NONE", ScoreKind: "none", Outcome: status, Reasons: []string{"MANUAL_REQUIRED", "NO_AUTOMATIC_CREATE"}, RequiresReview: true})
		}
	}
	tx, now, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e = reviewReplay(ctx, tx, actor, session, key, "build", in, &out)
	if e != nil {
		return out, e
	}
	if replay {
		out.Repeated = true
		return out, tx.Commit(ctx)
	}
	if now != epoch {
		return out, ErrSessionStale
	}
	if e = reloadNodes(ctx, tx, session, in.ShopID, epoch.session, all); e != nil {
		return out, e
	}
	candidates, e = verifyPriorLinks(ctx, tx, session, in.ShopID, sources, all, batch, candidates)
	if e != nil {
		return out, e
	}
	suggestions := candidates
	if in.NewProduct {
		suggestions = newProductSuggestions(candidates, all)
	}
	groups := suggestReviewGroups(suggestions, all)
	if in.NewProduct {
		groups = catalogGroups(suggestions, all)
	}
	next, e := bumpReview(ctx, tx, session)
	if e != nil {
		return out, e
	}
	pool := reviewPool{in.SourceIDs, all}
	pb, _ := json.Marshal(pool)
	cb, _ := json.Marshal(candidates)
	gb, _ := json.Marshal(groups)
	status := status1 + "/" + status2
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_match_batches(id,session_id,session_revision,review_revision,actor_id,input_fingerprint,sources,candidates,groups,safe_status) VALUES($1::uuid,$2::uuid,$3,$4,$5::uuid,$6,$7,$8,$9,$10)`, batch, session, epoch.session, epoch.review, actor, sessionHash(pool), pb, cb, gb, status)
	if e != nil {
		return out, e
	}
	for _, c := range candidates {
		b, _ := json.Marshal(c)
		if _, e = tx.Exec(ctx, `INSERT INTO onboarding_candidates(id,batch_id,source_id,session_id,payload) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5)`, c.ID, batch, c.SourceID, session, b); e != nil {
			return out, e
		}
	}
	out = ReviewBuild{ID: batch, SessionRevision: rev, ReviewRevision: next, Status: status, CandidateCount: len(candidates), Groups: groups}
	if e = saveReviewCommand(ctx, tx, actor, session, key, "build", in, out); e != nil {
		return out, e
	}
	if e = reviewAudit(ctx, tx, actor, session, next, "CANDIDATES_BUILT", []string{}, map[string]any{"batch_id": batch, "status": status}); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
