"""Disjoint validation roles, sigmoid calibration and conservative proposal policy."""
import copy
import hashlib
import math

import numpy as np
from scipy.special import expit
from sklearn.linear_model import LogisticRegression
from sklearn.metrics import average_precision_score, roc_auc_score

from .io import require
from .pair_features import SEED
from .retrieval_contract import CandidateScope, content_hash

REVIEW_GRID = [(p, gap) for p in (.25, .4, .5, .6, .75, .85) for gap in (0., .05, .1)]
HIGH_GRID = [(p, gap) for p in (.9, .95, .98, .99) for gap in (.05, .1, .2)]


def validation_roles(bundle):
    truth = {row["listing_id"]: row for row in bundle["truth"]}
    records = {row["listing_id"]: row for row in bundle["listings"]}
    assets = {row["asset_id"]: row for row in bundle["assets"]}
    families = {row["family_id"] for row in truth.values() if row["split"] == "validation"}
    parent = {key: key for key in families}
    def root(key):
        while parent[key] != key:
            parent[key] = parent[parent[key]]
            key = parent[key]
        return key
    seen = {}
    for identity, row in truth.items():
        if row["split"] != "validation":
            continue
        for image in records[identity]["image_refs"]:
            for value in (assets[image]["byte_sha256"], assets[image]["pixel_sha256"]):
                if value in seen:
                    parent[root(row["family_id"])] = root(seen[value])
                seen[value] = row["family_id"]
    components = {}
    for family in sorted(families):
        components.setdefault(root(family), []).append(family)
    ordered = sorted(components.values(), key=lambda group: content_hash({"seed": SEED, "families": sorted(group)}))
    result = {"calibration": [], "selection": []}
    for group in ordered:
        destination = "calibration" if len(result["calibration"]) <= len(result["selection"]) else "selection"
        result[destination].extend(group)
    for key in result:
        result[key].sort()
    require(not set(result["calibration"]) & set(result["selection"]), "calibration/selection family overlap")
    result.update(components=len(components), policy="whole family/image components, deterministic hash order, no label stratification")
    return result


def restrict_scope(scope, truth, families):
    data = copy.deepcopy(scope.document)
    keep = {key for key in scope.records if truth[key]["family_id"] in families}
    for name in ("allowed_ids", "query_ids", "candidate_ids", "verified_ids"):
        data[name] = [key for key in data[name] if key in keep]
    data["records"] = [row for row in data["records"] if row["listing_id"] in keep]
    return CandidateScope(data)


def fit_sigmoid(probabilities, labels, independent_families):
    probabilities, labels = np.asarray(probabilities), np.asarray(labels)
    require(probabilities.shape == labels.shape and np.isfinite(probabilities).all() and ((probabilities >= 0) & (probabilities <= 1)).all(), "invalid calibration scores")
    require(set(np.unique(labels)) <= {0, 1}, "invalid calibration labels")
    counts = {str(value): int((labels == value).sum()) for value in (0, 1)}
    if min(counts.values()) < 50 or independent_families < 5:
        return {"status": "INSUFFICIENT_CALIBRATION_DATA", "method": "identity", "counts": counts, "families": independent_families}
    logits = np.log(np.clip(probabilities, 1e-6, 1-1e-6) / np.clip(1-probabilities, 1e-6, 1-1e-6))
    model = LogisticRegression(C=1000., l1_ratio=0., solver="lbfgs", max_iter=1000, tol=1e-9, random_state=SEED).fit(logits[:, None], labels)
    return {"status": "FITTED_DISJOINT_VALIDATION", "method": "sigmoid", "a": float(model.coef_[0, 0]), "b": float(model.intercept_[0]),
            "counts": counts, "families": independent_families, "class_weight": None, "C": 1000., "domain": "original sampled validation pairs, not production/query-top1 probability"}


def pair_metrics(probabilities, labels):
    p, y = np.asarray(probabilities), np.asarray(labels)
    require(p.shape == y.shape and np.isfinite(p).all() and ((p >= 0) & (p <= 1)).all(), "invalid evaluation probabilities")
    if not len(y):
        return {"samples": 0, "status": "NO_SCORED_PAIRS"}
    positive = y == 1
    bins, ece = [], 0.
    for i in range(10):
        mask = (p >= i / 10) & ((p < (i+1) / 10) if i < 9 else (p <= 1))
        count = int(mask.sum())
        mean, observed = (float(p[mask].mean()), float(y[mask].mean())) if count else (None, None)
        bins.append({"low": i / 10, "high": (i+1) / 10, "count": count, "mean_probability": mean, "positive_rate": observed})
        if count:
            ece += count / len(y) * abs(mean-observed)
    clipped = np.clip(p, 1e-12, 1-1e-12)
    predicted = p >= .5
    tp, fp, fn = int((predicted & positive).sum()), int((predicted & ~positive).sum()), int((~predicted & positive).sum())
    return {"samples": len(y), "positive": int(positive.sum()), "negative": int((~positive).sum()), "prevalence": float(y.mean()),
            "brier": float(np.mean((p-y)**2)), "log_loss": float(-np.mean(y*np.log(clipped)+(1-y)*np.log(1-clipped))), "ece_10_bins": ece, "reliability_bins": bins,
            "roc_auc": float(roc_auc_score(y, p)) if len(np.unique(y)) == 2 else None,
            "average_precision": float(average_precision_score(y, p)) if positive.any() else None,
            "precision_at_0_5": tp/(tp+fp) if tp+fp else None, "recall_at_0_5": tp/(tp+fn) if tp+fn else None,
            "f1_at_0_5": 2*tp/(2*tp+fp+fn) if 2*tp+fp+fn else None}


