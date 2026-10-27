# eBay Sandbox integration

## Scope currently implemented

The connector is opt-in and Sandbox-only. It supports eBay Seller authorization-code OAuth through an eBay-issued RuName, one-time short-lived state validation, encrypted access/refresh token storage, serialized refresh, and redacted connection status. OAuth is initiated by an ADMIN; the provider callback is unauthenticated by design and protected by the stored state.

Read operations currently supported are Seller identity and privilege verification, Inventory Item and Inventory Location reads, Offer list/detail reads, and Fulfillment order reads. Verification runs save operation, scope, HTTP status, request ID, safe error code, and evidence reference. The Seller UI exposes the connection in the Sales Channel workspace and provides Overview, Products, Inventory, Orders, History, and Settings views. Product mapping uses exact SKU only: preview re-reads the selected remote item, Offer, marketplace, location, and Core candidates; an ADMIN can then explicitly import eligible Core mappings. Mapping conflicts remain visible through the existing mapping-issue ledger.

The shared inventory dispatcher and reconciler can route eBay Sandbox listings through a read-only adapter. Reconciliation reads the exact mapped Offer's `availableQuantity`; the Inventory Item quantity is stored separately as evidence and is never treated as the Offer quantity. The adapter records a `BLOCKED / WRITE_DISABLED` outcome for any push and makes no eBay mutation.

When eBay is enabled and the existing inbound-order service is available (currently non-production server environments), a two-minute polling worker reads Fulfillment orders only for connected channels whose latest Seller verification passed. It uses an overlap window and per-channel PostgreSQL advisory lock, persists a minimized receipt ledger, and calls Core's inbound-order service only after currency and line-price checks. Core's existing idempotency and reservation rules remain the write boundary. Orders in non-VND currency, with mismatched Core prices, unsupported fulfillment state, or unresolved mappings remain quarantined/skipped with safe reason codes. Quarantined mapping/price issues are re-evaluated from the minimized receipt snapshot. There is no FX conversion or eBay order mutation.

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

When generating the token encryption key, use a cryptographically secure random source. The API refuses to start an enabled connector without credentials, a RuName, and a valid 32-byte key. It rejects every eBay write flag set to `true`; there is no supported way to enable remote writes in this implementation. Do not use Production credentials or a Production redirect.

The database migration is `apps/api/db/migrations/00043_ebay_sandbox_integration.sql`. Apply it through the project's normal migration procedure after reviewing the environment. It is not run automatically by the application.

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
- `GET /api/v1/channels/{channelId}/ebay/orders`
- `POST /api/v1/channels/{channelId}/ebay/mappings/preview`
- `POST /api/v1/channels/{channelId}/ebay/mappings/import`

Read endpoints require an authenticated Seller staff/admin session. OAuth start, verification, and mapping mutations require ADMIN plus CSRF protection. Mapping import writes only the Core channel mapping tables; it does not publish or mutate eBay resources.

## Not implemented / not verified

- No eBay inventory write adapter is implemented. The registered adapter only reads Offer/Inventory Item state; outbox pushes are terminally blocked with evidence, and no remote inventory update is possible.
- Polling and Core inbound ingestion are implemented for orders that pass the currency, mapping, price, and fulfillment checks. Actual Sandbox order ingestion has not been exercised. The connector intentionally quarantines non-VND orders because Core orders are VND-only.
- No eBay Notification subscription or delivery endpoint is implemented.
- Product creation or publishing is not implemented.
- The migration has not been applied to a database as part of this change, and no eBay Sandbox account was connected during implementation. OAuth exchange and remote API behavior still require environment-level Sandbox acceptance.

Remote inventory writes, product publishing, automated eBay cancellation/refund management, and Notifications remain unimplemented. Any future inventory writer must use the existing allocation/version lease, respect the eBay Offer versus Inventory Item quantity distinction, and verify by remote read-back before it can be enabled.

## eBay references checked

- [Authorization code flow](https://developer.ebay.com/develop/guides/sell/authorization)
- [Inventory API overview](https://developer.ebay.com/api-docs/sell/inventory/overview.html)
- [Fulfillment API](https://developer.ebay.com/develop/api/sell/fulfillment_api)
- [Discover unfulfilled orders and query limits](https://developer.ebay.com/api-docs/sell/static/orders/discovering-unfulfilled-orders.html)
- [Identity API](https://www.developer.ebay.com/develop/api/buy/identity_api)

