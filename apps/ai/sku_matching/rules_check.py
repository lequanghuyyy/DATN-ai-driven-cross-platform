"""Read a local JSON diagnostic batch; print normalized evidence and gates."""
import argparse
import json
from pathlib import Path
import sys

from .rules import check_batch


def main():
    # Windows pipes may default to cp1252; evidence is an explicit UTF-8 protocol.
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", required=True, type=Path)
    args = parser.parse_args()
    try:
        report = check_batch(json.loads(args.input.read_text(encoding="utf-8")))
    except (OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"rule input error: {error}\n")
    print(json.dumps(report, ensure_ascii=False, sort_keys=True, allow_nan=False))


if __name__ == "__main__":
    main()
