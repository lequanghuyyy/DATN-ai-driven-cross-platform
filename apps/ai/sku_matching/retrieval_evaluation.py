"""Truth is read only AFTER retrieval; never passed to a scorer or pool generator."""
import threading
import time

import numpy as np
import psutil

from .dataset import feature_record
from .io import require
from .retrieval_contract import CandidateScope, METHODS, RETRIEVAL_VERSION


class PeakMemory:
    def __enter__(self):
        self.process = psutil.Process()
        self.initial = self.peak = self.process.memory_info().rss
        self.stop = threading.Event()
        def sample():
            while not self.stop.wait(.01):
                self.peak = max(self.peak, self.process.memory_info().rss)
        self.thread = threading.Thread(target=sample, daemon=True)
        self.thread.start()
        return self

    def __exit__(self, *args):
        self.stop.set()
        self.thread.join(2)
        self.peak = max(self.peak, self.process.memory_info().rss)

    @property
    def report(self):
        return {"peak_rss_mib": self.peak / 1048576, "rss_increase_mib": (self.peak - self.initial) / 1048576, "sampling_ms": 10,
                "coverage": "loading, encoding, retrieval, evaluation and canonical prediction hash; excludes final file IO"}


def dataset_scope(bundle, split, cohort, mode):
    require(split in {"train", "validation", "test"} and mode in {"cross_channel", "to_core_proxy"}, "unsupported dataset evaluation protocol")
    records = {row["listing_id"]: row for row in bundle["listings"]}
    # Cohorts are predeclared granularity pools from task 02, NOT query identities.
    population = sorted(row["listing_id"] for row in bundle["truth"] if row["split"] == split and row["cohort"] == cohort)
    queries, candidates, scoped = [], [], []
    for key in population:
        listing = records[key]
        core_proxy = mode == "to_core_proxy" and listing["channel"] == "shopify"
        if mode == "cross_channel" or not core_proxy:
            queries.append(key)
        if mode == "cross_channel" or core_proxy:
            candidates.append(key)
        scoped.append({"listing_id": key, "shop_id": "research-shop", "session_id": "research-session", "session_revision": "1",
                       "connection_id": "research-" + ("core" if core_proxy else listing["channel"]),
                       "channel": "core" if core_proxy else listing["channel"], "listing_kind": "single",
                       "features": feature_record(listing), "attribute_sources": {}})
    return CandidateScope({"version": RETRIEVAL_VERSION, "shop_id": "research-shop", "session_id": "research-session", "session_revision": "1",
                           "mode": "cross_channel" if mode == "cross_channel" else "to_core", "connection_ids": sorted({row["connection_id"] for row in scoped}),
                           "allowed_ids": population, "query_ids": queries, "candidate_ids": candidates, "verified_ids": [], "records": scoped})


