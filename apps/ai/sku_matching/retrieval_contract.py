"""Offline projection of a Go-authorized candidate scope, with no truth sidecar."""
import copy
import json
from dataclasses import dataclass
import hashlib

from .dataset import feature_record
from .io import require
from .leakage import FeatureLeakageGuard
from .normalization import FIELDS

RETRIEVAL_VERSION = "1.0.0"
PROJECTION_VERSION = "1.0.0"
METHODS = ("B0", "B1", "B2", "M1", "HYBRID")
CONFIG = {"k": 20, "route_k": 20, "ngram_range": [3, 5], "b2_lexical_weight": .85,
          "hybrid_lexical_weight": .6, "batch_size": 16, "max_length": 128}


def content_hash(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"), allow_nan=False).encode()).hexdigest()


def feature_text(features):
    # Deliberately exclude SKU, size_state, IDs, image refs/paths and provenance.
    return " | ".join(str(features[key]) for key in ("title", "description", "brand", "category", "model", "color", "size", "size_system", "pack", "gtin") if features[key] is not None)


def rule_snapshot(record):
    features = record["features"]
    attributes = []
    for field in FIELDS:
        meta = record.get("attribute_sources", {}).get(field, {})
        attribute = {"name": field, "raw": "" if features[field] is None else str(features[field]),
                     "source": meta.get("source", "catalog"), "verified": meta.get("verified", False)}
        if field == "size":
            attribute.update(system=features["size_system"] or "", size_state=features["size_state"] or "")
        attributes.append(attribute)
    return {"listing_id": record["listing_id"], "channel": record["channel"], "external_sku": features["sku"] or "",
            "listing_kind": record["listing_kind"], "title": features["title"] or "", "attributes": attributes}


@dataclass
class CandidateScope:
    document: dict

    def __post_init__(self):
        self.document = copy.deepcopy(self.document)
        data = self.document
        required = {"version", "shop_id", "session_id", "session_revision", "connection_ids", "allowed_ids", "query_ids", "candidate_ids", "verified_ids", "mode", "records"}
        require(set(data) == required, "unexpected/missing scope field; truth is not retrieval input")
        require(data["version"] == RETRIEVAL_VERSION and data["mode"] in {"cross_channel", "to_core"}, "unsupported scope version/mode")
        for key in ("shop_id", "session_id", "session_revision"):
            require(isinstance(data[key], str) and bool(data[key].strip()), "scope identity must be a nonempty string")
        for key in ("connection_ids", "allowed_ids", "query_ids", "candidate_ids", "verified_ids"):
            values = data[key]
            require(isinstance(values, list) and all(isinstance(value, str) and value.strip() for value in values) and len(set(values)) == len(values), "duplicate/invalid scope IDs")
        allowed = set(data["allowed_ids"])
        require(all(set(data[key]) <= allowed for key in ("query_ids", "candidate_ids", "verified_ids")), "ID outside allowed candidate scope")
        require(isinstance(data["records"], list), "records must be a list")
        self.records = {}
        private = allowed | set(data["connection_ids"]) | {data["shop_id"], data["session_id"]}
        guard = FeatureLeakageGuard({value for value in private if len(value) >= 6}, [])
        for record in data["records"]:
            keys = {"listing_id", "shop_id", "session_id", "session_revision", "connection_id", "channel", "listing_kind", "features", "attribute_sources"}
            require(isinstance(record, dict) and set(record) == keys, "unexpected/missing scoped record field")
            identity = record["listing_id"]
            require(identity in allowed and identity not in self.records, "unknown/duplicate scoped listing")
            require(all(record[key] == data[key] for key in ("shop_id", "session_id", "session_revision")), "listing crosses shop/session/revision")
            require(record["connection_id"] in data["connection_ids"], "listing connection outside session")
            require(record["channel"] in {"core", "shopify", "woocommerce", "lazada", "tiki"}, "unknown channel")
            require(record["listing_kind"] in {"single", "combo", "bundle", "unknown"}, "unknown listing kind")
            features = feature_record(record)
            for key, value in features.items():
                require(value is None or (type(value) is int and value >= 1 if key == "pack" else isinstance(value, str)), "invalid feature scalar")
            sources = record["attribute_sources"]
            require(isinstance(sources, dict) and set(sources) <= set(FIELDS), "unknown attribute evidence field")
            for value in sources.values():
                require(isinstance(value, dict) and set(value) == {"source", "verified"} and isinstance(value["source"], str) and type(value["verified"]) is bool, "invalid attribute evidence")
            guard.check(features)
            self.records[identity] = record
        require(set(self.records) == allowed, "scope record coverage differs from allowlist")
        self.verified = set(data["verified_ids"])
        self.queries = sorted(set(data["query_ids"]) - self.verified)
        if data["mode"] == "to_core":
            require(all(self.records[key]["channel"] == "core" for key in data["candidate_ids"]), "to_core requires explicit Core targets")
            require(all(self.records[key]["channel"] != "core" for key in data["query_ids"]), "Core cannot be a to_core source")

    @property
    def fingerprint(self):
        return content_hash(self.document)

    def candidates_for(self, query_id):
        require(query_id in self.queries, "unknown/already verified query")
        channel = self.records[query_id]["channel"]
        return sorted(key for key in self.document["candidate_ids"] if key not in self.verified and key != query_id and self.records[key]["channel"] != channel)
