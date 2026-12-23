"""Versioned identity evidence; never rewrite external identifiers or raw values."""
import copy
import re
import unicodedata

NORMALIZATION_VERSION = "1.0.1"
FIELDS = ("brand", "model", "color", "size", "pack", "gtin")
REQUIRED_FIELDS = ("color", "size", "pack")
SOURCES = {"manual": 4, "option": 3, "catalog": 2, "title": 1, "description": 0}
TRUSTED_SOURCES = {"manual", "option", "catalog"}


def text(value):
    value = unicodedata.normalize("NFKC", value).casefold()
    return " ".join("".join(c if c.isalnum() or unicodedata.category(c).startswith("M") else " " for c in value).split())


def literal_text(value):
    """Normalize Unicode/case/space while retaining model and quantity syntax."""
    return " ".join(unicodedata.normalize("NFKC", value).casefold().split())


ALIASES = {
    "brand": "brand", "thương hiệu": "brand", "thuong hieu": "brand", "nhãn hiệu": "brand",
    "model": "model", "mẫu mã": "model", "mau ma": "model", "mã mẫu": "model",
    "color": "color", "colour": "color", "màu": "color", "màu sắc": "color", "mau sac": "color",
    "size": "size", "kích cỡ": "size", "kich co": "size", "kích thước": "size", "cỡ": "size",
    "pack": "pack", "pack size": "pack", "quy cách": "pack", "quy cach": "pack", "số lượng gói": "pack",
    "gtin": "gtin", "ean": "gtin", "upc": "gtin", "barcode": "gtin", "mã vạch": "gtin",
}
COLORS = {alias: color for color, aliases in {
    "white": ("white", "trắng", "trang"), "cream": ("cream", "kem"), "beige": ("beige", "be"),
    "navy": ("navy", "navy blue", "xanh navy", "xanh than", "xanh dương đậm"),
    "black": ("black", "đen", "den"), "red": ("red", "đỏ", "do"),
    "blue": ("blue", "xanh dương"), "green": ("green", "xanh lá"),
}.items() for alias in aliases}
SYSTEMS = {"eu": "eu", "us": "us", "uk": "uk", "cm": "cm", "alpha": "alpha", "int": "alpha",
           "intl": "alpha", "international": "alpha", "one size": "one_size"}


def scalar(field, attribute):
    raw = attribute.get("raw", "")
    if field in {"model", "pack"}:
        # Punctuation may distinguish a model or negate/fractionate a quantity.
        value = literal_text(raw)
        if not value:
            return "", "missing"
        if field == "model":
            return value, "known"
        for pattern in (r"([0-9]+)(?: chiếc| cái| pcs?| pieces?| units?)?", r"pack of ([0-9]+)", r"gói ([0-9]+) chiếc"):
            match = re.fullmatch(pattern, value)
            if match and 0 < int(match[1]) <= 1000000:
                return str(int(match[1])), "known"
        return value, "ambiguous"
    value = text(raw)
    if not value:
        return "", "missing"
    if field == "brand":
        return value, "known"
    if field == "color":
        return COLORS.get(value, value), "known" if value in COLORS else "ambiguous"
    if field == "gtin":
        digits = re.sub(r"[\s-]", "", unicodedata.normalize("NFKC", raw))
        valid = bool(re.fullmatch(r"[0-9]{8}|[0-9]{12,14}", digits))
        valid = valid and sum(int(c) * (3 if i % 2 == 0 else 1) for i, c in enumerate(digits[::-1][1:])) % 10 == (-int(digits[-1])) % 10
        return digits.zfill(14) if valid else digits, "known" if valid else "ambiguous"
    # Preserve a decimal size before punctuation folding.
    size = unicodedata.normalize("NFKC", raw).casefold().strip().replace(",", ".")
    size = re.sub(r"^(?:size|cỡ|co)\s*[:=-]?\s*", "", size)
    if text(size) in {"free", "free size", "freesize", "one size", "onesize"}:
        if text(size) in {"one size", "onesize"} and attribute.get("size_state") == "verified" and SYSTEMS.get(text(attribute.get("system", ""))) == "one_size":
            return "one_size:one", "known"
        return "convention:free", "ambiguous"
    raw_system = text(attribute.get("system", ""))
    system = SYSTEMS.get(raw_system, "")
    if raw_system and not system:
        return value, "ambiguous"
    prefix = re.fullmatch(r"(eu|us|uk|cm)\s*[-:]?\s*([0-9]+(?:\.[0-9]+)?)", size)
    if prefix:
        if system and system != prefix[1]:
            return value, "ambiguous"
        system, size = prefix[1], prefix[2]
    if size in {"xxs", "xs", "s", "m", "l", "xl", "xxl", "xxxl"}:
        return ("alpha:" + size, "known") if system in {"", "alpha"} else (value, "ambiguous")
    if re.fullmatch(r"[0-9]+(?:\.[0-9]+)?", size) and system in {"eu", "us", "uk", "cm"}:
        whole, _, fraction = size.partition(".")
        number = str(int(whole)) + (("." + fraction.rstrip("0")) if fraction.rstrip("0") else "")
        if int(whole) > 0:
            return system + ":" + number, "known"
    return value, "ambiguous"


