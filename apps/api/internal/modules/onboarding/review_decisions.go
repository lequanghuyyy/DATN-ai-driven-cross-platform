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

type reviewChoiceEvidence struct {
	Metadata  *ReviewProposedMetadata `json:"metadata,omitempty"`
	Nodes     []reviewNode            `json:"nodes"`
	Rules     GroupResult             `json:"rules"`
	Candidate *ReviewCandidate        `json:"candidate"`
}
type reviewDecisionEvidence struct {
	Choices    []reviewChoiceEvidence `json:"choices"`
	Superseded []ReviewDecision       `json:"superseded"`
}

func applyReviewProof(choice ReviewChoice, nodes []reviewNode) ([]Snapshot, error) {
	rules := []Snapshot{}
	seen := map[string]bool{}
	for _, v := range choice.Verifications {
		if !sessionUUID.MatchString(v.SnapshotID) || !contains(identityFields, v.Name) || len(v.Raw) > 128 || len(v.System) > 32 || !contains([]string{"", "verified", "unknown"}, v.SizeState) || seen[v.SnapshotID+":"+v.Name] {
			return nil, ErrSessionInvalid
		}
		seen[v.SnapshotID+":"+v.Name] = true
		present := false
		for _, n := range nodes {
			present = present || n.Kind == "snapshot" && n.ID == v.SnapshotID
		}
		if !present {
			return nil, ErrSessionInvalid
		}
	}
	for _, n := range nodes {
		r := n.Rule
		r.Attributes = append([]Attribute{}, r.Attributes...)
		if n.Kind == "snapshot" && choice.UnitListingConfirmed {
			r.ListingKind = "single"
			r.Attributes = append(r.Attributes, Attribute{Name: "pack", Raw: "1", Source: "manual", Verified: true})
		}
		for _, v := range choice.Verifications {
			if v.SnapshotID == n.ID {
				r.Attributes = append(r.Attributes, Attribute{Name: v.Name, Raw: v.Raw, Source: "manual", Verified: true, System: v.System, SizeState: v.SizeState})
			}
		}
		rules = append(rules, r)
	}
	return rules, nil
}
func validateReviewChoice(ctx context.Context, tx pgx.Tx, session, shop string, epoch reviewEpoch, choice ReviewChoice, approval bool) (reviewChoiceEvidence, error) {
	out := reviewChoiceEvidence{Nodes: []reviewNode{}}
	if e := validateMetadataOverride(choice); e != nil {
		return out, e
	}
	if !contains([]string{"match", "create", "skip"}, choice.Kind) || !reviewIDs(choice.Members, 1, 8) || len(choice.Verifications) > 48 || len(choice.NewFamilyKey) > 64 || choice.NewFamilyKey != "" && !sessionKey.MatchString(choice.NewFamilyKey) {
		return out, ErrSessionInvalid
	}
	for _, id := range choice.Members {
		n, e := loadReviewNode(ctx, tx, session, shop, epoch.session, ReviewTarget{"snapshot", id})
		if e != nil {
			return out, e
		}
		out.Nodes = append(out.Nodes, n)
	}
	if choice.Kind == "match" {
		if choice.Target == nil {
			return out, ErrSessionInvalid
		}
		target, e := loadReviewNode(ctx, tx, session, shop, epoch.session, *choice.Target)
		if e != nil {
			return out, e
		}
		found := false
		for _, n := range out.Nodes {
			found = found || n.Kind == target.Kind && n.ID == target.ID
		}
		if !found {
			out.Nodes = append(out.Nodes, target)
		}
		if len(out.Nodes) < 2 {
			return out, ErrReviewGroup
		}
	} else if choice.Target != nil || choice.CandidateID != nil || choice.BatchID != nil {
		return out, ErrSessionInvalid
	}
	if (choice.CandidateID == nil) != (choice.BatchID == nil) {
		return out, ErrSessionInvalid
	}
	if choice.CandidateID != nil {
		if !sessionUUID.MatchString(*choice.CandidateID) || !sessionUUID.MatchString(*choice.BatchID) {
			return out, ErrSessionInvalid
		}
		var b, poolRaw []byte
		var sessionRevision int64
		e := tx.QueryRow(ctx, `SELECT c.payload,b.sources,b.session_revision FROM onboarding_candidates c JOIN onboarding_match_batches b ON b.id=c.batch_id WHERE c.id=$1::uuid AND c.batch_id=$2::uuid AND c.session_id=$3::uuid FOR SHARE OF c,b`, *choice.CandidateID, *choice.BatchID, session).Scan(&b, &poolRaw, &sessionRevision)
		if errors.Is(e, pgx.ErrNoRows) {
			return out, ErrReviewEvidence
		}
		if e != nil {
			return out, e
		}
		var c ReviewCandidate
		if json.Unmarshal(b, &c) != nil || sessionRevision != epoch.session || c.Target == nil || c.Target.Kind != choice.Target.Kind || c.Target.ID != choice.Target.ID || !contains(choice.Members, c.SourceID) {
			return out, ErrReviewEvidence
		}
		for _, n := range out.Nodes {
			if n.ID == c.SourceID && n.Fingerprint != c.SourceFingerprint || n.Kind == c.Target.Kind && n.ID == c.Target.ID && n.Fingerprint != c.TargetFingerprint {
				return out, ErrReviewEvidence
			}
		}
		var pool reviewPool
		if json.Unmarshal(poolRaw, &pool) != nil {
			return out, ErrReviewEvidence
		}
		bound := []reviewNode{}
		for _, n := range pool.Nodes {
			if n.Kind == "snapshot" && n.ID == c.SourceID || n.Kind == c.Target.Kind && n.ID == c.Target.ID {
				bound = append(bound, n)
			}
		}
		if len(bound) != 2 {
			return out, ErrReviewEvidence
		}
		if e = reloadNodes(ctx, tx, session, shop, epoch.session, bound); e != nil {
			return out, e
		}
		out.Candidate = &c
	}
	if _, e := applyReviewProof(choice, out.Nodes); e != nil {
		return out, e
	}
	if choice.Kind != "skip" {
		existingCore := ""
		for _, n := range out.Nodes {
			if n.ExistingCoreID != "" {
				if existingCore != "" && existingCore != n.ExistingCoreID {
					return out, ErrReviewGroup
				}
				existingCore = n.ExistingCoreID
			}
		}
		if existingCore != "" && choice.Kind == "match" && (choice.Target == nil || choice.Target.Kind != "core" || choice.Target.ID != existingCore) {
			return out, ErrReviewGroup
		}
		if choice.Kind == "create" {
			metadata, e := proposedReviewMetadata(choice, out.Nodes)
			if e != nil {
				return out, e
			}
			if e = checkProposedCoreSKU(ctx, tx, metadata.SKU); e != nil {
				return out, e
			}
			if choice.MetadataOverride != nil {
				out.Metadata = &metadata
			}
			// Renaming proposed metadata cannot bypass the existing duplicate guard
			// on original native SKUs or clone an already linked Core identity.
			for _, n := range out.Nodes {
				if e = checkProposedCoreSKU(ctx, tx, n.SKU); e != nil {
					return out, e
				}
			}
		}
		if !distinctReviewChannels(out.Nodes) {
			return out, ErrReviewGroup
		}
		if !contains(choice.Members, choice.MetadataSourceID) {
			targetMember := choice.Target != nil && choice.Target.ID == choice.MetadataSourceID
			if !targetMember {
				return out, ErrSessionInvalid
			}
		}
		for _, n := range out.Nodes {
			if n.Kind == "snapshot" && (n.EntityKind != "listing" || strings.TrimSpace(n.SKU) == "") {
				return out, ErrReviewGroup
			}
			if n.ExistingCoreID != "" && (choice.Kind == "create" || choice.Target != nil && choice.Target.Kind == "core" && choice.Target.ID != n.ExistingCoreID) {
				return out, ErrReviewGroup
			}
		}
		rules, e := applyReviewProof(choice, out.Nodes)
		if e != nil {
			return out, e
		}
		group, e := CompareGroup(rules, nil)
		if e != nil {
			return out, e
		}
		if group.HardConflict {
			return out, ErrReviewGroup
		}
		// Creating a single new variant has no pair, but still needs complete trusted identity.
		if choice.Kind == "create" && len(rules) == 1 {
			norm := NormalizeSnapshot(rules[0])
			issues, hard := snapshotIssues(norm)
			delete(issues, "GROUP_TOO_SMALL")
			for _, field := range defaultRequiredFields {
				f := norm.Fields[field]
				if f.State != "known" || !f.Trusted {
					issues["REQUIRED_"+strings.ToUpper(field)+"_MISSING"] = true
				}
			}
			group.HardConflict = hard
			group.ReasonCodes = sortedCodes(issues)
			group.Eligible = !hard && len(issues) == 0
		}
		if approval && !group.Eligible {
			return out, ErrReviewGroup
		}
		out.Rules = group
	}
	return out, nil
}
func loadReviewDecision(ctx context.Context, tx pgx.Tx, session, id string) (ReviewDecision, reviewDecisionEvidence, error) {
	var out ReviewDecision
	var ev reviewDecisionEvidence
	if !sessionUUID.MatchString(id) {
		return out, ev, ErrSessionInvalid
	}
	var payload, b []byte
	var sr, rev int64
	e := tx.QueryRow(ctx, `SELECT id::text,action,payload,evidence,status,actor_id::text,approved_by::text,session_revision,created_revision,created_at FROM onboarding_review_decisions WHERE id=$1::uuid AND session_id=$2::uuid FOR UPDATE`, id, session).Scan(&out.ID, &out.Action, &payload, &b, &out.Status, &out.ActorID, &out.ApprovedBy, &sr, &rev, &out.CreatedAt)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ev, ErrSessionNotFound
	}
	if e != nil {
		return out, ev, e
	}
	var in ReviewDecisionInput
	if json.Unmarshal(payload, &in) != nil || json.Unmarshal(b, &ev) != nil {
		return out, ev, ErrReviewEvidence
	}
	out.Choices = in.Choices
	out.Reason = in.Reason
	out.SupersedesIDs = in.SupersedesIDs
	out.SessionRevision = strconv.FormatInt(sr, 10)
	out.ReviewRevision = strconv.FormatInt(rev, 10)
	return out, ev, nil
}
func validateReviewDecision(ctx context.Context, tx pgx.Tx, session, shop string, epoch reviewEpoch, in ReviewDecisionInput, approval bool) (reviewDecisionEvidence, error) {
	out := reviewDecisionEvidence{Choices: []reviewChoiceEvidence{}, Superseded: []ReviewDecision{}}
	// A multi-variant create is one atomic parent, never split across commits.
	limit := 8
	if in.Action == "create" {
		limit = 64
		count := 0
		for _, choice := range in.Choices {
			count += len(choice.Members)
		}
		if count > 64 {
			return out, ErrSessionInvalid
		}
	}
	if len(in.Reason) > 512 || !contains([]string{"match", "create", "skip", "split", "reselect"}, in.Action) || len(in.Choices) < 1 || len(in.Choices) > limit || !reviewIDs(in.SupersedesIDs, 0, 8) {
		return out, ErrSessionInvalid
	}
	if in.Action == "create" && len(in.Choices) > 1 {
		if len(in.SupersedesIDs) != 0 || in.Choices[0].NewFamilyKey == "" {
			return out, ErrSessionInvalid
		}
		for _, choice := range in.Choices {
			if choice.Kind != "create" || choice.NewFamilyKey != in.Choices[0].NewFamilyKey || !choice.UnitListingConfirmed {
				return out, ErrSessionInvalid
			}
		}
	} else if contains([]string{"match", "create", "skip"}, in.Action) && (len(in.Choices) != 1 || in.Choices[0].Kind != in.Action || len(in.SupersedesIDs) != 0) {
		return out, ErrSessionInvalid
	}
	if in.Action == "split" && (len(in.Choices) < 2 || len(in.SupersedesIDs) == 0) || in.Action == "reselect" && (len(in.Choices) != 1 || len(in.SupersedesIDs) == 0) {
		return out, ErrSessionInvalid
	}
	memberSet := map[string]bool{}
	for _, choice := range in.Choices {
		ev, e := validateReviewChoice(ctx, tx, session, shop, epoch, choice, approval)
		if e != nil {
			return out, e
		}
		for _, n := range ev.Nodes {
			if n.Kind == "snapshot" {
				if memberSet[n.ID] {
					return out, ErrSessionConflict
				}
				memberSet[n.ID] = true
			}
		}
		out.Choices = append(out.Choices, ev)
	}
	if e := checkCreateReviewMetadata(ctx, tx, in.Choices, out.Choices); e != nil {
		return out, e
	}
	oldMembers := []string{}
	for _, id := range in.SupersedesIDs {
		d, ev, e := loadReviewDecision(ctx, tx, session, id)
		if e != nil {
			return out, e
		}
		if d.Status == "SUPERSEDED" || d.SessionRevision != strconv.FormatInt(epoch.session, 10) {
			return out, ErrSessionStale
		}
		for _, c := range ev.Choices {
			if e = reloadNodes(ctx, tx, session, shop, epoch.session, c.Nodes); e != nil {
				return out, e
			}
		}
		for _, c := range ev.Choices {
			for _, n := range c.Nodes {
				if n.Kind == "snapshot" {
					oldMembers = append(oldMembers, n.ID)
				}
			}
		}
		out.Superseded = append(out.Superseded, d)
	}
	if len(in.SupersedesIDs) > 0 {
		members := []string{}
		for id := range memberSet {
			members = append(members, id)
		}
		if !equalIDs(oldMembers, members) {
			return out, ErrSessionConflict
		}
	}
	return out, nil
}
func (s *ReviewService) Decide(ctx context.Context, actor, session, key string, in ReviewDecisionInput) (ReviewDecision, error) {
	var out ReviewDecision
	if in.SupersedesIDs == nil {
		in.SupersedesIDs = []string{}
	}
	for i := range in.Choices {
		if in.Choices[i].Verifications == nil {
			in.Choices[i].Verifications = []ReviewVerification{}
		}
	}
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	found, e := reviewReplay(ctx, tx, actor, session, key, "decide", in, &out)
	if e != nil {
		return out, e
	}
	if found {
		out.Repeated = true
		return out, tx.Commit(ctx)
	}
	if e = checkReviewEpoch(epoch, in.ReviewScopeInput); e != nil {
		return out, e
	}
	ev, e := validateReviewDecision(ctx, tx, session, in.ShopID, epoch, in, false)
	if e != nil {
		return out, e
	}
	rev, e := bumpReview(ctx, tx, session)
	if e != nil {
		return out, e
	}
	out.ID = newSessionID()
	payload, _ := json.Marshal(in)
	b, _ := json.Marshal(ev)
	e = tx.QueryRow(ctx, `INSERT INTO onboarding_review_decisions(id,session_id,session_revision,created_revision,actor_id,action,payload,evidence) VALUES($1::uuid,$2::uuid,$3,$4::bigint,$5::uuid,$6,$7,$8) RETURNING created_at`, out.ID, session, epoch.session, rev, actor, in.Action, payload, b).Scan(&out.CreatedAt)
	if e != nil {
		return out, e
	}
	out.Action = in.Action
	out.Reason = in.Reason
	out.Choices = in.Choices
	out.SupersedesIDs = in.SupersedesIDs
	out.Status = "DRAFT"
	out.ActorID = actor
	out.SessionRevision = in.SessionRevision
	out.ReviewRevision = rev
	if e = saveReviewCommand(ctx, tx, actor, session, key, "decide", in, out); e != nil {
		return out, e
	}
	if e = reviewAudit(ctx, tx, actor, session, rev, "DECISION_DRAFTED", []string{out.ID}, ev); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}

