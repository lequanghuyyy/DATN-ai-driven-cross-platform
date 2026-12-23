package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *ReviewService) Candidates(ctx context.Context, actor, shop, session, after, source, filter string, limit int) (ReviewCandidatePage, error) {
	out := ReviewCandidatePage{Items: []ReviewCandidate{}, Groups: []ReviewGroup{}}
	if after != "" && !sessionUUID.MatchString(after) || source != "" && !sessionUUID.MatchString(source) || limit < 1 || limit > 100 || filter != "" && !contains([]string{"CANDIDATES", "NO_CANDIDATES", "AI_UNAVAILABLE", "VERIFIED_EXISTING", "NEEDS_VERIFICATION"}, filter) {
		return out, ErrSessionInvalid
	}
	tx, epoch, e := s.tx(ctx, actor, session, shop, false)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	out.SessionRevision = strconv.FormatInt(epoch.session, 10)
	out.ReviewRevision = strconv.FormatInt(epoch.review, 10)
	if source != "" {
		if _, e = loadReviewNode(ctx, tx, session, shop, epoch.session, ReviewTarget{"snapshot", source}); e != nil {
			return out, e
		}
	}
	// Resolve the latest batch once per source. Re-reading every batch's large
	// evidence document for each candidate makes later review pages time out.
	rows, e := tx.Query(ctx, `WITH latest AS MATERIALIZED (
 SELECT DISTINCT ON (ids.source_id) ids.source_id,b.id
 FROM onboarding_match_batches b
 CROSS JOIN LATERAL jsonb_array_elements_text(b.sources->'source_ids') ids(source_id)
 WHERE b.session_id=$1::uuid AND b.session_revision=$2
 ORDER BY ids.source_id,b.created_at DESC,b.id DESC
 )
 SELECT c.payload,b.sources FROM onboarding_candidates c JOIN onboarding_match_batches b ON b.id=c.batch_id
 JOIN latest ON latest.id=c.batch_id AND latest.source_id=c.source_id::text
 WHERE c.session_id=$1::uuid AND b.session_revision=$2 AND c.id>COALESCE(NULLIF($3,'')::uuid,'00000000-0000-0000-0000-000000000000'::uuid)
 AND ($4='' OR c.source_id::text=$4) AND ($5='' OR c.payload->>'outcome'=$5)
 ORDER BY c.id LIMIT $6`, session, epoch.session, after, source, filter, limit+1)
	if e != nil {
		return out, e
	}
	type row struct {
		c    ReviewCandidate
		pool reviewPool
	}
	loaded := []row{}
	for rows.Next() {
		var b, p []byte
		if e = rows.Scan(&b, &p); e != nil {
			rows.Close()
			return out, e
		}
		var item row
		if json.Unmarshal(b, &item.c) != nil || json.Unmarshal(p, &item.pool) != nil {
			rows.Close()
			return out, ErrReviewEvidence
		}
		loaded = append(loaded, item)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	for i, item := range loaded {
		if i == limit {
			out.NextAfter = out.Items[len(out.Items)-1].ID
			break
		}
		used := []reviewNode{}
		for _, n := range item.pool.Nodes {
			if n.Kind == "snapshot" && n.ID == item.c.SourceID || item.c.Target != nil && n.Kind == item.c.Target.Kind && n.ID == item.c.Target.ID {
				used = append(used, n)
			}
		}
		if e = reloadNodes(ctx, tx, session, shop, epoch.session, used); e != nil {
			return out, e
		}
		item.c.TargetProduct = nil
		for _, n := range used {
			if item.c.Target != nil && n.Kind == item.c.Target.Kind && n.ID == item.c.Target.ID && n.Fingerprint == item.c.TargetFingerprint {
				product := &ReviewProductSummary{Title: n.Title, SKU: n.SKU}
				for _, attribute := range n.Rule.Attributes {
					switch strings.ToLower(strings.TrimSpace(attribute.Name)) {
					case "color":
						product.Color = attribute.Raw
					case "size":
						product.Size = attribute.Raw
					}
				}
				item.c.TargetProduct = product
				break
			}
		}
		out.Items = append(out.Items, item.c)
	}
	if after == "" && source == "" && filter == "" {
		out.Grouping, e = readGrouping(ctx, tx, session, shop, epoch.session)
		if e != nil {
			return out, e
		}
		var g, p []byte
		e = tx.QueryRow(ctx, `SELECT groups,sources FROM onboarding_match_batches WHERE session_id=$1::uuid AND session_revision=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, session, epoch.session).Scan(&g, &p)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return out, e
		}
		if e == nil {
			var pool reviewPool
			if json.Unmarshal(g, &out.Groups) != nil || json.Unmarshal(p, &pool) != nil {
				return out, ErrReviewEvidence
			}
			ids := map[string]bool{}
			for _, group := range out.Groups {
				for _, id := range group.Members {
					ids["snapshot:"+id] = true
				}
				if group.Target != nil {
					ids[group.Target.Kind+":"+group.Target.ID] = true
				}
			}
			used := []reviewNode{}
			for _, n := range pool.Nodes {
				if ids[n.Kind+":"+n.ID] {
					used = append(used, n)
				}
			}
			if e = reloadNodes(ctx, tx, session, shop, epoch.session, used); e != nil {
				return out, e
			}
		}
	}
	return out, tx.Commit(ctx)
}
func (s *ReviewService) Decisions(ctx context.Context, actor, shop, session, after string, limit int) (ReviewDecisionPage, error) {
	out := ReviewDecisionPage{Items: []ReviewDecision{}}
	if after != "" && !sessionUUID.MatchString(after) || limit < 1 || limit > 100 {
		return out, ErrSessionInvalid
	}
	tx, epoch, e := s.tx(ctx, actor, session, shop, false)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	out.ReviewRevision = strconv.FormatInt(epoch.review, 10)
	out.SessionRevision = strconv.FormatInt(epoch.session, 10)
	rows, e := tx.Query(ctx, `SELECT id::text FROM onboarding_review_decisions WHERE session_id=$1::uuid AND id>COALESCE(NULLIF($2,'')::uuid,'00000000-0000-0000-0000-000000000000'::uuid) ORDER BY id LIMIT $3`, session, after, limit+1)
	if e != nil {
		return out, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	for i, id := range ids {
		if i == limit {
			out.NextAfter = out.Items[len(out.Items)-1].ID
			break
		}
		d, _, e := loadReviewDecision(ctx, tx, session, id)
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, d)
	}
	return out, tx.Commit(ctx)
}
func (s *ReviewService) Feedback(ctx context.Context, actor, shop, session, after string, limit int) (ReviewFeedbackPage, error) {
	out := ReviewFeedbackPage{Items: []ReviewFeedback{}}
	if after != "" && !sessionUUID.MatchString(after) || limit < 1 || limit > 100 {
		return out, ErrSessionInvalid
	}
	tx, _, e := s.tx(ctx, actor, session, shop, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	// Page by decision, not a partial choice, so split rows cannot be dropped.
	rows, e := tx.Query(ctx, `SELECT f.decision_id::text,f.choice_index,f.label,f.evidence FROM onboarding_review_feedback f JOIN onboarding_review_decisions d ON d.id=f.decision_id
 WHERE f.session_id=$1::uuid AND f.curated_at IS NOT NULL AND f.label='positive' AND d.status='APPROVED'
 AND f.decision_id IN (SELECT DISTINCT z.decision_id FROM onboarding_review_feedback z JOIN onboarding_review_decisions x ON x.id=z.decision_id WHERE z.session_id=$1::uuid AND z.curated_at IS NOT NULL AND z.label='positive' AND x.status='APPROVED' AND z.decision_id>COALESCE(NULLIF($2,'')::uuid,'00000000-0000-0000-0000-000000000000'::uuid) ORDER BY z.decision_id LIMIT $3)
 ORDER BY f.decision_id,f.choice_index`, session, after, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var row ReviewFeedback
		var b []byte
		if e = rows.Scan(&row.DecisionID, &row.ChoiceIndex, &row.Label, &b); e != nil {
			return out, e
		}
		if !contains(ids, row.DecisionID) {
			ids = append(ids, row.DecisionID)
		}
		if len(ids) > limit {
			out.NextAfter = ids[limit-1]
			break
		}
		if json.Unmarshal(b, &row.Evidence) != nil {
			return out, ErrReviewEvidence
		}
		out.Items = append(out.Items, row)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	rows.Close()
	return out, tx.Commit(ctx)
}

// Multiple proposals pointing at one Core variant form one effective group.
// Check all their members together as well as each separate decision.
func checkCoreReviewGroups(choices []ReviewChoice, proof []reviewChoiceEvidence) error {
	groups := map[string][]Snapshot{}
	channels := map[string]map[string]bool{}
	for i, c := range choices {
		if c.Kind != "match" || c.Target == nil || c.Target.Kind != "core" {
			continue
		}
		rules, e := applyReviewProof(c, proof[i].Nodes)
		if e != nil {
			return e
		}
		id := c.Target.ID
		if channels[id] == nil {
			channels[id] = map[string]bool{}
		}
		for j, n := range proof[i].Nodes {
			if n.Kind == "core" && channels[id][n.ChannelID] {
				continue
			}
			if channels[id][n.ChannelID] {
				return ErrReviewGroup
			}
			channels[id][n.ChannelID] = true
			groups[id] = append(groups[id], rules[j])
		}
	}
	keys := []string{}
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g, e := CompareGroup(groups[k], nil)
		if e != nil {
			return e
		}
		if g.HardConflict || !g.Eligible {
			return ErrReviewGroup
		}
	}
	return nil
}
