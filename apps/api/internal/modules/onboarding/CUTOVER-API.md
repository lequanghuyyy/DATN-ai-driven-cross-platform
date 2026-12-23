# AI03-22 · cutover-preview/1 · Backend v1.0.0

Feature flag `ONBOARDING_ENABLED` remains off by default. This API only stores
immutable previews; it cannot activate mappings, change inventory/quotas, enqueue
inventory work, or call a native API. No task 23/24 implementation is included.

## HTTP and authority

- `POST /api/v1/onboarding/sessions/{sessionID}/cutover/preview`, JSON
  `CutoverInput`, mandatory `Idempotency-Key`; cookie sessions require CSRF.
- `GET /api/v1/onboarding/sessions/{sessionID}/cutover/previews/{previewID}?shop_id=...`.
- Both require ADMIN and a current managing shop membership. Plans belong to the
  actor who created them. Every request checks the shop, session expiry and scope.
  The existing single-shop restriction remains. UUIDs, revisions and native IDs
  stay strings. Unknown JSON fields and missing/null target quantities fail.
- Errors: 400 invalid input; 401 authentication; 403 role/membership/scope;
  404 unknown/other actor plan or disabled route; 409 revision/idempotency conflict;
  410 expired session; 503 unavailable. `Cache-Control: no-store`.

OpenAPI: `apps/api/internal/transport/openapi.json`, schemas `Cutover*`.
Generated Seller types: `apps/seller/src/api/generated/openapi.ts`, operations
`previewOnboardingCutover` / `getOnboardingCutoverPreview`. No UI changes needed
for this delivery; task 24 may consume this contract after review.

```json
{
  "shop_id": "<shop UUID>",
  "expected_revision": "<current session revision>",
  "counts": [{
    "variant_id": "<Core variant UUID>",
    "physical_count": 50,
    "count_basis": "core_physical_including_unshipped",
    "unavailable_non_order": 0,
    "unavailable_confirmed": false
  }],
  "targets": [{"listing_id": "<in-scope listing UUID>", "quantity": 12,
               "tiki_zero_consent": false}]
}
```

`physical_count: null` or absent means unentered; zero means counted zero. Count
only the verified Core warehouse, including goods physically present for open
unshipped orders. Do not include FBL/other warehouses or sum marketplace stock.
`unavailable_non_order` is counted damaged/separately held stock, excluding every
order obligation. Positive values require explicit confirmation. Existing Core
accounting still needs separate evidence; this field cannot adjust a live balance.
Inputs accept up to 100 variants / 1000 targets, quantities 0..2,000,000,000.

## Reading the result

- `rows` exposes the entered physical count/warehouse basis, current balance and
  version, reserved/safety buffer, POS revision/remaining quota, actual ledger
  evidence per source line, accounted sold/held and unreflected obligations,
  projected on-hand/ATS, discrepancy, every budget listing and unallocated quota.
- New Core baseline: physical count minus unreflected obligations and confirmed
  non-order holds. Historical fully delivered units are not deducted again.
  Existing Core: preserve current on-hand; expected physical count equals current
  on-hand plus already debited open unshipped units. Held reservations already
  reduce ATS. Unreflected obligations, count discrepancy or ambiguous prior holds
  block the affected row until a separate authorized reconciliation resolves them.
- ATS uses existing `inventory.Balance.AvailableToSell`; no new AI buffer or
  Reservation Lock. Whole-SKU budget always includes all shop listings, including
  those outside the chosen write scope: preserved quota + proposed quota + POS +
  unallocated = projected ATS. Preserve the maximum of Core target, read-back and
  outstanding absolute writes. Outside targets cannot be supplied or rewritten.
- Scope capability comes from the session; omitted active listings stay preserved.
  An inactive mapping in scope requires an explicit proposed quantity. Every
  budget channel needs current identity/generation, a complete source run within
  10 minutes and a sealed account inbox/readback with native coverage receipts.
  Missing outside-scope source coverage blocks; omission never frees its budget.
- `coverage` reports source page `covered_from/to` separately from DB runtime
  `observed_at`, current inbox sequence, scope/run/account/environment/generation
  and safe reason. A historical range does not prove absence outside that range.
  Registry obligations are checked across the account, beyond just the imported
  historical subset. No source range or completeness is fabricated from a clock.
- `requires_checkout_control` and `requires_decrease_readback` describe controls
  required before a future handoff. Tiki zero requires explicit per-listing
  consent when reducing known exposure (or when exposure is unknown). Read access
  does not grant write authority. Tiki uses only its verified Core warehouse at
  the current generation and a supported seller inventory policy; other warehouse
  quantities never contribute. Ambiguous reserved/sellable data blocks.

`preview_only` is always true and `can_activate` is always false, even if
`reviewable` is true. A blocked row cannot be promoted based on the displayed
numeric projection. Show `issues` and keep that row unavailable. Successful rows
can be inspected independently; this endpoint never commits a partial handoff.

## Digest, retry and staleness

Immutable plans expire within 10 minutes, capped by session expiry. Digest covers
actor/shop/session, input, exact rows/quotas and proof. Proof binds source runs,
snapshots, native coverage/read receipts and capture cycle, inbox/registry,
identity/mapping/generation, balance and stock events, reservations, POS, all
linked listings, queued/in-flight writes and native pending receipt metadata.
Credentials and native customer payloads are excluded from proof queries/storage.

GET rechecks current proof and authority. On change, the original version/digest
and rows remain inspectable, with `stale=true`, `reviewable=false` and
`PREVIEW_STALE_REBUILD_REQUIRED`. Deleted/released scope also invalidates a plan;
revoked membership denies reading it. Same idempotency key/body returns the same
plan and rechecks staleness; a different body conflicts. Create a fresh key and
current session revision to rebuild. Task23 must revalidate all proof inside its
future transaction and execute checkout/decrease controls; a task 22 digest alone
is never a stock or activation command.
