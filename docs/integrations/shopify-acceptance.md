# Shopify integration acceptance

Run date for this workspace: 2026-10-27 (Asia/Saigon).

Overall live integration status: `NOT_VERIFIED`. `PASS` means a local automated check completed. `SKIP` means a test command was run but its external test dependency was unavailable. `BLOCKED` means a live acceptance step needs a product, local backend/database, webhook endpoint, or explicit write approval. `SUPERSEDED` means a later dated read changed that observation. Read-only Shopify Admin API checks ran on 2026-10-27. No inventory write or test order was run. The earlier rows below preserve a prior same-day baseline; the newer dated acceptance section supersedes its Shopify currency and catalog observations.

| Phase / case | Status | Evidence |
| --- | --- | --- |
| Branch is `feat/shopify-dev-store-integration` from current `origin/main` | PASS | Branch created from fetched `origin/main` at `cdfd44eb9fab0948d3a4a6da776aa63b493ebe41`. |
| Config defaults, domain/version/URL validation and secret redaction | PASS | `apps/api/internal/config` tests. |
| Client Credentials form, token caching/early refresh, concurrent exchange and safe retries | PASS | Shopify API client unit tests. |
| Missing scopes, `shop_not_permitted`, GraphQL error classification and quantity mutation `userErrors` | PASS | Shopify API client unit tests. |
| Shopify write scopes imply their matching read scopes | PASS | Confirmed by Shopify `currentAppInstallation` and covered by a unit test. |
| Exact mapping validation, duplicate SKU, invalid IDs, missing inventory, tracking and location | PASS | Shopify mapping unit tests. |
| Stable idempotency key for one logical quantity write | PASS | Shopify mapping/sync unit tests. |
| Webhook HMAC, order normalization, cancellation normalization | PASS | Shopify webhook unit tests. |
| Adapter routing refuses unconfigured channels and keeps simulator isolated | PASS | `apps/api/internal/modules/syncing` router unit test. |
| Shopify exact SKU import and repeated import idempotency against PostgreSQL | SKIP | `go test -tags=integration ./internal/modules/shopify` was run; `APP_ENV=test` and `DATABASE_URL` are not set. |
| Inventory exact ATS allocation, CAS, lost acknowledgement and independent read-back | SKIP | The DB-backed integration test uses an HTTP GraphQL mock; `APP_ENV=test` and `DATABASE_URL` are not set. |
| Shopify receipt duplicate and Core inbound order idempotency against PostgreSQL | SKIP | Same integration test gate. |
| Cancellation arriving before order creation against PostgreSQL | SKIP | Same integration test gate; it uses a disposable schema when enabled. |
| Full Go unit suite | PASS | `go test ./...` completed on 2026-10-27. |
| Seller typecheck | PASS | `npm run typecheck` completed on 2026-10-27. |
| OpenAPI contract validation and generated TypeScript stability | PASS | `npm run validate:contracts`; repeated `npm run api:generate` produced the same output. |
| Frontend secret policy | PASS | `npm run check:secrets` completed on 2026-10-27. |
| Seller unit suite | PASS | `npm test`: 51 files and 445 tests passed on 2026-10-27. |
| Local Shopify configuration | PASS | Ignored root `.env` contains domain, verified active location, API version `2026-10`, and `SHOPIFY_ENABLED=true`; `SHOPIFY_WRITE_ENABLED=false`. |
| Client Credentials exchange | PASS | Shopify issued a token; token value was not printed or persisted. |
| Shop identity and currency read | PASS | GraphQL returned `OctoFlow Store`, `octoflow-store.myshopify.com`, currency `USD`. |
| Shop/Core currency compatibility for inbound orders | SUPERSEDED | The earlier read reported `USD`; the later read-only acceptance below verified Shopify and Core are both `VND`. |
| Granted app permissions | PASS | `currentAppInstallation` confirmed `read_products`, `read_inventory`, `read_locations`, `read_orders`, `write_products`, and `write_inventory`. `write_webhooks` is not granted. |
| Active location read | PASS | Shopify returned one active location; its GID is stored only in ignored local `.env`. |
| Product variant page read | SUPERSEDED | The earlier read returned zero variants; the later complete paginated read found the four target SKUs documented below. |
| Opt-in live connection test | PASS | `go test -tags=live ./internal/modules/shopify -run '^TestShopifyLiveConnectionReadOnly$' -v`; shop identity, product page and one location read; no writes. |
| OctoFlow channel registration through backend | PASS | User verified the connection from the Seller UI. `/api/v1/system` reports `shopify_integration_enabled=true` and `shopify_connection_verified=true`; the database has a `shopify` sandbox channel and verified connection for the configured domain. |
| Local Docker stack | PASS | `docker compose up -d --build` completed after fixing duplicate migration numbering; `/health/ready` returned `ready` and the web app returned HTTP 200 on 2026-10-27. |
| Local channel seed | PASS | `dbtools seed-channels` created 3 channels and 4 mappings; Shopify still has no SKU mappings. |
| Local catalog seed | BLOCKED | The safety guard found existing demo variant IDs whose color/size values differ from the seed. The transaction rolled back without changing catalog data. |
| Core catalog to Shopify catalog | CODE READY / LIVE BLOCKED | Added an admin-only, CSRF-protected, idempotent product upsert that sends one Core product and its complete SKU/price/options as a Shopify draft. It checks Core currency, the last verified store currency, and Shopify's live currency are all VND before mutation. `SHOPIFY_PRODUCT_WRITE_ENABLED` is separate from inventory writes and defaults to false; local dev configuration enables it for the approved one-product trial. The current verified store currency is still USD, so no product was pushed. |
| Product export safety and contract | PASS | `productSet` uses a unique Core product ID, exports complete Core variant/options data, escapes plain-text descriptions, creates drafts, and sends no stock or order data. Targeted Go/frontend tests, OpenAPI validation, full Go tests and Seller tests passed. |
| Real SKU mapping | SUPERSEDED | The earlier read found no variants. The later read found all four target SKUs, but they are Draft and untracked; the current mapping blocker is documented below. |
| Remote inventory mutation with independent read-back | BLOCKED | `SHOPIFY_WRITE_ENABLED` remains false; the user approved only a one-product catalog trial. No inventory write was attempted. |
| Shopify order webhook subscription and Core outbox flow | BLOCKED | No public HTTPS webhook URL is configured; app also lacks `write_webhooks`. No live order was created. |
| Live retry/reconciliation behavior | BLOCKED | Requires a connected Dev Store and recorded live observations. |

