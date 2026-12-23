"""Minimal internal matcher wire contract. No external IDs, orders, paths or URLs."""
import hashlib
import json
import re
from typing import Annotated, Literal

from pydantic import BaseModel, ConfigDict, Field, StringConstraints, model_validator

VERSION = "1.0.0"
FROZEN_M2_SHA = "19f57df088f5045f2449103be0e21e89c798e5999ecb71c0f14e1a85643c3f7d"
MAX_BATCH, MAX_SNAPSHOTS, MAX_CANDIDATES, MAX_PAIRS = 16, 256, 128, 2048
MAX_BODY_BYTES, MAX_RESPONSE_BYTES = 262144, 2097152
Identifier = Annotated[str, StringConstraints(strict=True, min_length=1, max_length=128, pattern=r"^[A-Za-z0-9][A-Za-z0-9._:-]*$")]
Digest = Annotated[str, StringConstraints(strict=True, pattern=r"^[0-9a-f]{64}$")]
Revision = Annotated[str, StringConstraints(strict=True, min_length=1, max_length=20, pattern=r"^[1-9][0-9]*$")]
Text = Annotated[str, StringConstraints(strict=True, max_length=128)]
Channel = Literal["core", "shopify", "woocommerce", "lazada", "tiki"]


def canonical_digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"), allow_nan=False).encode()).hexdigest()


class Closed(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True, allow_inf_nan=False)


class Features(Closed):
    title: Annotated[str, StringConstraints(max_length=256)] | None
    description: Annotated[str, StringConstraints(max_length=1024)] | None
    brand: Text | None
    category: Text | None
    color: Text | None
    size: Text | None
    size_state: Literal["verified", "synthetic", "unknown", "missing", "convention", "source", "free_convention"] | None
    size_system: Text | None
    sku: Text | None
    model: Text | None
    pack: int | None = Field(ge=1, le=1000000)
    gtin: Text | None

    @model_validator(mode="after")
    def filtered_text(self):
        # Go must strip PII before transport. Reject obvious accidental forwarding;
        # this is not a claim that arbitrary prose can be proven PII-free.
        for value in self.model_dump().values():
            if not isinstance(value, str):
                continue
            # Avoid retrying an unanchored scheme/email regex at every position
            # of a long valid word. Keep validation linear for bounded large batches.
            forbidden = "://" in value or re.search(r"(?:file:|data:|[a-z]:[\\/]|\\\\|(?:^|\s)\.{1,2}[\\/]|/etc/|/home/|/users/|bearer\s|access_token|refresh_token|api[_-]?key|password|(?:phone|sđt|sdt|email)\s*[:=])", value, re.I)
            email = "@" in value and re.search(r"(?<![\w.+-])[\w.+-]+@[\w.-]+\.[a-z]{2,}", value, re.I)
            if forbidden or email:
                raise ValueError("product metadata must exclude PII, credentials, paths and URLs")
        return self


class Evidence(Closed):
    source: Literal["manual", "option", "catalog", "title", "description"]
    verified: bool


class ProcessedImage(Closed):
    # M2 uses no image feature. Only a preprocessing result/absence is forwarded;
    # there is no URL/path/remote reference resolver or image download facility.
    state: Literal["processed", "missing", "error"]
    level: Literal["parent", "variant", "unknown"]
    content_sha256: Digest | None = None


class Connection(Closed):
    connection_id: Identifier
    channel: Channel
    generation: Revision


class Snapshot(Closed):
    snapshot_id: Identifier
    snapshot_digest: Digest
    connection_id: Identifier
    connection_generation: Revision
    channel: Channel
    listing_kind: Literal["single", "combo", "bundle", "unknown"]
    features: Features
    attribute_sources: dict[Literal["brand", "model", "color", "size", "pack", "gtin"], Evidence]
    image: ProcessedImage = Field(default_factory=lambda: ProcessedImage(state="missing", level="unknown"))


class CandidateScope(Closed):
    source_snapshot_id: Identifier
    candidate_ids: list[Identifier] = Field(max_length=MAX_CANDIDATES)


