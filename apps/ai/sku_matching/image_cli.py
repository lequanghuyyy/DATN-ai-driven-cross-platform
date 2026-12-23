"""AI03-06 local CPU train/seal/evaluate/infer. No uploads or operational writes."""
import argparse
import json
from pathlib import Path
import sys
import time
import unicodedata

import numpy as np

from .artifacts import check_output, load_bundle
from .image_evaluation import components, evaluate_scope, pair_bootstrap
from .image_features import FEATURE_NAMES, ImageEncoder, ImageFeatures, PIN, RUNTIME, SCHEMA_SHA, VERSION, audit_images
from .image_models import IDS, ImageRegistry, fit_models, save_models
from .io import DatasetError, require
from .pair_calibration import fit_sigmoid, pair_metrics, validation_roles
from .pair_cli import load_cache, phase_masks
from .pair_features import PairFeatureBuilder, pair_xy, selected_pairs
from .pair_models import LGB_PARAMS, LR_PARAMS, TrustedRegistry, sha_file, write_json
from .retrieval import Retriever
from .retrieval_contract import CONFIG, content_hash
from .retrieval_evaluation import PeakMemory, dataset_scope
from .retrieval_index import LexicalIndex, OnnxEncoder

PROTOCOL = {"version": VERSION, "seed": 20261213, "feature_schema_sha256": SCHEMA_SHA, "image_model_pin_sha256": content_hash(PIN),
            "image_runtime": RUNTIME, "retrieval_config": CONFIG, "lr_params": LR_PARAMS, "lgb_params": LGB_PARAMS | {"num_boost_round": 120},
            "calibration": "same whole-family roles as frozen M2; sigmoid C=1000 only calibration fold; no test fit",
            "review_policy": "copy frozen M2 thresholds/margins verbatim; high=false; no threshold tuning for M3",
            "primary": "M3b versus M2b sampled-pair F1 at 0.5", "image_adoption": {"min_delta_f1": .005, "delta_ci_lower_must_exceed": 0., "max_review_precision_drop": .01},
            "bootstrap": "1000 dyadic family/image component resamples, seed 20261213; query component resamples",
            "cluster": "complete-link; every pair in fixed union and above frozen review threshold; one per channel; independent 03 gate",
            "guard_ablation": "report-only raw union; same auth scope; cannot authorize writes",
            "scenarios": ["observed_parent_images", "all_images_missing_exact_M2_fallback", "authored_different_views_fixture"],
            "quality_targets": {"recall_at_20": .95, "high_precision": .98}, "high_enabled": False}


def code_hashes():
    root = Path(__file__).parent
    names = [p.name for p in root.glob("image_*.py")] + ["image-model-pin.json", "pair_models.py", "pair_features.py", "pair_calibration.py", "pair_cli.py",
             "retrieval.py", "retrieval_index.py", "retrieval_contract.py", "retrieval_evaluation.py", "rules.py", "normalization.py", "validation.py", "leakage.py", "artifacts.py"]
    return {name: sha_file(root/name) for name in sorted(names)}


def fallback(args):
    return TrustedRegistry(args.m2_artifact, args.trusted_m2_sha, require_frozen=True)


def encoder(args):
    return ImageEncoder(args.image_model_dir, args.image_cache) if args.image_model_dir else None


def title_has_vietnamese_diacritics(listing):
    value = listing["features"]["title"] or ""
    return any(unicodedata.combining(c) for c in unicodedata.normalize("NFD", value)) or "đ" in value.casefold()


