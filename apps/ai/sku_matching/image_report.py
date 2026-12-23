"""Export aggregate model cards, tables and plots without restricted rows or IDs."""
import argparse
import csv
import json
from pathlib import Path

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np

from .image_cli import PROTOCOL
from .io import require
from .pair_models import sha_file, write_json


def adoption(report):
    delta = report["bootstrap"]["deltas"]["M3b"]
    threshold = PROTOCOL["image_adoption"]
    lower = delta["paired_component_bootstrap_95"][0]
    drops = []
    for key, protocol in report["protocols"].items():
        m2, m3 = (protocol["guarded"][name]["review"]["precision"] for name in ("M2b", "M3b"))
        if m2 is not None and m3 is not None:
            drops.append({"protocol": key, "m2_minus_m3": m2-m3})
    reasons = []
    if delta["delta_f1"] < threshold["min_delta_f1"]: reasons.append("DELTA_F1_BELOW_PREDECLARED_MINIMUM")
    if lower is None or lower <= threshold["delta_ci_lower_must_exceed"]: reasons.append("DELTA_CI_LOWER_NOT_POSITIVE")
    if any(row["m2_minus_m3"] > threshold["max_review_precision_drop"] for row in drops): reasons.append("REVIEW_PRECISION_DROP_EXCEEDS_LIMIT")
    return {"image_adoption_pass": not reasons, "recommended_model": "M3b" if not reasons else "M2b", "reasons": reasons,
            "primary": delta, "review_precision_drops": drops, "high_enabled": False,
            "scope": "research recommendation only; synthetic labels and small sample prevent deployment/high approval"}


def export(report_path, performance_path, protocol_path, out):
    report = json.loads(Path(report_path).read_text(encoding="utf-8"))
    require(report["split"] == "test", "final comparison requires sealed held-out report")
    performance = json.loads(Path(performance_path).read_text(encoding="utf-8"))
    protocol = json.loads(Path(protocol_path).read_text(encoding="utf-8"))
    require(sha_file(protocol_path) == report["protocol_sha256"] and protocol["protocol"] == PROTOCOL, "report protocol mismatch")
    out = Path(out); out.mkdir(parents=True, exist_ok=True)
    # The evaluation report is already aggregate-only. Private rankings remain under results/.
    result = report | {"adoption": adoption(report), "performance": performance, "sealed_protocol_file_sha256": sha_file(protocol_path)}
    write_json(out/"AI03-06-results.json", result)
    write_json(out/"AI03-06-protocol.json", protocol)
    columns = ["split", "protocol", "scenario", "model", "queries", "answerable", "recall1_hits", "recall20_hits", "recall20_rate", "review_correct", "review_resolved", "review_selected", "review_unresolved", "review_precision", "review_precision_ci_low", "review_precision_ci_high", "review_coverage", "high", "purity_numerator", "purity_denominator", "pair_tp", "pair_fp", "pair_fn", "pair_precision", "pair_recall", "p95_ms", "queries_per_second"]
    with (out/"AI03-06-comparison.csv").open("w", newline="", encoding="utf-8") as stream:
        writer = csv.DictWriter(stream, fieldnames=columns); writer.writeheader()
        for key, item in report["protocols"].items():
            for scenario in ("guarded", "no_guard_research_only", "all_images_missing"):
                for name, metrics in item[scenario].items():
                    review, cluster = metrics["review"], metrics["cluster"]
                    ci = metrics["component_bootstrap"]["precision_95"]
                    row = {"split": report["split"], "protocol": key, "scenario": scenario, "model": name, "queries": metrics["queries"], "answerable": metrics["answerable"],
                        "recall1_hits": metrics["recall_at"]["1"]["hits"], "recall20_hits": metrics["recall_at"]["20"]["hits"], "recall20_rate": metrics["recall_at"]["20"]["rate"],
                        "review_correct": review["correct"], "review_resolved": review["resolved"], "review_selected": review["selected"], "review_unresolved": review["unresolved"],
                        "review_precision": review["precision"], "review_precision_ci_low": ci[0], "review_precision_ci_high": ci[1], "review_coverage": review["coverage"], "high": metrics["high_proposals"],
                        **{key: cluster.get(key) for key in ("purity_numerator", "purity_denominator", "pair_tp", "pair_fp", "pair_fn", "pair_precision", "pair_recall")},
                        "p95_ms": metrics["performance"]["p95_ms"], "queries_per_second": metrics["performance"]["queries_per_second"]}
                    writer.writerow(row)
    names = list(report["pairs"])
    values = [report["pairs"][name]["f1_at_0_5"] for name in names]
    ci = np.array([report["bootstrap"]["f1_95"][name] for name in names])
    fig, axes = plt.subplots(1, 2, figsize=(11, 4))
    axes[0].bar(names, values, color=["#61788b", "#61788b", "#40a0a4", "#40a0a4"])
    axes[0].errorbar(names, values, yerr=np.maximum(np.array([values-ci[:, 0], ci[:, 1]-values]), 0), fmt="none", capsize=4, color="black")
    axes[0].set(ylim=(.7, 1), ylabel="Held-out sampled-pair F1 @ 0.5", title="H&M generated listings; component bootstrap 95%")
    protocols = [key for key in report["protocols"] if key.endswith("/size") or key.endswith("/base")]
    for name in ("M2b", "M3b"):
        axes[1].plot(range(len(protocols)), [report["protocols"][key]["guarded"][name]["review"]["precision"] for key in protocols], "o-", label=name)
    axes[1].set_xticks(range(len(protocols)), [key.replace("cross_channel", "cross").replace("to_core_proxy", "core proxy") for key in protocols], rotation=25, ha="right")
    axes[1].set(ylim=(0, 1.02), ylabel="Resolved review precision", title="Same frozen M2 review thresholds; high disabled")
    axes[1].legend()
    fig.tight_layout(); fig.savefig(out/"AI03-06-comparison.png", dpi=170); plt.close(fig)
    return result["adoption"]


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--report", type=Path, required=True)
    parser.add_argument("--performance", type=Path, required=True)
    parser.add_argument("--protocol", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args(argv)
    print(json.dumps(export(args.report, args.performance, args.protocol, args.out), sort_keys=True))


if __name__ == "__main__":
    main()
