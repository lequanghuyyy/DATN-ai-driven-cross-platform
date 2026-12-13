"""CPU estimators, native safe formats and an externally pinned model registry."""
import hashlib
import json
from pathlib import Path
import re
import time

import lightgbm as lgb
import numpy as np
from scipy.special import expit
from sklearn.linear_model import LogisticRegression

from .io import require
from .artifacts import check_output
from .pair_features import FEATURE_NAMES, FEATURE_SCHEMA, PAIR_VERSION, SCHEMA_SHA, SEED, validate_matrix
from .retrieval_contract import content_hash
from .retrieval_index import package_versions

MODEL_IDS = ("M2a", "M2b")
RUNTIME = package_versions(("numpy", "scipy", "scikit-learn", "lightgbm"))
LR_PARAMS = {"C": 1., "l1_ratio": 0., "solver": "lbfgs", "max_iter": 1000, "tol": 1e-8, "class_weight": "balanced", "random_state": SEED}
LGB_PARAMS = {"objective": "binary", "metric": "binary_logloss", "learning_rate": .05, "num_leaves": 15, "min_data_in_leaf": 30,
              "lambda_l2": 1., "seed": SEED, "num_threads": 2, "deterministic": True, "force_col_wise": True, "verbosity": -1}


def sha_file(path):
    with Path(path).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def write_json(path, value):
    Path(path).write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2, allow_nan=False) + "\n", encoding="utf-8")


class PairModel:
    def __init__(self, model_id, state, booster=None):
        require(model_id in MODEL_IDS, "unregistered model ID")
        self.model_id, self.state, self.booster = model_id, state, booster
        self.calibration = {"status": "UNFITTED", "method": "identity"}
        self.policy = {"high_enabled": False, "high_threshold": None, "high_margin": None, "review_threshold": .5, "review_margin": 0., "reasons": ["NOT_CALIBRATED"]}

    def raw_predict(self, matrix, columns=FEATURE_NAMES):
        matrix = validate_matrix(matrix, columns)
        if not len(matrix):
            return np.empty(0, dtype=np.float64)
        if self.model_id == "M2a":
            coef = np.asarray(self.state["coef"], dtype=np.float64)
            require(coef.shape == (len(FEATURE_NAMES),) and np.isfinite(coef).all() and np.isfinite(self.state["intercept"]), "invalid logistic state")
            result = expit(matrix @ coef + self.state["intercept"])
        else:
            require(self.booster is not None and self.booster.num_feature() == len(FEATURE_NAMES) and self.booster.feature_name() == FEATURE_NAMES, "LightGBM feature schema mismatch")
            result = np.asarray(self.booster.predict(matrix, num_threads=2), dtype=np.float64)
        require(result.shape == (len(matrix),) and np.isfinite(result).all() and ((result >= 0) & (result <= 1)).all(), "invalid model probability")
        return result

    def predict(self, matrix, columns=FEATURE_NAMES):
        raw = self.raw_predict(matrix, columns)
        if self.calibration["method"] == "sigmoid":
            score = np.log(np.clip(raw, 1e-6, 1-1e-6) / np.clip(1-raw, 1e-6, 1-1e-6))
            result = expit(self.calibration["a"] * score + self.calibration["b"])
            require(np.isfinite(result).all(), "invalid calibrated probability")
            return result
        require(self.calibration["method"] == "identity", "unknown calibration method")
        return raw


def fit_models(matrix, labels):
    matrix = validate_matrix(matrix)
    labels = np.asarray(labels)
    require(labels.shape == (len(matrix),) and set(np.unique(labels)) == {0, 1}, "training requires exactly two nonempty classes")
    counts = {int(label): int((labels == label).sum()) for label in (0, 1)}
    weights = {label: len(labels) / (2 * count) for label, count in counts.items()}
    started = time.perf_counter()
    logistic = LogisticRegression(**LR_PARAMS).fit(matrix, labels)
    lr_time = time.perf_counter() - started
    lr_state = {"coef": logistic.coef_[0].tolist(), "intercept": float(logistic.intercept_[0]), "params": LR_PARAMS,
                "importance": {name: {"coefficient": float(value), "absolute": abs(float(value))} for name, value in zip(FEATURE_NAMES, logistic.coef_[0])}}
    started = time.perf_counter()
    train = lgb.Dataset(matrix, label=labels, weight=np.asarray([weights[int(label)] for label in labels]), feature_name=FEATURE_NAMES)
    booster = lgb.train(LGB_PARAMS, train, num_boost_round=120)
    tree_time = time.perf_counter() - started
    tree_state = {"params": LGB_PARAMS | {"num_boost_round": 120}, "importance": {name: {"gain": float(gain), "split": int(split)} for name, gain, split in zip(FEATURE_NAMES, booster.feature_importance("gain"), booster.feature_importance("split"))}}
    models = {"M2a": PairModel("M2a", lr_state), "M2b": PairModel("M2b", tree_state, booster)}
    # A numerical check before persisting the explicit logistic representation.
    require(np.allclose(models["M2a"].raw_predict(matrix), logistic.predict_proba(matrix)[:, 1], rtol=0, atol=1e-12), "logistic export differs from estimator")
    return models, {"samples": len(labels), "counts": counts, "weights": weights, "weight_formula": "n / (2*n_class)", "fit_seconds": {"M2a": lr_time, "M2b": tree_time}}


