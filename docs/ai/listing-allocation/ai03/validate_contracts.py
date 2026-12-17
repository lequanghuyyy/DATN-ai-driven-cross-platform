"""Offline validation of AI03-01 design examples; never connects to Core or a channel."""

import copy
import argparse
import hashlib
import json
from datetime import datetime
from pathlib import Path

from jsonschema import Draft202012Validator, FormatChecker

BASE = Path(__file__).resolve().parent
REPO = BASE.parents[3]


class ContractError(ValueError):
    def __init__(self, code, message):
        super().__init__(message)
        self.code = code


def require(condition, code, message):
    if not condition:
        raise ContractError(code, message)


def read(path):
    return json.loads(path.read_text(encoding="utf-8"))


def instant(value):
    return datetime.fromisoformat(value.replace("Z", "+00:00"))


def order_identity(observation):
    scope = observation["scope"]
    # Generation and delivery/session IDs must never create a second order identity.
    return tuple(scope[key] for key in ("shop_id", "channel_id", "seller_id")) + (
        observation["external_order_id"],
    )


class Examples:
    def __init__(self):
        self.schema = read(BASE / "contracts.schema.json")
        Draft202012Validator.check_schema(self.schema)
        self.validator = Draft202012Validator(self.schema, format_checker=FormatChecker())
        self.manifest = read(BASE / "fixtures/manifest.json")
        require(self.manifest["synthetic"] is True, "MANIFEST", "examples must be synthetic")
        self.context = self.manifest["context"]
        self.documents = {
            case["path"]: read(BASE / case["path"]) for case in self.manifest["cases"]
        }
        valid = [self.documents[c["path"]] for c in self.manifest["cases"] if c["expect"] == "VALID"]
        self.snapshots = {d["snapshot_id"]: d for d in valid if d["kind"] == "ExternalVariantSnapshot"}
        self.candidates = {d["candidate_id"]: d for d in valid if d["kind"] == "Candidate"}
        self.coverages = {d["coverage_id"]: d for d in valid if d["kind"] == "Coverage"}
        self.candidate_sets = {d["candidate_set_id"]: d for d in self.context["candidate_sets"]}
        self.budgets = {d["budget_snapshot_id"]: d for d in self.context["budget_snapshots"]}

    def check_definition(self, name, document):
        validator = Draft202012Validator(
            {"$ref": f"#/$defs/{name}", "$defs": self.schema["$defs"]},
            format_checker=FormatChecker(),
        )
        errors = list(validator.iter_errors(document))
        require(not errors, "SCHEMA_INVALID", errors[0].message if errors else "")

    def check_session(self, document):
        require(document["session_id"] == self.context["session_id"], "SCOPE_MISMATCH", "wrong session")
        for key in ("session_revision", "expected_session_revision"):
            if key in document:
                require(document[key] == self.context["session_revision"], "STALE_REVISION", "session revision changed")

    def check_scope(self, scope, overrides):
        connection = next((c for c in self.context["connections"] if c["channel_id"] == scope["channel_id"]), None)
        require(connection is not None, "SCOPE_MISMATCH", "channel is outside selected connections")
        for key in ("shop_id", "seller_id", "platform", "environment"):
            require(scope[key] == connection[key], "SCOPE_MISMATCH", f"{key} differs from connection")
        generation = overrides.get(scope["channel_id"], connection["connection_generation"])
        require(scope["connection_generation"] == generation, "CONNECTION_CHANGED", "generation is stale")

    def check_target(self, target, overrides, source_snapshot=None):
        if target["type"] == "core_variant":
            require(target["id"] in self.context["allowed_core_variant_ids"], "CANDIDATE_OUT_OF_SET", "unknown Core variant")
        else:
            require(target["id"] in self.snapshots and target["id"] != source_snapshot,
                    "CANDIDATE_OUT_OF_SET", "unknown or self target snapshot")
            return self.check_snapshot_ref({"snapshot_id": target["id"], "fingerprint": target["fingerprint"]}, overrides)

    def check_snapshot_ref(self, reference, overrides):
        snapshot = self.snapshots.get(reference["snapshot_id"])
        require(snapshot is not None, "CANDIDATE_OUT_OF_SET", "unknown snapshot")
        self.validate(snapshot, overrides)
        require(reference["fingerprint"] == snapshot["revision"]["fingerprint"], "STALE_REVISION", "snapshot changed")
        return snapshot

    def check_group_conflicts(self, snapshots):
        for name in ("color", "size", "model", "gtin", "pack"):
            values = {a["normalized"] for snapshot in snapshots for a in snapshot["attributes"]
                      if a["name"] == name and a["state"] == "known"}
            require(len(values) <= 1, "HARD_ATTRIBUTE_CONFLICT", f"group or target conflicts on {name}")

    def check_catalog_group(self, members, target=None):
        # Only the target may already be present. Original members are never deduplicated.
        group = list(members)
        if target is not None and target["snapshot_id"] not in {m["snapshot_id"] for m in members}:
            group.append(target)
        require(target is None or len(group) > 1, "DECISION_INVALID", "an external self-link needs another distinct snapshot")
        require(all(snapshot["entity_kind"] == "listing" and snapshot["external_sku"]
                    and snapshot["external_sku"].strip() for snapshot in group),
                "MAPPING_SCHEMA_LIMIT", "draft or missing SKU cannot commit mapping")
        channels = [snapshot["scope"]["channel_id"] for snapshot in group]
        require(len(channels) == len(set(channels)), "MAPPING_SCHEMA_LIMIT", "effective group has multiple listings per channel/variant")
        self.check_group_conflicts(group)

    def check_candidate(self, document, overrides):
        source = self.check_snapshot_ref(document["snapshot"], overrides)
        require(document["scope"] == source["scope"], "SCOPE_MISMATCH", "candidate source scope differs")
        candidate_set = self.candidate_sets.get(document["candidate_set_id"])
        require(candidate_set is not None, "CANDIDATE_OUT_OF_SET", "unknown candidate set")
        self.check_definition("CandidateSet", candidate_set)
        self.check_session(candidate_set)
        self.check_scope(candidate_set["scope"], overrides)
        self.check_snapshot_ref(candidate_set["source"], overrides)
        require(candidate_set["source"] == document["snapshot"] and candidate_set["scope"] == document["scope"],
                "CANDIDATE_SOURCE_MISMATCH", "candidate set belongs to another source")
        frozen = {item["candidate_id"]: item["target"] for item in candidate_set["candidates"]}
        require(len(frozen) == len(candidate_set["candidates"]), "CANDIDATE_OUT_OF_SET", "duplicate candidate ID in source set")
        for target in frozen.values():
            self.check_target(target, overrides, source["snapshot_id"])
        require(frozen.get(document["candidate_id"]) == document["target"],
                "CANDIDATE_OUT_OF_SET", "candidate ID/target is not a member of its source set")
        target = self.check_target(document["target"], overrides, source["snapshot_id"])
        if target is not None:
            self.check_group_conflicts([source, target])
        return source

    def check_quota_evidence(self, evidence, overrides):
        self.check_definition("QuotaEvidence", evidence)
        self.check_session(evidence)
        self.check_scope(evidence["scope"], overrides)
        snapshot = self.check_snapshot_ref(evidence["snapshot"], overrides)
        self.check_target({"type": "core_variant", "id": evidence["variant_id"], "fingerprint": None}, overrides)
        require(evidence["scope"] == snapshot["scope"] and evidence["external_product_id"] == snapshot["external_product_id"]
                and evidence["external_variant_id"] == snapshot["external_variant_id"],
                "IDENTITY_CONFLICT", "quota evidence refers to another listing")
        require(evidence["observed_quantity"] == snapshot["stock"]["observed_quantity"],
                "BUDGET_STALE", "quota observation differs from source snapshot")
        return snapshot

    def validate(self, document, overrides=None, budget_snapshot=None):
        errors = list(self.validator.iter_errors(document))
        require(not errors, "SCHEMA_INVALID", errors[0].message if errors else "")
        overrides = overrides or {}
        self.check_session(document)
        if "scope" in document:
            self.check_scope(document["scope"], overrides)
        else:
            require(document["shop_id"] == self.context["shop_id"], "SCOPE_MISMATCH", "wrong shop")
            for scope in document["scopes"]:
                self.check_scope(scope, overrides)
        if "actor_id" in document:
            require(document["actor_id"] == self.context["actor_id"], "SCOPE_MISMATCH", "wrong actor")
        kind = document["kind"]
        if kind == "Candidate":
            self.check_candidate(document, overrides)
        elif kind == "Decision":
            members = [self.check_snapshot_ref(r, overrides) for r in document["members"]]
            require(len({m["snapshot_id"] for m in members}) == len(members), "MAPPING_SCHEMA_LIMIT", "duplicate original member")
            channels = [m["scope"]["channel_id"] for m in members]
            require(len(channels) == len(set(channels)), "MAPPING_SCHEMA_LIMIT", "multiple listings per channel/variant")
            require(document["scope"] in [m["scope"] for m in members], "SCOPE_MISMATCH", "decision source missing from group")
            target = None
            if document["action"] == "link":
                require(document["target"] is not None, "DECISION_INVALID", "link requires target")
                target = self.check_target(document["target"], overrides)
                require(document["proposed_variant_id"] is None and document["proposed_family_id"] is None,
                        "DECISION_INVALID", "link cannot create a variant")
            elif document["action"] == "create":
                require(document["target"] is None and document["proposed_variant_id"] is not None and document["proposed_family_id"] is not None,
                        "DECISION_INVALID", "create requires proposed family and variant")
                require(document["proposed_variant_id"] not in self.context["allowed_core_variant_ids"],
                        "IDENTITY_CONFLICT", "create cannot reuse an existing Core variant ID")
            else:
                require(all(document[k] is None for k in ("target", "candidate_id", "candidate_set_id", "proposed_variant_id", "proposed_family_id")),
                        "DECISION_INVALID", "skip must not include a write target")
            if document["action"] != "skip":
                self.check_catalog_group(members, target)
            require((document["candidate_id"] is None) == (document["candidate_set_id"] is None),
                    "CANDIDATE_OUT_OF_SET", "candidate ID and set must be supplied together")
            if document["candidate_id"] is not None:
                candidate = self.candidates.get(document["candidate_id"])
                require(candidate is not None and candidate["candidate_set_id"] == document["candidate_set_id"] and candidate["target"] == document["target"],
                        "CANDIDATE_OUT_OF_SET", "decision candidate or target changed")
                self.validate(candidate, overrides)
                require(candidate["snapshot"] in document["members"] and candidate["scope"] == document["scope"]
                        and candidate["expected_session_revision"] == document["expected_session_revision"],
                        "CANDIDATE_SOURCE_MISMATCH", "decision reused a candidate from another source group")
        elif kind == "OrderObservation":
            ids = [line["external_line_id"] for line in document["lines"]]
            require(len(ids) == len(set(ids)), "LINE_COMPLETENESS", "duplicate external line ID")
            if document["lines_complete"] and document["expected_line_count"] is not None:
                require(len(ids) == document["expected_line_count"], "LINE_COMPLETENESS", "missing order lines")
            require(instant(document["external_created_at"]) <= instant(document["external_updated_at"]), "REVISION_INVALID", "source timestamps reversed")
            for line in document["lines"]:
                require(line["fulfilled_quantity"] + line["cancelled_quantity"] <= line["quantity"] and line["accounted_quantity"] <= line["quantity"],
                        "LINE_QUANTITY", "line quantities exceed ordered quantity")
                require(not line["accounted_quantity"] or line["core_effect_ids"], "OPEN_OBLIGATION_UNPROVEN", "accounted quantity needs Core evidence")
                if line["mapped_variant_id"] is not None:
                    self.check_target({"type": "core_variant", "id": line["mapped_variant_id"], "fingerprint": None}, overrides)
                raw, state = line["external_status"], line["status_state"]
                require((raw is None) == (state == "missing"), "ITEM_STATUS_UNVERIFIED", "missing item status must be explicit null")
                if document["scope"]["platform"] == "lazada" and state == "known":
                    require(raw.strip().lower() in {"unpaid", "pending", "repacked", "topack", "toship", "packed", "ready_to_ship", "shipped", "shipping", "delivered", "canceled"},
                            "ITEM_STATUS_UNVERIFIED", "unrecognized Lazada item status cannot be marked known")
                require(state == "known" or line["obligation_evidence"] != "verified",
                        "ITEM_STATUS_UNVERIFIED", "unknown/missing item status is not verified obligation evidence")
            if document["takeover_eligible"]:
                require(all(line["status_state"] == "known" for line in document["lines"]), "ITEM_STATUS_UNVERIFIED", "takeover requires observed item states")
                if document["scope"]["platform"] == "lazada":
                    require(len({line["external_status"].strip().lower() for line in document["lines"]}) == 1,
                            "MIXED_ITEM_STATUSES", "mixed Lazada item states must remain staged")
                    require(all(line["external_status"].strip().lower() in {"pending", "repacked", "topack", "toship", "packed", "ready_to_ship"}
                                for line in document["lines"]), "OPEN_OBLIGATION_UNPROVEN", "item state does not prove an unshipped open obligation")
                require(document["order_state"] == "open" and document["lines_complete"]
                        and document["expected_line_count"] == len(document["lines"])
                        and all(line["obligation_evidence"] == "verified" and line["mapped_variant_id"] is not None
                                and line["fulfilled_quantity"] == 0 and line["cancelled_quantity"] == 0 for line in document["lines"]),
                        "OPEN_OBLIGATION_UNPROVEN", "takeover needs complete mapped and reconciled open lines")
        elif kind == "Coverage":
            windows = document["observed_windows"] + [gap["window"] for gap in document["gaps"]]
            if document["requested_window"] is not None:
                requested = document["requested_window"]
                require(instant(requested["from"]) < instant(requested["to"]), "COVERAGE_INCOMPLETE", "invalid requested window")
                for window in windows:
                    require(instant(requested["from"]) <= instant(window["from"]) < instant(window["to"]) <= instant(requested["to"]),
                            "COVERAGE_INCOMPLETE", "window outside request")
            if document["status"] == "complete":
                require(not document["gaps"] and document["next_cursor"] is None, "COVERAGE_INCOMPLETE", "complete with gaps or cursor")
                require(document["expected_total"] is None or document["records_read"] == document["expected_total"], "COVERAGE_INCOMPLETE", "total differs")
                if document["resource"] == "orders":
                    requested = document["requested_window"]
                    require(requested is not None, "COVERAGE_INCOMPLETE", "orders need requested window")
                    cursor = instant(requested["from"])
                    for window in sorted(document["observed_windows"], key=lambda w: instant(w["from"])):
                        require(instant(window["from"]) <= cursor, "COVERAGE_INCOMPLETE", "unreported window gap")
                        cursor = max(cursor, instant(window["to"]))
                    require(cursor == instant(requested["to"]), "COVERAGE_INCOMPLETE", "window not exhausted")
        elif kind == "OpeningPreview":
            self.check_opening(document, overrides, budget_snapshot)

    def check_opening(self, document, overrides, budget_snapshot):
        require(document["ledger_watermark"] == self.context["ledger_watermark"], "STALE_PREVIEW", "new ledger event")
        require(instant(document["created_at"]) <= instant(self.context["now"]) < instant(document["expires_at"]), "STALE_PREVIEW", "preview expired or future")
        current_id = budget_snapshot or self.context["current_budget_snapshot_id"]
        require(document["budget_snapshot_id"] == current_id, "BUDGET_STALE", "budget snapshot is no longer current")
        budget = self.budgets.get(current_id)
        require(budget is not None, "BUDGET_INCOMPLETE", "unknown authoritative SKU budget")
        self.check_definition("BudgetSnapshot", budget)
        self.check_session(budget)
        require(budget["shop_id"] == document["shop_id"] and budget["budget_revision"] == document["budget_revision"],
                "BUDGET_STALE", "budget shop or revision changed")
        canonical_scopes = {scope["channel_id"]: scope for scope in budget["scopes"]}
        plan_scopes = {scope["channel_id"]: scope for scope in document["budget_scopes"]}
        require(len(canonical_scopes) == len(budget["scopes"]) and len(plan_scopes) == len(document["budget_scopes"]),
                "BUDGET_INCOMPLETE", "duplicate budget connection")
        for scope in budget["scopes"] + document["budget_scopes"]:
            self.check_scope(scope, overrides)
        require(plan_scopes == canonical_scopes, "BUDGET_INCOMPLETE", "global budget scopes were omitted or replaced")
        selected = {scope["channel_id"]: scope for scope in document["scopes"]}
        require(len(selected) == len(document["scopes"]), "SCOPE_MISMATCH", "duplicate write connection")
        require(all(plan_scopes.get(channel) == scope for channel, scope in selected.items()),
                "SCOPE_MISMATCH", "write scopes differ from global budget scopes")
        lines = {line["variant_id"]: line for line in document["lines"]}
        frozen_lines = {line["variant_id"]: line for line in budget["lines"]}
        require(len(lines) == len(document["lines"]) and len(frozen_lines) == len(budget["lines"]) and set(lines) == set(frozen_lines),
                "BUDGET_INCOMPLETE", "missing or duplicate SKU budget")
        for variant, line in lines.items():
            for key in ("inventory_version", "allocation_revision", "membership_revision", "pos_revision", "pos_remaining"):
                require(line[key] == frozen_lines[variant][key], "BUDGET_STALE", f"SKU budget {key} changed")
        frozen = {}
        external_ids = set()
        for evidence in budget["listings"]:
            self.check_quota_evidence(evidence, overrides)
            identity = tuple(evidence["scope"][key] for key in ("shop_id", "channel_id", "seller_id")) + (evidence["external_product_id"], evidence["external_variant_id"])
            require(evidence["listing_id"] not in frozen and identity not in external_ids,
                    "BUDGET_INCOMPLETE", "duplicate listing or external identity in authoritative budget")
            require(plan_scopes.get(evidence["scope"]["channel_id"]) == evidence["scope"] and evidence["variant_id"] in lines,
                    "SCOPE_MISMATCH", "quota evidence outside global SKU scope")
            frozen[evidence["listing_id"]] = evidence
            external_ids.add(identity)
        coverage = [self.coverages.get(i) for i in document["coverage_ids"]]
        require(all(coverage), "COVERAGE_INCOMPLETE", "unknown coverage")
        require(len(set(document["coverage_ids"])) == len(coverage), "COVERAGE_INCOMPLETE", "duplicate coverage reference")
        for item in coverage:
            self.validate(item, overrides)
            require(plan_scopes.get(item["scope"]["channel_id"]) == item["scope"],
                    "SCOPE_MISMATCH", "coverage scope differs from full preview scope")
        if document["confirmable"]:
            require(not document["blockers"] and document["checkout_control"] == "verified", "CHECKOUT_UNCONTROLLED", "missing checkout evidence")
            require(all(c["status"] == "complete" for c in coverage), "COVERAGE_INCOMPLETE", "incomplete history or catalog")
            for channel in plan_scopes:
                require({c["resource"] for c in coverage if c["scope"] == plan_scopes[channel]} == {"catalog", "orders"},
                        "COVERAGE_INCOMPLETE", "each budget channel needs current catalog and order coverage")
        quantities, preserved_quantities, used = {}, {}, set()

        def use_evidence(evidence):
            self.check_quota_evidence(evidence, overrides)
            listing = evidence["listing_id"]
            require(listing not in used, "BUDGET_INCOMPLETE", "listing counted twice across write/preserve scopes")
            require(frozen.get(listing) == evidence, "BUDGET_STALE", "quota identity/revision/evidence changed")
            used.add(listing)

        for target in document["targets"]:
            self.check_scope(target["scope"], overrides)
            require(selected.get(target["scope"]["channel_id"]) == target["scope"], "SCOPE_MISMATCH", "target outside write scope")
            evidence = target["quota_evidence"]
            use_evidence(evidence)
            snapshot = self.check_snapshot_ref({"snapshot_id": target["snapshot_id"], "fingerprint": target["mapping_fingerprint"]}, overrides)
            require(target["scope"] == snapshot["scope"] == evidence["scope"]
                    and target["external_product_id"] == snapshot["external_product_id"] == evidence["external_product_id"]
                    and target["external_variant_id"] == snapshot["external_variant_id"] == evidence["external_variant_id"]
                    and target["snapshot_id"] == evidence["snapshot"]["snapshot_id"]
                    and target["variant_id"] == evidence["variant_id"], "IDENTITY_CONFLICT", "target identity changed")
            require(target["observed_quantity"] == evidence["observed_quantity"], "BUDGET_STALE", "target readback changed")
            if document["confirmable"] and target["scope"]["platform"] == "tiki":
                require(target["tiki_zero_consent"], "REMOTE_BASELINE_UNVERIFIED", "Tiki zero consent required")
            variant = target["variant_id"]
            quantities[variant] = quantities.get(variant, 0) + target["proposed_quantity"]
        require(len({(t["scope"]["channel_id"], t["variant_id"]) for t in document["targets"]}) == len(document["targets"]),
                "MAPPING_SCHEMA_LIMIT", "duplicate channel/variant target")
        for item in document["preserved_quotas"]:
            evidence = item["quota_evidence"]
            use_evidence(evidence)
            require(evidence["scope"]["channel_id"] not in selected, "SCOPE_MISMATCH", "preserved quota overlaps write scope")
            conservative = max(evidence["current_quota"], evidence["observed_quantity"], evidence["in_flight_quantity"])
            require(item["preserved_quantity"] == conservative, "BUDGET_STALE", "preserved quota was changed or understated")
            variant = evidence["variant_id"]
            preserved_quantities[variant] = preserved_quantities.get(variant, 0) + conservative
        require(used == set(frozen), "BUDGET_INCOMPLETE", "a live listing is omitted from write/preserve partition")
        for variant, line in lines.items():
            if document["confirmable"]:
                require(line["warehouse_ownership"] == "core", "WAREHOUSE_NOT_CORE", "external warehouse")
            if line["mode"] == "new_baseline":
                require(line["physical_count"] is not None, "COUNT_MISMATCH", "count missing; zero is valid")
                expected = line["physical_count"] - line["unreflected_open_quantity"]
            else:
                expected = line["current_on_hand"]
            require(expected == line["projected_on_hand"], "COUNT_MISMATCH", "double subtraction or remote-sum baseline")
            ats = expected - line["reserved"] - line["safety_buffer"]
            require(ats >= 0 and ats == line["available_to_sell"], "COUNT_MISMATCH", "invalid Core ATS")
            require(ats == frozen_lines[variant]["available_to_sell"], "BUDGET_STALE", "authoritative Core budget changed")
            require(preserved_quantities.get(variant, 0) + quantities.get(variant, 0) + line["pos_remaining"] + line["unallocated"] == ats,
                    "QUOTA_EXCEEDED", "preserved plus proposed plus POS plus unallocated differs from Core ATS")

    def run(self, show_review=False, contracts_only=False):
        reference_maps = {name: copy.deepcopy(getattr(self, name)) for name in
                          ("snapshots", "candidates", "coverages", "candidate_sets", "budgets")}
        review_results = {}
        for case in self.manifest["cases"]:
            # Fixture-only dependency injection. These are never accepted API parameters.
            for name, entries in reference_maps.items():
                setattr(self, name, copy.deepcopy(entries))
            for name, patches in case.get("reference_overrides", {}).items():
                require(name in reference_maps, "MANIFEST", "unknown reference collection")
                for identity, patch in patches.items():
                    require(identity in getattr(self, name), "MANIFEST", "unknown reference identity")
                    getattr(self, name)[identity].update(copy.deepcopy(patch))
            actual = "VALID"
            try:
                self.validate(self.documents[case["path"]], case.get("generation_override"), case.get("budget_snapshot_override"))
            except ContractError as error:
                actual = error.code
            require(actual == case["expect"], "FIXTURE_FAILED", f"{case['path']}: expected {case['expect']}, got {actual}")
            if "review" in case:
                review_results.setdefault(case["review"], []).append(actual)
                if show_review:
                    print(f"PASS {case['review']} {Path(case['path']).stem}: {actual}")
        for name, entries in reference_maps.items():
            setattr(self, name, entries)
        files = {p.relative_to(BASE).as_posix() for p in (BASE / "fixtures").rglob("*.json") if p.name != "manifest.json"}
        require(files == set(self.documents), "MANIFEST", "unlisted or missing fixture")
        self.check_scenarios()
        if contracts_only:
            print("NOT_RUN historical source audit: contracts-only mode; baseline hashes are not current runtime evidence")
        else:
            self.check_source_audit()
        valid = sum(c["expect"] == "VALID" for c in self.manifest["cases"])
        print(f"PASS schema 2.0.0: {valid} valid, {len(files) - valid} rejected as expected; all JSON parsed")
        for review, results in sorted(review_results.items()):
            print(f"PASS {review}: {results.count('VALID')} valid, {len(results) - results.count('VALID')} rejected with expected reason")
        print("PASS design traces: four accounts, two Lazada sellers, multi-line/unresolved, replay after refresh, open order during session, 50->47, existing Core preserved")
        print("Runtime/DB/remote write safety: NOT_RUN (design validation only)")

    def check_scenarios(self):
        scenario = self.manifest["scenarios"]
        snapshots = [self.snapshots[i] for i in scenario["four_account_snapshot_ids"]]
        require(len({s["scope"]["platform"] for s in snapshots}) == 4 and len({s["external_sku"] for s in snapshots}) == 4,
                "SCENARIO", "expected four platforms and four different SKUs")
        history, replay, other, live = [self.documents[scenario[key]] for key in ("history", "replay", "other_seller", "during_session")]
        require(order_identity(history) == order_identity(replay) != order_identity(other), "SCENARIO", "seller/generation identity regression")
        require(history["revision"]["fingerprint"] == replay["revision"]["fingerprint"], "SCENARIO", "replay must refer to same source content")
        require(len(history["lines"]) == 3 and any(l["mapped_variant_id"] is None for l in history["lines"]), "SCENARIO", "unresolved line lost")
        require(live["disposition"] == "staged_open" and sum(l["quantity"] for l in live["lines"]) == 3, "SCENARIO", "open obligation lost")
        require(sum(s["stock"]["observed_quantity"] for s in snapshots) == 65, "SCENARIO", "remote exposure fixture changed")
        for key in ("new_preview", "existing_preview"):
            require(self.documents[scenario[key]]["lines"][0]["projected_on_hand"] == 47, "SCENARIO", "baseline example changed")
        woo = self.documents[scenario["woo_add"]]
        self.validate(woo, budget_snapshot=woo["budget_snapshot_id"])
        require(sum(item["preserved_quantity"] for item in woo["preserved_quotas"]) == 35
                and woo["targets"][0]["proposed_quantity"] == 12 and len(woo["scopes"]) == 1,
                "SCENARIO", "adding Woo must preserve the other 35 units")
        mixed = self.documents[scenario["mixed_status"]]
        require([line["external_status"] for line in mixed["lines"]] == ["pending", "ready_to_ship"]
                and len({line["quantity"] for line in mixed["lines"]}) == 1 and not mixed["takeover_eligible"],
                "SCENARIO", "equal quantities must not erase mixed item statuses")
        # An event arriving after preview invalidates that same plan, including a late event.
        stale = copy.deepcopy(self.documents[scenario["new_preview"]])
        stale["ledger_watermark"] = "4"
        try:
            self.validate(stale)
        except ContractError as error:
            require(error.code == "STALE_PREVIEW", "SCENARIO", "wrong stale-plan rejection")
        else:
            raise ContractError("SCENARIO", "new event did not invalidate plan")

    def check_source_audit(self):
        audit = read(BASE / "source-audit.json")
        for entry in audit["files"]:
            content = (REPO / entry["path"]).read_bytes()
            require(hashlib.sha256(content).hexdigest() == entry["sha256"], "SOURCE_CHANGED", entry["path"])
        print(f"PASS source audit: {len(audit['files'])} source hashes, {len(audit['sku_checks'])} SKU check locations")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--review", action="store_true", help="show each review counterexample and reason")
    parser.add_argument("--contracts-only", action="store_true", help="validate examples without claiming historical source hashes match current runtime")
    args = parser.parse_args()
    try:
        Examples().run(show_review=args.review, contracts_only=args.contracts_only)
    except (ContractError, OSError, ValueError) as error:
        raise SystemExit(f"FAIL {getattr(error, 'code', 'INPUT')}: {error}") from error