def train(args, out):
    frozen = fallback(args)
    raw = TrustedRegistry(args.m2_training, args.trusted_training_sha)
    require(frozen.registry["metadata"]["source_training_registry_sha256"] == raw.digest, "M2 training/frozen lineage mismatch")
    bundle = load_bundle(args.dataset)
    require(bundle["manifest"]["logical_sha256"] == frozen.registry["metadata"]["feature_context"]["dataset_logical_sha256"], "M3/M2 dataset mismatch")
    arrays, pairs = load_cache(raw, bundle)
    roles = validation_roles(bundle)
    require(roles == frozen.registry["metadata"]["validation_roles"], "M3 must reuse frozen M2 validation roles")
    image_encoder = encoder(args)
    images = ImageFeatures(bundle, args.images_root, image_encoder, ("train", "validation"))
    matrices = {split: images.append(arrays[split+"_x"], [(p["left_id"], p["right_id"]) for p in pairs[split]]) for split in pairs}
    models, statistics = fit_models(matrices["train"], arrays["train_y"], {name: frozen.load(name) for name in ("M2a", "M2b")})
    masks = phase_masks(bundle, pairs["validation"], roles)
    cal_reports = {}
    for name, model in models.items():
        score = model.raw_predict(matrices["validation"])
        model.calibration = fit_sigmoid(score[masks["calibration"]], arrays["validation_y"][masks["calibration"]], len(roles["calibration"]))
        cal_reports[name] = {"calibration": model.calibration, "selection": pair_metrics(model.predict(matrices["validation"])[masks["selection"]], arrays["validation_y"][masks["selection"]])}
    timing = statistics.pop("fit_seconds")
    metadata = {"protocol": PROTOCOL, "dataset_logical_sha256": bundle["manifest"]["logical_sha256"], "m2_training_sha256": raw.digest,
                "m2_feature_context": frozen.registry["metadata"]["feature_context"], "validation_roles_sha256": content_hash(roles), "training": statistics,
                "image_encoder_sha256": image_encoder.fingerprint if image_encoder else None, "heldout_used": False,
                "image_audit": images.audit_counts, "calibration_pair_counts": {key: int(value.sum()) for key, value in masks.items()}}
    digest = save_models(out, models, metadata, frozen.digest)
    loaded = ImageRegistry(out, digest, frozen)
    probe = matrices["validation"]
    missing = images.append(arrays["validation_x"], [(p["left_id"], p["right_id"]) for p in pairs["validation"]], True)
    deltas, missing_deltas = {}, {}
    for name, model in models.items():
        deltas[name] = float(np.max(np.abs(model.predict(probe)-loaded.load(name).predict(probe))))
        missing_deltas[name] = float(np.max(np.abs(loaded.load(name).predict(missing)-frozen.load(name.replace("M3", "M2")).predict(arrays["validation_x"]))))
    require(all(value <= 1e-12 for value in deltas.values()) and all(value == 0 for value in missing_deltas.values()), "M3 reload/fallback mismatch")
    report = {"version": VERSION, "registry_sha256": digest, "metadata": metadata, "calibration": cal_reports, "reload_max_absolute_error": deltas,
              "missing_fallback_max_absolute_error": missing_deltas, "fit_seconds": timing, "image_encoder": {"seconds": image_encoder.seconds, "encodes": image_encoder.encodes, "cache_hits": image_encoder.hits} if image_encoder else {"status": "NOT_CONFIGURED"}}
    write_json(out/"training-report.json", report)
    return report


def seal(args, out):
    frozen = fallback(args)
    registry = ImageRegistry(args.artifact, args.trusted_registry_sha, frozen)
    bundle = load_bundle(args.dataset)
    index = LexicalIndex.load(args.index, bundle["manifest"]["logical_sha256"])
    require(registry.registry["metadata"]["protocol"] == PROTOCOL, "M3 protocol mismatch")
    require(registry.registry["metadata"]["dataset_logical_sha256"] == bundle["manifest"]["logical_sha256"], "seal dataset mismatch")
    context = registry.registry["metadata"]["m2_feature_context"]
    require(context["lexical_sha256"] == index.fingerprint, "seal lexical context mismatch")
    text_encoder = OnnxEncoder(args.model_dir, args.text_cache)
    require(context["encoder_pin_sha256"] == text_encoder.fingerprint, "seal text encoder mismatch")
    image_encoder = encoder(args)
    require(registry.registry["metadata"]["image_encoder_sha256"] == (image_encoder.fingerprint if image_encoder else None), "seal image encoder mismatch")
    protocol = {"frozen_before_test": True, "protocol": PROTOCOL, "registry_sha256": registry.digest, "m2_registry_sha256": frozen.digest,
                "dataset_logical_sha256": bundle["manifest"]["logical_sha256"], "lexical_sha256": index.fingerprint,
                "text_encoder_pin_sha256": text_encoder.fingerprint, "image_encoder_sha256": image_encoder.fingerprint if image_encoder else None,
                "code_sha256": code_hashes(), "heldout_status_at_seal": "NOT_RUN"}
    out.mkdir(parents=True, exist_ok=True)
    write_json(out/"protocol.json", protocol)
    return {"version": VERSION, "protocol_sha256": sha_file(out/"protocol.json"), "heldout_status": "NOT_RUN"}


def verify_seal(args):
    require(args.protocol is not None and args.trusted_protocol_sha is not None and sha_file(args.protocol) == args.trusted_protocol_sha, "trusted sealed protocol required")
    sealed = json.loads(args.protocol.read_text(encoding="utf-8"))
    require(sealed["frozen_before_test"] is True and sealed["protocol"] == PROTOCOL and sealed["code_sha256"] == code_hashes(), "sealed protocol/code changed")
    require(sealed["registry_sha256"] == args.trusted_registry_sha and sealed["m2_registry_sha256"] == args.trusted_m2_sha, "sealed registry mismatch")
    return sealed


