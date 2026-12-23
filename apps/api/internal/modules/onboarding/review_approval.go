package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type reviewPreviewEvidence struct {
	Decisions []ReviewDecision         `json:"decisions"`
	Evidence  []reviewDecisionEvidence `json:"evidence"`
}

func (s *ReviewService) Preview(ctx context.Context, actor, session, key string, in ReviewPreviewInput) (ReviewPreview, error) {
	var out ReviewPreview
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e := reviewReplay(ctx, tx, actor, session, key, "preview", in, &out)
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
	ds, ev, e := batchReviewEvidence(ctx, tx, session, in.ShopID, epoch, in.DecisionIDs)
	if e != nil {
		return out, e
	}
	members := map[string]bool{}
	for _, d := range ev {
		for _, c := range d.Choices {
			for _, n := range c.Nodes {
				if n.Kind == "snapshot" {
					members[n.ID] = true
				}
			}
		}
	}
	if len(members) > 64 {
		return out, ErrSessionInvalid
	}
	proof := reviewPreviewEvidence{ds, ev}
	out.ID = newSessionID()
	out.Digest = sessionHash([]any{session, epoch.session, epoch.review, proof})
	out.DecisionIDs = in.DecisionIDs
	out.SessionRevision = in.SessionRevision
	out.ReviewRevision = in.ReviewRevision
	out.RequiresConfirmation = true
	out.Changes = []ReviewChoice{}
	for _, d := range ds {
		out.Changes = append(out.Changes, d.Choices...)
	}
	ids, _ := json.Marshal(in.DecisionIDs)
	b, _ := json.Marshal(proof)
	e = tx.QueryRow(ctx, `INSERT INTO onboarding_review_previews(id,session_id,actor_id,session_revision,review_revision,decision_ids,digest,evidence) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8) RETURNING expires_at`, out.ID, session, actor, epoch.session, epoch.review, ids, out.Digest, b).Scan(&out.ExpiresAt)
	if e != nil {
		return out, e
	}
	if e = saveReviewCommand(ctx, tx, actor, session, key, "preview", in, out); e != nil {
		return out, e
	}
	if e = reviewAudit(ctx, tx, actor, session, in.ReviewRevision, "REVIEW_PREVIEWED", in.DecisionIDs, proof); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
func (s *ReviewService) Approve(ctx context.Context, actor, session, key string, in ReviewApproveInput) (ReviewReceipt, error) {
	var out ReviewReceipt
	if !in.ConfirmCatalogOnly || !sessionUUID.MatchString(in.PreviewID) || !sessionDigest.MatchString(in.Digest) || !reviewIDs(in.DecisionIDs, 1, 32) {
		return out, ErrSessionInvalid
	}
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e := reviewReplay(ctx, tx, actor, session, key, "approve", in, &out)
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
	var sr, rev int64
	var digest, owner string
	var ids, b []byte
	var expired, used bool
	e = tx.QueryRow(ctx, `SELECT session_revision,review_revision,digest,actor_id::text,decision_ids,evidence,expires_at<=clock_timestamp(),used_at IS NOT NULL FROM onboarding_review_previews WHERE id=$1::uuid AND session_id=$2::uuid FOR UPDATE`, in.PreviewID, session).Scan(&sr, &rev, &digest, &owner, &ids, &b, &expired, &used)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionNotFound
	}
	if e != nil {
		return out, e
	}
	var selected []string
	if json.Unmarshal(ids, &selected) != nil {
		return out, ErrReviewEvidence
	}
	if expired || used || sr != epoch.session || rev != epoch.review || digest != in.Digest || owner != actor || !equalIDs(in.DecisionIDs, selected) {
		return out, ErrSessionStale
	}
	ds, ev, e := batchReviewEvidence(ctx, tx, session, in.ShopID, epoch, in.DecisionIDs)
	if e != nil {
		return out, e
	}
	proof := reviewPreviewEvidence{ds, ev}
	var previous reviewPreviewEvidence
	if json.Unmarshal(b, &previous) != nil || sessionHash(previous) != sessionHash(proof) || sessionHash([]any{session, epoch.session, epoch.review, proof}) != digest {
		return out, ErrReviewEvidence
	}
	next, e := bumpReview(ctx, tx, session)
	if e != nil {
		return out, e
	}
	for i, d := range ds {
		tag, e := tx.Exec(ctx, `UPDATE onboarding_review_decisions SET status='APPROVED',approved_by=$2::uuid,approved_at=clock_timestamp() WHERE id=$1::uuid AND status='DRAFT'`, d.ID, actor)
		if e != nil {
			return out, e
		}
		if tag.RowsAffected() != 1 {
			return out, ErrSessionConflict
		}
		for _, old := range d.SupersedesIDs {
			if _, e = tx.Exec(ctx, `UPDATE onboarding_review_decisions SET status='SUPERSEDED' WHERE id=$1::uuid AND session_id=$2::uuid AND status IN ('DRAFT','APPROVED')`, old, session); e != nil {
				return out, e
			}
		}
		for j, c := range d.Choices {
			label := "unlabeled"
			if c.Kind == "match" {
				label = "positive"
			}
			training := map[string]any{"features": []matcherSnapshot{}, "model": ev[i].Choices[j].Candidate, "decision_kind": c.Kind}
			snapshots := []matcherSnapshot{}
			rules, e := applyReviewProof(c, ev[i].Choices[j].Nodes)
			if e != nil {
				return out, e
			}
			for k, n := range ev[i].Choices[j].Nodes {
				n.Rule = rules[k]
				snapshots = append(snapshots, wireSnapshot(n))
			}
			training["features"] = snapshots
			fb, _ := json.Marshal(training)
			if _, e = tx.Exec(ctx, `INSERT INTO onboarding_review_feedback(decision_id,choice_index,session_id,label,evidence) VALUES($1::uuid,$2,$3::uuid,$4,$5)`, d.ID, j, session, label, fb); e != nil {
				return out, e
			}
		}
	}
	if _, e = tx.Exec(ctx, `UPDATE onboarding_review_previews SET used_at=clock_timestamp() WHERE id=$1::uuid`, in.PreviewID); e != nil {
		return out, e
	}
	out = ReviewReceipt{DecisionIDs: in.DecisionIDs, ReviewRevision: next, CatalogOnly: true}
	if e = saveReviewCommand(ctx, tx, actor, session, key, "approve", in, out); e != nil {
		return out, e
	}
	if e = reviewAudit(ctx, tx, actor, session, next, "CATALOG_REVIEW_APPROVED", in.DecisionIDs, proof); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
func (s *ReviewService) Curate(ctx context.Context, actor, session, key string, in ReviewCurateInput) (ReviewReceipt, error) {
	var out ReviewReceipt
	if !reviewIDs(in.DecisionIDs, 1, 32) {
		return out, ErrSessionInvalid
	}
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	replay, e := reviewReplay(ctx, tx, actor, session, key, "curate", in, &out)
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
	for _, id := range in.DecisionIDs {
		d, ev, e := loadReviewDecision(ctx, tx, session, id)
		if e != nil {
			return out, e
		}
		if d.Status != "APPROVED" || d.SessionRevision != strconv.FormatInt(epoch.session, 10) {
			return out, ErrSessionStale
		}
		for _, c := range ev.Choices {
			if e = reloadNodes(ctx, tx, session, in.ShopID, epoch.session, c.Nodes); e != nil {
				return out, e
			}
		}
		if _, e = tx.Exec(ctx, `UPDATE onboarding_review_feedback SET curated_by=$2::uuid,curated_at=clock_timestamp() WHERE decision_id=$1::uuid AND curated_by IS NULL`, id, actor); e != nil {
			return out, e
		}
	}
	next, e := bumpReview(ctx, tx, session)
	if e != nil {
		return out, e
	}
	out = ReviewReceipt{DecisionIDs: in.DecisionIDs, ReviewRevision: next, CatalogOnly: true}
	if e = saveReviewCommand(ctx, tx, actor, session, key, "curate", in, out); e != nil {
		return out, e
	}
	if e = reviewAudit(ctx, tx, actor, session, next, "FEEDBACK_CURATED", in.DecisionIDs, map[string]bool{"training_export_requires_curation": true}); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
