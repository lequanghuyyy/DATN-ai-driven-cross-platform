"""Strict consumer of octoflow-sales/1.0.1; no model training or allocation side effects.

The existing 7-day forecast provider is deliberately not retargeted. This export
supplies the separate T02.3 24-hour feature/label pipeline.
"""
import hashlib
import json
from datetime import datetime, timedelta


def load_feed(raw: bytes, *, expected_sha256: str, shop_id: str,
              scope_digest: str, purpose: str = "label") -> dict:
    if hashlib.sha256(raw).hexdigest() != expected_sha256:
        raise ValueError("export hash mismatch")
    f = json.loads(raw)
    if (f["version"] != "octoflow-sales/1.0.1" or f["shop_id"] != shop_id
            or f["scope_digest"] != scope_digest or purpose not in {"label", "feature"}):
        raise ValueError("scope/version mismatch")
    def stamp(key):
        t = datetime.fromisoformat(f[key].replace("Z", "+00:00"))
        if t.utcoffset() != timedelta(0):
            raise ValueError("UTC required")
        return t
    t, end, asof, available = map(stamp, ["period_start", "period_end", "as_of", "label_available_at"])
    if end - t != timedelta(hours=24) or available - t != timedelta(hours=48):
        raise ValueError("24-hour target required")
    if f["state"] != "complete" or type(f["units"]) is not int or f["units"] < 0:
        raise ValueError("missing/quota/source evidence; retain existing policy")
    if purpose == "label" and (f["phase"] != "final" or asof != available):
        raise ValueError("provisional data cannot train labels")
    if asof > available or asof < t:
        raise ValueError("invalid knowledge cutoff")
    seen, rows, total = set(), [], 0
    for line in f["lines"]:
        if line["reason"]:
            continue
        key = (line["registry_id"], line["line_id"])
        if key in seen or not all(line[k] for k in ["mapping_key", "variant_id", "listing_id", "account_key", "channel_id"]):
            raise ValueError("duplicate/unmapped line")
        seen.add(key)
        if type(line["units"]) is not int or line["units"] < 0 or line["environment"] != "production":
            raise ValueError("invalid units/source")
        total += line["units"]
        rows.append(line)
    if total != f["units"]:
        raise ValueError("Orders line reconciliation mismatch")
    return {"target_hours": 24, "purpose": purpose, "units": total, "rows": rows,
            "period_start": f["period_start"], "as_of": f["as_of"],
            "sha256": expected_sha256, "scope_digest": scope_digest}
