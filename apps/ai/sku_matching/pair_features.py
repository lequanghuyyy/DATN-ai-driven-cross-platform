"""Numeric, symmetric pair features. Routing/truth/labels never enter X."""
from difflib import SequenceMatcher

import numpy as np

from .dataset import feature_record
from .io import require
from .normalization import FIELDS, NORMALIZATION_VERSION, incompatible, literal_text, normalize_snapshot
from .retrieval_contract import content_hash, feature_text, rule_snapshot
from .retrieval_index import EncoderUnavailable

PAIR_VERSION = "1.0.0"
SEED = 20261213
BASE_FEATURES = ["tfidf_cosine", "embedding_cosine", "embedding_missing", "title_similarity", "sku_similarity", "sku_exact_raw", "sku_missing_any", "sku_missing_both", "model_similarity"]
FEATURE_NAMES = BASE_FEATURES + [field + "_" + state for field in FIELDS for state in ("match", "conflict", "missing", "ambiguous")] + ["size_system_match", "size_system_conflict", "size_system_missing", "size_unverified_any", "size_convention_any"]
FEATURE_SCHEMA = {"version": PAIR_VERSION, "dtype": "float64", "columns": FEATURE_NAMES, "null_policy": "similarities=0; missing/ambiguous flags; embedding_missing=1 if unavailable",
                  "attribute_states": "known canonical value comparisons; conflict is a SOFT feature, never a trusted operational override",
                  "bounds": {name: [-1, 1] if name == "embedding_cosine" else [0, 1] for name in FEATURE_NAMES},
                  "normalization_version": NORMALIZATION_VERSION}
SCHEMA_SHA = content_hash(FEATURE_SCHEMA)


def validate_matrix(values, columns=FEATURE_NAMES):
    require(list(columns) == FEATURE_NAMES, "pair feature schema/order mismatch")
    values = np.asarray(values)
    require(values.dtype == np.float64 and values.ndim == 2 and values.shape[1] == len(FEATURE_NAMES), "pair feature dtype/shape mismatch")
    require(np.isfinite(values).all(), "NaN/infinite pair feature")
    for i, name in enumerate(FEATURE_NAMES):
        low, high = FEATURE_SCHEMA["bounds"][name]
        require(((values[:, i] >= low - 1e-10) & (values[:, i] <= high + 1e-10)).all(), "pair feature outside schema bounds")
    return values


def similarity(left, right):
    if not left or not right:
        return 0.0
    a, b = literal_text(str(left)), literal_text(str(right))
    return (SequenceMatcher(None, a, b, autojunk=False).ratio() + SequenceMatcher(None, b, a, autojunk=False).ratio()) / 2


