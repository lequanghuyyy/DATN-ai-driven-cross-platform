"""Research-only ablations, complete-link clustering and component bootstrap CIs."""
from collections import Counter
from itertools import combinations
import time

import numpy as np

from .io import require
from .pair_calibration import decision
from .pair_features import FEATURE_NAMES as BASE_NAMES
from .pair_queries import query_metrics
from .retrieval import checked_gate
from .retrieval_contract import METHODS, rule_snapshot


def weighted_f1(y, probabilities, weights=None):
    positive, predicted = np.asarray(y) == 1, np.asarray(probabilities) >= .5
    w = np.ones(len(y)) if weights is None else weights
    tp, fp, fn = (float(w[mask].sum()) for mask in (positive & predicted, ~positive & predicted, positive & ~predicted))
    return 2*tp/(2*tp+fp+fn) if 2*tp+fp+fn else None


def pair_bootstrap(pairs, truth, labels, scores, repetitions=1000):
    """Dyadic family bootstrap: preserve dependence through BOTH pair endpoints.

    Dataset validation joins duplicate-image families into a single split; actual
    image audit rejects cross-split copies. Within-split image-connected families
    must be collapsed by the caller's component mapping (built from actual hashes).
    """
    families = sorted({truth[p[key]]["component"] for p in pairs for key in ("left_id", "right_id")})
    positions = {key: i for i, key in enumerate(families)}
    left = np.array([positions[truth[p["left_id"]]["component"]] for p in pairs])
    right = np.array([positions[truth[p["right_id"]]["component"]] for p in pairs])
    rng = np.random.default_rng(20261213)
    samples = {name: [] for name in scores}
    for _ in range(repetitions):
        counts = np.bincount(rng.integers(0, len(families), len(families)), minlength=len(families))
        weights = np.where(left == right, counts[left], counts[left]*counts[right])
        for name, probabilities in scores.items():
            value = weighted_f1(labels, probabilities, weights)
            samples[name].append(value if value is not None else np.nan)
    def interval(values):
        finite = np.asarray(values)[np.isfinite(values)]
        return np.quantile(finite, [.025, .975]).tolist() if len(finite) else [None, None]
    deltas = {m3: {"reference": m2, "delta_f1": weighted_f1(labels, scores[m3])-weighted_f1(labels, scores[m2]),
                       "paired_component_bootstrap_95": interval(np.array(samples[m3])-np.array(samples[m2]))}
              for m3, m2 in (("M3a", "M2a"), ("M3b", "M2b"))}
    return {"method": "dyadic family/image component bootstrap; same endpoint count, cross endpoint count product", "components": len(families),
            "repetitions": repetitions, "seed": 20261213, "f1_95": {name: interval(values) for name, values in samples.items()}, "deltas": deltas}


def components(bundle, audit):
    truth = {row["listing_id"]: dict(row) for row in bundle["truth"]}
    parent = {row["family_id"]: row["family_id"] for row in truth.values()}
    def root(key):
        while parent[key] != key:
            parent[key] = parent[parent[key]]
            key = parent[key]
        return key
    seen = {}
    for row in bundle["listings"]:
        family = truth[row["listing_id"]]["family_id"]
        for ref in row["image_refs"]:
            for kind in ("byte_sha256", "pixel_sha256"):
                value = audit.get(ref, {}).get(kind)
                if not value:
                    continue
                key = (kind, value)
                if key in seen:
                    parent[root(family)] = root(seen[key])
                seen[key] = family
    for row in truth.values():
        row["component"] = root(row["family_id"])
    return truth


def query_ci(rows, policy, repetitions=1000):
    known = [row for row in rows if row["known_query"]]
    groups = sorted({row["component"] for row in known})
    if not groups:
        return {"precision_95": [None, None], "coverage_95": [None, None], "components": 0}
    lookup = {key: i for i, key in enumerate(groups)}
    pos = np.array([lookup[row["component"]] for row in known])
    selected = np.array([row["score"] is not None and row["score"] >= policy["review_threshold"] and row["margin"] >= policy["review_margin"] for row in known])
    resolved = np.array([row["correct"] is not None for row in known])
    correct = np.array([row["correct"] is True for row in known])
    precision, coverage = [], []
    rng = np.random.default_rng(20261213)
    for _ in range(repetitions):
        counts = np.bincount(rng.integers(0, len(groups), len(groups)), minlength=len(groups))[pos]
        n = counts[selected & resolved].sum()
        if n:
            precision.append(float(counts[selected & correct].sum()/n))
        coverage.append(float(counts[selected].sum()/counts.sum()))
    return {"precision_95": np.quantile(precision, [.025, .975]).tolist() if precision else [None, None],
            "coverage_95": np.quantile(coverage, [.025, .975]).tolist(), "components": len(groups), "repetitions": repetitions}


