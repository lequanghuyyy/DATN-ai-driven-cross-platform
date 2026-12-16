# AI03-17 · Catalog commit v1.0.1

Base: `/api/v1/onboarding/sessions/{sessionID}/catalog`. Feature flag remains
`ONBOARDING_ENABLED=false` by default. Backend owns the OpenAPI and generated
Seller types.

1. Complete task 15 review preview/approve. This approves a staging plan only.
2. `POST /preview` with `shop_id`, string `session_revision`, string
   `review_revision`, and explicit approved `decision_ids` (1–32, unique).
3. Show **every returned change**, including blocked rows and original external
   identities. Confirm once, then `POST /commit` with the same fields plus
   `preview_id`, `digest`, `confirm_catalog_only: true`.
4. Adopt the returned `review_revision`. `GET /batches?shop_id=...&limit=20`
   restores durable completed receipts after reload. Use `next_after` as `after`.
   Never automatically retry with another selection/digest after HTTP 409.

POSTs require ADMIN, current effective shop management permission, CSRF, and an
`Idempotency-Key`. Reads permit scoped ADMIN/STAFF. Actor and credentials are
server-owned. Revocation, session expiry/cancel and native connection identity
are checked on each command. A receipt retry returns `repeated=true` without
refetching or executing Core again; changing the payload under a key conflicts.
Another key for an already committed preview returns its same receipt after
current authorization. Another preview cannot execute the same choice twice.

`changes[]` identifies the decision and choice index, family key, selected metadata
source, proposed Core product/variant fields, original native links, reason codes,
and blocked state. Empty Core IDs mean a new Core entity. Successful receipts
fill Core/listing IDs and a Core fingerprint. Links preserve native string IDs,
original SKU, channel, account identity, generation and source fingerprint.
`source_metadata` preserves the adapter metadata namespace separately from options.
New Shopify links store InventoryItem/Location GIDs and tracking; Woo stores stock
mode; Tiki stores native Tiki SKU separately from seller SKU in its existing
metadata table. Missing operational identity remains an explicit readiness reason.
Existing-Core rows include `existing_core` metadata for an exact read-only preview.
Conflicting native inventory identity or pre-existing ACTIVE permission on a new
mapping blocks the choice; catalog review cannot inherit operational authority.
Verified model evidence is retained in Core catalog attributes and re-read by the
hard-rule loader, including significant punctuation such as S24+.
`active` describes an existing live mapping; a new link is always false.
An existing mapping/Core variant is preserved exactly, including live membership.
Parent color/size are represented on variants; other selected attributes remain
parent metadata. Family keys apply only to new parents within this batch and do
not merge existing Core products. Unrepresentable or conflicting rows remain in
staging with reasons; all representable rows commit in one transaction. A changed
proof refuses the batch and reports affected `decision_ids`; request a fresh
preview for the unaffected approved subset if appropriate.

If any member of a new family is blocked, the entire family stays staged with
`FAMILY_MEMBER_BLOCKED`; a blocked row cannot donate its master SKU or metadata.
An explicit fresh preview selecting only valid siblings may create their parent
using that subset's own SKU and metadata. Decision UUID ordering and input array
ordering do not change this rule.

Native detail refetch happens **outside** the Core transaction, both before
preview and before commit. All native fields, source revision, prices, stock,
image URLs and minimal raw evidence are compared. Downloaded image observations
are excluded because detail readers do not return them. Source coverage and DB
observation clocks are unchanged. At most 64 distinct snapshots per batch; HTTP
deadline 30 seconds. Missing readers, permission/capability failure, source
changes, revision/generation changes or expired 10-minute previews fail closed.

Refetch validates/canonicalizes both raw detail and stored snapshot through the
same `validateVariant` used by staging, including UTC microsecond timestamps,
empty collections and derived review reasons such as `STOCK_UNKNOWN`. Invalid
raw detail returns `CATALOG_SOURCE_INVALID`; this does not relax validation or
turn unknown stock into zero. Native read scope uses the scan's existing
five-minute overlap, not a new history/coverage claim. Actual source changes
continue to return `CATALOG_SOURCE_CHANGED`.

New parents use the Core create/import service's common transaction writer,
draft/inactive, VND, one zero balance and default zero POS quota per variant.
Missing price remains NULL and missing category remains empty, matching import;
no price, SKU or remote ID is invented. Original external SKUs must fit the
existing 128-character listing column; Core SKU/color/size obey Core constraints.
Core GTINs are normalized through the existing verified rules and checked for
equivalent stored GTINs. Concurrent catalog sessions serialize their final Core
validation; existing database unique indexes also arbitrate with normal writers.
Native tuple uniqueness is durable across scans. Re-scan recognizes unchanged
committed identities only while account, generation, source projection, Core
fingerprint and hard rules still agree. Changes require verification.

New links are `listed=false`, allocation `excluded`, ATS basis, with no target/pushed/reported
quantity. Existing live links are not deactivated. New inactive links receive
`IDENTITY_APPROVED`, which confers no write authority. No publication, price,
membership, inventory, order, allocation or synchronization event is emitted.
Identity history, choice checkpoints, audit and idempotency receipt commit with
Core or roll back together. Neither native client nor matcher is called in a DB
transaction. This does not perform stock takeover or activate any channel.

`source_image_urls` makes selected source media explicit in the preview. Image
URLs and observations stay staged (`SOURCE_MEDIA_REMAINS_STAGED`); this endpoint
does not download/copy remote images into Core's private image-byte library.
Use the existing reviewed Core media workflow for that operation. Catalog commit
is not evidence that product media or marketplace readiness is complete.

For new variants, the metadata listing supplies the initial price by default.
An optional `price_source_id` on a create choice selects a snapshot in the same
approved variant group. Its price must be present, integral, nonnegative VND
in the metadata currency. Zero is a price. Selecting another price does not
change the product name, attributes, photos, external prices or an existing
Core variant. Native proof is rechecked on preview and commit.

After commit a managing ADMIN can request
`GET /image?shop_id=…&preview_id=…&product_id=…&index=0`. The session, committed
receipt and created product scope the deduplicated, zero-based image list.
The server fetches only approved metadata URLs using the scanner's safe image
policy and `ONBOARDING_IMAGE_HOSTS` (empty denies all). The response is a
private, uncached JPEG or PNG with `X-Image-Count`. Selecting it in Seller
prepares a local file. The normal media upload still requires explicit action.
If the image is unavailable, the seller can choose a file from their device.

Typed conflicts use `{error:{code,message,decision_ids}}`; generic session/review
409 responses retain the existing Error shape. Typical typed codes:
`CATALOG_REVIEW_REQUIRED`, `CATALOG_ALREADY_COMMITTED`,
`CATALOG_SOURCE_CHANGED`, `CATALOG_SOURCE_UNVERIFIED`,
`CATALOG_SOURCE_INVALID`,
`CATALOG_READER_UNAVAILABLE`, `CATALOG_CONCURRENT_CONFLICT`.
Do not render arbitrary native failure text or log order/source payloads.

Contracts: `internal/transport/openapi.json`, generated
`apps/seller/src/api/generated/openapi.ts`, compile-time examples in
`onboarding-catalog.contract.test.ts`.
