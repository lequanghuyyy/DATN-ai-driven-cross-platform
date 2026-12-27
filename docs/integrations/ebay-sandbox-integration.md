# eBay Sandbox integration

## Scope currently implemented

The connector is opt-in and Sandbox-only. It supports eBay Seller authorization-code OAuth through an eBay-issued RuName, one-time short-lived state validation, encrypted access/refresh token storage, serialized refresh, and redacted connection status. OAuth is initiated by an ADMIN; the provider callback is unauthenticated by design and protected by the stored state. The app requests read scopes by default and requests `sell.inventory` only when the Sandbox inventory writer or product publishing is explicitly enabled, and `sell.fulfillment` only when order writes are enabled.

Read operations currently supported are Seller identity and privilege verification, Inventory Item and Inventory Location reads, Offer list/detail reads, and Fulfillment order reads. Verification runs save operation, scope, HTTP status, request ID, safe error code, and evidence reference. The Seller UI exposes the connection in the Sales Channel workspace and provides Overview, Products, Inventory, Orders, History, and Settings views. Product mapping uses exact SKU only: preview re-reads the selected remote item, Offer, marketplace, location, and Core candidates; an ADMIN can then explicitly import eligible Core mappings. Mapping conflicts remain visible through the existing mapping-issue ledger.

The shared inventory dispatcher and reconciler can route eBay Sandbox listings through an eBay adapter. Reconciliation reads the exact mapped Offer and Inventory Item independently; effective published availability is their minimum. Quantity writes are opt-in with `EBAY_INVENTORY_WRITE_ENABLED=false` by default. When enabled, the writer still refuses outside a non-production Sandbox app environment, without a connected seller and granted `sell.inventory` scope, with stale Core inventory/version data, an inexact seller/SKU/Offer/marketplace/location mapping, multiple published offers for the SKU, or missing readiness evidence. It serializes updates by seller and SKU, uses eBay's bulk quantity endpoint for both Inventory Item and Offer quantities, does not retry an ambiguous write blindly, and reports success only after independently reading both values back and confirming they match. Raising remote stock is deferred unless order polling is current and there are no unresolved order receipts. No live Sandbox write was exercised during implementation.

When eBay is enabled and the existing inbound-order service is available (currently non-production server environments), a polling worker scheduled by `ORDER_POLL_INTERVAL` (default 10 seconds) reads Fulfillment orders only for connected channels whose latest Seller verification passed. It uses a bounded overlap window, validates pagination, holds a per-channel PostgreSQL advisory lock, and persists an idempotent receipt ledger. `EBAY_US` USD orders (and supported GBP, AUD, CAD, and EUR marketplaces) preserve the marketplace amount and currency in the eBay receipt and inbound event. Core order prices still come from the Core catalog and stay in the shop currency (currently VND); there is no FX conversion and marketplace amounts are never compared directly to VND prices. Unsupported marketplace currency, invalid money, unmapped SKU, or unsupported fulfillment state is quarantined with a safe reason code. Retryable mapping and ingestion issues are re-evaluated from the receipt snapshot. Malformed remote rows are recorded in a minimized failure ledger and stop cursor advancement. Polling never changes an eBay order.

Product publishing and shipping fulfillment writes were added after the first version of this page and are off by default. With `EBAY_PRODUCT_PUBLISH_ENABLED=true`, an ADMIN can queue a draft, sync, publish, withdraw or price-sync action for a product. A worker writes the Inventory Item, Inventory Item Group and Offer, then reads them back. With `EBAY_ORDER_WRITE_ENABLED=true`, an ADMIN can create a shipping fulfillment for an imported order that is packed or shipped in Core, with a confirmed carrier, tracking number and order lines. It is recorded as verified only after read-back. Neither path has been run on a connected Sandbox seller account.

## Cross-channel and recovery safeguards

