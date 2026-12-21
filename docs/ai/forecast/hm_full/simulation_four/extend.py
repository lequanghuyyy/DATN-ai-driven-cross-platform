"""Re-use the four locked walkers and fit only the eight earlier vintages."""
from datetime import date, timedelta
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
BASE = HERE.parent
sys.path[:0] = [str(BASE/"lightgbm_walk"), str(BASE/"simulation"), str(BASE)]
from experiment import WORK, SOURCE, digest, np, panel, read, verify, write
import fit

CACHE = WORK.parent / "simulation_four"
fit.WORK = CACHE


def vintages():
    early = read(BASE / "simulation/earlier_models.json")
    late = read(BASE / "models.json")
    assert early["matrix_sha256"] == late["matrix_sha256"]
    models = sorted(early["folds"]+late["folds"], key=lambda f: -f["fold"])
    assert [f["fold"] for f in models] == list(reversed(range(12)))
    _, first = panel()
    start = date(2018, 9, 20)
    for j, f in enumerate(models):
        lo = 62+56*j
        assert f["test_indices"] == [lo, lo+56]
        for name, a, b in (("train", 7, lo-28), ("validation", lo-28, lo), ("test", lo, lo+56)):
            n = np.maximum(0, b - np.maximum(first+7, a)).sum()
            assert f[name] == [str(start+timedelta(days=a)), str(start+timedelta(days=b-1)), n]
    return models


def model_path(f):
    return (CACHE if f["fold"] >= 4 else WORK) / f"fold-{f['fold']}.txt"


def checked_model(f):
    path = model_path(f)
    record = read(path.with_suffix(".json"))
    assert record["fold"] == f["fold"] and digest(path) == record["model_sha256"]
    for group in ("train", "validation"):
        assert record["groups"][group]["rows"] == f[group][2]
    if f["fold"] < 4:
        previous = read(BASE / "lightgbm_walk/comparison.json")
        assert previous["params"] == fit.PARAMS
        assert previous["folds"][3-f["fold"]]["fit"] == record
    return record


def verify_inputs():
    verify()
    early = read(BASE / "simulation/earlier_models.json")
    assert digest(SOURCE/"channel1.npy") == early["channel1_sha256"]
    q, _ = panel()
    c = np.load(SOURCE/"channel1.npy", mmap_mode="r")
    assert c.shape == q.shape and c.sum() == 9408462 and q.sum()-c.sum() == 22379862
    for j in range(0, len(c), 2048):
        assert (c[j:j+2048] <= q[j:j+2048]).all()
    for f in vintages()[8:]:
        checked_model(f)
    print("Channel counts, dates and four original boosters verified.", flush=True)


def run():
    CACHE.mkdir(exist_ok=True, parents=True)
    verify_inputs()
    for j, f in enumerate(vintages()[:8]):
        print("Period", j+1, f["test"], flush=True)
        for stage in ("prepare", "fit"):
            subprocess.run([sys.executable, "-B", "-u", __file__, stage, str(j)], check=True)
        checked_model(f)


if __name__ == "__main__":
    if len(sys.argv) == 1:
        run()
    else:
        j = int(sys.argv[2])
        assert 0 <= j < 8
        {"prepare": fit.prepare, "fit": fit.fit}[sys.argv[1]](vintages()[j])
