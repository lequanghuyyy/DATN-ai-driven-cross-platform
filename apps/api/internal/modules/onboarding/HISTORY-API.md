# Historical order import · AI03-19 v1.0.0

`HistoricalOrderImportService` is assembled only when onboarding is enabled
(default OFF). It reuses task09 account registry, immutable observations and
per-native-line history, plus the four task11–14 `NativeReader` adapters. It
does not call `orders.Create`, inbound sale/lifecycle, reservation, allocation,
returns or any marketplace mutation. Payment history does not use the existing
`payment_observed` inbound event, which migration79 currently rejects.

All routes are below `/api/v1/onboarding/sessions/{sessionID}/orders`:

| Method/path | Input/output |
|---|---|
| POST `/backfill` | `HistoricalBackfillInput` → `HistoricalJob`; Idempotency-Key required |
| POST `/backfills/{jobID}/resume` | `HistoricalResumeInput` → `HistoricalJob` |
| GET `/backfills/{jobID}?shop_id=…&limit=50&after=…` | `HistoricalReport`; keyset page of at most 100 registries |
| POST `/history/{registryID}/links` | `HistoricalLineLinkInput` → latest `HistoricalOrder` |

OpenAPI owns these named schemas and generated Seller
`src/api/generated/openapi.ts` owns operation types. No UI implementation was
changed. Commands require ADMIN, current `can_manage` shop membership, active
user, same session scope and CSRF. GET permits current read membership. IDs,
revisions, native prices and amounts stay strings. Raw bodies/contact/credentials
are not accepted or returned. Unknown/duplicate JSON fields are rejected.

Backfill body:

```json
{
  "shop_id": "<uuid>",
  "scope_id": "<session scope uuid>",
  "expected_revision": "1",
  "orders_from": "2026-12-01T00:00:00Z",
  "orders_to": "2026-12-02T00:00:00Z"
}
```

The create revision is the **session** revision. The requested inclusive window
must fit its session. One request reads one native page, at most 50 orders. PENDING
means more source pages; COMPLETE means verified source pagination, **never**
permission for takeover. A replay of the same key/payload returns state without
another read. Different payload with the same key conflicts. Resume supplies
`{shop_id, expected_revision}` using the returned **job** revision. Continue
PENDING pages; inspect PARTIAL reason/coverage and explicitly retry the same job.
There is no new automatic scheduler. A disconnected/changed account, cancelled
or revised session, revoked actor or stale job revision cannot commit a page.

Native HTTP runs outside transactions. A committed 90-second DB-clock lease
fences each page. Lost requests/crashes can resume after expiry; older workers
cannot commit. The shared native window guard accepts a historical subwindow only
with a matching current DB job/lease/actor. Empty historical fields preserve the
original exact scan/capture overlap guard. This does not weaken shop/account,
country, sandbox/development, credential, permissions or location checks.

Checkpoint, normalized delivery inbox and imported registry membership commit
atomically. Missing/duplicate native line IDs, incomplete latest lines, missing
creation date, permission/coverage limits and failed pages keep the cursor and
page count. A stale complete page cannot seal over a newer incomplete registry
observation. Full orders are retained, including unresolved/deleted listings and
two lines with the same SKU at different prices. Latest revision selection and
cross-live deduplication use task09; opaque revision conflicts stay quarantined.
Old observations/lines and deliveries remain available in that registry.

A durable history identity with no Core order cannot be sold by a later poller
or webhook, even with a fresh delivery ID or after onboarding is disabled. The
shared ingress lock makes first import versus live sale atomic: either Core
already owns the sale, or the history fence quarantines it as UNADOPTED_SCOPE
before reservations/lifecycle. The server keeps a selective history-aware gate
when the optional feature is OFF; it leaves identities absent from history on
their previous live path. Owned Core orders retain normal task09 stale/account
guards and live lifecycle. Task23 must explicitly adopt an unowned open history
identity; importing or manually labeling a line never does so.

Reports contain requested window, actual native coverage per cursor, capabilities,
job progress, total registry count and original evidence: header, line IDs,
quantities, original unit prices, discounts/tax/fees/totals, payment/refunds,
fulfillment/cancellation source fields, source timestamps and test/redaction
flags. No Core repricing occurs. `order` is null if a conflicted registry has no
latest observation. Arrays of lines remain arrays for incomplete observations.
Reports follow the current shared latest observation, including later live
refund/cancel observations; they do not call the operational lifecycle.

`OBSERVE_ONLY` is proven closed item obligations; `AWAITING_RECONCILIATION` is an
open order awaiting explicit reconciliation. Mixed/partial, missing evidence,
unresolved lines or warehouse/seller fulfillment uncertainty are BLOCKED or
QUARANTINED. These are review/takeover blockers; they do not turn off unrelated
active live operations. `takeover_eligible` is always false in task19. No AI score,
payment status or header alone proves stock obligation/warehouse eligibility.

To label a historical SKU, send `shop_id`, current `observation_id`, exact
`line_key` (`native:<id>`), `variant_id`, the report's observation
`evidence_fingerprint`, `reason` (1–500 characters), and `confirmed:true`.
This records an immutable human-reviewed history-only link with actor/time/source
proof. It never changes the listing mapping, merges Core variants or grants
activation. A newer observation requires another review; an incompatible second
choice conflicts. The label does not clear incomplete/source conflict evidence.

Refund/cancel observations do not receive goods or restore inventory. For a
registry already linked with proven account identity to an eligible existing Core
order, use the existing authenticated/CSRF/idempotent order return commands:
create a return referencing its registry/refund in the reason, explicitly receive
quantities, then inspect sellable quantities. These commands record actor,
order/item provenance and keys. Receiving alone does not restore stock; inspection
does so exactly once. A history-only order without a Core order must await the
separate adoption/warehouse workflow; the importer creates no fake reservation
or Core order to enable a return. No new physical-return endpoint is added here.

Limits: one Core shop, VND, 200 native lines/order, 50 orders/page, 2000 committed
pages/job, window at most 3660 days and within session. Native history rights may
be narrower. CoveredFrom/To are native source evidence; lease/received timestamps
use DB clock and never fabricate source coverage. Review progress/evidence for
exact offline tests, fixture assumptions and NOT_RUN before task20 integration.