func batchReviewEvidence(ctx context.Context, tx pgx.Tx, session, shop string, epoch reviewEpoch, ids []string) ([]ReviewDecision, []reviewDecisionEvidence, error) {
	if !reviewIDs(ids, 1, 32) {
		return nil, nil, ErrSessionInvalid
	}
	sorted := append([]string{}, ids...)
	sort.Strings(sorted)
	decisions := []ReviewDecision{}
	evidence := []reviewDecisionEvidence{}
	used := map[string]bool{}
	superseded := map[string]bool{}
	for _, id := range sorted {
		d, old, e := loadReviewDecision(ctx, tx, session, id)
		if e != nil {
			return nil, nil, e
		}
		if d.Status != "DRAFT" || d.SessionRevision != strconv.FormatInt(epoch.session, 10) {
			return nil, nil, ErrSessionStale
		}
		in := ReviewDecisionInput{Action: d.Action, Choices: d.Choices, SupersedesIDs: d.SupersedesIDs}
		ev, e := validateReviewDecision(ctx, tx, session, shop, epoch, in, true)
		if e != nil {
			return nil, nil, e
		}
		if sessionHash(ev) != sessionHash(old) {
			return nil, nil, ErrReviewEvidence
		}
		for _, choice := range ev.Choices {
			for _, n := range choice.Nodes {
				if n.Kind == "snapshot" {
					if used[n.ID] {
						return nil, nil, ErrSessionConflict
					}
					used[n.ID] = true
				}
			}
		}
		for _, id := range d.SupersedesIDs {
			if superseded[id] || contains(ids, id) {
				return nil, nil, ErrSessionConflict
			}
			superseded[id] = true
		}
		decisions = append(decisions, d)
		evidence = append(evidence, ev)
	}
	// An already approved choice cannot be overwritten by an unrelated batch.
	rows, e := tx.Query(ctx, `SELECT id::text,evidence,payload FROM onboarding_review_decisions WHERE session_id=$1::uuid AND session_revision=$2 AND status='APPROVED'`, session, epoch.session)
	if e != nil {
		return nil, nil, e
	}
	aggregateChoices := []ReviewChoice{}
	aggregateProof := []reviewChoiceEvidence{}
	for i, d := range decisions {
		aggregateChoices = append(aggregateChoices, d.Choices...)
		aggregateProof = append(aggregateProof, evidence[i].Choices...)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var b, p []byte
		if e = rows.Scan(&id, &b, &p); e != nil {
			return nil, nil, e
		}
		if superseded[id] {
			continue
		}
		var old reviewDecisionEvidence
		var input ReviewDecisionInput
		if json.Unmarshal(p, &input) != nil {
			return nil, nil, ErrReviewEvidence
		}
		if json.Unmarshal(b, &old) != nil {
			return nil, nil, ErrReviewEvidence
		}
		aggregateChoices = append(aggregateChoices, input.Choices...)
		aggregateProof = append(aggregateProof, old.Choices...)
		for _, c := range old.Choices {
			for _, n := range c.Nodes {
				if n.Kind == "snapshot" && used[n.ID] {
					return nil, nil, ErrSessionConflict
				}
			}
		}
	}
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	rows.Close()
	for _, p := range aggregateProof {
		if e = reloadNodes(ctx, tx, session, shop, epoch.session, p.Nodes); e != nil {
			return nil, nil, e
		}
	}
	if e = checkCoreReviewGroups(aggregateChoices, aggregateProof); e != nil {
		return nil, nil, e
	}
	if e = checkCreateReviewMetadata(ctx, tx, aggregateChoices, aggregateProof); e != nil {
		return nil, nil, e
	}
	return decisions, evidence, nil
}