def evaluate(args, out, inference_only=False):
    # Gate precedes even loading held-out features/labels.
    require(args.split != "test" or args.allow_heldout_test, "held-out test requires explicit opt-in after seal")
    sealed = verify_seal(args) if args.split == "test" else None
    frozen = fallback(args)
    registry = ImageRegistry(args.artifact, args.trusted_registry_sha, frozen)
    require(registry.registry["metadata"]["protocol"] == PROTOCOL, "M3 protocol changed")
    bundle = load_bundle(args.dataset)
    index = LexicalIndex.load(args.index, bundle["manifest"]["logical_sha256"])
    text_encoder = OnnxEncoder(args.model_dir, args.text_cache)
    require(registry.registry["metadata"]["dataset_logical_sha256"] == bundle["manifest"]["logical_sha256"], "M3 evaluation dataset mismatch")
    context = registry.registry["metadata"]["m2_feature_context"]
    require(context["lexical_sha256"] == index.fingerprint and context["encoder_pin_sha256"] == text_encoder.fingerprint, "M3 evaluation text/index mismatch")
    image_encoder = encoder(args)
    require(registry.registry["metadata"]["image_encoder_sha256"] == (image_encoder.fingerprint if image_encoder else None), "M3 evaluation image encoder mismatch")
    if sealed:
        require(sealed["dataset_logical_sha256"] == bundle["manifest"]["logical_sha256"] and sealed["lexical_sha256"] == index.fingerprint and sealed["text_encoder_pin_sha256"] == text_encoder.fingerprint
                and sealed["image_encoder_sha256"] == (image_encoder.fingerprint if image_encoder else None), "sealed evaluation context mismatch")
    # Audit all actual split bytes/pixels BEFORE test encoding/scoring.
    audit, audit_counts = audit_images(bundle, args.images_root, ("train", "validation", "test") if args.split == "test" else ("train", "validation"))
    truth = components(bundle, audit)
    builder = PairFeatureBuilder(bundle, index, text_encoder, (args.split,))
    images = ImageFeatures(bundle, args.images_root, image_encoder, (args.split,))
    models = {name: frozen.load(name) for name in ("M2a", "M2b")} | {name: registry.load(name) for name in IDS}
    pairs = selected_pairs(bundle, args.split)
    if inference_only:
        pairs = pairs[:8]
    base, labels = pair_xy(builder, pairs)
    matrix = images.append(base, [(p["left_id"], p["right_id"]) for p in pairs])
    scores = {name: model.predict(matrix if name in IDS else base) for name, model in models.items()}
    missing = images.append(base, [(p["left_id"], p["right_id"]) for p in pairs], True)
    fallback_deltas = {name: float(np.max(np.abs(models[name].predict(missing)-scores[name.replace("M3", "M2")]))) for name in IDS}
    require(all(value == 0 for value in fallback_deltas.values()), "held-out missing fallback differs from M2")
    out.mkdir(parents=True, exist_ok=True)
    if inference_only:
        report = {"version": VERSION, "registry_sha256": registry.digest, "samples": len(pairs), "probabilities": {name: value.tolist() for name, value in scores.items()}, "high_enabled": False, "write_eligible": False}
        write_json(out/"inference.json", report)
        return report
    pair_report = {name: pair_metrics(value, labels) for name, value in scores.items()}
    bootstrap = pair_bootstrap(pairs, truth, labels, scores)
    # Explicit numerators/denominators, including slice errors for synthetic size.
    for name, values in scores.items():
        yhat = values >= .5
        pair_report[name]["confusion_at_0_5"] = {"tp": int(((labels == 1) & yhat).sum()), "fp": int(((labels == 0) & yhat).sum()), "fn": int(((labels == 1) & ~yhat).sum()), "tn": int(((labels == 0) & ~yhat).sum())}
        slices = {}
        listing = {row["listing_id"]: row for row in bundle["listings"]}
        for key, predicate in {"same_parent_image_different_size": lambda a, b: bool(set(a["image_refs"]) & set(b["image_refs"])) and bool(a["features"]["size"] and b["features"]["size"]) and a["features"]["size"] != b["features"]["size"],
                               "different_image_refs": lambda a, b: bool(a["image_refs"] and b["image_refs"]) and not bool(set(a["image_refs"]) & set(b["image_refs"])),
                               "mixed_title_diacritics_language_proxy": lambda a, b: title_has_vietnamese_diacritics(a) != title_has_vietnamese_diacritics(b)}.items():
            mask = np.array([predicate(listing[p["left_id"]], listing[p["right_id"]]) for p in pairs], dtype=bool)
            slices[key] = {"pairs": int(mask.sum()), "errors": int((yhat[mask] != labels[mask]).sum()), "known_positive": int(labels[mask].sum())}
        pair_report[name]["slices"] = slices
    protocols, predictions = {}, []
    for mode in ("cross_channel", "to_core_proxy"):
        for cohort in sorted({row["cohort"] for row in truth.values() if row["split"] == args.split}):
            scope = dataset_scope(bundle, args.split, cohort, mode)
            engine = Retriever(scope, index, text_encoder)
            baseline = engine.retrieve_all(20)
            key = mode+"/"+cohort
            protocols[key] = {"queries": len(scope.queries), "raw_pool_edges": sum(len(row["raw_pool_ids"]) for row in baseline),
                              "guarded_pool_edges": sum(len(row["candidate_pool_ids"]) for row in baseline), "retrieval_setup_seconds": engine.setup_seconds,
                              "retrieval_query_p95_ms": float(np.quantile(engine.query_seconds, .95)*1000) if engine.query_seconds else None}
            for ablation, missing_images, label in ((False, False, "guarded"), (True, False, "no_guard_research_only"), (False, True, "all_images_missing")):
                result, rows = evaluate_scope(scope, baseline, builder, images, models, truth, mode, cohort, ablation, missing_images)
                protocols[key][label] = result
                predictions.extend(rows)
    report = {"version": VERSION, "split": args.split, "source": bundle["manifest"]["source"], "protocol_sha256": args.trusted_protocol_sha,
              "registry_sha256": registry.digest, "m2_registry_sha256": frozen.digest, "dataset_logical_sha256": bundle["manifest"]["logical_sha256"],
              "pairs": pair_report, "bootstrap": bootstrap, "protocols": protocols, "audit": audit_counts, "missing_fallback_max_absolute_error": fallback_deltas,
              "predictions_logical_sha256": content_hash(predictions), "high_enabled": False, "automatic_approval": False,
              "image_encoder": {"encodes": image_encoder.encodes, "hits": image_encoder.hits, "seconds": image_encoder.seconds} if image_encoder else {"status": "NOT_CONFIGURED"},
              "cost": {"external_inference_calls": 0, "external_inference_charge_usd": 0, "local_compute_cost": "NOT_METERED; CPU wall time/RSS measured"},
              "limitations": ["H&M source catalog; generated channel text, labels and sizes", "Core is Shopify research proxy", "different views are not verified physical angles", "WDC NOT_RUN; independent two-person labels NOT_RUN", "test once protocol sealed; no test tuning"]}
    write_json(out/"evaluation-report.json", report)
    (out/"predictions.jsonl").write_text("".join(json.dumps(row, sort_keys=True)+"\n" for row in predictions), encoding="utf-8")
    report["predictions_file_sha256"] = sha_file(out/"predictions.jsonl")
    write_json(out/"evaluation-report.json", report)
    return report


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("train", "seal", "evaluate", "infer"):
        command = commands.add_parser(name)
        command.add_argument("--dataset", type=Path, required=True)
        command.add_argument("--out", type=Path, required=True)
        command.add_argument("--m2-artifact", type=Path, required=True)
        command.add_argument("--trusted-m2-sha", required=True)
        command.add_argument("--images-root", type=Path, required=True)
        command.add_argument("--image-model-dir", type=Path)
        command.add_argument("--image-cache", type=Path)
        if name == "train":
            command.add_argument("--m2-training", type=Path, required=True)
            command.add_argument("--trusted-training-sha", required=True)
        else:
            command.add_argument("--artifact", type=Path, required=True)
            command.add_argument("--trusted-registry-sha", required=True)
            command.add_argument("--index", type=Path, required=True)
            command.add_argument("--model-dir", type=Path)
            command.add_argument("--text-cache", type=Path)
        if name in {"evaluate", "infer"}:
            command.add_argument("--split", choices=("validation", "test"), default="validation")
            command.add_argument("--allow-heldout-test", action="store_true")
            command.add_argument("--protocol", type=Path)
            command.add_argument("--trusted-protocol-sha")
    args = parser.parse_args(argv)
    try:
        require(not args.image_model_dir or args.image_cache is not None, "image cache required with model")
        inputs = [value for key, value in vars(args).items() if key != "out" and isinstance(value, Path)]
        out = check_output(args.out, True, inputs)
        started = time.perf_counter()
        with PeakMemory() as memory:
            if args.command == "train":
                report = train(args, out)
            elif args.command == "seal":
                report = seal(args, out)
            else:
                report = evaluate(args, out, args.command == "infer")
        write_json(out/"run-performance.json", {"seconds": time.perf_counter()-started, "memory": memory.report})
        print(json.dumps({key: report[key] for key in ("version", "registry_sha256", "protocol_sha256", "split", "reload_max_absolute_error", "missing_fallback_max_absolute_error", "predictions_logical_sha256", "high_enabled") if key in report}, sort_keys=True))
        return 0
    except (DatasetError, OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"image experiment error: {error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
