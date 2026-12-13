"""Rerank the existing 04 pool; truth enters only the separate measurement step."""
import numpy as np

from .io import require
from .pair_calibration import decision, proposal_statistics
from .pair_features import FEATURE_NAMES
from .retrieval import checked_gate
from .retrieval_contract import rule_snapshot


def rerank(scope, baseline_rows, builder, models, mode, truth, cohort):
    require({row["query_id"] for row in baseline_rows} == set(scope.queries) and len(baseline_rows) == len(scope.queries), "M2 baseline query coverage mismatch")
    pairs, contexts, ranges = [], [], {}
    scope_sha = scope.fingerprint
    for row in baseline_rows:
        query = row["query_id"]
        require(row["scope_sha256"] == scope_sha, "M2 baseline scope mismatch")
        ids = row["candidate_pool_ids"]
        require(len(ids) == len(set(ids)) and set(ids) <= set(scope.candidates_for(query)), "M2 candidate outside original pool")
        start = len(pairs)
        for target in ids:
            gate = checked_gate(rule_snapshot(scope.records[query]), rule_snapshot(scope.records[target]))
            require(not gate["hard_conflict"], "M2 pool contains independently blocked candidate")
            pairs.append((query, target))
            contexts.append(row["candidate_details"][target]["evidence"])
        ranges[query] = (start, len(pairs))
    matrix = builder.matrix(pairs)
    # Use the exact cosines from the fixed 04 context (quantized batching can matter).
    for i, values in enumerate(contexts):
        matrix[i, FEATURE_NAMES.index("tfidf_cosine")] = np.clip(values["tfidf_cosine"], 0, 1)
        present = values["embedding_cosine"] is not None
        matrix[i, FEATURE_NAMES.index("embedding_cosine")] = np.clip(values["embedding_cosine"], -1, 1) if present else 0.
        matrix[i, FEATURE_NAMES.index("embedding_missing")] = not present
    results = {}
    for name, model in models.items():
        probabilities = model.predict(matrix)
        rows, predictions = [], []
        policy = model.policy.get("protocols", {}).get(mode, model.policy)
        effective = policy | {"high_enabled": policy["high_enabled"] and model.policy["high_enabled"]}
        for query in scope.queries:
            start, end = ranges[query]
            scores = {pairs[i][1]: float(probabilities[i]) for i in range(start, end)}
            ids = sorted(scores, key=lambda key: (-scores[key], key))[:20]
            query_truth = truth[query]
            known = query_truth["variant_id"] is not None
            answers = {key for key in scope.candidates_for(query) if known and truth[key]["variant_id"] == query_truth["variant_id"]}
            rank = next((i for i, key in enumerate(ids, 1) if key in answers), None)
            top = ids[0] if ids else None
            margin = scores[top] - scores[ids[1]] if len(ids) > 1 else scores[top] if top else 0.
            correct = (truth[top]["variant_id"] == query_truth["variant_id"]) if top and known and truth[top]["variant_id"] is not None else None
            top_gate = checked_gate(rule_snapshot(scope.records[query]), rule_snapshot(scope.records[top])) if top else None
            selected_decision = decision(scores[top], margin, top_gate, effective) if top else "ABSTAIN"
            row = {"query_id": query, "family_id": query_truth["family_id"], "known_query": known, "answerable": bool(answers), "correct": correct,
                   "score": scores[top] if top else None, "margin": margin, "gold_rank": rank, "decision": selected_decision, "gate": top_gate, "cohort": cohort,
                   "sku_missing": not bool(scope.records[query]["features"]["sku"] and scope.records[query]["features"]["sku"].strip()),
                   "size_missing": not bool(scope.records[query]["features"]["size"])}
            rows.append(row)
            predictions.append({"query_id": query, "model_id": name, "mode": mode, "cohort": cohort, "scope_sha256": scope_sha,
                                "ranking": [{"candidate_id": key, "rank": i, "probability": scores[key]} for i, key in enumerate(ids, 1)],
                                "score_kind": "calibrated_sampled_pair_probability" if model.calibration["method"] == "sigmoid" else "uncalibrated_model_probability",
                                "decision": selected_decision, "automatic_approval": False})
        results[name] = {"rows": rows, "predictions": predictions}
    return results


def query_metrics(rows, policy=None):
    known = [row for row in rows if row["known_query"]]
    answerable = [row for row in known if row["answerable"]]
    unmatched = [row for row in known if not row["answerable"]]
    high = [row for row in rows if row["decision"] == "HIGH_PROPOSAL_REQUIRES_SELLER_CONFIRMATION"]
    counts = {str(k): sum(row["gold_rank"] is not None and row["gold_rank"] <= k for row in answerable) for k in (1, 5, 20)}
    errors = {}
    for key, condition in {"all": lambda row: True, "sku_missing": lambda row: row["sku_missing"], "size_missing": lambda row: row["size_missing"]}.items():
        subset = [row for row in known if condition(row)]
        errors[key] = {"queries": len(subset), "known_wrong_top1": sum(row["correct"] is False for row in subset), "unresolved_top1": sum(row["correct"] is None and row["score"] is not None for row in subset)}
    if policy is None:
        policy = {"review_threshold": .5, "review_margin": 0.}
    return {"queries": len(rows), "unknown_queries_not_scored": len(rows)-len(known), "answerable": len(answerable),
            "recall_at": {k: {"hits": value, "queries": len(answerable), "rate": value/len(answerable) if answerable else None} for k, value in counts.items()},
            "top1": counts["1"]/len(answerable) if answerable else None,
            "mrr": sum(1/row["gold_rank"] for row in answerable if row["gold_rank"] is not None)/len(answerable) if answerable else None,
            "no_known_match": {"queries": len(unmatched), "wrong_top1": sum(row["correct"] is False for row in unmatched),
                               "unresolved_top1": sum(row["correct"] is None and row["score"] is not None for row in unmatched), "abstentions": sum(row["score"] is None for row in unmatched)},
            "review": proposal_statistics(known, policy["review_threshold"], policy["review_margin"]),
            "high_proposals": len(high), "high_known_correct": sum(row["correct"] is True for row in high), "errors": errors}
