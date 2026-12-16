# AI03-15 review API · 1.0.0

Backend contract for task 16; this task changes no screens. Public paths live in
`apps/api/internal/transport/openapi.json`, schemas prefixed
`OnboardingReview`. Generated Seller types are in
`apps/seller/src/api/generated/openapi.ts`, with a compile/runtime contract test
beside them. Regenerate with `npm run api:generate`; do not hand-edit generated
types. Default `ONBOARDING_ENABLED=false` keeps all review routes absent.

## Shop discovery (15 v1.0.2)

`GET /api/v1/onboarding/shops` returns
`{shops:[{shop_id,name,can_manage,channel_ids}]}` for the authenticated actor.
There is no caller-selected actor or shop parameter. Only active ADMIN/STAFF
users and nonrevoked `onboarding_shop_memberships` are listed; no membership
returns an empty array. `can_manage` is computed from the current DB user role
`ADMIN && membership.can_manage`, including when a cached principal had a
different role. `channel_ids` contains connected supported native connections
within that shop, with current connection checks; unrelated shops, unsupported
platforms, disconnected or unbound channels are omitted. No credentials or
account secrets are returned. Read-only STAFF can discover/read, not write.

Discovery neither picks a tenant nor grants a command permission. Every later
scan/review command rechecks current membership, role, generation and the
existing single-shop MVP guard. Revocation/demotion after discovery takes effect
on the next command. An installation with multiple authorized memberships can
discover those shops, but the MVP commands still fail `ONBOARDING_SINGLE_SHOP_REQUIRED`
when the database has multiple shops. The endpoint is absent when the onboarding
feature is disabled, and responses are `no-store`.
Frontend 16 should resolve the shop and selectable channel UUIDs from this route
before session/review calls, rather than hard-coding a shop or deriving write
permission solely from the browser's role. Treat the returned right as a display
hint and handle fresh 403/409 responses on every command.

## Catalog-first grouping (migration 143)

New catalog scans can set `auto_group: true`. This records the request in the
session creation transaction. An older session remains manual until an ADMIN
posts to `/api/v1/onboarding/sessions/{sessionID}/review/grouping` with
`shop_id`, `session_revision`, `review_revision`, `action` (start or cancel)
and Idempotency-Key. Start resumes successful chunks for a partial or
interrupted run. Cancel stops matching only. No GET enqueues a job.

The unfiltered first candidates page includes optional `grouping`. State is
waiting, running, ready, partial, cancelled or failed. Progress counts bounded
ranking requests. It does not count products. A finished projection includes a
version, families (product → variant → snapshot IDs), optional alternatives
per snapshot, existing mapping hints and IDs needing checks. Existing hints
alone never authorize linking. The review revision is independent of the
worker. The grouping revision follows the scan. Results are advisory and
final decisions re-load their source and Core evidence.

GET `/review/product-groups` under the same session accepts shop_id,
session_revision, review_revision, version, status, q and one-based page.
Each page includes up to sixteen rows, with matching count, overall row count
and snapshot count. Recheck the first candidates page after a version conflict.
Seller retains a per-run snapshot cache for manual lookup, gated by current
authorization, session revision, run and connection evidence.

Ranking is scoped to pairs of accounts, querying from the smaller population.
Up to 32 candidates per source and target account are compared in chunks of
eight. Grouping requires corroboration and rejects conflicting bridges and
ambiguous account assignments. Different sizes from a native parent are
distinct rows. A missing option requires seller evidence. Never infer a match
from score alone. Legacy builds keep the bounded per-parent shortlist below.

## Importing a product sold before onboarding

Use the optional `new_product: true` on the existing candidate build endpoint.
Send 1–8 variants from one native parent and one account. A Shopify DRAFT with a
real product ID, variant ID and seller SKU is a catalog record. Draft requests,
missing identities, blank SKUs and previously linked sources cannot enter this
path. No placeholder external identity is allocated. Lazada color_family is
recognized as a color option. The default build keeps the previous Core search.

