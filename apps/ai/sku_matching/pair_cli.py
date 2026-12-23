"""CPU train/calibrate/evaluate for M2; no endpoints, pickle or remote writes."""
import argparse
import copy
import hashlib
import io
import json
from pathlib import Path
import sys
import time

import numpy as np

from .artifacts import check_output, load_bundle
from .io import DatasetError, require
from .pair_calibration import decision, fit_sigmoid, pair_metrics, restrict_scope, select_policy, validation_roles
from .pair_features import FEATURE_NAMES, FEATURE_SCHEMA, PAIR_VERSION, PairFeatureBuilder, SCHEMA_SHA, pair_xy, selected_pairs, validate_matrix
from .pair_models import MODEL_IDS, TrustedRegistry, fit_models, save_registry, sha_file, write_json
from .pair_queries import query_metrics, rerank
from .retrieval import Retriever
from .retrieval_contract import content_hash
from .retrieval_evaluation import PeakMemory, dataset_scope, metric_summary
from .retrieval_index import LexicalIndex, OnnxEncoder


def build(args, splits=("train", "validation")):
    bundle = load_bundle(args.dataset)
    index = LexicalIndex.load(args.index, bundle["manifest"]["logical_sha256"])
    encoder = OnnxEncoder(args.model_dir, args.cache_dir)
    builder = PairFeatureBuilder(bundle, index, encoder, splits)
    return bundle, index, encoder, builder


def cache_payload(builder, train, validation):
    arrays = {}
    for split, pairs in (("train", train), ("validation", validation)):
        x, y = pair_xy(builder, pairs)
        arrays[split+"_x"], arrays[split+"_y"] = x, y
    buffer = io.BytesIO()
    np.savez_compressed(buffer, **arrays)
    data = buffer.getvalue()
    meta = {"schema_sha256": SCHEMA_SHA, "columns": FEATURE_NAMES, "train_ids": [row["pair_id"] for row in train], "validation_ids": [row["pair_id"] for row in validation]}
    meta_bytes = (json.dumps(meta, sort_keys=True)+"\n").encode()
    return data, meta_bytes, arrays


def load_cache(registry, bundle):
    hashes = registry.registry["metadata"]["cache_files"]
    require(set(hashes) == {"pair-features.npz", "pair-metadata.json"}, "unknown training cache files")
    for name, digest in hashes.items():
        path = (registry.root/name).resolve()
        require(path.is_relative_to(registry.root) and sha_file(path) == digest, "training cache checksum/path mismatch")
    meta = json.loads((registry.root/"pair-metadata.json").read_text(encoding="utf-8"))
    require(meta["schema_sha256"] == SCHEMA_SHA and meta["columns"] == FEATURE_NAMES, "training cache schema mismatch")
    with np.load(registry.root/"pair-features.npz", allow_pickle=False) as stored:
        require(set(stored.files) == {"train_x", "train_y", "validation_x", "validation_y"}, "unexpected training arrays")
        arrays = {key: stored[key] for key in stored.files}
    pairs = {}
    for split in ("train", "validation"):
        pairs[split] = selected_pairs(bundle, split)
        require(meta[split+"_ids"] == [row["pair_id"] for row in pairs[split]], "training cache split/row identity mismatch")
        validate_matrix(arrays[split+"_x"])
        require(len(arrays[split+"_x"]) == len(pairs[split]) and np.array_equal(arrays[split+"_y"], [int(row["label"] == "same") for row in pairs[split]]), "training cache label/row mismatch")
    return arrays, pairs


def source_context(registry, builder):
    require(registry.registry["metadata"]["feature_context"] == builder.context, "pair feature source/context mismatch")


def phase_masks(bundle, pairs, roles):
    truth = {row["listing_id"]: row for row in bundle["truth"]}
    masks = {}
    for role in ("calibration", "selection"):
        families = set(roles[role])
        masks[role] = np.asarray([all(truth[row[key]]["family_id"] in families for key in ("left_id", "right_id")) for row in pairs], dtype=bool)
    require(not (masks["calibration"] & masks["selection"]).any(), "calibration pair overlap")
    return masks


