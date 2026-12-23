"""M3 native artifacts, tied to an externally trusted, frozen M2 fallback."""
import copy
import json
from pathlib import Path
import time

import lightgbm as lgb
import numpy as np
from scipy.special import expit
from sklearn.linear_model import LogisticRegression

from .artifacts import check_output
from .image_features import BASE_NAMES, FEATURE_NAMES, RUNTIME, SCHEMA, SCHEMA_SHA, VERSION, validate_matrix
from .io import require
from .pair_models import LGB_PARAMS, LR_PARAMS, PairModel, sha_file, write_json

IDS = ("M3a", "M3b")


class ImageModel:
    def __init__(self, model_id, state, fallback, booster=None):
        require(model_id in IDS and fallback.model_id == model_id.replace("M3", "M2"), "M3/fallback identity mismatch")
        self.model_id, self.state, self.fallback, self.booster = model_id, state, fallback, booster
        self.calibration = {"method": "identity", "status": "UNFITTED"}
        self.policy = copy.deepcopy(fallback.policy)
        require(self.policy["high_enabled"] is False, "image experiment requires high disabled")

    def raw_predict(self, matrix, columns=FEATURE_NAMES):
        matrix = validate_matrix(matrix, columns)
        if not len(matrix):
            return np.empty(0, dtype=np.float64)
        if self.model_id == "M3a":
            coef = np.asarray(self.state["coef"], dtype=np.float64)
            require(coef.shape == (len(FEATURE_NAMES),) and np.isfinite(coef).all() and np.isfinite(self.state["intercept"]), "invalid M3 logistic state")
            result = expit(matrix @ coef + self.state["intercept"])
        else:
            require(self.booster.num_feature() == len(FEATURE_NAMES) and self.booster.feature_name() == FEATURE_NAMES, "M3 booster schema mismatch")
            result = self.booster.predict(matrix, num_threads=2)
        require(np.isfinite(result).all() and ((result >= 0) & (result <= 1)).all(), "invalid M3 probability")
        return result

    def predict(self, matrix, columns=FEATURE_NAMES):
        matrix = validate_matrix(matrix, columns)
        result = PairModel.predict(self, matrix, columns)
        missing = matrix[:, FEATURE_NAMES.index("image_available")] == 0
        if missing.any():
            result[missing] = self.fallback.predict(matrix[missing, :len(BASE_NAMES)])
        return result


def fit_models(matrix, labels, fallbacks):
    matrix = validate_matrix(matrix)
    labels = np.asarray(labels)
    require(labels.shape == (len(matrix),) and set(np.unique(labels)) == {0, 1}, "M3 training requires both classes")
    weights = {label: len(labels)/(2*int((labels == label).sum())) for label in (0, 1)}
    started = time.perf_counter()
    lr = LogisticRegression(**LR_PARAMS).fit(matrix, labels)
    lr_seconds = time.perf_counter()-started
    state = {"coef": lr.coef_[0].tolist(), "intercept": float(lr.intercept_[0]), "params": LR_PARAMS,
             "importance": dict(zip(FEATURE_NAMES, lr.coef_[0].tolist()))}
    started = time.perf_counter()
    booster = lgb.train(LGB_PARAMS, lgb.Dataset(matrix, label=labels, weight=[weights[int(y)] for y in labels], feature_name=FEATURE_NAMES), num_boost_round=120)
    models = {"M3a": ImageModel("M3a", state, fallbacks["M2a"]), "M3b": ImageModel("M3b", {"params": LGB_PARAMS | {"num_boost_round": 120},
              "importance": dict(zip(FEATURE_NAMES, booster.feature_importance("gain").tolist()))}, fallbacks["M2b"], booster)}
    require(np.allclose(models["M3a"].raw_predict(matrix), lr.predict_proba(matrix)[:, 1], atol=1e-12, rtol=0), "M3 logistic export mismatch")
    return models, {"samples": len(labels), "weights": weights, "fit_seconds": {"M3a": lr_seconds, "M3b": time.perf_counter()-started}}


def save_models(out, models, metadata, fallback_sha):
    out = check_output(out, True)
    out.mkdir(parents=True, exist_ok=True)
    write_json(out/"feature-schema.json", SCHEMA)
    files = {}
    for name in IDS:
        model = models[name]
        write_json(out/(name+".json"), {"state": model.state, "calibration": model.calibration, "policy": model.policy})
        files[name+".json"] = sha_file(out/(name+".json"))
        if name == "M3b":
            (out/(name+".txt")).write_text(model.booster.model_to_string(), encoding="utf-8")
            files[name+".txt"] = sha_file(out/(name+".txt"))
    write_json(out/"registry.json", {"version": VERSION, "schema_sha256": SCHEMA_SHA, "schema_file_sha256": sha_file(out/"feature-schema.json"),
               "runtime": RUNTIME, "files": files, "fallback_registry_sha256": fallback_sha, "metadata": metadata, "frozen": True, "high_enabled": False})
    return sha_file(out/"registry.json")


class ImageRegistry:
    def __init__(self, root, trusted_sha, fallback_registry):
        self.root, self.digest = Path(root).resolve(), trusted_sha
        require(isinstance(trusted_sha, str) and len(trusted_sha) == 64 and sha_file(self.root/"registry.json") == trusted_sha, "M3 registry checksum mismatch")
        self.registry = json.loads((self.root/"registry.json").read_text(encoding="utf-8"))
        data = self.registry
        require(data["version"] == VERSION and data["schema_sha256"] == SCHEMA_SHA and data["runtime"] == RUNTIME, "M3 registry schema/runtime mismatch")
        require(data["frozen"] is True and data["high_enabled"] is False and data["fallback_registry_sha256"] == fallback_registry.digest, "M3 freeze/fallback mismatch")
        require(sha_file(self.root/"feature-schema.json") == data["schema_file_sha256"] and json.loads((self.root/"feature-schema.json").read_text()) == SCHEMA, "M3 stored schema mismatch")
        require(set(data["files"]) == {"M3a.json", "M3b.json", "M3b.txt"}, "unexpected M3 artifact files")
        for name, digest in data["files"].items():
            path = (self.root/name).resolve()
            require(path.is_relative_to(self.root) and sha_file(path) == digest, "M3 artifact checksum/path mismatch")
        self.fallback = fallback_registry

    def load(self, name):
        require(name in IDS, "unregistered M3 model")
        state = json.loads((self.root/(name+".json")).read_text(encoding="utf-8"))
        fallback = self.fallback.load(name.replace("M3", "M2"))
        booster = lgb.Booster(model_str=(self.root/(name+".txt")).read_text(encoding="utf-8")) if name == "M3b" else None
        model = ImageModel(name, state["state"], fallback, booster)
        model.calibration, model.policy = state["calibration"], state["policy"]
        require(model.policy == fallback.policy and model.policy["high_enabled"] is False, "M3 must preserve frozen M2 policy")
        require(model.calibration["method"] in {"sigmoid", "identity"}, "invalid M3 calibration")
        if model.calibration["method"] == "sigmoid":
            require(np.isfinite([model.calibration["a"], model.calibration["b"]]).all(), "invalid M3 calibration coefficients")
        model.raw_predict(np.zeros((1, len(FEATURE_NAMES)), np.float64))
        return model