Only other accounts in the authorized session are ranked for new products.
Before M2b, prioritize matching SKU, title and shared title tokens, bounded to
floor(32 / source count) targets to control inference cost. This is a shortlist,
not exhaustive recall. Suggestions require corroboration (trusted GTIN, or
trusted color and size with the same title or SKU) and all-pairs conflict checks.
Manual alternatives can be chosen across catalog pages. Timeout keeps exact SKU
fallback and manual selection. No new score threshold or training is involved.

An initial `create` decision accepts 2–64 disjoint create choices (at most 64 total snapshots) for one family
when all share a nonempty key, consistent name, distinct SKUs and explicit
single-unit confirmation. Each choice is one variant. The client submits the
seller’s selection, including edits, as explicit create choices with no match
training label. Original single-choice create still works. Staging, preview,
approval and catalog commit retain their separate authority and version checks.
Approval rechecks trusted color, size and pack. No activation is implied.

## Review flow

Candidate reads may include optional `target_product` with `title`, `sku`,
`color` and `size` for seller presentation. These fields come from the frozen
target node only after the existing identity/fingerprint reload succeeds. No
additional catalog enumeration or model run is needed, including for older
batches. This summary is display data; candidate IDs, epochs, eligibility,
fingerprints and decision/approval validation remain authoritative. Clients
without this field show a neutral product label, never a UUID as its name.

All paths below start at
`/api/v1/onboarding/sessions/{sessionID}/review`. IDs are internal UUIDs (never
native product/request IDs). A snapshot includes its own native product/variant
identity; request drafts stay separate, review-only evidence. Core target IDs
refer to existing variants, never product families. `new_family_key` is an
explicit seller-selected staging family key; it does not create a Core row.

1. Read `GET /candidates?shop_id=...` or `GET /decisions?shop_id=...` to get the
   current `session_revision` and independent `review_revision` strings. Both
   start at `"1"`. Reads require ADMIN or STAFF plus scoped shop membership.
2. ADMIN uses `POST /candidates/build` with `shop_id`, both revisions and an
   explicit `source_ids` list (1–16 staged variant UUIDs). It returns a frozen
   batch ID, new review revision, candidate count and suggested groups. No Core,
   inventory, membership, order or marketplace state is changed.
3. `GET /candidates` supports `source_id`, `outcome`, UUID keyset `after` and
   `limit` 1–100. `next_after` continues the same filter. Only the latest batch
   containing each source is listed. Source/target evidence is revalidated;
   stale evidence returns 409, not a silently refreshed score. `Groups` on the
   unfiltered first page are the latest batch's suggestions. Every suggested
   merge checks all pairs; do not union candidate edges in the UI.
4. `POST /decisions` stages an action and returns its UUID/new review revision.
   `match`, `skip` and single-variant `create` take one corresponding choice. `split` takes two
   or more disjoint choices; `reselect` takes one replacement choice. Both
   require `supersedes_ids`, preserving the effective original snapshot set.
   Optional `reason` (at most 512 UTF-8 bytes) records the seller's explanation.
   Old decisions remain active until the replacement is explicitly approved.
5. `POST /preview` with an explicit `decision_ids` list rechecks scope, evidence,
   group conflicts and required identity fields for the entire batch. It returns
   server-computed changes, digest, expiry and exact IDs. ADMIN then uses
   `POST /approve` with those IDs, `preview_id`, `digest`, both revisions and
   `confirm_catalog_only=true`. Preview is bound to its actor, evidence and
   revisions, expires in ten minutes and can be used once. A separate actor can
   generate its own preview; concurrent approvals serialize, one becomes stale.

Every POST requires `Idempotency-Key` (1–128 characters); same actor/session/
operation/key plus same canonical input returns its durable result with
`repeated=true`. A different input under that key conflicts. Browser writes
require session cookie, allowed Origin and `X-CSRF-Token`; native bearer uses
the existing middleware. Actor/role are taken from authentication, never JSON.
Body cap is 64 KiB. Duplicate JSON keys (including nested), unknown fields,
nonfinite values and trailing objects are rejected. Feature-off is 404.

Any mutation (candidate build, decision, approval or curation) advances the
review revision. Preview creation does not. Reload both revisions after a 409;
do not silently retry a user's choice under a newer revision. Session revision
is owned by scan/retry/cancel and is never changed by review.

## Choice shape and validation