def save_registry(out, models, metadata, frozen=False):
    out = check_output(out, True)
    out.mkdir(parents=True, exist_ok=True)
    write_json(out / "feature-schema.json", FEATURE_SCHEMA)
    model_hashes = {}
    for name, model in models.items():
        require(name in MODEL_IDS, "unregistered model ID")
        directory = out / name
        directory.mkdir()
        write_json(directory / "state.json", model.state)
        write_json(directory / "calibration.json", model.calibration)
        write_json(directory / "policy.json", model.policy)
        files = ["state.json", "calibration.json", "policy.json"]
        if name == "M2b":
            (directory / "model.txt").write_text(model.booster.model_to_string(), encoding="utf-8")
            files.append("model.txt")
        manifest = {"version": PAIR_VERSION, "model_id": name, "schema_sha256": SCHEMA_SHA, "frozen": frozen,
                    "files": {file: sha_file(directory / file) for file in files}}
        write_json(directory / "manifest.json", manifest)
        model_hashes[name] = sha_file(directory / "manifest.json")
    registry = {"version": PAIR_VERSION, "schema_sha256": SCHEMA_SHA, "schema_file_sha256": sha_file(out / "feature-schema.json"),
                "runtime": RUNTIME, "models": model_hashes, "frozen": frozen, "metadata": metadata}
    write_json(out / "registry.json", registry)
    return sha_file(out / "registry.json")


class TrustedRegistry:
    """Server/operator supplies root + trusted digest; prediction accepts only model ID."""
    def __init__(self, root, trusted_sha256, require_frozen=False):
        require(isinstance(trusted_sha256, str) and re.fullmatch(r"[0-9a-f]{64}", trusted_sha256) is not None, "external trusted registry digest required")
        self.root = Path(root).resolve()
        require(sha_file(self.root / "registry.json") == trusted_sha256, "registry hash mismatch")
        self.registry = json.loads((self.root / "registry.json").read_text(encoding="utf-8"))
        data = self.registry
        require(data["version"] == PAIR_VERSION and data["schema_sha256"] == SCHEMA_SHA and data["runtime"] == RUNTIME, "registry schema/version/runtime mismatch")
        require(sha_file(self.root / "feature-schema.json") == data["schema_file_sha256"] and json.loads((self.root / "feature-schema.json").read_text(encoding="utf-8")) == FEATURE_SCHEMA, "stored feature schema mismatch")
        require(not require_frozen or data["frozen"], "artifact must be frozen before evaluation")
        self.digest = trusted_sha256

    def load(self, model_id):
        require(model_id in MODEL_IDS and model_id in self.registry["models"], "unregistered model ID/path")
        directory = (self.root / model_id).resolve()
        require(directory.is_relative_to(self.root), "model path escaped registry")
        require(sha_file(directory / "manifest.json") == self.registry["models"][model_id], "model manifest hash mismatch")
        manifest = json.loads((directory / "manifest.json").read_text(encoding="utf-8"))
        require(manifest["model_id"] == model_id and manifest["schema_sha256"] == SCHEMA_SHA and manifest["version"] == PAIR_VERSION, "model manifest identity/schema mismatch")
        require(manifest["frozen"] == self.registry["frozen"], "model/registry freeze state mismatch")
        expected = {"state.json", "calibration.json", "policy.json"} | ({"model.txt"} if model_id == "M2b" else set())
        require(set(manifest["files"]) == expected, "unexpected model files")
        for name, digest in manifest["files"].items():
            path = (directory / name).resolve()
            require(path.is_relative_to(directory) and sha_file(path) == digest, "artifact file checksum/path mismatch")
        state = json.loads((directory / "state.json").read_text(encoding="utf-8"))
        booster = lgb.Booster(model_str=(directory / "model.txt").read_text(encoding="utf-8")) if model_id == "M2b" else None
        result = PairModel(model_id, state, booster)
        result.calibration = json.loads((directory / "calibration.json").read_text(encoding="utf-8"))
        result.policy = json.loads((directory / "policy.json").read_text(encoding="utf-8"))
        if result.calibration["method"] == "sigmoid":
            require(np.isfinite([result.calibration["a"], result.calibration["b"]]).all(), "invalid calibration state")
        require(result.policy["high_enabled"] is False or (result.policy["high_threshold"] is not None and result.policy["high_margin"] is not None), "invalid high policy")
        result.raw_predict(np.zeros((1, len(FEATURE_NAMES)), dtype=np.float64))
        return result
