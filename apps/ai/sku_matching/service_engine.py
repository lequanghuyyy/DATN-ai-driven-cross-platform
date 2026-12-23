"""Read-only M2b serving in a bounded worker; no dataset/truth/network access."""
import numpy as np

from .normalization import normalize_snapshot
from .pair_features import PairFeatureBuilder
from .pair_models import TrustedRegistry
from .retrieval import checked_gate
from .retrieval_contract import feature_text, rule_snapshot
from .retrieval_index import EncoderUnavailable, LexicalIndex, OnnxEncoder
from .service_contracts import FROZEN_M2_SHA, MatchRequest, VERSION, canonical_digest, validate_response

MODEL_VERSION = "M2b/1.0.0"


class OnlineFeatures(PairFeatureBuilder):
    """Reuse the exact 38-column pair() implementation, without truth sidecars."""
    def __init__(self, records, lexical, encoder):
        self.records = records
        self.ids = sorted(records)
        self.position = {key: i for i, key in enumerate(self.ids)}
        texts = [feature_text(records[key]["features"]) for key in self.ids]
        self.lexical = lexical.transform(texts)
        self.normalized = {key: normalize_snapshot(rule_snapshot(records[key]))["fields"] for key in self.ids}
        vectors = encoder.encode(texts)
        if vectors.shape != (len(self.ids), 384) or not np.isfinite(vectors).all():
            raise ValueError("invalid online embeddings")
        self.embeddings, self.cache = dict(zip(self.ids, vectors)), {}


def records_from_request(request):
    return {row.snapshot_id: {"listing_id": row.snapshot_id, "channel": row.channel, "listing_kind": row.listing_kind,
            "features": row.features.model_dump(), "attribute_sources": {key: value.model_dump() for key, value in row.attribute_sources.items()}}
            for row in request.snapshots}