def metric_summary(scope, predictions, truth):
    require({row["query_id"] for row in predictions} == set(scope.queries) and len(predictions) == len(scope.queries), "prediction query coverage mismatch")
    targets = {key: truth[key]["variant_id"] for key in scope.records}
    answers = {query: {key for key in scope.candidates_for(query) if targets[query] is not None and targets[key] == targets[query]} for query in scope.queries}
    known = [query for query in scope.queries if targets[query] is not None]
    answerable = [query for query in known if answers[query]]
    no_known_match = [query for query in known if not answers[query]]
    fingerprint = scope.fingerprint
    require(all(row["scope_sha256"] == fingerprint for row in predictions), "prediction scope mismatch")
    for row in predictions:
        allowed = set(scope.candidates_for(row["query_id"]))
        pool = set(row["candidate_pool_ids"])
        require(pool <= allowed, "prediction union outside allowed pool")
        for stage in ("end_to_end", "common_pool"):
            for method in METHODS:
                ids = [item["candidate_id"] for item in row[stage][method]]
                require(len(ids) == len(set(ids)) and set(ids) <= pool, "prediction rank outside union or duplicate candidate")
    lookup = {row["query_id"]: row for row in predictions}
    pool_hits = [query for query in answerable if answers[query] & set(lookup[query]["candidate_pool_ids"])]

    def measure(stage, method, population):
        hits = {k: 0 for k in (1, 5, 20)}
        set_hits = {k: 0.0 for k in (1, 5, 20)}
        reciprocal, top_unknown, returned_review = 0.0, 0, 0
        for query in population:
            ranked = lookup[query][stage][method]
            ids = [row["candidate_id"] for row in ranked]
            require(len(ids) == len(set(ids)) and set(ids) <= set(scope.candidates_for(query)), "prediction outside allowed pool or duplicate candidate")
            rank = next((i for i, key in enumerate(ids, 1) if key in answers[query]), None)
            reciprocal += 1 / rank if rank else 0
            top_unknown += bool(ids and targets[ids[0]] is None)
            returned_review += bool(ranked and ranked[0]["decision"] == "REVIEW_REQUIRED")
            for k in hits:
                found = answers[query] & set(ids[:k])
                hits[k] += bool(found)
                set_hits[k] += len(found) / len(answers[query])
        n = len(population)
        return {"answerable_queries": n, "recall_at": {str(k): {"hits": hits[k], "queries": n, "rate": hits[k] / n if n else None} for k in hits},
                "set_recall_at": {str(k): set_hits[k] / n if n else None for k in set_hits},
                "mrr": reciprocal / n if n else None, "top1": hits[1] / n if n else None,
                "unknown_identity_top1": top_unknown, "review_required_top1": returned_review}

    stages = {}
    for stage in ("end_to_end", "common_pool"):
        methods = {}
        for method in METHODS:
            result = measure(stage, method, answerable)
            false, unresolved, abstentions = 0, 0, 0
            for query in no_known_match:
                ranked = lookup[query][stage][method]
                if not ranked:
                    abstentions += 1
                elif targets[ranked[0]["candidate_id"]] is None:
                    unresolved += 1
                else:
                    false += 1
            count = len(no_known_match)
            result["no_known_match"] = {"queries": count, "certified_wrong_top1": false, "unresolved_top1": unresolved, "abstentions": abstentions,
                                       "false_suggestion_rate": false / count if count else None, "unresolved_suggestion_rate": unresolved / count if count else None}
            if stage == "common_pool":
                result["conditional_on_gold_in_union"] = measure(stage, method, pool_hits)
            if method == "M1" and any(row["model_status"] != "READY" for row in predictions):
                result["status"] = "NOT_RUN_MODEL_UNAVAILABLE"
                result["recall_at"] = result["set_recall_at"] = result["mrr"] = result["top1"] = None
                result["no_known_match"] = None
                if stage == "common_pool":
                    result["conditional_on_gold_in_union"] = None
            else:
                result["status"] = "MEASURED"
            methods[method] = result
        stages[stage] = methods
    return {"queries": len(scope.queries), "excluded_verified_queries": len(scope.document["query_ids"]) - len(scope.queries),
            "known_identity_queries": len(known), "unknown_identity_queries_not_scored": len(scope.queries) - len(known),
            "answerable_queries": len(answerable), "no_known_match_queries": len(no_known_match),
            "union_gold_coverage": {"hits": len(pool_hits), "queries": len(answerable), "rate": len(pool_hits) / len(answerable) if answerable else None},
            "blocked_candidates": sum(len(row["blocked_candidates"]) for row in predictions),
            "recall_definition": "query hit recall: at least one known same-variant target; set recall also reported",
            "no_match_definition": "no KNOWN same-variant target in allowed pool; unknown candidates are unresolved, never certified negatives",
            "stages": stages}


def runtime_profile(engine):
    values = engine.query_seconds
    return {"setup_seconds": engine.setup_seconds, "query_count": len(values), "query_p50_ms": float(np.percentile(values, 50) * 1000) if values else None,
            "query_p95_ms": float(np.percentile(values, 95) * 1000) if values else None, "query_total_seconds": sum(values),
            "timing_definition": "per-query scoring + union + independent gate, excludes scope setup/embedding; setup reported separately"}
