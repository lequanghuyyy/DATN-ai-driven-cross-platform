# OctoFlow multi-channel commerce audit

Audit baseline: fetched `origin/main`, `b0e430aa0030b62216da9355b49edf45c59b94c3` (2026-10-31).
Implementation branch: `feat/multichannel-commerce-completion`.

## Dependency map

| Capability | Current path | Evidence / boundary |
|---|---|---|
| Product read | Seller `ProductDetailPage` → `getProduct` → `GET /api/v1/products/{productId}` → products handler/repository → sqlc → PostgreSQL | `apps/seller/src/features/products/ProductDetailPage.tsx`, `apps/seller/src/api/products.ts`, `apps/api/internal/transport/router.go`, `apps/api/internal/modules/products/repository.go`, `apps/api/db/queries/products.sql` |
| Product media | Seller media manager → authenticated media routes → product media service → PostgreSQL bytea storage with scope/order/primary metadata and actor audit | `apps/seller/src/features/products/components/ProductMediaManager.tsx`, `apps/api/internal/modules/products/media.go`, `apps/api/db/migrations/00056_product_media.sql` |
| Variant catalog write | Seller `VariantEditor` → `PATCH /api/v1/products/{productId}/variants/{variantId}` → authenticated/admin + CSRF route → products service transaction → idempotency command, row lock, variant update, audit | `apps/seller/src/features/products/components/VariantEditor.tsx`, `apps/api/internal/transport/router.go`, `apps/api/internal/modules/products/variant.go`, `apps/api/db/queries/products.sql` |
| Shopify catalog delivery | Product/variant database triggers increment `products.shopify_sync_version` and create a durable job for a connected Development Store; worker leases jobs and calls the Shopify adapter's `productSet` flow with readback | `apps/api/db/migrations/00046_shopify_sync_evidence.sql`, `apps/api/internal/modules/shopify/product_sync_worker.go`, `apps/api/internal/modules/shopify/product_export.go`; the independent version does not reuse `inventory_balances.version` |
| Inventory delivery | Inventory business transaction → transactional sync event/outbox → per-listing jobs, ATS allocation, connector writer, remote observation/readback | `docs/specs/inventory-lifecycle.md`, `apps/api/internal/modules/syncing`, `apps/api/internal/modules/shopify`; catalog edits do not write balances |
| External product mapping | Connector product reads and explicit SKU mapping; each connector has its own repository and capability gates | `apps/api/internal/modules/shopify/mapping.go`, `apps/api/internal/modules/woocommerce`, `apps/api/internal/modules/ebay`; import does not create physical stock |
| Receiving / cost | Receiving creates inventory through its receipt workflow. Product and variant schema currently has no unit-cost field. | `apps/api/internal/modules/receiving`, `apps/api/db/migrations/00020_goods_receiving.sql` |

## Product gaps found against code

| Requirement | Baseline finding | Evidence |
|---|---|---|
| Edit variant price | `price_minor` is stored and returned, and create/import paths can set it, but the update request, SQL update and editor omit it. | `apps/api/internal/modules/products/variant.go`, `apps/api/db/queries/products.sql`, `apps/seller/src/features/products/components/VariantEditor.tsx` |
| Price audit and concurrency | Existing `variant_update_audit` records SKU/color/size/reason/time only; it has no price pair or actor. The detail response does not expose the existing independent product sync version for optimistic checks. | `apps/api/db/migrations/00018_variant_update.sql`, `apps/api/db/queries/products.sql`, `apps/api/internal/modules/products/model.go` |
| Marketplace catalog fields | Core has name, description, brand, category, color, size, SKU, barcode, price, currency and status. There are no product media tables, general product attributes, shipping dimensions or weights. | `apps/api/db/migrations/00001_inventory.sql`, `00004_catalog_listing.sql`, `apps/api/internal/modules/products/model.go` |
| Image safety and storage | No product image upload/storage path or image validation/SSRF policy exists in the product module. | `rg` audit of `apps/api/internal/modules/products`, `apps/api/db/migrations`, and `apps/seller/src/features/products` |
| Receiving unit cost | Receiving records quantity and inventory movements but not a received unit cost suitable for a later cost report. | `apps/api/db/migrations/00020_goods_receiving.sql`, `apps/api/internal/modules/receiving` |
| Shopify product sync | Current code already has a gated product writer, durable versioned jobs, trigger fan-out and remote readback. Feature flag is separate from inventory writes and defaults off. | `apps/api/internal/modules/shopify/product_sync_worker.go`, `product_export.go`, `docs/integrations/shopify-integration.md` |
| WooCommerce product write | Current integration supports catalog reads/mapping and inbound orders; product-write configuration remains fail-closed. | `apps/api/internal/modules/woocommerce/config.go`, `docs/integrations/woocommerce-integration.md`, `docs/integrations/woocommerce-acceptance.md` |
| eBay product publishing | Inventory item and order reads exist, while product/offer publishing and fulfillment write are explicitly unsupported and their flags fail closed. | `docs/integrations/ebay-sandbox-integration.md`, `apps/api/internal/modules/ebay` |

## Documentation/code reconciliation

The repository's dated Shopify acceptance section says automatic product-change queueing was not implemented. That statement is stale relative to current `main`: migration `00046` adds the version trigger and transactional sync-job enqueue, and the current worker processes those jobs. This audit treats the fetched code/schema as the baseline and keeps live API mutation evidence separate from local implementation evidence.

## Phase 01 implementation sequence

1. Add price edits to the existing idempotent variant update without touching inventory.
2. Use the independent product version for stale-write rejection; record old/new price, actor and time transactionally.
3. Expose the edit in the live product detail UI and show per-channel sync state only where an API already supplies evidence.
4. Continue with additive marketplace catalog fields/media after validating storage and export ownership boundaries.

## Phase 01 progress

- Variant price edits now use the existing catalog revision for stale-write rejection, record old/new price with actor and timestamp, and flow through the existing versioned Shopify product queue. Price edits do not touch inventory balances.
- Receipt lines now accept an optional non-negative supplier unit cost in Core currency minor units. Unknown cost remains null; zero is valid. The value is receipt evidence only and does not change stock.
- Product create and edit now support short descriptions, string attributes, optional weight in grams, optional dimensions in millimeters, and an explicitly selected generic condition. Updates use the independent product revision, append an actor/time snapshot, and enqueue the existing product sync job without changing stock.
- Product images now use a private PostgreSQL store, bounded JPEG/PNG validation, product/variant scope, stable order and one representative image per scope. Reads require an authenticated staff/admin session; mutations require admin plus CSRF. Image uploads accept bytes only, so they cannot cause the server to fetch an attacker-controlled URL. Every successful media mutation records actor and before/after scope snapshots, advances the product revision, and creates the existing Shopify catalog queue job without changing inventory. The 5 MB per-image, 40-megapixel, 50 MB per-product and image-count limits bound database growth.
- The media API intentionally does not issue public image URLs. eBay publishing must continue to fail closed until a verified public HTTPS media origin and availability check exist; local authenticated paths are not public marketplace URLs. The existing Shopify exporter has not yet been extended to write/read back media, which belongs to the connector synchronization phase.
