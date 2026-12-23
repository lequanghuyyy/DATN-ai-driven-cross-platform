# Tiki onboarding reader · 1.0.0

Patch 1.0.1: a terminal order header cannot hide nonterminal, unrecognized or
contradictory item status. Such observations require reconciliation and cannot
seal the capture boundary; native statuses and absent physical quantities remain
unchanged. Optional seller objects at request root or in any child must match
the verified seller, including approved requests and unselected detail siblings.
Missing optional seller objects remain scoped by the authenticated connection;
an explicit foreign seller is never replaced with that scope.

`tikiscan.Reader` implements the task-10 `NativeReader` and is registered only
inside the existing default-off onboarding feature flag. It calls fixed GET
resources through the Tiki connector, using the encrypted server-side token.
It does not call mapping/import, stock-baseline verification, the business order
worker, OAuth Connect, or a queue/ACK endpoint.

The repository keeps `TIKI_SINGLE_SHOP_REQUIRED`. Its short token transaction
locks/checks the unique shop and exact channel, production environment, connected
seller, SID, credential fingerprint and generation, then commits before HTTP.
The reader additionally checks the active session/scope/revision/interval and
remote `/sellers/me` identity. An expired token or changed credential requires
the existing explicit connection flow and a fresh scan; the reader cannot
silently reconnect. With two shops, use a correctly configured, isolated
single-shop MVP installation; never remove the guard or delete a shop to pass.
API-direct success is not repository authorization. Shared worker authorization
and lease fences remain responsible for actor access and staging commits.

## Catalog and requests

Products use v2.1, `include=inventory`; details use
`includes=seller,inventory,attributes,images`. Native product IDs are separate
listing snapshots even when a master/super parent is shared; parent IDs are
retained as metadata. Native Tiki SKU and seller `original_sku` remain distinct.
Both documented attribute objects and attribute arrays are supported, with
duplicate option names rejected. Attributes cannot overwrite source metadata.
Description attributes populate description, not a trusted matching option.

Requests use v2, `include=products`, then detail for `create_product` in drafted
or approved state. A draft family is `tiki:request:{request_id}`, including
19-digit IDs without float conversion. Each child is namespaced by that request;
its tentative product ID stays metadata and cannot authorize a live detail or
write. A single unidentified child uses a request-local ordinal; these records
are review-only. Request name/images remain available when a tentative product
detail returns 404; the reader never needs that detail for a draft.

Approved requests add no second snapshot: their effective product IDs must
already exist in the current catalog run. A state change between list/detail,
an approved product not yet in catalog, or a drafted ID simultaneously found in
catalog fails the source for a fresh retry. Old snapshots remain archived;
only the current run is presented. Other request kinds/states are excluded,
not represented as readable drafts. Totals are verified per native resource,
not combined into an invented variant total. Page cursors bind the full scope;
duplicate IDs, missing pages and changing totals fail. Limits: 50 native rows
per page, 200 pages per resource, 100 snapshots per checkpoint, plus shared
task-10 limits.

`source_inventory` keeps each warehouse separately, including quantity,
available, reserved and sellable observations. No warehouse has been proved to
be Core's physical source at this phase; `observed_stock` stays null. Inactive
listings, empty seller SKU, draft requests and unverified warehouses remain
visible with reasons. Inventory read permission grants no write authority.

## Orders

Orders use v2 and an ascending creation-time walk with UTC+07:00 query dates.
Strict API boundaries expand by one second and results are filtered inclusively
to the exact requested UTC scope. Pagination proof records that filtered source
interval. `updated_*` filters are deprecated and unused. The common capture
starts before catalog IO and rereads details in its observed cycle; native
coverage never comes from the database's `ObservedAt` clock.

Details require explicit items, native invoice `items_count` and
`items_quantity`, unique item IDs, matching per-item seller, positive quantity,
and a present status-history array. Count/sum mismatch prevents inbox/page
checkpoints. Header/payment/confirmation never supplies a missing item status.
Unknown fulfillment, RMA/split or absent item status remains unknown and requires
reconciliation. Missing catalog product identity preserves the native order item
with the task-13 unverified-link marker; it cannot match Core by SKU alone.
Native historical prices, discounts, totals, payment status, fulfillment,
warehouse, inventory type and sanitized status histories are retained. Buyer
details, addresses and credentials are never persisted/logged by the adapter.

The native GET surface performs one bounded HTTP attempt (4 MiB, redirect
rejection, server host); common retry/cancellation/admission applies. Empty
arrays with complete paging are valid, 401/403 stop, missing evidence stops the
affected source. The live queue is untouched; durable inbox writes and common
page proof commit before cursor progress. `TakeoverEligible` remains false.

## Evidence limits

Offline fixtures are authored from the documented v2/v2.1 envelopes and existing
sanitized connector examples. Seven variants are a test/historical example,
never a runtime constant. No live seller permission, native API payload, actual
warehouse-to-Core linkage, historical completeness outside the selected interval,
or live queue takeover was verified. See the task-14 report for exact runs.

Protocol references (checked 2026-12-14):

- [Product API](https://open.tiki.vn/docs/docs/current/api-references/product-api/)
- [Order API v2](https://open.tiki.vn/docs/docs/current/api-references/order-api-v2/)
- [Order fields/status history](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-v2/)
- [Access scope](https://open.tiki.vn/docs/docs/current/getting-started/scope-of-access/)