class PairFeatureBuilder:
    def __init__(self, bundle, lexical, encoder, splits=("train", "validation")):
        from .validation import validate_bundle
        from .dataset import logical_hash
        validate_bundle(bundle)
        require(logical_hash(bundle) == bundle["manifest"]["logical_sha256"], "pair dataset logical checksum mismatch")
        require(set(splits) <= {"train", "validation", "test"}, "unknown feature split")
        require(lexical.state["dataset_logical_sha256"] == bundle["manifest"]["logical_sha256"] and lexical.state["fit_split"] == "train", "pair feature index/dataset mismatch")
        truth = {row["listing_id"]: row for row in bundle["truth"]}
        self.records = {row["listing_id"]: {"listing_id": row["listing_id"], "channel": row["channel"], "listing_kind": "single", "features": feature_record(row), "attribute_sources": {}}
                        for row in bundle["listings"] if truth[row["listing_id"]]["split"] in splits}
        self.ids = sorted(self.records)
        self.position = {key: i for i, key in enumerate(self.ids)}
        texts = [feature_text(self.records[key]["features"]) for key in self.ids]
        self.lexical = lexical.transform(texts)
        self.normalized = {key: normalize_snapshot(rule_snapshot(self.records[key]))["fields"] for key in self.ids}
        self.embeddings = {}
        status = "MODEL_NOT_CONFIGURED"
        if encoder is not None:
            try:
                # Exact split/cohort ordering used by 04, not an answer-driven batch.
                groups = sorted({(truth[key]["split"], truth[key]["cohort"]) for key in self.ids})
                for split, cohort in groups:
                    group = [key for key in self.ids if (truth[key]["split"], truth[key]["cohort"]) == (split, cohort)]
                    vectors = encoder.encode([feature_text(self.records[key]["features"]) for key in group])
                    require(vectors.shape[0] == len(group) and np.isfinite(vectors).all(), "invalid pair embedding rows")
                    self.embeddings.update(zip(group, vectors))
                status = "READY"
            except EncoderUnavailable as error:
                self.embeddings.clear()
                status = str(error)
        self.context = {"version": PAIR_VERSION, "schema_sha256": SCHEMA_SHA, "dataset_logical_sha256": bundle["manifest"]["logical_sha256"],
                        "lexical_sha256": lexical.fingerprint, "encoder_pin_sha256": encoder.fingerprint if encoder else None, "encoder_status": status,
                        "encoder_runtime": encoder.runtime_versions if encoder else None}
        self.cache = {}

    def pair(self, left_id, right_id):
        require(left_id in self.records and right_id in self.records and left_id != right_id, "pair feature endpoint outside loaded population")
        key = tuple(sorted((left_id, right_id)))
        if key in self.cache:
            return self.cache[key].copy()
        left, right = (self.records[k]["features"] for k in key)
        a, b = (self.normalized[k] for k in key)
        positions = [self.position[k] for k in key]
        cosine = float(self.lexical[positions[0]].multiply(self.lexical[positions[1]]).sum())
        embedded = all(k in self.embeddings for k in key)
        embed = float(np.dot(self.embeddings[key[0]], self.embeddings[key[1]])) if embedded else 0.
        sku_a, sku_b = (value if value and value.strip() else None for value in (left["sku"], right["sku"]))
        values = [float(np.clip(cosine, 0, 1)), float(np.clip(embed, -1, 1)), float(not embedded), similarity(left["title"], right["title"]),
                  similarity(sku_a, sku_b), float(bool(sku_a) and sku_a == sku_b), float(not sku_a or not sku_b), float(not sku_a and not sku_b), similarity(left["model"], right["model"])]
        for field in FIELDS:
            x, y = a[field], b[field]
            if x["state"] == "missing" or y["state"] == "missing":
                state = "missing"
            elif x["state"] == y["state"] == "known" and x["value"] == y["value"]:
                state = "match"
            elif x["state"] == y["state"] == "known" and incompatible(field, x["value"], y["value"]):
                state = "conflict"
            else:
                state = "ambiguous"
            values.extend(float(state == name) for name in ("match", "conflict", "missing", "ambiguous"))
        systems = [result["size"]["value"].partition(":")[0] if result["size"]["state"] == "known" else "" for result in (a, b)]
        values.extend([float(bool(systems[0]) and systems[0] == systems[1]), float(all(systems) and systems[0] != systems[1]), float(not all(systems)),
                       float(not a["size"]["trusted"] or not b["size"]["trusted"]), float(any(result["size"]["value"] == "convention:free" for result in (a, b)))])
        result = np.asarray(values, dtype=np.float64)
        validate_matrix(result[None, :])
        self.cache[key] = result
        return result.copy()

    def matrix(self, pairs):
        if not pairs:
            return np.empty((0, len(FEATURE_NAMES)), dtype=np.float64)
        return validate_matrix(np.vstack([self.pair(left, right) for left, right in pairs]))


def selected_pairs(bundle, split, family_ids=None):
    truth = {row["listing_id"]: row for row in bundle["truth"]}
    return [row for row in sorted(bundle["pairs"], key=lambda r: r["pair_id"]) if row["split"] == split and row["fit_eligible"] and row["label"] in {"same", "different"}
            and (family_ids is None or all(truth[row[key]]["family_id"] in family_ids for key in ("left_id", "right_id")))]


def pair_xy(builder, pairs):
    return builder.matrix([(row["left_id"], row["right_id"]) for row in pairs]), np.asarray([int(row["label"] == "same") for row in pairs], dtype=np.int64)
