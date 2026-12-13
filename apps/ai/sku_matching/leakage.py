"""Inspect feature values against private inventories without vectorizing metadata."""
import re
import unicodedata
from functools import lru_cache

from .io import require

UUID = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")
UUID_SEARCH = re.compile(r"(?=(?P<uuid>" + UUID.pattern + r"))")
HEX_RUN = re.compile(r"[0-9a-f]{64,}")
TOKENS = re.compile(r"[\w-]+")
NUMBERS = re.compile(r"\d{6,}")
MARKERS = ("file://", "read_path", "source_family_id", "variant_id", "article_id", "embedding_id")


def normalize(value):
    # Inspection only: never replace the stored SKU, GTIN, text or source path.
    return unicodedata.normalize("NFKC", value).casefold().replace("\\", "/")


def path_form(value):
    return re.sub(r"/{2,}", "/", normalize(value))


@lru_cache(maxsize=8)
def literal_pattern(values):
    return re.compile("|".join(re.escape(value) for value in sorted(values, key=lambda s: (-len(s), s)))) if values else None


class FeatureLeakageGuard:
    def __init__(self, identities, assets):
        identities = {normalize(value) for value in identities}
        self.uuid_ids = {value for value in identities if UUID.fullmatch(value)}
        structured = {value for value in identities - self.uuid_ids if not value.isdecimal()
                      and (len(value) >= 16 or any(char in value for char in "-_/ :"))}
        self.structured = literal_pattern(frozenset(structured))
        # Short/numeric source IDs retain token/digit-run semantics. A six-digit
        # source code occurring inside a legitimate longer GTIN is not proof of leakage.
        self.atomic_ids = identities - self.uuid_ids - structured
        self.hashes = set()
        paths = set()
        for asset in assets:
            self.hashes.update(normalize(asset[key]) for key in ("byte_sha256", "pixel_sha256"))
            paths.add(path_form(asset["read_path"]))
        self.paths = literal_pattern(frozenset(path for path in paths if path))

    def check(self, features):
        for value in features.values():
            if not isinstance(value, str):
                continue
            text = normalize(value)
            # Extract UUID candidates then do O(1) inventory lookups; avoid a
            # regex containing every listing/truth UUID or a per-ID substring loop.
            # Search overlaps: an unknown UUID may end inside a known private UUID.
            # Inventory fullmatch deliberately keeps the original consuming pattern.
            require(not any(match.group("uuid") in self.uuid_ids for match in UUID_SEARCH.finditer(text)),
                    "answer/source identity leaked into model features")
            require(self.structured is None or self.structured.search(text) is None,
                    "answer/source identity leaked into model features")
            tokens = set(TOKENS.findall(text)) | set(NUMBERS.findall(text))
            require(not tokens.intersection(self.atomic_ids), "answer/source identity leaked into model features")
            # Overlapping windows matter: hex prefixes/suffixes must not hide a
            # known 64-character digest behind a different first regex match.
            for match in HEX_RUN.finditer(text):
                run = match.group()
                require(not any(run[start:start + 64] in self.hashes for start in range(len(run) - 63)),
                        "private asset hash/path leaked into model features")
            require(self.paths is None or "/" not in text or self.paths.search(path_form(value)) is None,
                    "private asset hash/path leaked into model features")
            require(not any(marker in text for marker in MARKERS), "path/answer field leaked into model text")
