# Related orders — read-only preview

POST `/api/v1/onboarding/sessions/{sessionID}/related-orders/check`
requires current ADMIN/manage membership, normal cookie CSRF or mobile bearer,
and `Idempotency-Key`. Body:

```json
{
  "shop_id": "<shop UUID>",
  "snapshot_id": "<current complete catalog snapshot UUID>",
  "orders_from": "2026-12-01T00:00:00Z",
  "orders_to": "2026-12-02T00:00:00Z"
}
```

Dates describe native order creation in [from,to), at most 366 days, after 2000
and no later than five minutes in the future. Snapshot authority derives the
shop, channel/account, environment, generation, product and variant IDs from the
current verified source. Draft requests are not order identities (400).
SKU is display data and never joins orders to products.

Response includes `check_id` (pagination chain), `id` (page), snapshot/channel/
product/variant scope, dates, page number, `status`, `complete`, `items`, optional
`safe_error_code` and `next_after`. On a successful PARTIAL page, pass
`after=next_after` with the exact same snapshot and dates to read the next page.
Do not stop on an empty page when next_after exists. Items contain only the
selected native product/variant lines; native order header amounts, if present,
refer to the whole order. No buyer contact data is requested.

A page has its own persisted request fingerprint, 45-second lease and stored
response. Same key/body replays without native IO, after reauthorizing the live
session and snapshot. A live duplicate returns 503 busy. Expired leases can be
reclaimed with the same key. Concurrent changed epochs, cancellation, membership
revocation or connection replacement cannot commit a page. A new key starts a
fresh check/retry. Repeated native cursors are blocked within the same check,
independently of later rereads of the same date interval. Maximum 2,000 pages.

Native permission/throttle/read/identity failures produce a BLOCKED page with
complete=false, no result lines and a safe code. Only verified terminal native
pagination can report COMPLETE. Missing line identity or incomplete lines cannot
silently become an empty successful result. `complete` is preview pagination,
never order capture/readback, receipt, history import or cutover coverage.

Only `onboarding_order_checks` preview rows are written. There is no call to
order intake, observation import, order creation, inventory, catalog commit or
handoff. This endpoint works on either catalog-only or legacy combined sessions;
it does not alter either session's readiness or order coverage.

Historical import remains separately confirmed on legacy explicit-window
sessions. Catalog-only scans reject that operational workflow with
ORDER_WORKFLOW_REQUIRED rather than borrowing preview coverage.