def cluster_metrics(scope, edges, truth, threshold, guarded=True):
    """No transitive shortcut: every pair of a proposed merge must be supported."""
    members = {key: {key} for key in scope.records}
    owner = {key: key for key in scope.records}
    scores = {}
    for a, b, value in edges:
        key = tuple(sorted((a, b)))
        scores[key] = min(value, scores.get(key, value))
    def permitted(a, b):
        if scope.records[a]["channel"] == scope.records[b]["channel"]:
            return False
        if guarded and checked_gate(rule_snapshot(scope.records[a]), rule_snapshot(scope.records[b]))["hard_conflict"]:
            return False
        return scores.get(tuple(sorted((a, b))), -1) >= threshold
    for (a, b), value in sorted(scores.items(), key=lambda item: (-item[1], item[0])):
        x, y = owner[a], owner[b]
        if x == y or value < threshold or not all(permitted(i, j) for i in members[x] for j in members[y]):
            continue
        merged = members.pop(y)
        members[x].update(merged)
        for key in merged:
            owner[key] = x
    known = {key for key in scope.records if truth[key]["variant_id"] is not None}
    predicted = {tuple(sorted((a, b))) for group in members.values() for a, b in combinations(sorted(group & known), 2)}
    actual_groups = {}
    for key in known:
        actual_groups.setdefault(truth[key]["variant_id"], []).append(key)
    actual = {tuple(sorted(pair)) for group in actual_groups.values() for pair in combinations(group, 2)}
    tp, fp, fn = len(predicted & actual), len(predicted-actual), len(actual-predicted)
    purity_n = sum(max(Counter(truth[k]["variant_id"] for k in group & known).values(), default=0) for group in members.values())
    return {"clusters": len(members), "known_listings": len(known), "unknown_excluded": len(scope.records)-len(known), "purity": purity_n/len(known) if known else None,
            "purity_numerator": purity_n, "purity_denominator": len(known), "pair_tp": tp, "pair_fp": fp, "pair_fn": fn,
            "pair_precision": tp/(tp+fp) if tp+fp else None, "pair_recall": tp/(tp+fn) if tp+fn else None,
            "listings_in_non_singletons": sum(len(group) for group in members.values() if len(group) > 1), "threshold": threshold,
            "algorithm": "complete-link on available fixed-pool edges; one listing/channel; every pair checked", "automatic_approval": False}


