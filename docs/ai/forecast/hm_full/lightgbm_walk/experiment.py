"""Shared paths and checks for the four H&M folds. All writes stay in this worktree."""
import hashlib
import json
import os
from pathlib import Path
import sys
from datetime import date, timedelta

import numpy as np

HERE = Path(__file__).resolve().parent
BASE = HERE.parent
sys.path.insert(0, str(BASE))
WORK = BASE.parents[3] / "apps/ai/results/hm_all/lightgbm_walk"
SOURCE = Path(os.environ.get("HM_CACHE", WORK.parent)).resolve()
os.environ["NUMBA_CACHE_DIR"] = str(WORK / "jit")


def read(path):
    return json.loads(path.read_text(encoding="utf-8"))


def write(path, data):
    path.write_text(json.dumps(data, indent=2, allow_nan=False) + "\n", encoding="utf-8")


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def panel():
    q = np.load(SOURCE / "q.npy", mmap_mode="r")
    with np.load(SOURCE / "meta.npz") as meta:
        first = meta["first"]
    return q, first


def folds():
    return sorted(read(BASE / "models.json")["folds"], key=lambda f: f["test_indices"][0])


def verify():
    manifest = read(BASE / "source.json")
    data = read(BASE / "data.json")
    models = read(BASE / "models.json")
    assert len(manifest["files"]) == 8
    for info in manifest["files"]:
        path = SOURCE / info["name"]
        assert path.stat().st_size == info["bytes"] and digest(path) == info["sha256"], path
    assert digest(SOURCE / "q.npy") == data["matrix_sha256"] == models["matrix_sha256"]
    q, first = panel()
    assert q.shape == (data["articles"], data["days"]) == (105542, 734)
    assert q.sum() == data["rows"] == sum(data["units_by_channel"]) == 31788324
    assert q.max() == data["max_units"] < 4096 and (q.sum(axis=0) > 0).all()
    assert np.count_nonzero(q) == data["article_days_with_sales"]
    for start in range(0, len(q), 4096):
        batch = q[start:start+4096]
        expected = np.where(batch.any(axis=1), (batch > 0).argmax(axis=1), q.shape[1])
        np.testing.assert_array_equal(first[start:start+len(batch)], expected)
    assert (first < 734).sum() == data["with_sales"]
    assert (first+7 < 734).sum() == data["eligible_ever"] == 103880
    sys.path.insert(0, str(SOURCE / "lib"))
    import duckdb
    with duckdb.connect(config={"threads": 1, "memory_limit": "96MB"}) as db:
        ids, groups = db.execute("SELECT article_id, product_code FROM read_parquet(?) "
                                 "ORDER BY article_id", [str(SOURCE / "articles/*.parquet")]).fetchnumpy().values()
    with np.load(SOURCE / "meta.npz") as meta:
        np.testing.assert_array_equal(ids, meta["ids"])
        np.testing.assert_array_equal(groups, meta["groups"])
    assert (np.diff(ids) > 0).all() and len(ids) == len(q)
    assert len(np.unique(groups)) == data["products"]
    assert [f["fold"] for f in folds()] == [3, 2, 1, 0]
    origin = date.fromisoformat(data["start"])
    assert origin == date(2018, 9, 20) and str(origin + timedelta(days=733)) == data["end"]
    for i, fold in enumerate(folds()):
        lo = 510 + i*56
        assert fold["test_indices"] == [lo, lo+56]
        for key, a, b in (("train", 7, lo-28), ("validation", lo-28, lo), ("test", lo, lo+56)):
            n = np.maximum(0, b - np.maximum(a, first+7)).sum()
            assert fold[key] == [str(origin+timedelta(days=a)), str(origin+timedelta(days=b-1)), n]
            field = "training" if key == "train" else key
            assert fold[field+"_articles"] == (first+7 < b).sum()
    assert sum(f["test"][2] for f in folds()) == 20859823
    print("Verified 8 Parquet files, matrix, metadata and splits.", flush=True)


if __name__ == "__main__":
    verify()