- Inventory fan-out records a separate `sync_jobs` row and attempt for every listing. A blocked eBay writer does not stop Shopify or another channel. Failed/deferred work retries only its own nonterminal channel job; a prior success or superseded job is not sent again. The shared event remains failed/dead while any channel is unresolved, and delivered-channel evidence is derived from successful jobs.
- eBay upward inventory changes require a recent successful order poll and checkpoint, no polling error newer than the successful poll, no open malformed-order failure, no processing/failed/quarantined receipt, no pending inbound event, and no unexplained decrease from the last recorded remote quantity. An unexplained decrease is deferred until imported eBay order receipts account for it. A cursor older than the 90-day API coverage window raises `POLL_COVERAGE_GAP` and remains blocked for operator recovery.
- Before and after a write, the adapter checks Core version, exact listing `target_version` and `target_quantity`, current ATS allocation, on-hand/reserved/buffer, pushed version, listed state, seller readiness and scope, plus SKU/Offer/Listing/Marketplace/Location identity. A same-version quota or mapping change invalidates the old request.
- Bulk mutation acknowledgement is stored separately from remote observations. eBay returns per-SKU and per-Offer status codes (including partial bulk outcomes), so HTTP success alone is insufficient. The adapter validates the single requested SKU and Offer response, never retries an uncertain mutation blindly, reads both Inventory Item and Offer afterward, and records `VERIFIED` only when both match the target and the Core/listing state is still current. The effective available quantity is the lower of the Inventory Item and Offer quantities, per the [eBay bulk update guide](https://developer.ebay.com/api-docs/sell/static/inventory/bulk-updates.html).
- eBay reconciliation stays read-only when the Sandbox inventory writer is disabled. When explicitly enabled, reconciliation uses the same listing lease, adapter, inbound/order safety gates, independent remote reads, and evidence path as normal delivery; it does not contain a second mutation implementation. Shopify continues through its existing reconciliation path.
- Malformed order failures have open/retrying/blocked/resolved states and an audit row created before each retry, then completed with its result. `POST .../order-failures/{failureId}/retry` fetches the identified Sandbox order again and uses the normal receipt and Core inbound path. It resolves the failure only after the receipt proves Core imported the order. An invalid or missing external order ID remains blocked; there is no “skip order” action. Failure ledger entries are retained after recovery.
- The Seller overview reads polling counts/errors, pending and blocked channel jobs, and the last verified read-back from PostgreSQL. The Orders view lists malformed-order failures and exposes the retry action. Inventory mapping and History views continue to distinguish remote observations from verified writes.

### Evidence status for this bugfix branch

| Evidence label | Status | Evidence / limitation |
|---|---|---|
| CODE_COMPLETE | Implemented | Fan-out, upward safety, target checks, shared eBay repair gate, recovery ledger/API, operational UI, and migration 00049 are in source. |
| UNIT_TEST_PASS | PASS | Go syncing/eBay/orders/Shopify/transport tests, all 463 Seller Vitest tests, TypeScript typecheck, Seller build, OpenAPI generation and contract validation, and the frontend secret scan pass locally. |
| INTEGRATION_TEST_PASS | BLOCKED | Integration-tagged Go tests compile. Their PostgreSQL fixtures stop before connecting because `DB_PASSWORD` is unavailable; the database-backed assertions have not run. |
| SANDBOX_READ_VERIFIED | BLOCKED | No connected eBay Sandbox seller account was available for a live read. |
| SANDBOX_WRITE_VERIFIED | BLOCKED | Remote writes remain opt-in and were not enabled or sent. |
| END_TO_END_VERIFIED | BLOCKED | Requires the database integration suite and a connected Sandbox seller; this status is not inferred from mocked tests. |
| NOT_IMPLEMENTED | Changed after this branch | Product and Offer creation/publishing, price sync and fulfillment/tracking writes now exist behind flags and have no Sandbox run. Notifications remain out of scope. |

## Backend configuration

Add these values to the backend's local secret store or environment. Do not commit credentials or the encryption key.

```dotenv
EBAY_ENABLED=true
EBAY_ENVIRONMENT=sandbox
EBAY_CLIENT_ID=
EBAY_CLIENT_SECRET=
EBAY_REDIRECT_URI=<eBay-issued RuName>
EBAY_MARKETPLACE_ID=EBAY_US
EBAY_TOKEN_ENCRYPTION_KEY=<32 random bytes encoded as unpadded base64url>
EBAY_INVENTORY_WRITE_ENABLED=false
EBAY_PRODUCT_PUBLISH_ENABLED=false
EBAY_ORDER_WRITE_ENABLED=false
```

When generating the token encryption key, use a cryptographically secure random source. The API refuses to start an enabled connector without credentials, a RuName, and a valid 32-byte key. `EBAY_INVENTORY_WRITE_ENABLED` can opt into the guarded Sandbox quantity writer. `EBAY_PRODUCT_PUBLISH_ENABLED` turns on product publishing and `EBAY_ORDER_WRITE_ENABLED` turns on shipping fulfillment writes. Both require `EBAY_ENABLED=true` and the matching scope granted by the seller. The eBay connector itself is unavailable in `APP_ENV=production`, and Sandbox writes are rejected there as well. Do not use Production credentials or a Production redirect.

Apply migrations `apps/api/db/migrations/00043_ebay_sandbox_integration.sql` through `apps/api/db/migrations/00049_ebay_order_failure_recovery_audit.sql` with the project's normal migration procedure after reviewing the environment. They are not run automatically by the application. Migration 00048 creates the malformed-order ledger; migration 00049 adds resolution state, retry audit, and polling-error timestamps. Product publishing and fulfillment writes also need `00060_ebay_product_lifecycle.sql` and `00061_ebay_fulfillment_records.sql`.

## API surface

The contract is recorded in `apps/api/internal/transport/openapi.json` and generated Seller types:

- `GET /api/v1/integrations/ebay/status`
- `POST /api/v1/integrations/ebay/oauth/start`
- `GET /api/v1/integrations/ebay/oauth/callback` (state-protected provider callback)
- `POST /api/v1/channels/{channelId}/ebay/verify`
- `GET /api/v1/channels/{channelId}/ebay/capabilities`
- `GET /api/v1/channels/{channelId}/ebay/verifications`
- `GET /api/v1/channels/{channelId}/ebay/inventory-items`
- `GET /api/v1/channels/{channelId}/ebay/offers`
- `GET /api/v1/channels/{channelId}/ebay/offers/{offerId}`
- `GET /api/v1/channels/{channelId}/ebay/inventory-locations`
- `POST /api/v1/channels/{channelId}/ebay/inventory-locations`
- `POST /api/v1/channels/{channelId}/ebay/inventory-locations/{merchantLocationKey}/status`
- `GET /api/v1/channels/{channelId}/ebay/policies`
- `GET /api/v1/channels/{channelId}/ebay/category-tree`
- `GET /api/v1/channels/{channelId}/ebay/category-suggestions`
- `GET /api/v1/channels/{channelId}/ebay/category-aspects`
- `GET /api/v1/channels/{channelId}/ebay/products/{productId}/state`
- `GET /api/v1/channels/{channelId}/ebay/products/{productId}/jobs`
- `POST /api/v1/channels/{channelId}/ebay/products/{productId}/actions`
- `GET /api/v1/channels/{channelId}/ebay/orders`
- `GET /api/v1/channels/{channelId}/ebay/orders/{orderId}/fulfillments`
- `POST /api/v1/channels/{channelId}/ebay/orders/{orderId}/fulfillments`
- `GET /api/v1/channels/{channelId}/ebay/operational-status`
- `GET /api/v1/channels/{channelId}/ebay/order-failures`
- `GET /api/v1/channels/{channelId}/ebay/order-failures/{failureId}`
- `POST /api/v1/channels/{channelId}/ebay/order-failures/{failureId}/retry`
- `POST /api/v1/channels/{channelId}/ebay/mappings/preview`
- `POST /api/v1/channels/{channelId}/ebay/mappings/import`

Read endpoints require an authenticated Seller staff/admin session. OAuth start, verification, mapping mutations, inventory location changes, product actions, fulfillments, and malformed-order retries require ADMIN plus CSRF protection. Mapping import writes only the Core channel mapping tables; it does not publish or mutate eBay resources.

## Not implemented / not verified

- Product publishing and shipping fulfillment writes are implemented but not verified on a real Sandbox seller account. Once enabled and granted, their capability evidence is `GRANTED_UNTESTED / REMOTE_WRITE_NOT_VERIFIED`.
- eBay Notification topic discovery, subscription management, HTTPS delivery, and signature/public-key verification are not implemented. They require a configured public HTTPS endpoint and separately tested verification flow.
- No eBay Sandbox account was connected during implementation. OAuth exchange and remote API behavior—including quantity read-back—still require environment-level Sandbox acceptance. No remote mutation was sent.
- The migration has not been applied to the user's database as part of this change. Run the full migration sequence before enabling the connector.

Automated eBay cancellation/refund mutation is not implemented. Inbound cancellation states are observed by polling and handed to the existing Core inbound-order cancellation flow; no cancellation or refund is sent to eBay.

## eBay references checked

- [Authorization code flow](https://developer.ebay.com/develop/guides/sell/authorization)
- [Inventory API overview](https://developer.ebay.com/api-docs/sell/inventory/overview.html)
- [Bulk quantity and price updates](https://www.developer.ebay.com/api-docs/sell/static/inventory/bulk-updates.html)
- [Seller Account Management and business policies](https://developer.ebay.com/develop/guides/sell/account-management-guide)
- [Fulfillment API](https://developer.ebay.com/develop/api/sell/fulfillment_api)
- [Discover unfulfilled orders and query limits](https://developer.ebay.com/api-docs/sell/static/orders/discovering-unfulfilled-orders.html)
- [Notification API](https://developer.ebay.com/develop/api/buy/notification_api)
- [Identity API](https://www.developer.ebay.com/develop/api/buy/identity_api)
