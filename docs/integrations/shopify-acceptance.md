# Shopify integration acceptance

Run date for this workspace: 2026-10-27 (Asia/Saigon).

Overall live integration status: `NOT_VERIFIED`. `PASS` means a local automated check completed. `SKIP` means a test command was run but its external test dependency was unavailable. `BLOCKED` means a live acceptance step needs a product, local backend/database, webhook endpoint, or explicit write approval. Read-only Shopify Admin API checks ran on 2026-10-27. No inventory write or test order was run.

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
| Shop/Core currency compatibility for inbound orders | BLOCKED | Shopify is `USD`; Core order intake accepts `VND` only. The connector does not convert currency, so order receipts will be quarantined until the Dev Store uses VND or the Core money model is formally expanded. |
| Granted app permissions | PASS | `currentAppInstallation` confirmed `read_products`, `read_inventory`, `read_locations`, `read_orders`, `write_products`, and `write_inventory`. `write_webhooks` is not granted. |
| Active location read | PASS | Shopify returned one active location; its GID is stored only in ignored local `.env`. |
| Product variant page read | PASS | Admin GraphQL query completed successfully and returned zero variants. |
| Opt-in live connection test | PASS | `go test -tags=live ./internal/modules/shopify -run '^TestShopifyLiveConnectionReadOnly$' -v`; shop identity, product page and one location read; no writes. |
| OctoFlow channel registration through backend | PASS | User verified the connection from the Seller UI. `/api/v1/system` reports `shopify_integration_enabled=true` and `shopify_connection_verified=true`; the database has a `shopify` sandbox channel and verified connection for the configured domain. |
| Local Docker stack | PASS | `docker compose up -d --build` completed after fixing duplicate migration numbering; `/health/ready` returned `ready` and the web app returned HTTP 200 on 2026-10-27. |
| Local channel seed | PASS | `dbtools seed-channels` created 3 channels and 4 mappings; Shopify still has no SKU mappings. |
| Local catalog seed | BLOCKED | The safety guard found existing demo variant IDs whose color/size values differ from the seed. The transaction rolled back without changing catalog data. |
| Core catalog to Shopify catalog | CODE READY / LIVE BLOCKED | Added an admin-only, CSRF-protected, idempotent product upsert that sends one Core product and its complete SKU/price/options as a Shopify draft. It checks Core currency, the last verified store currency, and Shopify's live currency are all VND before mutation. `SHOPIFY_PRODUCT_WRITE_ENABLED` is separate from inventory writes and defaults to false; local dev configuration enables it for the approved one-product trial. The current verified store currency is still USD, so no product was pushed. |
| Product export safety and contract | PASS | `productSet` uses a unique Core product ID, exports complete Core variant/options data, escapes plain-text descriptions, creates drafts, and sends no stock or order data. Targeted Go/frontend tests, OpenAPI validation, full Go tests and Seller tests passed. |
| Real SKU mapping | BLOCKED | The Dev Store has no product variants and the Shopify channel has zero mappings. A Shopify variant with an exact active Core SKU, tracking enabled, and inventory at the configured location is needed. |
| Remote inventory mutation with independent read-back | BLOCKED | `SHOPIFY_WRITE_ENABLED` remains false; the user approved only a one-product catalog trial. No inventory write was attempted. |
| Shopify order webhook subscription and Core outbox flow | BLOCKED | No public HTTPS webhook URL is configured; app also lacks `write_webhooks`. No live order was created. |
| Live retry/reconciliation behavior | BLOCKED | Requires a connected Dev Store and recorded live observations. |

## Required operator steps for live acceptance

1. Rotate the client secret in Shopify Dev Dashboard because the previous value was pasted into chat, then update it in the ignored local `.env`.
2. Sign in as the Shopify store owner and change the Dev Store currency to VND in Settings > General > Store defaults. Recheck the connection in OctoFlow so the verified currency record is refreshed. Shopify's official instructions note that a currency change can relabel existing product/discount amounts without converting the numbers; the Dev Store currently has no product variants.
3. On the OctoFlow product detail for `Minimalist Leather Tote` (one priced SKU), use **Đồng bộ sản phẩm này** once. The API checks the live currency again and creates/updates the product as a draft; the user can confirm it in Shopify Admin > Products. Its Core variant list is authoritative for subsequent updates to that product.
4. To include this draft in inventory synchronization, publish/activate it in Shopify, turn on inventory tracking at the configured location, then use **Đọc và ghép SKU** to import the exact SKU mapping.
5. Add `write_webhooks` to the app's granted scopes and configure a public HTTPS URL ending with `/api/v1/webhooks/shopify` before verifying subscriptions.
6. Review the mapping and allocation target. Only after separate approval, enable `SHOPIFY_WRITE_ENABLED` for this Dev Store and run one controlled quantity update with read-back.
7. Create one explicitly approved Dev Store test order and verify its receipt, inbound event, order, stock transaction, outbox event, follow-up sync and reconciliation evidence. Do not use a production store.

No credentials or live evidence should be added to this document. Record each completed live step with a timestamp and sanitized response identifiers only.
