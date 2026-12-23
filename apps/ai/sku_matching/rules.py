"""Conservative identity gates; compatible evidence is never an approval command."""
from .normalization import FIELDS, NORMALIZATION_VERSION, REQUIRED_FIELDS, incompatible, normalize_snapshot, reliable

FIELD_NAMES = {"brand": "Thương hiệu", "model": "Model", "color": "Màu", "size": "Kích cỡ", "pack": "Quy cách", "gtin": "GTIN"}
REASONS_VI = {
    "COMBO_UNSUPPORTED": "Một listing phải tương ứng một đơn vị kho; combo chưa được hỗ trợ.",
    "DUPLICATE_CHANNEL": "Có nhiều listing cùng kênh trong một nhóm biến thể.",
    "DUPLICATE_LISTING": "Danh tính listing bị lặp trong nhóm.",
    "INVALID_IDENTITY": "Thiếu danh tính listing hoặc kênh không hợp lệ.",
    "EXTERNAL_SKU_MISSING": "Mã ngoài còn thiếu, cần xác minh trước khi kích hoạt.",
    "LISTING_KIND_UNVERIFIED": "Chưa xác minh listing bán một đơn vị hàng vật lý.",
    "GROUP_TOO_SMALL": "Nhóm cần ít nhất hai listing để đối chiếu.",
    "SIZE_SYSTEM_UNCOMPARABLE": "Khác hoặc chưa rõ hệ size; cần bảng quy đổi được xác minh.",
    "TITLE_OPTION_CONFLICT": "Tiêu đề mâu thuẫn với thuộc tính lựa chọn; cần xác minh nguồn.",
    "INVALID_GTIN": "GTIN sai độ dài, ký tự hoặc chữ số kiểm tra.",
}
for _field, _name in FIELD_NAMES.items():
    for _suffix, _message in {"CONFLICT": "đã xác minh khác nhau, chặn ghép.", "AMBIGUOUS": "còn mơ hồ, cần xác minh.", "UNVERIFIED": "chưa đủ bằng chứng xác minh.", "EVIDENCE_CONFLICT": "có bằng chứng nguồn đã xác minh mâu thuẫn."}.items():
        REASONS_VI[_field.upper() + "_" + _suffix] = _name + " " + _message
    REASONS_VI["REQUIRED_" + _field.upper() + "_MISSING"] = _name + " bắt buộc còn thiếu."


def snapshot_issues(normalized):
    codes, hard = set(), False
    raw = normalized["raw"]
    if not isinstance(raw.get("listing_id"), str) or not raw["listing_id"].strip() or raw.get("channel") not in {"core", "shopify", "woocommerce", "lazada", "tiki"}:
        codes.add("INVALID_IDENTITY")
        hard = True
    if not isinstance(raw.get("external_sku", ""), str) or not raw.get("external_sku", "").strip():
        codes.add("EXTERNAL_SKU_MISSING")
    if raw.get("listing_kind") in {"combo", "bundle"}:
        codes.add("COMBO_UNSUPPORTED")
        hard = True
    elif raw.get("listing_kind") != "single":
        codes.add("LISTING_KIND_UNVERIFIED")
    for field, result in normalized["fields"].items():
        values = [e["value"] for e in result["evidence"] if reliable(e, field)]
        if any(incompatible(field, a, b) for a in values for b in values):
            codes.add(field.upper() + "_EVIDENCE_CONFLICT")
            hard = True
        codes.update(w for w in result["warnings"] if w in REASONS_VI)
        if field == "pack" and any(e["state"] == "known" and int(e["value"]) != 1 for e in result["evidence"]):
            codes.add("COMBO_UNSUPPORTED")
            hard = True
    return codes, hard


