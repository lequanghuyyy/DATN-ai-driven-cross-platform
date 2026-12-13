"""Offline fit/retrieve/evaluate commands; never uploads text or writes to shops/DB."""
import argparse
import json
from pathlib import Path
import sys
import time

from .artifacts import check_output, load_bundle
from .io import DatasetError, require
from .retrieval import Retriever
from .retrieval_contract import CandidateScope, CONFIG, RETRIEVAL_VERSION, content_hash
from .retrieval_evaluation import PeakMemory, dataset_scope, metric_summary, runtime_profile
from .retrieval_index import LexicalIndex, OnnxEncoder


def save_result(out, reports, predictions):
    # Reports are aggregate only; predictions contain private routing IDs/evidence.
    (out / "report.json").write_text(json.dumps(reports, sort_keys=True, indent=2, ensure_ascii=False, allow_nan=False) + "\n", encoding="utf-8")
    (out / "predictions.jsonl").write_text("".join(json.dumps(row, sort_keys=True, ensure_ascii=False, allow_nan=False) + "\n" for row in predictions), encoding="utf-8")


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    fit = commands.add_parser("fit")
    fit.add_argument("--dataset", type=Path, required=True)
    fit.add_argument("--out", type=Path, required=True)
    retrieve = commands.add_parser("retrieve")
    retrieve.add_argument("--input", type=Path, required=True)
    evaluate = commands.add_parser("evaluate")
    evaluate.add_argument("--dataset", type=Path, required=True)
    evaluate.add_argument("--split", choices=("train", "validation", "test"), default="validation")
    evaluate.add_argument("--allow-heldout-test", action="store_true")
    evaluate.add_argument("--modes", default="cross_channel,to_core_proxy")
    for command in (retrieve, evaluate):
        command.add_argument("--index", type=Path, required=True)
        command.add_argument("--out", type=Path, required=True)
        command.add_argument("--model-dir", type=Path)
        command.add_argument("--cache-dir", type=Path)
        command.add_argument("--k", type=int, default=20)
    args = parser.parse_args(argv)
    try:
        if args.command == "fit":
            bundle = load_bundle(args.dataset)
            out = check_output(args.out, True, [args.dataset])
            index = LexicalIndex.fit(bundle)
            index.save(out)
            print(json.dumps({"version": RETRIEVAL_VERSION, "fit_split": "train", "fit_documents": index.state["fit_documents"], "index_sha256": index.fingerprint}))
            return 0
        require(1 <= args.k <= 100, "K must be in 1..100")
        require(args.command != "evaluate" or args.k >= 20, "evaluation Recall@20 requires K >= 20")
        inputs = [args.index] + ([args.model_dir] if args.model_dir else []) + ([args.cache_dir] if args.cache_dir else [])
        inputs.append(args.input if args.command == "retrieve" else args.dataset)
        out = check_output(args.out, True, inputs)
        started = time.perf_counter()
        all_predictions, reports, timings = [], {}, {}
        with PeakMemory() as memory:
            encoder = OnnxEncoder(args.model_dir, args.cache_dir)
            if args.command == "retrieve":
                scope = CandidateScope(json.loads(args.input.read_text(encoding="utf-8")))
                index = LexicalIndex.load(args.index)
                engine = Retriever(scope, index, encoder)
                all_predictions = engine.retrieve_all(args.k)
                reports = {"queries": len(all_predictions), "scope_sha256": scope.fingerprint, "model_status": engine.model_status}
                timings["scope"] = runtime_profile(engine)
            else:
                require(args.split != "test" or args.allow_heldout_test, "held-out test requires explicit --allow-heldout-test after config freeze")
                modes = args.modes.split(",")
                require(bool(modes) and len(modes) == len(set(modes)) and set(modes) <= {"cross_channel", "to_core_proxy"}, "invalid evaluation mode")
                bundle = load_bundle(args.dataset)
                require(bundle["manifest"]["source"] in {"hm_local", "synthetic"}, "retrieval benchmark requires complete local catalog pools; WDC paired data is not a full retrieval pool")
                index = LexicalIndex.load(args.index, bundle["manifest"]["logical_sha256"])
                truth = {row["listing_id"]: row for row in bundle["truth"]}
                for mode in modes:
                    for cohort in sorted({row["cohort"] for row in bundle["truth"] if row["split"] == args.split}):
                        scope = dataset_scope(bundle, args.split, cohort, mode)
                        engine = Retriever(scope, index, encoder)
                        predictions = engine.retrieve_all(args.k)
                        key = mode + "/" + cohort
                        reports[key] = metric_summary(scope, predictions, truth)
                        timings[key] = runtime_profile(engine)
                        all_predictions.extend({"protocol": key, **row} for row in predictions)
                reports = {"dataset_logical_sha256": bundle["manifest"]["logical_sha256"], "split": args.split, "protocols": reports,
                           "core_proxy": "Shopify listings assigned Core target role only in research view; no real Core dataset or changes to source listings"}
            predictions_hash = content_hash(all_predictions)
        result = {"version": RETRIEVAL_VERSION, "config": CONFIG | {"k": args.k}, "index_sha256": index.fingerprint,
                  "model": {"status": encoder.status, "pin_sha256": encoder.fingerprint, "revision": encoder.pin["revision"], "variant": encoder.pin["variant"],
                            "runtime_versions": encoder.runtime_versions,
                            "encode_seconds": encoder.encode_seconds, "cache_hits": encoder.cache_hits, "cache_rebuilds": encoder.cache_rebuilds},
                  "report": reports, "performance": {"protocols": timings, "memory": memory.report, "total_seconds": time.perf_counter() - started},
                  "predictions_logical_sha256": predictions_hash, "automatic_approval": False}
        out.mkdir(parents=True, exist_ok=True)
        save_result(out, result, all_predictions)
        print(json.dumps({key: result[key] for key in ("version", "predictions_logical_sha256", "model", "performance")}, ensure_ascii=False, sort_keys=True))
        return 0
    except (DatasetError, OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"retrieval error: {error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