```json
{
  "kind": "match",
  "members": ["<source snapshot UUID>"],
  "target": {"kind": "core", "id": "<Core variant UUID>"},
  "metadata_source_id": "<source snapshot UUID or effective target UUID>",
  "candidate_id": null,
  "batch_id": null,
  "unit_listing_confirmed": true,
  "verifications": [],
  "new_family_key": ""
}
```

For a **create** choice only, optional `metadata_override` can stage
`{name?: string, sku?: string}` for the proposed internal Core product/variant.
Omit the field when unchanged. An empty object, explicit null, unknown/duplicate
keys or null member values are invalid. Name must be nonblank, at most 200
Unicode characters and contain no control characters. SKU follows Core's
`^[A-Z0-9][A-Z0-9._-]{0,63}$` exactly (no automatic trimming/case conversion).
Unspecified values come from `metadata_source_id`; that source and
`new_family_key` remain independent unchanged references.

On create, optional `price_source_id` selects a snapshot UUID in this choice's
`members`. Omit it to use the metadata source. Null, empty, outside-group
and non-create selections are rejected. No client-supplied amount is accepted.
See [catalog validation](CATALOG-API.md) for currency and price constraints.

Override does not change the native title/SKU, identity attributes, matching
rules or existing Core metadata. It cannot repair a blank external SKU, turn a
request draft into a listing, suppress a size/GTIN conflict, clone an existing
verified Core mapping, or bypass the original-native-SKU duplicate guard.
Both proposed SKU and original SKU conflicts with Core are checked. Effective
new SKUs must also be unique across the approval batch and current approved
plans in the same session; choices sharing a nonempty family key must agree on
their proposed name. Review does not globally reserve a SKU across sessions.
These checks run again on preview/approve. A Core SKU inserted after preview
invalidates approval; later catalog commit must still enforce its own unique
constraint/current-state checks.

The raw override roundtrips through decision reads and preview changes. Effective
proposed name/SKU are frozen separately in staging proof, included in the digest
and audit, and protected by idempotency/revision/stale-evidence checks. Changing
a stored override after preview cannot reuse that preview. No Core row, balance,
listing, outbox, native order or marketplace metadata is updated here. Match and
skip reject the override; split/reselect may carry it only in create choices.

For a candidate-backed match, send its `candidate_id` and `batch_id` together.
The candidate is bound to its original source, scope, session revision and
target fingerprints; a real UUID from another pool/session/account is invalid.
Manual match uses both null and still goes through the same Go checks. Members
must be unique current staged variant snapshots; an external target already in
members is counted once. A self-only match, duplicate channel, request draft,
blank external SKU or trusted hard conflict is rejected. The channel key is
the actual connection UUID, allowing distinct Lazada sellers without confusing
them with two listings on one account.

`metadata_source_id` selects an effective group member or target, including the
existing Core target. It cannot select an unrelated parent or outside source.
This is a preferred source for the later catalog preview, not permission to
replace Core metadata during review. Core-first suggestions never merge two
Core IDs; existing native mappings with a Core target must be reviewed against
that same target. Existing Core sales history is immutable.

Native single-unit status is not fabricated by the reader. An ADMIN explicitly
confirms `unit_listing_confirmed`; optional `verifications` add bounded manual
brand/model/color/size/pack/GTIN evidence to current native evidence. They cannot
erase a native conflict or override combo evidence. Size verification also
requires `size_state="verified"` and a compatible size system where needed.
WooCommerce's native `source_metadata.global_unique_id` is retained as verified
catalog GTIN evidence when both the actual scope and metadata identify Woo.
It is appended alongside option GTIN and legacy barcode, never used to replace
them. Different valid GTINs conflict; an invalid checksum remains ambiguous and
blocks approval. Missing/empty GTIN stays missing under the existing optional
GTIN policy. Old decisions, candidate pools and previews are reloaded with this
evidence too: a pre-patch projection cannot bypass the current group rules, and
stale candidate/decision evidence must be rebuilt before approval.
Preview/approve require the complete trusted identity policy (color/size/pack).
Drafting may retain unresolved fields for review; it still rejects hard
conflicts. A single new-variant choice needs the same identity proof and a
duplicate-SKU check against Core. Split/reselect preserve previous decisions
and old/new IDs in evidence/audit. Skip can retain incomplete identity; it
creates no negative training label.