def combine_policy(protocols):
    enabled = bool(protocols) and all(policy["high_enabled"] for policy in protocols.values())
    return {"high_enabled": enabled, "high_threshold": max(policy["high_threshold"] for policy in protocols.values()) if enabled else None,
            "high_margin": max(policy["high_margin"] for policy in protocols.values()) if enabled else None,
            "review_threshold": .5, "review_margin": 0., "protocols": protocols,
            "reasons": sorted({reason for policy in protocols.values() for reason in policy["reasons"]})}


def calibrate(args, out):
    registry = TrustedRegistry(args.artifact, args.trusted_registry_sha)
    require(not registry.registry["frozen"], "calibration requires an unfrozen trained artifact")
    bundle, index, encoder, builder = build(args)
    source_context(registry, builder)
    arrays, pairs = load_cache(registry, bundle)
    models = {name: registry.load(name) for name in MODEL_IDS}
    roles = validation_roles(bundle)
    masks = phase_masks(bundle, pairs["validation"], roles)
    reports = {}
    for name, model in models.items():
        raw = model.raw_predict(arrays["validation_x"])
        model.calibration = fit_sigmoid(raw[masks["calibration"]], arrays["validation_y"][masks["calibration"]], len(roles["calibration"]))
        calibrated = model.predict(arrays["validation_x"])
        reports[name] = {"calibration": model.calibration,
                         "selection_pairs_raw": pair_metrics(raw[masks["selection"]], arrays["validation_y"][masks["selection"]]),
                         "selection_pairs_calibrated": pair_metrics(calibrated[masks["selection"]], arrays["validation_y"][masks["selection"]])}
    truth = {row["listing_id"]: row for row in bundle["truth"]}
    protocol_rows = {name: {mode: [] for mode in ("cross_channel", "to_core_proxy")} for name in MODEL_IDS}
    baseline_metrics, all_predictions = {}, []
    for mode in ("cross_channel", "to_core_proxy"):
        for cohort in sorted({row["cohort"] for row in bundle["truth"] if row["split"] == "validation"}):
            scope = restrict_scope(dataset_scope(bundle, "validation", cohort, mode), truth, set(roles["selection"]))
            baseline = Retriever(scope, index, encoder).retrieve_all()
            baseline_metrics[mode+"/"+cohort] = metric_summary(scope, baseline, truth)
            ranked = rerank(scope, baseline, builder, models, mode, truth, cohort)
            for name, value in ranked.items():
                protocol_rows[name][mode].extend(value["rows"])
                all_predictions.extend(value["predictions"])
    for name, model in models.items():
        # 02 generated labels have not been independently verified by humans.
        protocols = {mode: select_policy(rows, evidence_verified=False) for mode, rows in protocol_rows[name].items()}
        model.policy = combine_policy(protocols)
        decisions = {}
        for mode, rows in protocol_rows[name].items():
            effective = protocols[mode] | {"high_enabled": protocols[mode]["high_enabled"] and model.policy["high_enabled"]}
            for row in rows:
                row["decision"] = decision(row["score"], row["margin"], row["gate"], effective) if row["score"] is not None else "ABSTAIN"
                decisions[(mode, row["query_id"])] = row["decision"]
        for prediction in all_predictions:
            if prediction["model_id"] == name:
                prediction["decision"] = decisions[(prediction["mode"], prediction["query_id"])]
        reports[name]["policy"] = model.policy
        reports[name]["selection_queries"] = {mode: query_metrics(rows, protocols[mode]) for mode, rows in protocol_rows[name].items()}
    metadata = {"feature_context": builder.context, "source_training_registry_sha256": registry.digest, "training": registry.registry["metadata"]["training"],
                "validation_roles": roles, "validation_roles_sha256": content_hash(roles), "frozen_before_test": True, "heldout_test_used": False,
                "calibration_pair_counts": {role: int(mask.sum()) for role, mask in masks.items()},
                "excluded_cross_role_pairs": int((~(masks["calibration"] | masks["selection"])).sum())}
    digest = save_registry(out, models, metadata, frozen=True)
    loaded = TrustedRegistry(out, digest, require_frozen=True)
    deltas = {}
    probe = arrays["validation_x"] if len(arrays["validation_x"]) else arrays["train_x"][:128]
    for name, model in models.items():
        delta = float(np.max(np.abs(model.predict(probe) - loaded.load(name).predict(probe))))
        require(delta <= 1e-12, "calibrated save/reload prediction mismatch")
        deltas[name] = delta
    report = {"version": PAIR_VERSION, "registry_sha256": digest, "roles": {role: len(roles[role]) for role in ("calibration", "selection")},
              "components": roles["components"], "calibration_pair_counts": metadata["calibration_pair_counts"], "excluded_cross_role_pairs": metadata["excluded_cross_role_pairs"],
              "models": reports, "selection_baselines": baseline_metrics, "reload_max_absolute_error": deltas, "test_evaluation": "NOT_RUN"}
    write_json(out/"calibration-report.json", report)
    (out/"selection-predictions.jsonl").write_text("".join(json.dumps(row, sort_keys=True)+"\n" for row in all_predictions), encoding="utf-8")
    return report


