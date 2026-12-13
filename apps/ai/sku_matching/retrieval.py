"""B0/B1/B2/M1 retrieval with a shared, answer-independent candidate union."""
from collections import Counter
import copy
from difflib import SequenceMatcher
from functools import lru_cache
import json
import time

import numpy as np

from .io import require
from .normalization import NORMALIZATION_VERSION, literal_text, normalize_snapshot, text
from .retrieval_contract import CONFIG, METHODS, RETRIEVAL_VERSION, feature_text, rule_snapshot
from .retrieval_index import EncoderUnavailable
from .rules import compare_pair
from scipy.sparse import csr_matrix


@lru_cache(maxsize=30000)
def _gate_cached(version, left_json, right_json):
    return compare_pair(json.loads(left_json), json.loads(right_json))


def checked_gate(left, right):
    # Cache the independent 03 verdict, including all raw evidence and version.
    a, b = sorted(json.dumps(row, ensure_ascii=False, sort_keys=True) for row in (left, right))
    result = copy.deepcopy(_gate_cached(NORMALIZATION_VERSION, a, b))
    result.update(left_id=left["listing_id"], right_id=right["listing_id"])
    return result


class Retriever:
    def __init__(self, scope, lexical, encoder=None):
        started = time.perf_counter()
        self.scope, self.lexical, self.encoder = scope, lexical, encoder
        self.scope_sha256 = scope.fingerprint
        self.ids = sorted(scope.records)
        self.positions = {identity: i for i, identity in enumerate(self.ids)}
        self.texts = [feature_text(scope.records[key]["features"]) for key in self.ids]
        self.matrix = lexical.transform(self.texts) if self.texts else csr_matrix((0, len(lexical.state["vocabulary"])))
        self.snapshots = {key: rule_snapshot(scope.records[key]) for key in self.ids}
        self.normalized = {key: normalize_snapshot(value)["fields"] for key, value in self.snapshots.items()}
        self.embeddings = None
        self.model_status = "MODEL_NOT_CONFIGURED"
        if encoder is not None:
            try:
                self.embeddings = encoder.encode(self.texts)
                require(self.embeddings.shape[0] == len(self.ids) and self.embeddings.ndim == 2 and np.isfinite(self.embeddings).all(), "invalid encoder vectors")
                self.model_status = "READY"
            except EncoderUnavailable as error:
                self.model_status = str(error)
        self.setup_seconds = time.perf_counter() - started
        self.query_seconds = []

    @staticmethod
    def _top(ids, scores, limit):
        return sorted((key for key in ids if scores[key] > 0), key=lambda key: (-scores[key], key))[:limit]

    def retrieve(self, query_id, k=20):
        require(type(k) is int and 1 <= k <= 100, "K must be an integer in 1..100")
        started = time.perf_counter()
        ids = self.scope.candidates_for(query_id)
        query = self.scope.records[query_id]["features"]
        positions = [self.positions[key] for key in ids]
        lexical = self.matrix[self.positions[query_id]].dot(self.matrix[positions].T).toarray().ravel() if ids else np.array([])
        cosine = self.embeddings[positions].dot(self.embeddings[self.positions[query_id]]) if ids and self.embeddings is not None else np.zeros(len(ids))
        skus = Counter(self.scope.records[key]["features"]["sku"] for key in ids if self.scope.records[key]["features"]["sku"] and self.scope.records[key]["features"]["sku"].strip())
        gtins = {key: self.normalized[key]["gtin"]["value"] if self.normalized[key]["gtin"]["state"] == "known" else "" for key in [query_id] + ids}
        gtin_counts = Counter(gtins[key] for key in ids if gtins[key])
        scores = {method: {} for method in METHODS}
        routes = {method: {} for method in ("token", "model", "category")}
        evidence = {}
        query_tokens = set(text(query["title"] or "").split())
        for i, key in enumerate(ids):
            target = self.scope.records[key]["features"]
            sku_exact = bool(query["sku"] and query["sku"].strip()) and query["sku"] == target["sku"]  # RAW equality; whitespace-only is missing.
            gtin_exact = bool(gtins[query_id]) and gtins[query_id] == gtins[key]
            unique_sku = sku_exact and skus[query["sku"]] == 1
            unique_gtin = gtin_exact and gtin_counts[gtins[query_id]] == 1
            ratio = SequenceMatcher(None, literal_text(query["title"] or ""), literal_text(target["title"] or ""), autojunk=False).ratio() if query["title"] and target["title"] else 0.0
            target_tokens = set(text(target["title"] or "").split())
            token = len(query_tokens & target_tokens) / len(query_tokens | target_tokens) if query_tokens | target_tokens else 0.0
            model = float(bool(query["model"]) and self.normalized[query_id]["model"]["value"] == self.normalized[key]["model"]["value"])
            category = float(bool(query["category"]) and text(query["category"]) == text(target["category"] or ""))
            b2 = CONFIG["b2_lexical_weight"] * max(float(lexical[i]), 0.0) + (1 - CONFIG["b2_lexical_weight"]) * ratio
            m1 = max(float(cosine[i]), 0.0)
            scores["B0"][key] = float(sku_exact)
            scores["B1"][key] = float(unique_sku or unique_gtin)
            scores["B2"][key], scores["M1"][key] = b2, m1
            blended = CONFIG["hybrid_lexical_weight"] * b2 + (1 - CONFIG["hybrid_lexical_weight"]) * m1 if self.embeddings is not None else b2
            scores["HYBRID"][key] = max(float(unique_sku or unique_gtin), .95 * float(sku_exact), blended)
            routes["token"][key], routes["model"][key], routes["category"][key] = token, model, category
            evidence[key] = {"sku_exact_raw": sku_exact, "unique_sku": unique_sku, "gtin_format_exact": gtin_exact, "unique_gtin": unique_gtin,
                             "tfidf_cosine": float(lexical[i]), "string_similarity": ratio, "embedding_cosine": float(cosine[i]) if self.embeddings is not None else None,
                             "token": token, "model": model, "category": category}
        route_ids = {method: self._top(ids, values, CONFIG["route_k"]) for method, values in (scores | routes).items() if method != "HYBRID"}
        # No target label, family, variant truth or gold insertion enters this union.
        raw_pool = sorted({key for values in route_ids.values() for key in values})
        gates = {key: checked_gate(self.snapshots[query_id], self.snapshots[key]) for key in raw_pool}
        pool = [key for key in raw_pool if not gates[key]["hard_conflict"]]

        def ranked(method, candidate_ids):
            chosen = self._top(candidate_ids, scores[method], k)
            return [{"candidate_id": key, "rank": rank, "score": scores[method][key], "score_kind": "similarity_not_probability",
                     "decision": "REVIEW_REQUIRED" if gates[key]["requires_review"] else "SELLER_CONFIRMATION_REQUIRED"}
                    for rank, key in enumerate(chosen, 1)]

        end_to_end = {method: ranked(method, pool if method == "HYBRID" else [key for key in route_ids[method] if key in pool]) for method in METHODS}
        common = {method: ranked(method, pool) for method in METHODS}
        result = {"version": RETRIEVAL_VERSION, "query_id": query_id, "scope_sha256": self.scope_sha256,
                  "allowed_candidates": len(ids), "raw_pool_ids": raw_pool, "candidate_pool_ids": pool,
                  "route_ids": route_ids, "end_to_end": end_to_end, "common_pool": common,
                  "candidate_details": {key: {"scores": {name: scores[name][key] for name in METHODS}, "evidence": evidence[key], "gate": gates[key]} for key in raw_pool},
                  "blocked_candidates": [{"candidate_id": key, "gate": gates[key]} for key in raw_pool if gates[key]["hard_conflict"]],
                  "model_status": self.model_status, "fallback": "EXACT_LEXICAL_MANUAL_ONLY" if self.embeddings is None else None,
                  "automatic_approval": False}
        self.query_seconds.append(time.perf_counter() - started)
        return result

    def retrieve_all(self, k=20):
        return [self.retrieve(key, k) for key in self.scope.queries]
