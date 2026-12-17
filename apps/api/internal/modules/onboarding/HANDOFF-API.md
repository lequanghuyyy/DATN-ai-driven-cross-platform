# AI03-23 · Backend handoff/1 · v1.0.0

Backend contract for task24; no UI implementation here. Routes are gated by
`ONBOARDING_ENABLED` (default false), ADMIN + current managing membership, same
shop/session and plan owner. Cookie mutations require CSRF.

- POST `/api/v1/onboarding/sessions/{sessionID}/cutover/confirm`, mandatory
  `Idempotency-Key`, `HandoffConfirmInput`,202 `HandoffExecution`.
- GET `/api/v1/onboarding/sessions/{sessionID}/cutover/executions/{executionID}?shop_id=...`,200.
- POST `.../cutover/executions/{executionID}/resume`, `HandoffResumeInput`,202.

Confirm fields: `shop_id`, `expected_revision` (session revision string),
`preview_id`, `digest`, explicit `variant_ids[]`, `window_from/to` (UTC RFC3339),
`control_all_budget_listings:true`, `confirm_core_effects:true`,
`confirm_open_orders:true`, `tiki_zero_listing_ids[]`. The window starts within
one minute of the DB clock and ends within the preview TTL (at most10 minutes).
All selected rows must be current/reviewable and identity approved. A Tiki target
needs explicit zero consent even when its final target is positive: its safe
transition includes zero. Unselected/outside quotas are not overwritten.

`control_all_budget_listings` explicitly acknowledges temporary checkout control
over every listing consuming this SKU's budget, including old channels. It never
grants a quota reset. Evidence comes from a **server-supplied capability provider**;
a browser flag/receipt cannot prove pause, readback or permission. A missing
provider prevents new confirmations in the server. Previously queued work still
fails closed. The native readers alone cannot pause checkout.

## Product setup and transfer without inventory adjustments

Managing admins can read `GET /api/v1/onboarding/products/{productID}/setup`.
The server checks the single-shop membership and resolves the committed receipt,
linked variants, listings, open sessions and stock management issues. These
observations help the seller prepare. Only a fresh cutover preview and confirmed
execution can establish authority. Reviewing images remains possible after an
old scan closes, subject to current permissions and the committed receipt.

The seller enters physical counts and proposed per-listing quantities locally.
Reading order coverage is a separate choice covering the whole set of accounts.
The UI asks before closing a prior matching scan. Closing it and opening a new
one are separate commands. If the new scan fails to start, the old scan stays
closed. The existing inventory ledger changes only during the confirmed Core
phase. A verified handoff grants ongoing operational permissions, so running it
is inappropriate during a read-only test.

The API can integrate a separately operated checkout service via server-only
`ONBOARDING_CHECKOUT_ORIGIN` (HTTPS) and `ONBOARDING_CHECKOUT_KEY` (32 or more
characters). Both default to empty. No such service is bundled with Compose.
The controller must implement the actual store-side controls for Shopify,
WooCommerce and Lazada. Each platform must also pass its existing write gates.
An unavailable platform, unknown stock or any proposed quantity different from
verified stock blocks the transfer. The client implements no stock mutation.

POST JSON under `/v1/checkout/{hold,verify,read,release,released}` uses a bearer
credential and the checkoutRequest/checkoutReply structs in checkout_controller.go.
The service must authenticate requests, bind the full account, generation,
listing and warehouse tuple, hold every checkout until release with automatic
expiry at the end of the approved window, and read native stock independently.
Hold/release retries are idempotent by execution and window. Echo the current
nonce even on retry. Verify and released must re-observe actual state. The read
response must include quantity (including explicit zero), native identity and
receipt. Never deploy the test transport as an operational service.

States: QUEUED/RUNNING/PARTIAL/BLOCKED/VERIFIED; phases QUIESCE → REFRESH →
DECREASE → CORE → INCREASE → VERIFY → ACTIVATE → RELEASE → DONE. Read the returned
`revision` string for resume CAS; do not infer success from HTTP202. `core_applied`
states whether the atomic Core command/obligation transaction committed. `steps`
shows exact listing/direction/target/readback/status/attempt count. Unknown writes
are observed before retry; no restoring old remote quantities as rollback.

Resume input: `shop_id`, `expected_execution_revision`, optional `reconfirm`
(a complete fresh `HandoffConfirmInput`). Same approval can resume an unchanged
partial within its window. Expired/changed proof needs a newly reviewed preview
with the same SKU/listing/account identities. A replacement approval retains
Core/order receipts; it never repeats a baseline or sale. Old steps are archived
in immutable audit before replacing their command plan.

OpenAPI: `apps/api/internal/transport/openapi.json`, schemas `HandoffConfirmInput`,
`HandoffResumeInput`, `HandoffExecution`, `HandoffStep`. Generated types:
`apps/seller/src/api/generated/openapi.ts`; operations `confirmOnboardingCutover`,
`getOnboardingCutoverExecution`, `resumeOnboardingCutover`.
Native SDK credentials, environment/write/import flags and warehouse
proof remain server owned; no provider or native endpoint can be supplied by UI.

Outbound fences cover every listing consuming the selected SKU budget while the
server holds checkout control, including outside listings. Outside quantities,
allocation revisions and membership are retained. Ordinary allocator/outbox work
for the claimed SKU waits; unrelated SKUs continue. Core-created events are owned
by the execution and finalized only after independent remote readback. Existing
ordinary events are retained. Inbound obligation ownership is recorded separately
once Core commits, so safely identified new live orders can be accepted during a
partial handoff without granting outbound writes.

A provider's release operation must independently observe its own receipt and be
idempotent if the previous release succeeded before a crash. Every provider
mutation/retry must invoke the server Guard immediately before HTTP. Observation
time comes from the DB callback after HTTP; native coverage stays independent.
A replacement approval may recognize an independently read quantity previously
sent by this execution; it never assumes that an UNKNOWN write succeeded.

Tiki confirmation is blocked with `TIKI_ORDER_IMPORT_DISABLED` whenever the
server's existing order-import flag is off, even if no Tiki order is open yet.
The caller cannot enable that flag. Native seller prices/totals are retained in
the historical registry and external commercial snapshots consumed by unified
Orders/export/reports. Core commands keep the existing separate catalogue
subtotal; handoff never overwrites product prices or reprices old Core orders.
