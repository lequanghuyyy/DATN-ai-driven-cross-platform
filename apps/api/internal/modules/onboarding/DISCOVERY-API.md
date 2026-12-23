# AI03-24 Backend discovery/1 · v1.0.0

GET `/api/v1/onboarding/sessions/{sessionID}/inventory?shop_id=...` returns
`InventoryDirectory`: Core `variant_id`, `product_id`, SKU/name, balance version,
all old/new listings consuming that variant budget in the same shop, channel,
external identity/account/current generation, source status/issues and write scope.
The selection seed is a real listing on a session channel, including legacy rows
without catalog receipts. Never join by a SKU string. Other-shop variants/links are
not returned. Missing source evidence stays visible as blocked/UNKNOWN. Inactive
Core variants and shared Core scope carry issues. Inventory is ADMIN + current
managing membership and requires a live session. This is selection, not approval;
counting, preview and confirm retain their guards.

GET `.../checkpoints?shop_id=...&kind=backfill|preview|execution` returns
`CheckpointDirectory`: ID, session ID, status, revision, source session revision,
created/updated/expiry time, page count, stale flag and exact detail URL.
Backfill follows existing report STAFF/ADMIN membership rights. Preview/execution
require ADMIN/manage and are actor-bound. No other actor's plan is exposed.
Cancelled/expired sessions can recover their checkpoint IDs. Their current detail
GET may still reject; discovery never lifts detail/command expiry/scope guards.
`RECORDED` preview never means approved. `requires_detail_read` is always true;
UI must GET that exact ID and revalidate before any action, never auto-select latest.

Both lists: `limit` default25/max50, ascending UUID keyset `after`, returned
`next_after` (empty ends list), carry returned RFC3339 `as_of` on subsequent pages.
Creation cutoff excludes later inserts. Current metadata/status may change between
pages; as_of is not a bitemporal stock snapshot. No totals or unbounded arrays;
max100 listings/variant (exceeding returns400, never silent truncation).
`Cache-Control: no-store`. No SQL mutations, native API IO, allocation or activation.

Official OpenAPI schemas: InventoryDirectory/InventoryVariant/InventoryListing,
CheckpointDirectory/SessionCheckpoint. Generated types:
`apps/seller/src/api/generated/openapi.ts`, operations listOnboardingInventory and
listOnboardingCheckpoints. Flag remains off; no UI work in this delivery.

Inventory additionally returns `directory_revision`. Carry it on continuation;
missing value with after is400, a changed mapping/variant/source directory is409
and requires a fresh first page. This token is for directory consistency only,
not approval or an inventory version. No listing created_at column is assumed;
listing membership is protected by this token. Checkpoint pagination uses actual
immutable created_at timestamps with as_of. IDs remain strings throughout.


Product scans auto-select a shop only in the seller UI when the authorized shop
directory returns exactly one readable shop. Requests still name shop_id and all
server membership/single-shop guards run. Old checkpoint directories remain
readable under their existing access rules. Catalog readiness must not be inferred
from history/order checkpoint status, or vice versa; related-order preview pages
are not historical import checkpoints.