class MatchRequest(Closed):
    schema_version: Literal[VERSION]
    request_id: Identifier
    shop_id: Identifier
    session_id: Identifier
    session_revision: Revision
    mode: Literal["cross_channel", "to_core"]
    connections: list[Connection] = Field(min_length=1, max_length=8)
    snapshots: list[Snapshot] = Field(min_length=1, max_length=MAX_SNAPSHOTS)
    candidate_scopes: list[CandidateScope] = Field(min_length=1, max_length=MAX_BATCH)
    verified_snapshot_ids: list[Identifier] = Field(max_length=MAX_SNAPSHOTS)
    top_k: int = Field(default=5, ge=3, le=5)

    @model_validator(mode="after")
    def scope_valid(self):
        connections = {row.connection_id: row for row in self.connections}
        records = {row.snapshot_id: row for row in self.snapshots}
        if len(connections) != len(self.connections) or len(records) != len(self.snapshots):
            raise ValueError("duplicate connection/snapshot identity")
        if len(set(self.verified_snapshot_ids)) != len(self.verified_snapshot_ids) or not set(self.verified_snapshot_ids) <= records.keys():
            raise ValueError("invalid verified scope")
        sources = [row.source_snapshot_id for row in self.candidate_scopes]
        if len(set(sources)) != len(sources) or not set(sources) <= records.keys() or set(sources) & set(self.verified_snapshot_ids):
            raise ValueError("invalid/verified source scope")
        for row in self.snapshots:
            conn = connections.get(row.connection_id)
            if conn is None or conn.generation != row.connection_generation or conn.channel != row.channel:
                raise ValueError("connection/channel/generation mismatch")
        for scope in self.candidate_scopes:
            ids = scope.candidate_ids
            if len(ids) != len(set(ids)) or not set(ids) <= records.keys():
                raise ValueError("candidate outside snapshot scope or duplicated")
            if scope.source_snapshot_id in ids or set(ids) & set(self.verified_snapshot_ids):
                raise ValueError("self/verified candidate is not rankable")
            if self.mode == "to_core" and (records[scope.source_snapshot_id].channel == "core" or any(records[key].channel != "core" for key in ids)):
                raise ValueError("to_core requires external sources and explicit Core targets")
        if sum(len(row.candidate_ids) for row in self.candidate_scopes) > MAX_PAIRS:
            raise ValueError("too many pairs")
        from .leakage import FeatureLeakageGuard
        private = set(records) | set(connections) | {self.shop_id, self.session_id, self.request_id}
        image_hashes = [{"byte_sha256": row.image.content_sha256, "pixel_sha256": row.image.content_sha256, "read_path": ""}
                        for row in self.snapshots if row.image.content_sha256]
        guard = FeatureLeakageGuard({value for value in private if len(value) >= 6}, image_hashes)
        for snapshot in self.snapshots:
            guard.check(snapshot.features.model_dump())
        return self


class Candidate(Closed):
    candidate_id: Identifier
    candidate_snapshot_digest: Digest
    rank: int = Field(ge=1, le=5)
    method: Literal["M2b", "EXACT_SKU_RULES"]
    score: float = Field(ge=0, le=1)
    score_kind: Literal["calibrated_sampled_pair_probability", "similarity_not_probability"]
    reason_codes: list[Text] = Field(max_length=32)
    model_version: str | None
    requires_review: Literal[True]


class BlockedCandidate(Closed):
    candidate_id: Identifier
    candidate_snapshot_digest: Digest
    reason_codes: list[Text] = Field(min_length=1, max_length=32)


class MatchResult(Closed):
    source_snapshot_id: Identifier
    source_snapshot_digest: Digest
    candidate_scope_digest: Digest
    outcome: Literal["CANDIDATES", "NO_CANDIDATES", "AI_UNAVAILABLE"]
    review_state: Literal["REVIEW_REQUIRED", "MANUAL_REQUIRED"]
    requires_review: Literal[True]
    candidates: list[Candidate] = Field(max_length=5)
    blocked_candidates: list[BlockedCandidate] = Field(max_length=MAX_CANDIDATES)
    reason_codes: list[Text] = Field(max_length=32)

    @model_validator(mode="after")
    def outcome_consistent(self):
        if (self.outcome == "CANDIDATES") != bool(self.candidates):
            raise ValueError("outcome/candidate list mismatch")
        if self.outcome != "CANDIDATES" and self.review_state != "MANUAL_REQUIRED":
            raise ValueError("empty result requires manual handling")
        return self


