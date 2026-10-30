# WooCommerce WOO-04 evidence index

Run date: 2026-10-30. No secrets, webhook payloads, personal data or payment data included.

## PASS

- Go suite: `go test ./...`.
- Woo PostgreSQL integration: ATS/read-back; reconciliation defer safety; webhook + polling idempotency and cancel once; ADMIN retry plus durable audit.
- Seller typecheck, Vitest (54 files / 466 tests in 80.84s), production build, API contract validation and secret scan.
- WOO-04 API/web containers rebuilt; migration 52 applied to persistent PostgreSQL (216ms); API readiness returned HTTP 200.
- `docker compose config -q`.
- Playwright collection: 54 discovered across desktop/mobile, including Woo responsive spec (collection only).
- Live read-only REST smoke: store identity/version/VND, product/variation reads and GMT `modified_after`; about 2.37s total. The four DB integration cases took 12.866s total (reported case times: 3.19s, 1.99s, 4.42s, 3.04s).

## NOT RUN / NOT ACCEPTED

- Authenticated Playwright: attempted Woo desktop spec stopped at global setup because `E2E_AUTH_EMAIL` and `E2E_AUTH_PASSWORD` are absent; browser assertions did not run.
- WOO-04 API connection/register: WOO-04 runtime is deployed and migration 52 is applied, but `WOOCOMMERCE_ENABLED=false`.
- Live import, webhook/signature, checkout/order ingestion, live retry, stock PUT/read-back and repair: flags off, webhook secret/topics absent. No live mutation attempted.

Fixture-only stock evidence: before quantity 5, target/read-back 7. Synthetic order test deducted once and restored once on duplicate cancellation. These values do not describe live Woo stock.

See [connector diagrams and lifecycle](../../docs/integrations/woocommerce-integration.md) and [commands/results/URL routing](../../docs/integrations/woocommerce-acceptance.md).