def evaluate(args, out):
    registry = TrustedRegistry(args.artifact, args.trusted_registry_sha, require_frozen=True)
    require(args.split == "validation", "held-out test evaluation is not enabled by this 05 CLI; frozen artifact is ready for a separately authorized test protocol")
    bundle, index, encoder, builder = build(args)
    source_context(registry, builder)
    models = {name: registry.load(name) for name in MODEL_IDS}
    source = json.loads(args.baseline_report.read_text(encoding="utf-8"))
    require(source["version"] == "1.0.0" and source["inputs"]["dataset_logical_sha256"] == bundle["manifest"]["logical_sha256"] and source["training"]["index_sha256"] == index.fingerprint, "04 baseline context mismatch")
    require(sha_file(args.baseline_predictions) == source["repeatability"]["predictions_file_sha256"], "04 prediction checksum mismatch")
    baseline_rows = [json.loads(line) for line in args.baseline_predictions.read_text(encoding="utf-8").splitlines() if line]
    truth = {row["listing_id"]: row for row in bundle["truth"]}
    results, all_predictions = {}, []
    for mode in ("cross_channel", "to_core_proxy"):
        for cohort in sorted({row["cohort"] for row in bundle["truth"] if row["split"] == args.split}):
            protocol = mode+"/"+cohort
            scope = dataset_scope(bundle, args.split, cohort, mode)
            rows = [row for row in baseline_rows if row["protocol"] == protocol]
            baseline = metric_summary(scope, rows, truth)
            require(baseline == source["validation"]["protocols"][protocol], "04 baseline semantic metrics mismatch")
            ranked = rerank(scope, rows, builder, models, mode, truth, cohort)
            results[protocol] = {"baselines_04": baseline, "models": {name: query_metrics(value["rows"], models[name].policy["protocols"][mode]) for name, value in ranked.items()}}
            for value in ranked.values():
                all_predictions.extend(value["predictions"])
    pairs = selected_pairs(bundle, args.split)
    matrix, labels = pair_xy(builder, pairs)
    report = {"version": PAIR_VERSION, "registry_sha256": registry.digest, "split": args.split,
              "full_validation_is_descriptive_includes_calibration_rows": True, "protocols": results,
              "pairs": {name: {"raw": pair_metrics(model.raw_predict(matrix), labels), "calibrated": pair_metrics(model.predict(matrix), labels)} for name, model in models.items()},
              "predictions_logical_sha256": content_hash(all_predictions), "automatic_approval": False,
              "high_enabled": {name: model.policy["high_enabled"] for name, model in models.items()}, "test_evaluation": "NOT_RUN"}
    out.mkdir(parents=True, exist_ok=True)
    write_json(out/"evaluation-report.json", report)
    (out/"predictions.jsonl").write_text("".join(json.dumps(row, sort_keys=True)+"\n" for row in all_predictions), encoding="utf-8")
    return report


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    train = commands.add_parser("train")
    cal = commands.add_parser("calibrate")
    evaluation = commands.add_parser("evaluate")
    for command in (train, cal, evaluation):
        command.add_argument("--dataset", type=Path, required=True)
        command.add_argument("--index", type=Path, required=True)
        command.add_argument("--model-dir", type=Path)
        command.add_argument("--cache-dir", type=Path)
        command.add_argument("--out", type=Path, required=True)
    for command in (cal, evaluation):
        command.add_argument("--artifact", type=Path, required=True)
        command.add_argument("--trusted-registry-sha", required=True)
    evaluation.add_argument("--baseline-report", type=Path, required=True)
    evaluation.add_argument("--baseline-predictions", type=Path, required=True)
    evaluation.add_argument("--split", default="validation", choices=("validation", "test"))
    args = parser.parse_args(argv)
    try:
        inputs = [value for key, value in vars(args).items() if key not in {"out"} and isinstance(value, Path)]
        out = check_output(args.out, True, inputs)
        started = time.perf_counter()
        with PeakMemory() as memory:
            if args.command == "train":
                bundle, index, encoder, builder = build(args)
                train_pairs, val_pairs = selected_pairs(bundle, "train"), selected_pairs(bundle, "validation")
                data, meta, arrays = cache_payload(builder, train_pairs, val_pairs)
                models, statistics = fit_models(arrays["train_x"], arrays["train_y"])
                fit_times = statistics.pop("fit_seconds")
                metadata = {"feature_context": builder.context, "training": statistics | {"split": "train"},
                            "cache_files": {"pair-features.npz": hashlib.sha256(data).hexdigest(), "pair-metadata.json": hashlib.sha256(meta).hexdigest()}}
                digest = save_registry(out, models, metadata)
                (out/"pair-features.npz").write_bytes(data)
                (out/"pair-metadata.json").write_bytes(meta)
                loaded = TrustedRegistry(out, digest)
                probe = arrays["validation_x"] if len(arrays["validation_x"]) else arrays["train_x"][:128]
                deltas = {name: float(np.max(np.abs(model.raw_predict(probe) - loaded.load(name).raw_predict(probe)))) for name, model in models.items()}
                require(all(value <= 1e-12 for value in deltas.values()), "training save/reload mismatch")
                report = {"version": PAIR_VERSION, "registry_sha256": digest, "training": statistics, "fit_seconds": fit_times, "feature_context": builder.context,
                          "validation_pairs": len(val_pairs), "reload_max_absolute_error": deltas, "feature_schema_sha256": SCHEMA_SHA,
                          "feature_importance": {name: model.state["importance"] for name, model in models.items()}}
                write_json(out/"training-report.json", report)
            elif args.command == "calibrate":
                report = calibrate(args, out)
            else:
                report = evaluate(args, out)
        memory_report = memory.report | {"coverage": "whole pair stage including load/encode/features/fit-or-calibrate-or-evaluate and model/report IO; excludes final performance JSON"}
        write_json(out/"run-performance.json", {"seconds": time.perf_counter()-started, "memory": memory_report})
        print(json.dumps({key: report[key] for key in ("version", "registry_sha256", "reload_max_absolute_error", "high_enabled", "test_evaluation", "predictions_logical_sha256") if key in report}, sort_keys=True))
        return 0
    except (DatasetError, OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"pair model error: {error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
