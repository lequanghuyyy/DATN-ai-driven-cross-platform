# Phase 02: Shared channel publication workflow

## Implemented surface

The API now exposes one product publication coordinator at:

- `GET /api/v1/products/{productId}/publications`
- `POST /api/v1/products/{productId}/publications/preview`
- `POST /api/v1/products/{productId}/publications`
- `POST /api/v1/products/{productId}/publications/{channelId}/retry`
- `GET /api/v1/products/{productId}/publications/{channelId}/history`

The product detail page shows publication, mapping, catalog delivery, and inventory delivery as separate statuses. Admins can preview a draft, request a Shopify draft, retry a failed or blocked draft after confirmation, and inspect attempts and evidence. The workflow reuses `shopify_product_sync_jobs`; publication intent and readback evidence are recorded in migration 57.

## State semantics

- A completed Shopify catalog export is `publication_state=draft`, `catalog_sync_state=verified`; the connector writes Shopify status `DRAFT` and reads the product back.
- Mapping reaches `verified` only after the product worker completes its remote readback.
- Inventory remains `not_synced` until the inventory worker supplies its own delivery evidence.
- A newer Core product version makes catalog state pending even if no connector job can be queued.
- Unsupported or unready operations are saved as `preflight_failed` with stable issue codes and evidence. They do not call a connector.

## Current capability boundary

Only `draft` on a connected and verified Shopify development store can be queued in this phase. Preflight checks the configured writer, shop identity/environment, the verified `product_write` capability and `write_products` scope, Core revision, product lifecycle, currency, complete SKU/color/size/price variants, and mapping/ownership conflicts.

Publish, unpublish, catalog resync, price resync, and inventory resync can be previewed. They remain fail-closed until their channel adapters can perform the action and verify remote state. eBay draft preview returns `PRODUCT_PUBLIC_IMAGE_URL_REQUIRED`: product media is private to the authenticated app and does not provide public HTTPS image URLs. Stop-selling never deletes a remote product or changes on-hand inventory.

## Verification

- Migration 57 up, guarded down with history, and clean down/up are covered by integration tests.
- Publication requests cover expected product version, request-key replay/conflict, per-product/channel/operation/version deduplication, resubmission after a corrected preflight, draft queueing, retry confirmation, read history, and unchanged inventory version.
- Shopify worker integration covers request/attempt state transitions, readback evidence, remote mapping verification, and independent inventory state.
- API and seller checks are run during the phase commit; the standard OpenAPI contract route walk includes the new endpoints.