def evaluate_scope(scope, baseline, builder, images, models, truth, mode, cohort, ablation=False, force_missing=False):
    require({row["query_id"] for row in baseline} == set(scope.queries) and len(baseline) == len(scope.queries), "M3 baseline query mismatch")
    pairs, evidence, ranges = [], [], {}
    for row in baseline:
        query = row["query_id"]
        require(row["scope_sha256"] == scope.fingerprint, "M3 baseline scope mismatch")
        ids = row["raw_pool_ids"] if ablation else row["candidate_pool_ids"]
        require(len(ids) == len(set(ids)) and set(ids) <= set(scope.candidates_for(query)), "M3 pool outside authorized scope")
        start = len(pairs)
        for target in ids:
            gate = checked_gate(rule_snapshot(scope.records[query]), rule_snapshot(scope.records[target]))
            require(ablation or not gate["hard_conflict"], "M3 guarded pool contains conflict")
            pairs.append((query, target))
            evidence.append(row["candidate_details"][target])
        ranges[query] = (start, len(pairs))
    started = time.perf_counter()
    base = builder.matrix(pairs)
    for i, item in enumerate(evidence):
        value = item["evidence"]
        base[i, BASE_NAMES.index("tfidf_cosine")] = np.clip(value["tfidf_cosine"], 0, 1)
        base[i, BASE_NAMES.index("embedding_cosine")] = np.clip(value["embedding_cosine"], -1, 1) if value["embedding_cosine"] is not None else 0.
        base[i, BASE_NAMES.index("embedding_missing")] = value["embedding_cosine"] is None
    matrix = images.append(base, pairs, force_missing)
    feature_seconds = time.perf_counter()-started
    scores = {name: np.array([item["scores"][name] for item in evidence]) for name in METHODS}
    times = {}
    for name, model in models.items():
        started = time.perf_counter()
        scores[name] = model.predict(matrix if name.startswith("M3") else base)
        times[name] = time.perf_counter()-started
    results, predictions = {}, []
    for name, probabilities in scores.items():
        policy = models[name].policy["protocols"][mode] if name in models else {"high_enabled": False, "review_threshold": .5, "review_margin": 0.}
        require(policy["high_enabled"] is False, "image evaluation high must remain disabled")
        rows, edges, query_seconds = [], [], []
        for query in scope.queries:
            started = time.perf_counter()
            begin, end = ranges[query]
            scored = {pairs[i][1]: float(probabilities[i]) for i in range(begin, end) if name in models or probabilities[i] > 0}
            ids = sorted(scored, key=lambda key: (-scored[key], key))[:20]
            qt = truth[query]
            answers = {key for key in scope.candidates_for(query) if qt["variant_id"] is not None and truth[key]["variant_id"] == qt["variant_id"]}
            top = ids[0] if ids else None
            margin = scored[top] - scored[ids[1]] if len(ids) > 1 else scored[top] if top else 0.
            gate = checked_gate(rule_snapshot(scope.records[query]), rule_snapshot(scope.records[top])) if top else None
            correct = truth[top]["variant_id"] == qt["variant_id"] if top and qt["variant_id"] is not None and truth[top]["variant_id"] is not None else None
            # NO_GUARD is report-only; it is never passed to an operational decision.
            verdict = "NO_GUARD_RESEARCH_ONLY" if ablation else decision(scored[top], margin, gate, policy) if top else "ABSTAIN"
            row = {"query_id": query, "family_id": qt["family_id"], "component": qt["component"], "known_query": qt["variant_id"] is not None, "answerable": bool(answers),
                   "correct": correct, "score": scored[top] if top else None, "margin": margin, "gold_rank": next((i for i, key in enumerate(ids, 1) if key in answers), None),
                   "decision": verdict, "gate": gate, "sku_missing": not bool(scope.records[query]["features"]["sku"]), "size_missing": not bool(scope.records[query]["features"]["size"])}
            rows.append(row)
            edges.extend((query, target, value) for target, value in scored.items())
            predictions.append({"model_id": name, "query_id": query, "mode": mode, "cohort": cohort, "ablation": ablation, "missing_images": force_missing,
                                "ranking": [{"candidate_id": key, "score": scored[key]} for key in ids], "decision": verdict, "write_eligible": False})
            query_seconds.append(time.perf_counter()-started)
        stats = query_metrics(rows, policy)
        stats["component_bootstrap"] = query_ci(rows, policy)
        stats["variant_errors"] = {"known_wrong_top1": sum(row["correct"] is False for row in rows),
            "size": sum(row["correct"] is False and row["gate"] is not None and any("SIZE" in reason for reason in row["gate"].get("reason_codes", [])) for row in rows),
            "blocked_pool_edges": sum(len(row["blocked_candidates"]) for row in baseline), "guard_ablation": ablation}
        stats["cluster"] = cluster_metrics(scope, edges, truth, policy["review_threshold"], not ablation) if mode == "cross_channel" and name in models else {"status": "NOT_APPLICABLE_CORE_PROXY_OR_SIMILARITY_BASELINE"}
        # Includes amortized feature/model batches + measured rank/gate per query; image/text setup separately reported.
        per_query = feature_seconds/max(1, len(rows)) + times.get(name, 0)/max(1, len(rows))
        durations = np.array(query_seconds)+per_query
        stats["performance"] = {"scope_query_count": len(rows), "p95_ms": float(np.quantile(durations, .95)*1000) if len(rows) else None,
                                "queries_per_second": len(rows)/float(durations.sum()) if durations.sum() else None, "definition": "warm batch feature/model amortization plus per-query rank/gate; excludes encoder/index setup"}
        results[name] = stats
    return results, predictions
