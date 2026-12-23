"""Convert the Go probe log to a table. Fail on missing cases or unsuccessful tests."""

import csv
import re
import sys
from pathlib import Path


def extract(source, dest):
    text = source.read_text(encoding="utf-8-sig")
    pattern = (
        r"RQ1 (EX\d\d) cycle=(\d+) n=(\d+) channels=(\d+) calls=(\d+) "
        r"reads=(\d+) ms=([\d.]+) timedOut=(true|false)"
    )
    data = re.findall(pattern, text)
    expected = {(f"EX0{i}", str(j)) for i in range(1, 7) for j in range(1, 4)}
    if len(data) != 18 or {(v[0], v[1]) for v in data} != expected:
        raise ValueError("Need exactly three cycles for each of EX01..EX06")
    if "--- PASS: TestRQ1Step " not in text or "--- FAIL" in text:
        raise ValueError("The integration test did not pass")
    with dest.open("w", encoding="utf-8-sig", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(
            [
                "case",
                "cycle",
                "sku",
                "channels",
                "adapter_calls",
                "successful_reads",
                "elapsed_ms",
                "timeout",
                "fully_read_skus",
                "at_least_one_read_skus",
            ]
        )
        for row in data:
            c, n = int(row[3]), int(row[5])
            writer.writerow([*row, n // c, (n + c - 1) // c])
    for case in sorted({r[0] for r in data}):
        sub = [r for r in data if r[0] == case]
        print(case, [int(r[5]) for r in sub], sum(r[7] == "true" for r in sub))


if __name__ == "__main__":
    extract(Path(sys.argv[1]), Path(sys.argv[2]))