class MatchResponse(Closed):
    schema_version: Literal[VERSION]
    request_id: Identifier
    input_digest: Digest
    status: Literal["ok", "degraded"]
    model_version: str | None
    model_registry_sha256: Digest | None
    high_enabled: Literal[False]
    automatic_approval: Literal[False]
    results: list[MatchResult] = Field(min_length=1, max_length=MAX_BATCH)


class ErrorDetail(Closed):
    code: Text
    retryable: bool
    manual_required: Literal[True]


class ErrorResponse(Closed):
    schema_version: Literal[VERSION] = VERSION
    error: ErrorDetail


def error_body(code, retryable=False):
    return ErrorResponse(error=ErrorDetail(code=code, retryable=retryable, manual_required=True)).model_dump()


def validate_response(data, request):
    response = MatchResponse.model_validate(data)
    if response.status == "ok":
        if response.model_version != "M2b/1.0.0" or response.model_registry_sha256 != FROZEN_M2_SHA:
            raise ValueError("response model identity mismatch")
    elif response.model_version is not None or response.model_registry_sha256 is not None:
        raise ValueError("fallback must not claim a model probability")
    if response.request_id != request.request_id or response.input_digest != canonical_digest(request.model_dump()):
        raise ValueError("response request binding mismatch")
    snapshots = {row.snapshot_id: row for row in request.snapshots}
    scopes = {row.source_snapshot_id: row for row in request.candidate_scopes}
    if len(response.results) != len(scopes) or {row.source_snapshot_id for row in response.results} != set(scopes):
        raise ValueError("response source coverage mismatch")
    for result in response.results:
        scope = scopes[result.source_snapshot_id]
        if result.source_snapshot_digest != snapshots[result.source_snapshot_id].snapshot_digest or result.candidate_scope_digest != canonical_digest(sorted(scope.candidate_ids)):
            raise ValueError("response source/scope digest mismatch")
        all_ids = [row.candidate_id for row in result.candidates+result.blocked_candidates]
        if len(all_ids) != len(set(all_ids)) or not set(all_ids) <= set(scope.candidate_ids) or len(result.candidates) > request.top_k:
            raise ValueError("response outside candidate scope")
        eligible = len(scope.candidate_ids)-len(result.blocked_candidates)
        expected_outcome = "CANDIDATES" if result.candidates else "AI_UNAVAILABLE" if response.status == "degraded" and eligible else "NO_CANDIDATES"
        if result.outcome != expected_outcome or (response.status == "ok" and eligible and not result.candidates):
            raise ValueError("outcome/status/eligible scope mismatch")
        if response.status == "degraded" and result.review_state != "MANUAL_REQUIRED":
            raise ValueError("fallback requires manual handling")
        scope_reasons = set(result.reason_codes) & {"NO_ALLOWED_CANDIDATES", "ALL_CANDIDATES_BLOCKED"}
        expected_reasons = {"NO_ALLOWED_CANDIDATES"} if not scope.candidate_ids else {"ALL_CANDIDATES_BLOCKED"} if not eligible else set()
        if scope_reasons != expected_reasons:
            raise ValueError("outcome/scope reason mismatch")
        for rank, candidate in enumerate(result.candidates, 1):
            if candidate.rank != rank:
                raise ValueError("response rank mismatch")
            if response.status == "ok":
                if candidate.method != "M2b" or candidate.score_kind != "calibrated_sampled_pair_probability" or candidate.model_version != response.model_version:
                    raise ValueError("response score provenance mismatch")
            elif candidate.method != "EXACT_SKU_RULES" or candidate.score_kind != "similarity_not_probability" or candidate.model_version is not None:
                raise ValueError("fallback score provenance mismatch")
        ordering = [(-row.score, row.candidate_id) for row in result.candidates]
        if ordering != sorted(ordering):
            raise ValueError("response score order mismatch")
        for candidate in result.candidates+result.blocked_candidates:
            if candidate.candidate_snapshot_digest != snapshots[candidate.candidate_id].snapshot_digest:
                raise ValueError("response target digest mismatch")
    if len(response.model_dump_json().encode()) > MAX_RESPONSE_BYTES:
        raise ValueError("response too large")
    return response
