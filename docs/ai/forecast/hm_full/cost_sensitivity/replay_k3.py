"""Re-run only the Go cost rule with k=3, using the exact archived inputs and policies."""
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
PREVIOUS = HERE.parent / "stock_mode_go"
sys.path.insert(0, str(PREVIOUS))
import backend
from replay import (verify_inputs, vintages, panel, prepare_trees, build_lookup, SEED,
                    batch, FIELDS, SEGMENTS, NAMES, np, SOURCE, BASE, read)
from export import metrics, PERIODS
from extend import write

WORK = backend.WORK.parent / "cost_sensitivity"
COEFFICIENT = 3


def build():
    # Generate a new test overlay only in the ignored cache. Inject the setting
    # in both the batch call and its parity test, preserving Go's actual defaults.
    WORK.mkdir(exist_ok=True, parents=True)
    code = (PREVIOUS / "bridge_test.go").read_text(encoding="utf-8")
    for before, after in (
        ("Coefficient: stockModeDefaultCoefficient,", f"Coefficient: {COEFFICIENT},"),
        ("mode, why, d := buildStockModeAdvice(in, forecast, modeDefaults, prev)",
         "env := modeDefaults\n\t\tenv.coefficient = 3\n\t\t"
         "mode, why, d := buildStockModeAdvice(in, forecast, env, prev)\n\t\t"
         'if d.Coefficient != 3 {t.Fatal("wrong coefficient")}'),
    ):
        assert code.count(before) == 1
        code = code.replace(before, after)
    (WORK/"bridge_test.go").write_text(code, encoding="utf-8")
    backend.WORK = backend.HERE = WORK
    backend.EXE = WORK/"k3.test.exe"
    backend.build()


def run():
    assert __debug__ and np.little_endian
    build()
    verify_inputs()
    ref = read(PREVIOUS/"results.json")
    assert ref["backend"] == backend.REV and ref["coefficient"] == 20
    assert ref["seed"] == SEED and ref["delay_seconds"] == 300 and not ref["auto_transfer"]
    models = vintages()
    params, limits = build_lookup(models)
    trees, records = prepare_trees(models, limits)
    assert records == read(BASE/"simulation_four/results.json")["vintages"]
    assert [r["fit"]["model_sha256"] for r in records] == [m["sha256"] for m in ref["models"]]
    alpha = np.array([[0., 0., m["nb2"]["dispersion"], r["fit"]["validation"]["alpha"]]
                      for m, r in zip(models, records, strict=True)])
    q, first = panel()
    c = np.load(SOURCE/"channel1.npy", mmap_mode="r")
    total = np.zeros((len(SEGMENTS), len(NAMES), len(FIELDS)), np.int64)
    start = time.monotonic()
    with backend.Bridge() as bridge:
        for j in range(0, len(q), 6144):
            sl = slice(j, j+6144)
            total += batch(q[sl], c[sl], first[sl], SEED+j, params, alpha, limits, trees, True, bridge)
            print("k=3", min(j+6144, len(q)), round(time.monotonic()-start, 1), "s", flush=True)
    np.save(WORK/"k3.npy", total)
    windows = {label: metrics(total[sl].sum(axis=0)) for label, sl in PERIODS.items()}
    for label, rows in windows.items():
        for name, row in rows.items():
            old = ref["scenarios"]["cost"][label][name]
            assert row["requested"] == old["requested"] and row["article_days"] == old["article_days"]
            if label == "cold" or name in ("shared", "private"):
                assert row == old
            if label == "all":
                assert row["gap_to_shared"] >= 0 and row["requested"] == 31788324
    assert windows["last224"]["shared"]["article_days"] == 20859823
    result = {k: v for k, v in ref.items() if k not in ("scenarios", "coefficient")}
    result.update(coefficient=COEFFICIENT, scenarios={"cost": windows})
    write(HERE/"k3.json", result)
    print("All controls matched. Full-period totals:", total.sum(axis=0), flush=True)


if __name__ == "__main__":
    run()
