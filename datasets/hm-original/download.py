"""Fetch the pinned H&M files into the forecasting cache or verify them offline."""

import argparse
import json
import runpy
from pathlib import Path

HERE = Path(__file__).resolve().parent
FORECAST = HERE.parents[1] / "docs/ai/forecast/hm_full"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="Verify local files only")
    args = parser.parse_args()

    manifest = json.loads((HERE / "source.json").read_bytes())
    # Reuse the existing downloader without running its manifest-refresh step.
    loader = runpy.run_path(str(FORECAST / "download.py"))
    if (manifest != json.loads((FORECAST / "source.json").read_bytes())
            or manifest["dataset"] != loader["DATASET"]
            or manifest["revision"] != loader["REV"]):
        raise SystemExit("Dataset metadata differs from the forecasting configuration")

    cache = loader["CACHE"].resolve()
    failures = []
    for item in manifest["files"]:
        path = (cache / item["name"]).resolve()
        if not path.is_relative_to(cache):
            raise SystemExit("Dataset path outside cache")
        if not args.check:
            loader["fetch"](item)
        if (not path.is_file() or path.stat().st_size != item["bytes"]
                or loader["digest"](path) != item["sha256"]):
            failures.append(item["name"])
    if failures:
        raise SystemExit("Missing or invalid files: " + ", ".join(failures))
    print(f"Verified {len(manifest['files'])} files in {cache}")


if __name__ == "__main__":
    main()