def wilson(successes, count, z=1.959963984540054):
    if not count:
        return [None, None]
    fraction = successes/count
    denominator = 1+z*z/count
    center = (fraction+z*z/(2*count))/denominator
    radius = z*math.sqrt(fraction*(1-fraction)/count+z*z/(4*count*count))/denominator
    return [max(0., center-radius), min(1., center+radius)]


def proposal_statistics(rows, threshold, margin):
    # A repeated query in two protocols must be reported per protocol, not pooled.
    selected = [row for row in rows if row["score"] is not None and row["score"] >= threshold and row["margin"] >= margin]
    resolved = [row for row in selected if row["correct"] is not None]
    correct = sum(row["correct"] for row in resolved)
    families = {}
    for row in resolved:
        families.setdefault(row["family_id"], []).append(row["correct"])
    family_success = sum(all(values) for values in families.values())
    return {"selected": len(selected), "resolved": len(resolved), "correct": correct, "unresolved": len(selected)-len(resolved),
            "precision": correct/len(resolved) if resolved else None, "coverage": len(selected)/len(rows) if rows else 0.,
            "query_wilson_95": wilson(correct, len(resolved)), "family_all_correct_wilson_95": wilson(family_success, len(families)),
            "selected_families": len(families), "family_all_correct": family_success}


def select_policy(rows, evidence_verified=False):
    known = [row for row in rows if row["known_query"]]
    families = {row["family_id"] for row in known}
    no_match = sum(not row["answerable"] for row in known)
    candidates = []
    for threshold, margin in REVIEW_GRID:
        stats = proposal_statistics(known, threshold, margin)
        if stats["resolved"] and stats["precision"] >= .8 and len(families) >= 5:
            candidates.append((stats["correct"], -stats["selected"], threshold, margin, stats))
    if candidates:
        _, _, threshold, margin, stats = max(candidates, key=lambda item: (item[0], item[1], -item[2], -item[3]))
        review_status = "SELECTED_ON_VALIDATION_SELECTION_ONLY"
    else:
        threshold, margin, stats = .5, 0., proposal_statistics(known, .5, 0.)
        review_status = "FIXED_FALLBACK_INSUFFICIENT_SELECTION_EVIDENCE"
    reasons = []
    if not evidence_verified:
        reasons.append("LABELS_SYNTHETIC_OR_NOT_INDEPENDENTLY_VERIFIED")
    if len(families) < 30:
        reasons.append("INSUFFICIENT_INDEPENDENT_SELECTION_FAMILIES")
    if no_match < 50:
        reasons.append("INSUFFICIENT_NO_MATCH_QUERIES")
    high_candidates = []
    for high, gap in HIGH_GRID:
        measured = proposal_statistics(known, high, gap)
        lower = measured["family_all_correct_wilson_95"][0]
        if measured["resolved"] >= 200 and measured["unresolved"] == 0 and lower is not None and lower >= .98:
            high_candidates.append((measured["selected"], high, gap, measured))
    if not high_candidates:
        reasons.append("HIGH_PRECISION_FAMILY_CI_NOT_ESTABLISHED")
    enabled = not reasons
    chosen = max(high_candidates) if enabled else None
    return {"high_enabled": enabled, "high_threshold": chosen[1] if chosen else None, "high_margin": chosen[2] if chosen else None,
            "high_statistics": chosen[3] if chosen else proposal_statistics(known, 2., 2.), "review_threshold": threshold, "review_margin": margin, "review_status": review_status,
            "review_statistics": stats, "selection_families": len(families), "selection_no_match_queries": no_match, "reasons": reasons,
            "precision_target": .98, "minimum_high_selected": 200, "minimum_families": 30, "minimum_no_match": 50}


def decision(score, margin, gate, policy):
    require(np.isfinite([score, margin]).all(), "NaN/infinite decision score")
    if gate["hard_conflict"]:
        return "BLOCKED"
    if policy["high_enabled"] and gate["eligible"] and score >= policy["high_threshold"] and margin >= policy["high_margin"]:
        return "HIGH_PROPOSAL_REQUIRES_SELLER_CONFIRMATION"
    if score >= policy["review_threshold"] and margin >= policy["review_margin"]:
        return "REVIEW_REQUIRED"
    return "MANUAL_REQUIRED"