def title_attributes(title):
    """Only explicit size markers and whole known color phrases; no model guessing."""
    folded = " " + text(title) + " "
    found = []
    occupied = []
    # Longest aliases first, so navy blue is not also interpreted as blue.
    for alias in sorted(COLORS, key=lambda item: (-len(item), item)):
        if alias in {"be", "do", "den", "trang"}:
            continue
        for match in re.finditer(r"(?<!\w)" + re.escape(alias) + r"(?!\w)", folded):
            if any(match.start() < end and start < match.end() for start, end in occupied):
                continue
            occupied.append(match.span())
            found.append({"name": "color", "raw": alias, "source": "title", "verified": False})
    for match in re.finditer(r"(?<!\w)(?:(?:size|cỡ|co)(?:\s*[:=]\s*|\s+)((?:(?:eu|us|uk|cm)\s*[-:]?\s*)?(?:[0-9]+(?:[.,][0-9]+)?|xxxl|xxl|xxs|xl|xs|s|m|l|free|one size))|((?:eu|us|uk|cm)\s*[-:]?\s*[0-9]+(?:[.,][0-9]+)?))(?!\w)", literal_text(title)):
        found.append({"name": "size", "raw": match[1] or match[2], "source": "title", "verified": False})
    return found


def reliable(evidence, field):
    return (evidence["state"] == "known" and evidence["verified"] and evidence["source"] in TRUSTED_SOURCES
            and (field != "size" or evidence["size_state"] == "verified"))


def incompatible(field, left, right):
    return left != right and (field != "size" or left.partition(":")[0] == right.partition(":")[0])


def normalize_snapshot(snapshot):
    if not isinstance(snapshot, dict) or not isinstance(snapshot.get("attributes", []), list):
        raise ValueError("snapshot/attributes must be an object/list")
    if not all(isinstance(snapshot.get(key, ""), str) for key in ("listing_id", "channel", "external_sku", "title", "listing_kind")):
        raise ValueError("snapshot identity/title/kind must be strings")
    fields = {}
    attributes = snapshot.get("attributes", []) + title_attributes(snapshot.get("title", ""))
    for field in FIELDS:
        evidence = []
        for item in attributes:
            if not isinstance(item, dict) or not all(isinstance(item.get(key, ""), str) for key in ("name", "raw", "source", "system", "size_state")) or type(item.get("verified", False)) is not bool:
                raise ValueError("attribute has invalid scalar types")
            if ALIASES.get(text(item.get("name", ""))) != field:
                continue
            value, state = scalar(field, item)
            evidence.append({key: item.get(key, False if key == "verified" else "") for key in ("name", "raw", "source", "verified", "system", "size_state")} | {"value": value, "state": state})
        evidence.sort(key=lambda e: (-SOURCES.get(e["source"], -1), e["raw"], e["name"], e["system"], e["size_state"], e["verified"]))
        present = [e for e in evidence if e["state"] != "missing"]
        state, value, trusted = "missing", "", False
        warnings = []
        if present:
            value, state = present[0]["value"], present[0]["state"]
            values = {e["value"] for e in present}
            if len(values) > 1 or any(e["state"] == "ambiguous" for e in present):
                state = "ambiguous"
            if len(values) > 1:
                warnings.append("ATTRIBUTE_EVIDENCE_CONFLICT")
                if any(e["source"] == "title" for e in present) and any(e["source"] == "option" for e in present):
                    warnings.append("TITLE_OPTION_CONFLICT")
            if field == "gtin" and any(e["state"] == "ambiguous" for e in present):
                warnings.append("INVALID_GTIN")
            trusted = state == "known" and any(e["value"] == value and reliable(e, field) for e in present)
        fields[field] = {"state": state, "value": value, "trusted": trusted, "evidence": evidence, "warnings": warnings}
    return {"version": NORMALIZATION_VERSION, "raw": copy.deepcopy(snapshot), "fields": fields}
