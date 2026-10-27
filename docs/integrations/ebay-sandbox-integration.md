# eBay Sandbox integration

## Scope currently implemented

The connector is opt-in and Sandbox-only. It supports eBay Seller authorization-code OAuth through an eBay-issued RuName, one-time short-lived state validation, encrypted access/refresh token storage, serialized refresh, and redacted connection status. OAuth is initiated by an ADMIN; the provider callback is unauthenticated by design and protected by the stored state.

Read-only operations currently supported are Seller identity and privilege verification, Inventory Item and Inventory Location reads, Offer list/detail reads, and Fulfillment order reads. Verification runs save operation, scope, HTTP status, request ID, safe error code, and evidence reference. The Seller UI exposes the connection in the Sales Channel workspace and provides Overview, Products, Inventory, Orders, History, and Settings views. Product mapping uses exact SKU only: preview re-reads the selected remote item, Offer, marketplace, location, and Core candidates; an ADMIN can then explicitly import eligible Core mappings. Mapping conflicts remain visible through the existing mapping-issue ledger.

The eBay integration does not write to eBay. Inventory write, product publish, and order write flags are hard-rejected when enabled. Remote order reads are an inspection view and do not mean orders have been ingested into Core.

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

- No eBay inventory delivery adapter is registered in the shared outbox dispatcher. No remote inventory update, read-back reconciliation, or allocation push is performed.
- No automatic order polling worker, cursor advancement, eBay receipt ledger, or inbound-order normalization into Core is implemented. The UI only reads remote orders. Currency handling and quarantine are therefore not exercised by this connector.
- No eBay Notification subscription or delivery endpoint is implemented.
- Product creation or publishing is not implemented.
- The migration has not been applied to a database as part of this change, and no eBay Sandbox account was connected during implementation. OAuth exchange and remote API behavior still require environment-level Sandbox acceptance.

These capabilities must be built against the existing `syncing.AdapterRouter` and Core inbound-order contract, with their own database/integration tests and idempotency/read-back evidence, before any write or automated ingestion is enabled.

## eBay references checked

- [Authorization code flow](https://developer.ebay.com/develop/guides/sell/authorization)
- [Inventory API overview](https://developer.ebay.com/api-docs/sell/inventory/overview.html)
- [Fulfillment API](https://developer.ebay.com/develop/api/sell/fulfillment_api)
- [Discover unfulfilled orders and query limits](https://developer.ebay.com/api-docs/sell/static/orders/discovering-unfulfilled-orders.html)
- [Identity API](https://www.developer.ebay.com/develop/api/buy/identity_api)

