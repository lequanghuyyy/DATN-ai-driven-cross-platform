"""Explicit opt-in download of public pinned CLIP weights; never sends local data."""
import argparse
from pathlib import Path
import urllib.request

from .artifacts import check_output
from .image_features import PIN
from .io import require
from .pair_models import sha_file


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args(argv)
    out = check_output(args.out, True)
    out.mkdir(parents=True, exist_ok=True)
    for name, meta in PIN["files"].items():
        path = out/name
        path.parent.mkdir(parents=True, exist_ok=True)
        url = f"https://huggingface.co/{PIN['repo_id']}/resolve/{PIN['revision']}/{name}"
        with urllib.request.urlopen(url, timeout=120) as response, path.open("wb") as target:
            while chunk := response.read(1024*1024):
                target.write(chunk)
        require(path.stat().st_size == meta["bytes"] and sha_file(path) == meta["sha256"], "downloaded image encoder checksum mismatch")
    print("Public MIT CLIP ONNX weights verified against pinned revision and SHA-256.")


if __name__ == "__main__":
    main()