class Engine:
    def __init__(self, config):
        self.model = self.lexical = self.encoder = None
        self.load_count, self.requests = 1, 0
        self.status, self.reason = "degraded", "ARTIFACT_UNAVAILABLE"
        try:
            registry = TrustedRegistry(config["model_root"], FROZEN_M2_SHA, require_frozen=True)
            model = registry.load("M2b")
            if model.policy["high_enabled"] is not False or any(p["high_enabled"] is not False for p in model.policy["protocols"].values()):
                raise ValueError("high must remain disabled")
            context = registry.registry["metadata"]["feature_context"]
            lexical = LexicalIndex.load(config["index_root"], context["dataset_logical_sha256"])
            if lexical.fingerprint != context["lexical_sha256"]:
                raise ValueError("lexical context mismatch")
            encoder = OnnxEncoder(config["text_model_root"], None)  # no serving cache writes
            if encoder.status != "READY" or encoder.fingerprint != context["encoder_pin_sha256"] or encoder.runtime_versions != context["encoder_runtime"]:
                raise ValueError("text encoder context mismatch")
            self.model, self.lexical, self.encoder = model, lexical, encoder
            self.status, self.reason = "ready", None
        except Exception:
            # Never disclose file paths, model source data or exception messages.
            self.status, self.reason = "degraded", "ARTIFACT_UNAVAILABLE_OR_INVALID"

    def health(self):
        return {"status": self.status, "ml_ready": self.model is not None, "reason_code": self.reason,
                "model_version": MODEL_VERSION if self.model else None, "model_registry_sha256": FROZEN_M2_SHA if self.model else None,
                "high_enabled": False, "model_load_count": self.load_count, "completed_requests": self.requests}

    def match(self, data):
        request = MatchRequest.model_validate(data)
        records = records_from_request(request)
        snapshots = {row.snapshot_id: row for row in request.snapshots}
        gates, pairs = {}, []
        for scope in request.candidate_scopes:
            source = scope.source_snapshot_id
            for target in sorted(scope.candidate_ids):
                gate = checked_gate(rule_snapshot(records[source]), rule_snapshot(records[target]))
                gates[(source, target)] = gate
                if not gate["hard_conflict"]:
                    pairs.append((source, target))
        scores, degraded = {}, self.reason
        if self.model is not None and pairs:
            try:
                used = {key for pair in pairs for key in pair}
                builder = OnlineFeatures({key: records[key] for key in used}, self.lexical, self.encoder)
                matrix = builder.matrix(pairs)
                probabilities = self.model.predict(matrix)
                if probabilities.shape != (len(pairs),) or not np.isfinite(probabilities).all() or not ((probabilities >= 0) & (probabilities <= 1)).all():
                    raise ValueError("invalid inference output")
                scores = {pair: float(value) for pair, value in zip(pairs, probabilities)}
            except Exception:
                degraded = "INFERENCE_FAILED"
                self.status, self.reason = "degraded", degraded
                self.model = self.lexical = self.encoder = None
        if degraded:
            for source, target in pairs:
                sku = records[source]["features"]["sku"]
                if sku and sku.strip() and sku == records[target]["features"]["sku"]:
                    scores[(source, target)] = 1.
        results = []
        for scope in request.candidate_scopes:
            source = scope.source_snapshot_id
            blocked = [{"candidate_id": target, "candidate_snapshot_digest": snapshots[target].snapshot_digest,
                        "reason_codes": gates[(source, target)]["reason_codes"]} for target in sorted(scope.candidate_ids) if gates[(source, target)]["hard_conflict"]]
            ranking = sorted((target for target in scope.candidate_ids if (source, target) in scores), key=lambda key: (-scores[(source, key)], key))[:request.top_k]
            candidates = []
            image_error = snapshots[source].image.state != "processed"
            for rank, target in enumerate(ranking, 1):
                reasons = set(gates[(source, target)]["reason_codes"]) | {"SELLER_CONFIRMATION_REQUIRED"}
                reasons.add("EXACT_SKU_MANUAL_FALLBACK" if degraded else "CALIBRATED_SAMPLED_PAIRS_ONLY")
                if image_error or snapshots[target].image.state != "processed":
                    reasons.add("IMAGE_UNAVAILABLE_TEXT_ONLY")
                else:
                    reasons.add("IMAGE_NOT_USED_BY_M2")
                if degraded:
                    reasons.add(degraded)
                candidates.append({"candidate_id": target, "candidate_snapshot_digest": snapshots[target].snapshot_digest, "rank": rank,
                    "method": "EXACT_SKU_RULES" if degraded else "M2b", "score": scores[(source, target)],
                    "score_kind": "similarity_not_probability" if degraded else "calibrated_sampled_pair_probability",
                    "reason_codes": sorted(reasons), "model_version": None if degraded else MODEL_VERSION, "requires_review": True})
            eligible = len(scope.candidate_ids)-len(blocked)
            outcome = "CANDIDATES" if ranking else "AI_UNAVAILABLE" if degraded and eligible else "NO_CANDIDATES"
            reasons = ([degraded, "MANUAL_REQUIRED"] if degraded else []) + (["NO_ALLOWED_CANDIDATES"] if not scope.candidate_ids else ["ALL_CANDIDATES_BLOCKED"] if not eligible else [])
            review = "MANUAL_REQUIRED"
            if ranking and not degraded:
                protocol = self.model.policy["protocols"]["to_core_proxy" if request.mode == "to_core" else "cross_channel"]
                if scores[(source, ranking[0])] >= protocol["review_threshold"]:
                    review = "REVIEW_REQUIRED"
            results.append({"source_snapshot_id": source, "source_snapshot_digest": snapshots[source].snapshot_digest,
                "candidate_scope_digest": canonical_digest(sorted(scope.candidate_ids)), "outcome": outcome, "review_state": review,
                "requires_review": True, "candidates": candidates, "blocked_candidates": blocked, "reason_codes": reasons})
        response = {"schema_version": VERSION, "request_id": request.request_id, "input_digest": canonical_digest(request.model_dump()),
            "status": "degraded" if degraded else "ok", "model_version": None if degraded else MODEL_VERSION,
            "model_registry_sha256": None if degraded else FROZEN_M2_SHA, "high_enabled": False, "automatic_approval": False, "results": results}
        result = validate_response(response, request).model_dump()
        self.requests += 1
        return result