def compare_pair(left, right, required_fields=REQUIRED_FIELDS):
    if not set(required_fields) <= set(FIELDS):
        raise ValueError("unknown required identity field")
    normalized = [normalize_snapshot(row) for row in (left, right)]
    issues = [snapshot_issues(row) for row in normalized]
    codes = issues[0][0] | issues[1][0]
    hard = issues[0][1] or issues[1][1]
    if left.get("listing_id") == right.get("listing_id"):
        codes.add("DUPLICATE_LISTING")
        hard = True
    if left.get("channel") == right.get("channel"):
        codes.add("DUPLICATE_CHANNEL")
        hard = True
    states = {}
    for field in FIELDS:
        a, b = (row["fields"][field] for row in normalized)
        reliable_a = [e["value"] for e in a["evidence"] if reliable(e, field)]
        reliable_b = [e["value"] for e in b["evidence"] if reliable(e, field)]
        code = ""
        if any(incompatible(field, x, y) for x in reliable_a for y in reliable_b):
            state, code, hard = "conflict", field.upper() + "_CONFLICT", True
        elif a["state"] == "missing" or b["state"] == "missing":
            state = "missing"
            if field in required_fields:
                code = "REQUIRED_" + field.upper() + "_MISSING"
        elif field == "size" and a["value"].partition(":")[0] != b["value"].partition(":")[0]:
            state, code = "ambiguous", "SIZE_SYSTEM_UNCOMPARABLE"
        elif a["state"] == b["state"] == "known" and a["value"] == b["value"] and a["trusted"] and b["trusted"]:
            state = "match"
        else:
            state = "ambiguous"
            code = field.upper() + ("_UNVERIFIED" if a["state"] == b["state"] == "known" and a["value"] == b["value"] else "_AMBIGUOUS")
        states[field] = state
        if code:
            codes.add(code)
    return {"version": NORMALIZATION_VERSION, "left_id": left.get("listing_id", ""), "right_id": right.get("listing_id", ""),
            "fields": states, "hard_conflict": hard, "requires_review": bool(codes) and not hard,
            "eligible": not codes, "reason_codes": sorted(codes)}


def compare_group(snapshots, required_fields=REQUIRED_FIELDS):
    if not set(required_fields) <= set(FIELDS):
        raise ValueError("unknown required identity field")
    # Every unordered pair, even if a previous edge was compatible or blocked.
    pairs = [compare_pair(left, right, required_fields) for i, left in enumerate(snapshots) for right in snapshots[i + 1:]]
    codes = {code for pair in pairs for code in pair["reason_codes"]}
    hard = any(pair["hard_conflict"] for pair in pairs)
    for snapshot in snapshots:
        local_codes, local_hard = snapshot_issues(normalize_snapshot(snapshot))
        codes.update(local_codes)
        hard |= local_hard
    if len(snapshots) < 2:
        codes.add("GROUP_TOO_SMALL")
    return {"version": NORMALIZATION_VERSION, "pairs": pairs, "hard_conflict": hard,
            "requires_review": bool(codes) and not hard, "eligible": not codes, "reason_codes": sorted(codes)}


def check_batch(document):
    """Local diagnostic input. Authorization/candidate scope belongs to Go task 15."""
    if document.get("version") != NORMALIZATION_VERSION:
        raise ValueError("unsupported normalization version")
    snapshots = document["snapshots"]
    required = document.get("required_fields", REQUIRED_FIELDS)
    if not set(required) <= set(FIELDS):
        raise ValueError("unknown required identity field")
    if any(len(ids) != 2 for ids in document.get("pairs", {}).values()):
        raise ValueError("pair requires exactly two IDs")
    return {"version": NORMALIZATION_VERSION,
            "normalizations": {key: normalize_snapshot(value)["fields"] for key, value in snapshots.items()},
            "pairs": {key: compare_pair(snapshots[ids[0]], snapshots[ids[1]], required) for key, ids in document.get("pairs", {}).items()},
            "groups": {key: compare_group([snapshots[item] for item in ids], required) for key, ids in document.get("groups", {}).items()}}
