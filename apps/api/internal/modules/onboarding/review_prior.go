package onboarding

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// Existing native mappings without historical account evidence remain review-only.
// A prior approved review can collapse only an unchanged, fully rebound group.
func verifyPriorLinks(ctx context.Context, tx pgx.Tx, session, shop string, sources, all []reviewNode, batch string, candidates []ReviewCandidate) ([]ReviewCandidate, error) {
	type prior struct {
		input    ReviewDecisionInput
		evidence reviewDecisionEvidence
	}
	priors := []prior{}
	rows, e := tx.Query(ctx, `SELECT d.payload,d.evidence FROM onboarding_review_decisions d JOIN onboarding_sessions s ON s.id=d.session_id WHERE s.shop_id=$1::uuid AND d.status='APPROVED' ORDER BY d.approved_at DESC,d.id LIMIT 200 FOR SHARE OF d`, shop)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var p, b []byte
		if e = rows.Scan(&p, &b); e != nil {
			rows.Close()
			return nil, e
		}
		var item prior
		if json.Unmarshal(p, &item.input) != nil || json.Unmarshal(b, &item.evidence) != nil {
			rows.Close()
			return nil, ErrReviewEvidence
		}
		priors = append(priors, item)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	for _, source := range sources {
		candidate, verified, err := catalogPriorCandidate(ctx, tx, session, shop, batch, source)
		if err != nil {
			return nil, err
		}
		if verified {
			filtered := []ReviewCandidate{}
			for _, c := range candidates {
				if c.SourceID != source.ID {
					filtered = append(filtered, c)
				}
			}
			candidates = append(filtered, candidate)
			continue
		}
		var verifiedTarget *ReviewTarget
		var targetDigest string
		needsVerification := source.ExistingCoreID != ""
	priorSearch:
		for _, prior := range priors {
			for i, oldChoice := range prior.input.Choices {
				if oldChoice.Kind != "match" || oldChoice.Target == nil || i >= len(prior.evidence.Choices) {
					continue
				}
				old := prior.evidence.Choices[i]
				mapping := map[string]string{}
				rebased := []reviewNode{}
				matchedSource := false
				unchanged := true
				for _, n := range old.Nodes {
					var current *reviewNode
					for j := range all {
						t := &all[j]
						same := n.Kind == t.Kind && n.Kind == "core" && n.ID == t.ID || n.Kind == "snapshot" && t.Kind == "snapshot" && n.ChannelID == t.ChannelID && n.ProductID == t.ProductID && n.VariantID == t.VariantID && n.SKU == t.SKU && n.AccountIdentity == t.AccountIdentity
						if same {
							current = t
							break
						}
					}
					if current == nil {
						unchanged = false
						break
					}
					mapping[n.ID] = current.ID
					if current.ID == source.ID {
						matchedSource = true
					}
					if n.Fingerprint != current.Fingerprint || n.ContentDigest != current.ContentDigest || n.Generation != current.Generation {
						unchanged = false
					}
					rebased = append(rebased, *current)
				}
				if !matchedSource {
					continue
				}
				needsVerification = true
				if !unchanged {
					break priorSearch
				}
				choice := oldChoice
				choice.Members = append([]string{}, oldChoice.Members...)
				for j, id := range choice.Members {
					choice.Members[j] = mapping[id]
				}
				choice.Verifications = append([]ReviewVerification{}, oldChoice.Verifications...)
				for j, v := range choice.Verifications {
					choice.Verifications[j].SnapshotID = mapping[v.SnapshotID]
				}
				rules, e := applyReviewProof(choice, rebased)
				if e != nil {
					break priorSearch
				}
				g, e := CompareGroup(rules, nil)
				if e != nil || g.HardConflict || !g.Eligible {
					break priorSearch
				}
				oldTarget := oldChoice.Target
				for _, n := range rebased {
					if n.ID == mapping[oldTarget.ID] && !(n.Kind == "snapshot" && n.ID == source.ID) {
						verifiedTarget = &ReviewTarget{n.Kind, n.ID}
						targetDigest = n.Fingerprint
						break
					}
				}
				if verifiedTarget == nil {
					for _, n := range rebased {
						if n.Kind == "core" || n.ID != source.ID {
							verifiedTarget = &ReviewTarget{n.Kind, n.ID}
							targetDigest = n.Fingerprint
							break
						}
					}
				}
				break priorSearch
			}
		}
		if verifiedTarget != nil {
			filtered := []ReviewCandidate{}
			for _, c := range candidates {
				if c.SourceID != source.ID {
					filtered = append(filtered, c)
				}
			}
			candidates = append(filtered, ReviewCandidate{ID: newSessionID(), BatchID: batch, SourceID: source.ID, SourceFingerprint: source.Fingerprint, Target: verifiedTarget, TargetFingerprint: targetDigest, Method: "APPROVED_IDENTITY_RECHECK", ScoreKind: "none", Outcome: "VERIFIED_EXISTING", Reasons: []string{"UNCHANGED_APPROVED_EVIDENCE"}, RequiresReview: false})
		} else if needsVerification {
			for i := range candidates {
				if candidates[i].SourceID == source.ID {
					candidates[i].RequiresReview = true
					candidates[i].Reasons = append(candidates[i].Reasons, "PRIOR_LINK_REQUIRES_VERIFICATION")
					if candidates[i].Target == nil {
						candidates[i].Outcome = "NEEDS_VERIFICATION"
					}
				}
			}
		}
	}
	return candidates, nil
}
