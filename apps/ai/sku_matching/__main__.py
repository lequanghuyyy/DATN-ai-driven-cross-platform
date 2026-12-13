"""Run with: python -m sku_matching prepare|manifest|review-labels ..."""
import argparse
import json
from pathlib import Path

from .artifacts import load_bundle, save_bundle, check_output
from .dataset import prepare_catalog
from .external import prepare_wdc
from .io import DatasetError, load_catalog, load_articles, require, read_csv
from .labels import consensus


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    prepare = commands.add_parser("prepare")
    prepare.add_argument("--source", choices=("hm-local", "hm-original", "synthetic", "wdc"), required=True)
    prepare.add_argument("--catalog", type=Path)
    prepare.add_argument("--csv", type=Path)
    prepare.add_argument("--articles", type=Path)
    prepare.add_argument("--images-root", type=Path)
    prepare.add_argument("--train", type=Path)
    prepare.add_argument("--validation", type=Path)
    prepare.add_argument("--test", type=Path)
    prepare.add_argument("--limit-families", type=int)
    prepare.add_argument("--out", type=Path, required=True)
    prepare.add_argument("--seed", type=int, default=20261213)
    prepare.add_argument("--split", default="0.7,0.15,0.15")
    prepare.add_argument("--no-size-branch", action="store_true")
    manifest = commands.add_parser("manifest")
    manifest.add_argument("--dataset", type=Path, required=True)
    review = commands.add_parser("review-labels")
    review.add_argument("--reviews", type=Path, required=True, action="append")
    review.add_argument("--out", type=Path, required=True)
    args = parser.parse_args(argv)
    try:
        if args.command == "manifest":
            report = load_bundle(args.dataset)["manifest"]
        elif args.command == "review-labels":
            # Reviews may contain restricted text/notes; use the same ignored-output policy.
            out = check_output(args.out, True, args.reviews)
            reviews = []
            for path in args.reviews:
                reviews.extend(read_csv(path) if path.suffix.lower() == ".csv" else
                               [json.loads(line) for line in path.read_text(encoding="utf-8-sig").splitlines() if line.strip()])
            rows = consensus(reviews)
            out.mkdir(parents=True, exist_ok=True)
            (out / "consensus.jsonl").write_text("".join(json.dumps(row, sort_keys=True) + "\n" for row in rows), encoding="utf-8")
            report = {"pairs": len(rows), "fit_eligible": sum(row["fit_eligible"] for row in rows), "human_review_verified": "NOT_VERIFIED_BY_TOOL"}
        else:
            if args.source == "wdc":
                require(all((args.train, args.validation, args.test)), "WDC requires all three original split paths")
                require(args.split == "0.7,0.15,0.15", "--split cannot override WDC original splits")
                inputs = [args.train, args.validation, args.test]
                bundle = prepare_wdc(dict(zip(("train", "validation", "test"), inputs)), args.seed)
            else:
                if args.source == "hm-original":
                    require(args.articles is not None, "--articles required only for hm-original")
                    catalog, assets, audit = load_articles(args.articles, args.images_root, args.limit_families)
                    inputs = [args.articles]
                else:
                    require(args.catalog is not None, "--catalog required")
                    catalog, assets, audit = load_catalog(args.catalog, args.csv, args.images_root, "synthetic" if args.source == "synthetic" else "hm_local")
                    require(args.source != "synthetic" or all(str(p.get("source", "")).startswith("synthetic") for p in catalog), "synthetic mode requires explicitly synthetic source records")
                    inputs = [args.catalog] + ([args.csv] if args.csv else [])
                bundle = prepare_catalog(catalog, assets, audit, args.seed, tuple(float(x) for x in args.split.split(",")), not args.no_size_branch)
            if args.images_root:
                inputs.append(args.images_root)
            report = save_bundle(bundle, args.out, inputs)
        # Only aggregate report/hash; never dump source IDs, paths, text or labels here.
        print(json.dumps({key: report[key] for key in ("logical_sha256", "summary", "split", "validation", "pairs", "fit_eligible", "human_review_verified") if key in report}, ensure_ascii=False, sort_keys=True))
        return 0
    except (DatasetError, OSError, ValueError) as error:
        parser.exit(2, f"dataset error: {error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
