"""Convert the last evaluated X22 fold to the input convention of sku24h.lgbm.v1."""
import hashlib
import json
import math
import sys
from pathlib import Path

import numpy as np

HERE = Path(__file__).resolve().parent
STUDY = HERE.parent
AI = STUDY.parents[3] / "apps/ai"
SOURCE = AI / "results/hm_all/feature_ablation/f0-22.txt"
TARGET = HERE / "model/sku24h_lgbm_hm.txt"
sys.path.insert(0, str(AI))
from forecast.sku24h.features import GBM_COLUMNS
from forecast.sku24h.lgbm import LgbmModel, load_default_dispersion, sidecar


def read(path):
    return json.loads(path.read_text(encoding="utf-8-sig"))


def write(path, obj):
    path.write_bytes((json.dumps(obj, indent=2, allow_nan=False) + "\n").encode())


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def reference():
    fold = next(t for t in read(STUDY / "models.json")["folds"] if t["fold"] == 0)
    fitted = read(STUDY / "feature_stock_mode/results.json")["models"][-1]["models"]["22"]
    assert fold["test_indices"] == [678, 734] and fitted["fold"] == 0
    assert sha(SOURCE) == fitted["model_sha256"]
    return fold, fitted


def domain(j, largest):
    # For the four counts, include at least one value above the largest split
    # for every possible history length. Larger integer counts stay to the right.
    if j == 0:
        return np.log((np.arange(math.ceil(math.exp(largest)*7)+2)+.5)/7)
    if j == 1:
        return np.unique(np.concatenate([
            np.log((np.arange(math.ceil(math.exp(largest)*n)+2)+.5)/n)
            for n in range(7, 29)]))
    if j in (2, 3):
        return np.log1p(np.arange(math.ceil(math.exp(largest))+2))
    if j == 4:
        return np.unique(np.concatenate([np.arange(n+1)/n for n in range(7, 29)]))
    assert j == 5
    return np.log(np.arange(7, 29))


def convert(raw, center, scale):
    """Change units of numeric thresholds, keeping every leaf and split direction."""
    text = raw.decode("ascii").replace("\r\n", "\n")
    head, trees = text.split("tree_sizes=")
    sizes, trees = trees.split("\n\n", 1)
    sizes = [int(n) for n in sizes.split()]
    start = 0
    rewritten = []
    edges = [[] for _ in range(6)]
    for i, size in enumerate(sizes):
        part = trees[start:start+size]
        start += size
        assert part.startswith(f"Tree={i}\n") and part.endswith("\n\n\n")
        lines = part.split("\n")
        fields = dict(s.split("=", 1) for s in lines if "=" in s)
        assert fields["num_cat"] == "0" and fields["is_linear"] == "0"
        assert set(fields["decision_type"].split()) == {"2"}
        cols = list(map(int, fields["split_feature"].split()))
        cuts = fields["threshold"].split()
        assert len(cols) == len(cuts)
        for h, j in enumerate(cols):
            if j < 6:
                v = float(cuts[h])
                w = center[j] + scale[j]*v
                cuts[h] = format(w, ".17g")
                edges[j].append((v, float(cuts[h])))
        lines[lines.index("threshold="+fields["threshold"])] = "threshold="+" ".join(cuts)
        rewritten.append("\n".join(lines))
    assert trees[start:].startswith("end of trees")
    for j, pairs in enumerate(edges):
        old, new = np.array(pairs).T
        domain_j = domain(j, max(new))
        z = ((domain_j-center[j])/scale[j]).astype("f").astype("d")
        x = domain_j.astype("f").astype("d")
        # Compare the last attainable value sent left at every threshold.
        np.testing.assert_array_equal(np.searchsorted(z, old, side="right"),
                                      np.searchsorted(x, new, side="right"))
        assert z[-1] > max(old) and x[-1] > max(new)
    head, infos = head.split("feature_infos=")
    values = infos.split()
    for j in range(6):
        bounds = [center[j] + scale[j]*float(a) for a in values[j][1:-1].split(":")]
        values[j] = "[%.17g:%.17g]" % tuple(bounds)
    header = head + "feature_infos=" + " ".join(values) + "\ntree_sizes="
    header += " ".join(str(len(s)) for s in rewritten) + "\n\n"
    return (header+"".join(rewritten)+trees[start:]).encode("ascii"), list(map(len, edges))


def export():
    if not __debug__:
        raise RuntimeError("Verification requires Python assertions")
    fold, fitted = reference()
    raw, counts = convert(SOURCE.read_bytes(), fold["mean"], fold["scale"])
    alpha = fitted["validation"]["alpha"]
    assert math.exp(-12) < alpha < math.exp(4)
    dispersion = dict(load_default_dispersion(), lgbm=[math.log(alpha), 0.])
    meta = dict(label="hm_x22_last_walk_f0", source="hm", source_sha256=sha(SOURCE),
                train=fold["train"], validation=fold["validation"], test=fold["test"],
                num_trees=fitted["best_iteration"], feature_dtype="float32",
                input="gbm_features unscaled; integer item counts",
                scaled_thresholds_per_column=counts, alpha=alpha)
    TARGET.parent.mkdir(exist_ok=True)
    TARGET.write_bytes(raw)
    write(TARGET.with_suffix(".json"), sidecar(raw, dispersion, meta))
    deployed = LgbmModel.load(TARGET)
    assert deployed.booster.feature_name() == GBM_COLUMNS
    assert deployed.booster.num_trees() == fitted["best_iteration"]
    print(sha(TARGET), sum(counts), "splits converted", flush=True)


if __name__ == "__main__":
    export()
