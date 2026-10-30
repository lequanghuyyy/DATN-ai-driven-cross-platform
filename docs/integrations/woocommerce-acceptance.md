# WooCommerce WOO-04 acceptance

Date: 2026-10-30  
Branch: `feat/woocommerce-completion-acceptance`  
Base WOO-03 commit: `cc8d60616895aa56738d733a74d54a606319a8a0`  
Migration added: `00052_woocommerce_recovery_reconciliation.sql`

## Audit summary

WOO-03 already contained connection/client, catalog/variation reads, exact-SKU mapping, inventory adapter/read-back, webhook intake, order ingestion and basic idempotency. WOO-04 adds persisted leased polling, overlap and same-timestamp revision detection, bounded retry with retry-after/jitter/dead-letter, ADMIN manual retry audit, adapter-based reconciliation safety/evidence, recovery APIs and panels in existing channel tabs. It retains existing order/inventory/dispatcher and other channel paths.

The WOO-04 API and Seller image were built and recreated locally. Migration 52 was applied to the existing persistent PostgreSQL volume and verified; the Woo connector remains fail-closed (`WOOCOMMERCE_ENABLED=false`). No live write, webhook, checkout or order import is claimed.

## Results

| Check | Result | Notes |
|---|---|---|
| `go test ./...` | **PASS** | All Go packages. |
| Woo PostgreSQL integration | **PASS** | Four cases below; disposable schemas. |
| Seller typecheck | **PASS** | `npm run typecheck`. |
| Vitest | **PASS** | 54 files / 466 tests passed, including channel UI tests (80.84s reported duration). |
| Seller production build | **PASS** | `npm run build`; TypeScript and Vite completed. Vite emitted its configured large-chunk advisory. |
| OpenAPI generation/contracts | **PASS** | Generated contract refreshed and validated. |
| Secret scan | **PASS** | `npm run check:secrets`; `.env` ignored/untracked. |
| Compose config | **PASS** | `docker compose config -q`. |
| Playwright collection | **PASS** | 54 discovered across desktop/mobile including Woo spec; collection only. |
| Authenticated browser E2E | **BLOCKED** | Attempted Woo desktop Playwright; global setup exited before browser assertions because `E2E_AUTH_EMAIL` and `E2E_AUTH_PASSWORD` are absent. |
| Live Woo read-only smoke | **PASS** | WC 11.2.1 / WP 7.1.4, VND, 4 products, 7 SKU rows, 4 variations; GMT modified-after page read from API network. |
| Live WOO-04 connect/import/checkout/webhook/stock write | **NOT RUN** | WOO-04 runtime is healthy, but `WOOCOMMERCE_ENABLED=false`; import/write flags off; webhook secret/topics absent. |

Integration command from `apps/api` (DB values loaded from ignored `.env`, credentials omitted):

```powershell
go test -tags=integration ./internal/modules/woocommerce -run 'TestWoo(OrderWebhookAndPollingAreIdempotentAndCancelOnce|ManualRetryQueuesReceiptsAndWritesAudit|ReconciliationDefersWithoutWebhooksAndOnRecoveryReceipts|InventoryWriteUsesATSAndRequiresIndependentReadback)' -count=1 -v
```

All four named tests passed in 12.866s total: `TestWooInventoryWriteUsesATSAndRequiresIndependentReadback` (3.19s; fixture before 5, ATS target/read-back 7); `TestWooReconciliationDefersWithoutWebhooksAndOnRecoveryReceipts` (1.99s); `TestWooOrderWebhookAndPollingAreIdempotentAndCancelOnce` (4.42s; no duplicate Core order/deduction, cancel once); `TestWooManualRetryQueuesReceiptsAndWritesAudit` (3.04s). They use test clients and fixtures, not live Woo mutations.

The live smoke used an ephemeral Go container sharing the API network namespace. It only read store identity, paginated catalog/variations and the Orders `modified_after` filter. Overall time was about **2.37s**, not a per-request performance benchmark. It verified actual Woo accepts `modified_after` with `dates_are_gmt=true`; no order details or personal data were captured.

```powershell
$apiContainerId = (docker compose ps -q api).Trim()
docker run --rm --network "container:$apiContainerId" --env-file .env -e WOOCOMMERCE_LIVE_READ_ONLY_TEST=1 -v "${PWD}/apps/api:/src:ro" -w /src golang:1.26.8-bookworm go test ./internal/modules/woocommerce -run TestLiveReadOnlyDevelopmentStore -count=1 -v
```

## URLs and operation

- Browser: `http://localhost:8090/shop/`, `http://localhost:8090/wp-admin/admin.php?page=wc-admin`.
- Host API / Seller: `http://localhost:8080` / `http://localhost:5173`.
- Backend container to Woo: `http://wordpress/wp-json/wc/v3/`.
- Webhook destination: `http://api:8080/api/v1/webhooks/woocommerce/{channelId}`.
- Internal Woo DB: `woocommerce-db:3306`.

Compose parsed; API, PostgreSQL, WordPress and MariaDB were healthy; WOO-04 API `/health/ready` returned 200, WordPress store/Admin endpoints returned 200, and `wordpress` DNS/REST were reachable from the API network namespace. Migration 52 was applied persistently with `docker compose run --rm migrate up` (Goose reported version 52; migration elapsed 216ms); service restart retained the existing named volumes. Do not run `docker compose down -v` on working data: it removes PostgreSQL and Woo named volumes. Integration cleanup drops its disposable schema only.

To deploy this local branch and apply additive migrations: `docker compose build api web migrate`; `docker compose run --rm migrate up`; `docker compose up --detach --wait api web`. Woo integration remains disabled by default. Run checks from repository root/app folders: `docker compose config -q`; `cd apps/api; go test ./...`; `cd ../seller; npm run typecheck; npm test; npm run build; npm run validate:contracts; npm run check:secrets; npx playwright test --list`.

Authenticated Playwright requires credentials in the local process/secret manager. Live mutation requires enabling the configured connector, registering a verified store, confirming key scope, configuring webhook secret/topics and deliberately enabling reviewed flags; then use local BACS/offline checkout without transferring money. Until completed, live checkout/order E2E and remote inventory mutation are **not accepted**. Woo has no cross-system transaction/CAS, so concurrent sales retain an eventual-consistency/oversell window.
