# Shopify integration acceptance

Run date for this workspace: 2026-10-27 (Asia/Saigon).

Overall live integration status: `NOT_VERIFIED`. `PASS` means a local automated check completed. `SKIP` means a test command was run but its external test dependency was unavailable. `BLOCKED` means a live acceptance step needs credentials, a verified Dev Store, or an HTTPS webhook endpoint that is not configured in this workspace. No live Shopify request, inventory write, or test order was run for this acceptance record.

| Phase / case | Status | Evidence |
| --- | --- | --- |
| Branch is `feat/shopify-dev-store-integration` from current `origin/main` | PASS | Branch created from fetched `origin/main` at `cdfd44eb9fab0948d3a4a6da776aa63b493ebe41`. |
| Config defaults, domain/version/URL validation and secret redaction | PASS | `apps/api/internal/config` tests. |
| Client Credentials form, token caching/early refresh, concurrent exchange and safe retries | PASS | Shopify API client unit tests. |
| Missing scopes, `shop_not_permitted`, GraphQL error classification and quantity mutation `userErrors` | PASS | Shopify API client unit tests. |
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
| Shopify credential exchange and shop identity | BLOCKED | `SHOPIFY_SHOP_DOMAIN`, `SHOPIFY_CLIENT_ID` and `SHOPIFY_CLIENT_SECRET` are absent from this process environment. |
| Product read and real SKU mapping | BLOCKED | Requires the verified Dev Store credentials, configured domain and location GID. |
| Remote inventory mutation with independent read-back | BLOCKED | `SHOPIFY_WRITE_ENABLED` remains false by default; a live write has not been authorized or attempted. |
| Shopify order webhook receipt and Core outbox flow | BLOCKED | No public HTTPS webhook URL is configured and no live order was created. |
| Live retry/reconciliation behavior | BLOCKED | Requires a connected Dev Store and recorded live observations. |

## Required operator steps for live acceptance

1. Provide the local Dev Store domain, app client ID and client secret through process environment or a local secret manager. Confirm the app and Dev Store qualify for Shopify Client Credentials Grant and have the requested scopes.
2. Configure `SHOPIFY_LOCATION_GID` and set up a publicly reachable HTTPS tunnel or host whose URL ends with `/api/v1/webhooks/shopify`.
3. Run migrations, connect with writes disabled, confirm the displayed shop name/currency and import a single exact SKU mapping.
4. Review the mapping and allocation target. Only after explicit approval, enable `SHOPIFY_WRITE_ENABLED` for the Dev Store and run one controlled quantity update with read-back.
5. Create one explicitly approved Dev Store test order and verify its receipt, inbound event, order, stock transaction, outbox event, follow-up sync and reconciliation evidence. Do not use a production store.

No credentials or live evidence should be added to this document. Record each completed live step with a timestamp and sanitized response identifiers only.
