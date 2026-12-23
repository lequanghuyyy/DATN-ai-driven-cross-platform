# Unified Orders API · AI03-20 Backend v1.0.0 (integration contract)

Backend owns OpenAPI and generated Seller `src/api/generated/openapi.ts`.
Frontend owns the Orders UI and UI tests. No UI code is implemented here.

New authenticated routes, enabled with onboarding:

| Route | Result |
|---|---|
| GET `/api/v1/orders/unified` | `UnifiedOrderPage` |
| GET `/api/v1/orders/unified/{logicalID}` | `UnifiedOrderDetail` |
| GET `/api/v1/orders/unified/resolve` | canonical logical ID for a Core or registry UUID |
| GET `/api/v1/orders/unified/export` | CSV using the same filters/projection |
| GET `/api/v1/reports/orders/unified` | same aggregate/coverage as list, grouped money by currency |

Filters: required `shop_id`; optional `channel_id`, `channel_code`, `status`,
`state` (open/closed/unknown), `from`, `to` (source creation date, `[from,to)`),
`sku`, `q` (order code/reference), `session_id`, `kind`. List adds `limit`
(1–100, default 50) and opaque `cursor`. Never send client credentials or actor ID.

The canonical ID is a dedicated read identity, not a remote ordinal or SKU. Use
`href` for `/orders/{logicalID}` navigation and `command_order_id` only for existing
Core commands when `can_operate=true`. A history-to-Core link keeps the older read
identity; if two formerly separate identities converge, old logical aliases keep
resolving to the canonical ID. Resolve legacy Core IDs when navigating an old link.

List, export and report use one deduplicated projection. A source+Core order is
one row. `total_amount` is a decimal string or null; totals are separate currency
buckets with known/unknown counts. Neither money nor units claim settled revenue.
Never sum different currencies or treat null/missing coverage as zero sales.

Authoritative imported native prices/lines remain attached after Core ownership.
Current native status/refunds and Core lifecycle are separately visible. Detail
includes original evidence, full source lines/unresolved state, Core snapshots
where present, and the task19 history-line verification context/endpoint. Viewing
never replays sale/cancel/return. Historical-only IDs cannot address Core commands.

Every page carries `dataset_revision`. Cursor binds actor and filter scope; any
committed read-model change rejects a stale next page with 409. Reload from page
one rather than merging stale pages. Timestamp ties use logical UUID as tiebreaker.
Export/report accept the same revision for comparison with the displayed list.

For export/report send `dataset_revision=page.summary.dataset_revision` together
with the exact list filters (omit page cursor and limit). A 409 requires a fresh
list and a new explicit export/report request. Export contains all matching rows,
not just the displayed page. Limits: 10,000 export rows, 200 coverage jobs per
request; narrow the filters when exceeded. Money represents original order value,
not settled revenue, refunds received, or accounting postings.

`order.can_operate` and `order.command_order_id` concern existing Core commands.
They require current ADMIN/STAFF membership and Core ownership. Existing command
roles, state checks and native guards still apply. They grant no permission to
verify historical lines. Historical-only orders have no command ID.

Detail `verification` is the server's current verification context:
`can_verify`, `reason`, `session_id`, `registry_id`, `observation_id`,
`evidence_fingerprint`, and `lines[{line_key,can_verify,reason,verified_variant_id}]`.
Use the selected line's permission, not Core operation permission. The backend
only supplies a nonempty `history_link_url` when the actor is active ADMIN with
effective `can_manage`, the session/scope/account/generation are still current,
and at least one native line has a unique known ID and no immutable manual link.
Revocation or a changed scope removes this capability; POST checks again.

POST that URL using task19 `HistoricalLineLinkInput`, the latest `verification`
context, selected eligible `line_key`, chosen `variant_id`, a human reason and
`confirmed:true`. The response is the actual `HistoricalOrder` receipt. Confirm
`receipt.registry_id === submitted.registry_id`,
`receipt.observation_id === submitted.observation_id`, and
`receipt.verified_lines[submitted.line_key] === submitted.variant_id` before
showing success. Then refetch detail and the list revision. The receipt is a
historical label only; it grants no inventory or takeover permission. A retry
of an identical accepted link is idempotent. Changed evidence requires refresh.
Do not use `commercial.observation_id` or its fingerprint as the current POST
context: original commercial evidence may be older than the latest observation.

AI03-20 v1.0.1 retry authorization: both Shopify receipt reprocess aliases
(`orders/receipts/{receiptId}/reprocess` and
`webhook-receipts/{receiptId}/reprocess`) use the same current ADMIN membership
check against the actual receipt's shop/channel/native identity. Webhook and
poll receipts are resolved explicitly; unknown, invalid or ambiguous receipt IDs
never reach requeue. A second Core shop still returns the MVP 409 guard.
Simulator retry resolves the stored event's shop and accepts simulated channels
only; simulator receive also requires current ADMIN shop membership. The eBay
order-failure retry alias uses its channel scope. Existing native lifecycle,
source and CSRF guards remain in force. These checks apply with onboarding
enabled; the feature flag remains off by default. No response/type shape changed.

OpenAPI schemas `UnifiedOrderPage`, `UnifiedOrderDetail`, `UnifiedSummary`,
`UnifiedVerification` and `UnifiedLinePermission` are generated in Seller
`src/api/generated/openapi.ts`. UI should consume these fields without inferring
capabilities from role names, order states, or the presence of commercial data.

Coverage exposes requested/observed windows, source capabilities/limits, history,
open and blocked counts; source test flags remain in detail evidence. Closed
observe-only history is not counted as blocked just because it has no Core owner.
Open historical obligations require reconciliation before operation. Existing POS
and accounting/revenue reports retain their Core definitions; the unified screen,
its CSV and its order-value report must all use the new routes above.
`session_id` lets the onboarding handoff open the exact
Orders subset; preserve it in back navigation. See progress/evidence for the
verified final shape, limits and tests before UI integration.