## Real listing mapping and channel UI acceptance (2026-10-27)

This run extends the earlier acceptance record. The API was read-only: no Shopify mutation was attempted, and the local public database was not migrated or written. The live test returned `LIVE_VERIFICATION_BLOCKED` after reading the complete catalog because all four matching listings are Draft and have inventory tracking disabled. Therefore no live mapping was imported or claimed as complete.

| Check | Status | Evidence |
| --- | --- | --- |
| Current branch and fetched upstream | PASS | Branch: `feat/shopify-real-listing-mapping-channel-ui`; fetched `origin/main` at `b45de596eac3b547a286b5dc0c6ec3ca521aa1ec`. Worktree started from `53205231be49c594d62bca34ab6352f498a0900b`, which contains the preceding verified Shopify sandbox-permissions change. |
| Shopify identity, environment, scopes and location | PASS | Read-only GraphQL check: `octoflow-store.myshopify.com`, Shop GID `gid://shopify/Shop/100928979251`, verified Development Store, currency `VND`, API `2026-10`; required scopes `read_products`, `read_inventory`, `read_locations`; active configured Location GID `gid://shopify/Location/115353157939`. Identity was verified at `2026-10-27T05:17:16.3322454Z`. |
| Core catalog fixtures | PASS | Read-only Core DB query confirmed all four active SKUs under Product UUID `10000000-0000-4000-8000-000000000001`, Core Shop UUID `10000000-0000-4000-8000-0000000000f1`, and Shopify Channel UUID `6d2ed413-4bda-486f-b580-ef36a708721e`. |
| Four real Shopify SKU listings | PASS — read only | All exact SKUs were present in the complete paginated Shopify response. Each belongs to Product GID `gid://shopify/Product/15445916483891`, has inventory at the configured active location, and was returned with the following identifiers. |
| `SHOE-001-BLK-41` | BLOCKED for mapping | Core Variant UUID `20000000-0000-4000-8000-000000000001`; Shopify Variant GID `gid://shopify/ProductVariant/67802995163443`; Inventory Item GID `gid://shopify/InventoryItem/69788866740531`; product status `DRAFT`; tracking `false`. |
| `SHOE-001-BLK-42` | BLOCKED for mapping | Core Variant UUID `20000000-0000-4000-8000-000000000002`; Shopify Variant GID `gid://shopify/ProductVariant/67802995196211`; Inventory Item GID `gid://shopify/InventoryItem/69788866773299`; product status `DRAFT`; tracking `false`. |
| `SHOE-001-WHT-41` | BLOCKED for mapping | Core Variant UUID `20000000-0000-4000-8000-000000000003`; Shopify Variant GID `gid://shopify/ProductVariant/67802995228979`; Inventory Item GID `gid://shopify/InventoryItem/69788866806067`; product status `DRAFT`; tracking `false`. |
| `SHOE-001-WHT-42` | BLOCKED for mapping | Core Variant UUID `20000000-0000-4000-8000-000000000004`; Shopify Variant GID `gid://shopify/ProductVariant/67802995261747`; Inventory Item GID `gid://shopify/InventoryItem/69788866838835`; product status `DRAFT`; tracking `false`. |
| Live import and database read-back | BLOCKED, safely not attempted | The acceptance gate rejects Draft and untracked listings before mapping. The test did not call an import mutation or write to Shopify. Existing public DB channel mappings were read as empty; that DB remains at schema migration 00040. Migration `00041` and its mapping changes were exercised in disposable integration-test schemas. |
| Shopify mapper and pagination unit tests | PASS | `go test ./...`, including exact SKU/GID validation, incomplete pagination rejection and active-location identity cases. |
| PostgreSQL integration tests | PASS | With `APP_ENV=test` and the local Docker PostgreSQL credentials supplied as `DB_*`, `go test -p 1 -tags=integration ./internal/modules/shopify ./internal/modules/channels ./internal/transport` passed. Tests created and dropped disposable schemas. |
| Seller unit tests, types, build and contracts | PASS | `npm test` (53 files, 453 tests), `npm run typecheck`, `npm run build`, `npm run api:generate`, `npm run validate:contracts`, and `npm run check:secrets` passed. Build emitted the existing 500 KB chunk-size warning. |
| Channel Playwright E2E | BLOCKED | The workspace has only the PostgreSQL container running; no API/web stack or E2E login environment (`E2E_AUTH_EMAIL`, `E2E_AUTH_PASSWORD`) is available. Browser E2E was not represented as passed. |
| Capacitor and native verification | PARTIAL / BLOCKED | `npm run mobile:verify`: frontend build and Android Capacitor sync passed. Android run/build is blocked because `ANDROID_SDK_ROOT`/`ANDROID_HOME` is unset; native API packaging is blocked because `VITE_API_URL` is unset; iOS requires macOS/Xcode, unavailable on this Windows host. Local ignored report: `evidence/mobile/mobile-verification.json`. |
| Secret scan | PASS | Frontend source and generated bundles checked: zero local env files in the Seller source scan and no detected secrets. Shopify write flags were forced off only in the live-test process; the ignored `.env` was not edited. |

