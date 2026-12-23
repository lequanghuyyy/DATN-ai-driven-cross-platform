package onboarding

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// A committed inactive identity may be recognized on another scan. Recognition
// is not activation: the native projection, account, generation and hard rules
// must still agree with the reviewed receipt. Existing operational mappings use
// the stricter historical proof path in verifyPriorLinks.
func catalogPriorCandidate(ctx context.Context, tx pgx.Tx, session, shop, batch string, n reviewNode) (ReviewCandidate, bool, error) {
	var out ReviewCandidate
	if n.ExistingCoreID == "" {
		return out, false, nil
	}
	var raw, current, payload []byte
	var coreID, coreFingerprint string
	var proofRaw []byte
	e := tx.QueryRow(ctx, `SELECT i.variant_id::text,v.normalized,now.normalized,d.payload,d.evidence,cc.result->>'core_fingerprint'
 FROM onboarding_catalog_identities i JOIN onboarding_variant_snapshots v ON v.id=i.snapshot_id
 JOIN onboarding_variant_snapshots now ON now.id=$7::uuid
 JOIN onboarding_catalog_choices cc ON cc.preview_id=i.preview_id
 JOIN onboarding_review_decisions d ON d.id=cc.decision_id
 WHERE i.channel_id=$1::uuid AND i.account_identity=$2 AND i.connection_generation=$3 AND i.external_product_id=$4 AND i.external_variant_id=$5 AND i.external_sku=$6
 AND cc.result->>'variant_id'=i.variant_id::text AND d.status='APPROVED'
 ORDER BY d.id LIMIT 1`, n.ChannelID, n.AccountIdentity, n.Generation, n.ProductID, n.VariantID, n.SKU, n.ID).Scan(&coreID, &raw, &current, &payload, &proofRaw, &coreFingerprint)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, false, nil
	}
	if e != nil {
		return out, false, e
	}
	var old, now VariantSnapshot
	var approved ReviewDecisionInput
	if json.Unmarshal(raw, &old) != nil || json.Unmarshal(current, &now) != nil || json.Unmarshal(payload, &approved) != nil {
		return out, false, ErrReviewEvidence
	}
	if catalogSourceDigest(old) != catalogSourceDigest(now) {
		return out, false, nil
	}
	var revision int64
	if e = tx.QueryRow(ctx, `SELECT revision FROM onboarding_sessions WHERE id=$1::uuid`, session).Scan(&revision); e != nil {
		return out, false, e
	}
	core, e := loadReviewNode(ctx, tx, session, shop, revision, ReviewTarget{"core", coreID})
	if e != nil {
		return out, false, e
	}
	if core.Fingerprint != coreFingerprint {
		return out, false, nil
	}
	for _, c := range approved.Choices {
		if c.Kind == "skip" || !c.UnitListingConfirmed {
			continue
		}
		// Rebind only source-specific evidence; foreign old snapshot IDs cannot
		// silently supply attributes for the current source.
		oldID := ""
		var proof reviewDecisionEvidence
		if json.Unmarshal(proofRaw, &proof) != nil {
			return out, false, ErrReviewEvidence
		}
		for _, p := range proof.Choices {
			for _, node := range p.Nodes {
				if node.Kind == "snapshot" && node.ChannelID == n.ChannelID && node.ProductID == n.ProductID && node.VariantID == n.VariantID {
					oldID = node.ID
				}
			}
		}
		if !contains(c.Members, oldID) && (c.Target == nil || c.Target.ID != oldID) {
			continue
		}
		freshChoice := ReviewChoice{Kind: "match", Members: []string{n.ID}, Target: &ReviewTarget{"core", core.ID}, UnitListingConfirmed: true}
		for _, v := range c.Verifications {
			if v.SnapshotID == oldID {
				v.SnapshotID = n.ID
				freshChoice.Verifications = append(freshChoice.Verifications, v)
			}
		}
		rules, e := applyReviewProof(freshChoice, []reviewNode{n, core})
		if e != nil {
			return out, false, e
		}
		group, e := CompareGroup(rules, nil)
		if e != nil || !group.Eligible || group.HardConflict {
			return out, false, nil
		}
		out = ReviewCandidate{ID: newSessionID(), BatchID: batch, SourceID: n.ID, SourceFingerprint: n.Fingerprint, Target: &ReviewTarget{"core", coreID}, TargetFingerprint: core.Fingerprint, Method: "COMMITTED_CATALOG_IDENTITY_RECHECK", ScoreKind: "none", Outcome: "VERIFIED_EXISTING", Reasons: []string{"UNCHANGED_COMMITTED_IDENTITY", "ACTIVATION_REQUIRES_SEPARATE_APPROVAL"}, RequiresReview: false}
		return out, true, nil
	}
	return out, false, nil
}
