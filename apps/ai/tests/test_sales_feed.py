import hashlib
import json
import pytest
from sales_feed import load_feed


def fixture():
    return dict(version="octoflow-sales/1.0.1", shop_id="shop", scope_digest="scope",
                period_start="2026-12-01T00:00:00Z", period_end="2026-12-02T00:00:00Z",
                as_of="2026-12-03T00:00:00Z", label_available_at="2026-12-03T00:00:00Z",
                phase="final", state="complete", units=2, lines=[dict(
                    registry_id="order", line_id="line", mapping_key="mapA1", variant_id="core",
                    listing_id="listing", account_key="seller", channel_id="woo", units=2,
                    environment="production", reason="")])


def load(f, **kw):
    raw = json.dumps(f).encode()
    return load_feed(raw, expected_sha256=hashlib.sha256(raw).hexdigest(), shop_id="shop", scope_digest="scope", **kw)


def test_sales_consumer_units_not_money():
    f = fixture(); f["total_amount"] = "99999999"
    assert load(f)["units"] == 2


@pytest.mark.parametrize("case", ["missing", "quota", "provisional", "scope", "duplicate", "wrong_sum", "float", "target7", "old_version"])
def test_sales_consumer_rejects_unsafe(case):
    f = fixture()
    if case in {"missing", "quota"}: f["state"] = case; f["units"] = None
    if case == "provisional": f["phase"] = "provisional"
    if case == "old_version": f["version"] = "octoflow-sales/1"
    if case == "scope": f["shop_id"] = "different"
    if case == "duplicate": f["lines"] *= 2
    if case == "wrong_sum": f["units"] = 3
    if case == "float": f["units"] = 2.0
    if case == "target7": f["period_end"] = "2026-12-08T00:00:00Z"
    with pytest.raises(ValueError): load(f)


def test_go_export_roundtrip():
    import os
    from pathlib import Path
    target = os.environ.get("SALES_FEED_FIXTURE_OUT")
    if not target:
        pytest.skip("Requires private DB golden export")
    raw = Path(target).read_bytes()
    f = json.loads(raw)
    result = load_feed(raw, expected_sha256=hashlib.sha256(raw).hexdigest(),
                       shop_id=f["shop_id"], scope_digest=f["scope_digest"])
    assert result["units"] == 3
    assert len(result["rows"]) == 1


def test_go_empty_order_seal_is_not_a_zero_label():
    import os
    from pathlib import Path
    path = os.environ.get("SALES_FEED_EMPTY_OUT")
    if not path:
        pytest.skip("Requires R1 DB sealed export")
    raw = Path(path).read_bytes()
    f = json.loads(raw)
    assert f["state"] == "missing" and f["units"] is None
    with pytest.raises(ValueError, match="missing/quota/source"):
        load_feed(raw, expected_sha256=hashlib.sha256(raw).hexdigest(),
                  shop_id=f["shop_id"], scope_digest=f["scope_digest"])