Different decisions targeting the same Core variant are rechecked as one
effective group, including already approved decisions in the current session.
An unrelated approved decision cannot be overwritten without explicit
supersession. Preview and approval re-read every selected source and external
target's current run, session revision, account identity, generation, fingerprint
and normalized-content digest, plus current Core evidence. A changed sibling,
Core revision or revoked connection invalidates the preview.

## Matcher boundary

`SKU_MATCHER_URL` optionally identifies a private service (loopback or the fixed
`sku-matcher` internal hostname); `SKU_MATCHER_API_KEY` is a dedicated server
credential, 32–256 characters. Keep these out of the browser. Empty URL keeps
exact/manual fallback. The default flag remains off. The service uses the
existing Python `/internal/sku-matching/match` schema 1.0.0, frozen M2b/1.0.0
registry `19f57df088f5045f2449103be0e21e89c798e5999ecb71c0f14e1a85643c3f7d`.

Go rechecks previously approved identity groups first. Unchanged groups collapse
as `VERIFIED_EXISTING` and are not reranked. A changed proof stays review-only;
an unproven legacy native mapping is not treated as historical account evidence.
It retrieves Core first, then external staging. Pools are bounded (128 Core,
200 external discovered nodes, 128 allowed targets/source, 16 sources; wire cap
256 snapshots, 8 connections, 2048 pairs); deterministic UUID ordering and exact
SKU priority bound this MVP retrieval. **This is not exhaustive semantic recall
on larger catalogs.** Manual search can use known scoped snapshot/Core UUIDs.

Only bounded product title/SKU and identity attributes are sent. Description,
orders, raw payloads, credentials, stock and remote image references are excluded;
obvious URLs/paths/email/credential text is stripped. M2 is text-only here; image
identity never overrides trusted size. Full free-text PII detection is not
claimed. Python cannot select URLs, write the DB or change the source pool.

Calls hold no DB transaction; HTTP deadline is two seconds, four connections,
no redirects/proxy, 256 KiB request and 2 MiB response limits. Go checks closed
JSON/required fields/duplicates, input and scope digests, source/target ID and
fingerprint, ranks/count/order, finite range 0–1, score kind/model/registry, and
`high_enabled=false`/`automatic_approval=false`. It runs hard rules again before
grouping, draft, preview and approval. Invalid output, timeout or no model keeps
bounded exact raw-SKU/manual review (`similarity_not_probability`). Model output
uses `calibrated_sampled_pair_probability`, which is not production confidence.
`NO_CANDIDATES` and `AI_UNAVAILABLE` never auto-create a SKU.

## Feedback and follow-on boundary

Approval stores actor/evidence/model/old and new references, choices, source
proofs and audit in `onboarding_*` tables only. `catalog_only=true` means an
approved review plan; **it does not perform the catalog import**. Task 19 owns
the later explicit Core catalog/mapping commit; activation remains a separate
approval in later tasks. No Core balances, current listings, native orders,
outbox or marketplace writes occur in task 15.

ADMIN `POST /feedback/curate` explicitly selects approved decision IDs for a
later training batch. `GET /feedback` exports only curated, still-approved
positive match choices, paged by decision (all split choices stay together).
Uncurated rows and superseded decisions are excluded. Create and skip remain
`unlabeled`; neither is an inferred negative. This API never triggers training
or changes the frozen model.

Errors use the existing error envelope: 400 invalid input, 401 unauthenticated,
403 role/shop/CSRF, 404 outside scoped session/feature off, 409 revisions,
identity/group/evidence/key conflict, 413 body cap, 415 media type, 503 storage
dependency unavailable. `REVIEW_EVIDENCE_CHANGED` asks for reload/rebuild;
`REVIEW_IDENTITY_CONFLICT` asks for verification or changed group, not an
automatic overwrite. Storage/model exceptions and credentials are not exposed.

Task 16 may consume these typed routes after independent review. No frontend
agent/UI task has been started. Live marketplace permissions, production load,
recall beyond the bounded pool, catalog import and activation remain unverified.