To complete live mapping acceptance, publish the four Shopify listings as Active, enable inventory tracking for each at the configured location, then run the admin-only import and verify the four stored Core UUID ↔ Shopify GID pairs through the Go API and database. No currency change or inventory write is needed for that read-and-map flow.

## Required operator steps for live acceptance

1. Rotate the client secret in Shopify Dev Dashboard because the previous value was pasted into chat, then update it in the ignored local `.env`.
2. No currency change is needed for listing mapping: the latest read verified Shopify and Core are both `VND`.
3. No product export is needed for these four SKUs; they already exist in Shopify. In Shopify Admin, publish/activate the listing and enable inventory tracking at the configured location for each target variant.
4. Recheck the connection in OctoFlow, then use **Đọc và ghép SKU**. Verify the four mapping pairs through the Go API and PostgreSQL before claiming live mapping acceptance.
5. Add `write_webhooks` to the app's granted scopes and configure a public HTTPS URL ending with `/api/v1/webhooks/shopify` before verifying subscriptions.
6. Review the mapping and allocation target. Only after separate approval, enable `SHOPIFY_WRITE_ENABLED` for this Dev Store and run one controlled quantity update with read-back.
7. Create one explicitly approved Dev Store test order and verify its receipt, inbound event, order, stock transaction, outbox event, follow-up sync and reconciliation evidence. Do not use a production store.

No credentials or live evidence should be added to this document. Record each completed live step with a timestamp and sanitized response identifiers only.

## Confirmed inventory sync implementation (2026-10-27)

The offline inventory-sync implementation, evidence ledger, cross-process GraphQL rate coordination and mapping-ledger verification UI are documented in [shopify-inventory-sync-acceptance.md](shopify-inventory-sync-acceptance.md). Go unit/integration tests, all 457 Seller tests, TypeScript/OpenAPI checks, secret scan and `docker compose build api migrate web` passed. The Seller bundle has the existing 500 KB chunk-size warning. This implementation does not advance live acceptance: all four real listings remain Draft with tracking off, webhook write scope is not granted, and no inventory mutation was approved or attempted. The task report records the final commit SHA.
