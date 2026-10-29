# eBay Sandbox integration

## Scope currently implemented

The connector is opt-in and Sandbox-only. It supports eBay Seller authorization-code OAuth through an eBay-issued RuName, one-time short-lived state validation, encrypted access/refresh token storage, serialized refresh, and redacted connection status. OAuth is initiated by an ADMIN; the provider callback is unauthenticated by design and protected by the stored state. The app requests read scopes by default and requests `sell.inventory` only when the Sandbox inventory writer is explicitly enabled.

Read operations currently supported are Seller identity and privilege verification, Inventory Item and Inventory Location reads, Offer list/detail reads, and Fulfillment order reads. Verification runs save operation, scope, HTTP status, request ID, safe error code, and evidence reference. The Seller UI exposes the connection in the Sales Channel workspace and provides Overview, Products, Inventory, Orders, History, and Settings views. Product mapping uses exact SKU only: preview re-reads the selected remote item, Offer, marketplace, location, and Core candidates; an ADMIN can then explicitly import eligible Core mappings. Mapping conflicts remain visible through the existing mapping-issue ledger.

The shared inventory dispatcher and reconciler can route eBay Sandbox listings through an eBay adapter. Reconciliation reads the exact mapped Offer and Inventory Item independently; effective published availability is their minimum. Quantity writes are opt-in with `EBAY_INVENTORY_WRITE_ENABLED=false` by default. When enabled, the writer still refuses outside a non-production Sandbox app environment, without a connected seller and granted `sell.inventory` scope, with stale Core inventory/version data, an inexact seller/SKU/Offer/marketplace/location mapping, multiple published offers for the SKU, or missing readiness evidence. It serializes updates by seller and SKU, uses eBay's bulk quantity endpoint for both Inventory Item and Offer quantities, does not retry an ambiguous write blindly, and reports success only after independently reading both values back and confirming they match. Raising remote stock is deferred unless order polling is current and there are no unresolved order receipts. No live Sandbox write was exercised during implementation.

When eBay is enabled and the existing inbound-order service is available (currently non-production server environments), a two-minute polling worker reads Fulfillment orders only for connected channels whose latest Seller verification passed. It uses a bounded overlap window, validates pagination, holds a per-channel PostgreSQL advisory lock, and persists an idempotent receipt ledger. `EBAY_US` USD orders (and supported GBP, AUD, CAD, and EUR marketplaces) preserve the marketplace amount and currency in the eBay receipt and inbound event. Core order prices still come from the Core catalog and stay in the shop currency (currently VND); there is no FX conversion and marketplace amounts are never compared directly to VND prices. Unsupported marketplace currency, invalid money, unmapped SKU, or unsupported fulfillment state is quarantined with a safe reason code. Retryable mapping and ingestion issues are re-evaluated from the receipt snapshot. Malformed remote rows are recorded in a minimized failure ledger and stop cursor advancement. There is no eBay order mutation.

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

When generating the token encryption key, use a cryptographically secure random source. The API refuses to start an enabled connector without credentials, a RuName, and a valid 32-byte key. `EBAY_INVENTORY_WRITE_ENABLED` can opt into the guarded Sandbox quantity writer. Product publishing and shipment fulfillment writes are not implemented; setting `EBAY_PRODUCT_PUBLISH_ENABLED` or `EBAY_ORDER_WRITE_ENABLED` to `true` fails closed. The eBay connector itself is unavailable in `APP_ENV=production`, and Sandbox writes are rejected there as well. Do not use Production credentials or a Production redirect.

Apply migrations `apps/api/db/migrations/00043_ebay_sandbox_integration.sql` through `apps/api/db/migrations/00048_ebay_order_recovery.sql` with the project's normal migration procedure after reviewing the environment. They are not run automatically by the application. Migration 00048 adds malformed-order recovery evidence and request metadata to shared channel sync evidence.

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

- Product creation/publishing and shipment fulfillment/tracking writes are not implemented. The current Core model lacks the product media/attributes and shipping tracking data needed to do these safely. Their capability evidence is always `NOT_SUPPORTED / NOT_IMPLEMENTED`, and config flags fail closed.
- eBay Notification topic discovery, subscription management, HTTPS delivery, and signature/public-key verification are not implemented. They require a configured public HTTPS endpoint and separately tested verification flow.
- No eBay Sandbox account was connected during implementation. OAuth exchange and remote API behavior—including quantity read-back—still require environment-level Sandbox acceptance. No remote mutation was sent.
- The migration has not been applied to the user's database as part of this change. Run the full migration sequence before enabling the connector.

Automated eBay cancellation/refund mutation is not implemented. Inbound cancellation states are observed by polling and handed to the existing Core inbound-order cancellation flow; eBay itself is never mutated.

## eBay references checked

- [Authorization code flow](https://developer.ebay.com/develop/guides/sell/authorization)
- [Inventory API overview](https://developer.ebay.com/api-docs/sell/inventory/overview.html)
- [Bulk quantity and price updates](https://www.developer.ebay.com/api-docs/sell/static/inventory/bulk-updates.html)
- [Seller Account Management and business policies](https://developer.ebay.com/develop/guides/sell/account-management-guide)
- [Fulfillment API](https://developer.ebay.com/develop/api/sell/fulfillment_api)
- [Discover unfulfilled orders and query limits](https://developer.ebay.com/api-docs/sell/static/orders/discovering-unfulfilled-orders.html)
- [Notification API](https://developer.ebay.com/develop/api/buy/notification_api)
- [Identity API](https://www.developer.ebay.com/develop/api/buy/identity_api)
