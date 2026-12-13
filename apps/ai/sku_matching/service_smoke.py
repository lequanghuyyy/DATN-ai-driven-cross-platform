"""Loopback HTTP smoke/benchmark of a temporary isolated service, no public port."""
import argparse
import json
import math
import os
from pathlib import Path
import socket
import statistics
import subprocess
import sys
import time
import urllib.error
import urllib.request


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--fixture", type=Path, required=True)
    parser.add_argument("--requests", type=int, default=30)
    parser.add_argument("--expect-ready", action="store_true")
    args = parser.parse_args(argv)
    if not 2 <= args.requests <= 100:
        parser.error("requests must be 2..100")
    key = os.environ["SKU_MATCHER_API_KEY"]
    payload = args.fixture.read_bytes()
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    command = [sys.executable, "-m", "uvicorn", "sku_matching.serve:app", "--host", "127.0.0.1", "--port", str(port), "--workers", "1", "--no-access-log", "--limit-concurrency", "32"]
    flags = subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0
    started = time.perf_counter()
    process = subprocess.Popen(command, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, creationflags=flags)
    base = f"http://127.0.0.1:{port}"
    def get(path):
        with urllib.request.urlopen(base+path, timeout=3) as response:
            return json.load(response)
    try:
        end = time.monotonic()+60
        while time.monotonic() < end:
            if process.poll() is not None:
                raise RuntimeError("temporary HTTP service failed to start")
            try:
                health = get("/ready")
                break
            except (OSError, urllib.error.HTTPError):
                time.sleep(.05)
        else:
            raise RuntimeError("service readiness timeout")
        startup_seconds = time.perf_counter()-started
        assert health["service"] == "sku-matching"
        assert health["ml_ready"] is args.expect_ready
        latencies, bodies = [], []
        for _ in range(args.requests):
            request = urllib.request.Request(base+"/internal/sku-matching/match", data=payload,
                    headers={"Content-Type": "application/json", "X-Matcher-Key": key})
            tick = time.perf_counter()
            with urllib.request.urlopen(request, timeout=25) as response:
                bodies.append(json.load(response))
            latencies.append(time.perf_counter()-tick)
        assert all(value == bodies[0] for value in bodies)
        assert bodies[0]["high_enabled"] is False and bodies[0]["automatic_approval"] is False
        assert bodies[0]["status"] == ("ok" if args.expect_ready else "degraded")
        assert bodies[0]["results"][0]["blocked_candidates"]
        health = get("/health")
        assert health["model_load_count"] == 1 and health["completed_requests"] == args.requests
        candidate = bodies[0]["results"][0]["candidates"][0]
        print(json.dumps({"status": "PASS", "transport": "real HTTP loopback, no public port", "requests": args.requests,
            "ml_ready": health["ml_ready"], "method": candidate["method"], "score_kind": candidate["score_kind"], "high_enabled": False,
            "stable_response": True, "model_load_count": health["model_load_count"], "startup_seconds": startup_seconds,
            "p95_http_ms": sorted(latencies)[math.ceil(.95*len(latencies))-1]*1000,
            "mean_http_ms": statistics.mean(latencies)*1000, "requests_per_second": len(latencies)/sum(latencies),
            "worker_peak_rss_mib": health["worker_peak_rss_mib"], "limits": health["limits"]}, sort_keys=True))
    finally:
        process.terminate()
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            process.kill(); process.wait(timeout=5)
        if process.stderr is not None:
            process.stderr.close()


if __name__ == "__main__":
    main()
