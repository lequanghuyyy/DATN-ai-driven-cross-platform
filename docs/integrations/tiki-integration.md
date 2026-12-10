# Tiki In-house App — implementation and acceptance ledger

## Order intake correction (2026-12-07)

Orders in `queueing` / `cho_in` with item confirmation `waiting` are accepted into Core as `placed`.
Tiki has already accepted these buyer orders; seller availability confirmation remains a separate action.
Only a fresh detail with every item `seller_confirmed` / `ready_to_pick` can promote a queueing order to
`confirmed`. Missing/unknown confirmations and waiting confirmations on later fulfillment states remain
quarantined. Shared SKU mapping, stock lifecycle, idempotency and transactional outbox checks still apply.
See [Tiki order status](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-status-v2/).

## Guided publication configuration (2026-12-02)

Update (2026-12-07): creation supports 1–50 active Core SKUs in one request and one seller warehouse.
For multiple SKUs, differing Core color/size values become up to two Tiki options; the worker resolves their
labels from the selected category's live `optionLabels`. Missing values or duplicate combinations block creation.
Each variant keeps its effective channel/Core price and its own market price, initially inactive with zero stock.
Approval requires the exact complete SKU set and independent identity/price/warehouse read-back before all mappings
commit together. Activation/deactivation also checks every SKU; uncertain partial writes are reconciled without replay.
The form keeps OEM (`111461`) hidden and selected by default; no brand search or optional certificate form is shown.
Small Core JPG/PNG images are automatically enlarged to a 500 px shortest side, preserving aspect ratio and format,
only when served through the signed Tiki image capability. Valid larger images pass through byte-for-byte, and Core
media is never overwritten. Preflight and the capability route share the same format/dimension limits; corrupt or
extreme-aspect images which cannot fit both 500 px minimum and 10,000 px maximum remain blocked.

The product and channel workspaces use the same guided Tiki form. Authenticated staff/admin reads from
`GET /api/v1/channels/{channelId}/tiki/publication-options` reuse the existing single-shop, seller and credential checks.
The endpoint exposes only allowlisted read-only reference resources: registered models and active pickup warehouses,
listable leaf categories, category attributes, attribute values and required documents. Remote IDs remain strings.

The form fills a unique exact category/brand match, a single registered supported model, a single eligible warehouse,
and text attributes already present under the same Core code. Ambiguous results stay unselected. Category/brand changes
reload requirements; document identity/type comes from Tiki and the seller supplies the actual document URL. Optional
attributes and technical ID overrides are under disclosures. Requests default to inactive with zero stock; worker validation,
explicit confirmation, tracking, separate activation and shared allocation remain mandatory.

Core image IDs, MIME types and content digests are frozen with the reviewed product projection. If no channel URL override
is set, the worker uses up to 12 Core images and issues content-bound HMAC URLs just before sending. The URLs expire after
48 hours and are served by the narrowly scoped Tiki media route; existing authenticated Core media routes stay private.
`TIKI_MEDIA_PUBLIC_URL` supplies a reachable public HTTPS gateway; the existing `SHOPIFY_WEBHOOK_PUBLIC_URL` origin is a fallback.
Preflight checks gateway DNS and public addresses, and the worker still reads and validates image bytes before any create request.
Required legal documents remain seller inputs. FBT/instock creation remains blocked.

Category attributes preserve case-sensitive Tiki codes such as `Organization_name` and `Organization_address`, and support
textarea values. Name/description requirements resolve directly from the current Core projection rather than duplicate form fields.
The delivery selector reads the current channel's registered models from `publication-options?resource=setup`.
Unregistered models remain visible and disabled; FBT displays its local creation limitation and remains blocked.
The selected `operation_model` survives form edits, configuration saves, reloads and queued delivery payloads; only a missing
choice defaults to `dropship`. Seller delivery uses `seller_backorder`, distinct from the order's `seller_delivery` fulfillment type.
Worker validation rechecks seller registration before sending. Dropship creation uses
the registered `dropship` product-request value described in the [creation inventory contract](https://open.tiki.vn/docs/docs/current/guides/tiki-theory/inventory-type/).
Stock read-back retains its separate inventory-type checks; registering a model does not grant stock-write access.

The reviewed Core projection also freezes catalog attributes and canonical measurements. Required cm/kg attributes use
Core mm/g values with exact conversion; the channel price projection supplies the `price` attribute even when Tiki labels
its input type `price`. Name, description and price are not duplicated as editable Tiki fields. Missing descriptions may use
the existing Core short description; when both are empty the form retains an actionable content requirement.
Brand/origin use a single suggestion control populated by Tiki, with only verified choices persisted. Product photos come
from Core without an extra upload/URL form. Enabled create preflight uses the implemented worker checks for both preview
and local configuration saves rather than reporting obsolete missing-implementation warnings; actual data errors remain.

For local Cloudflare use, run `node scripts/tiki-media-gateway.mjs`, then
`cloudflared tunnel --no-autoupdate --protocol http2 --url http://127.0.0.1:5187`.
The loopback gateway only forwards GET requests matching the signed image route, sends no session/authorization headers,
and returns 404 for other paths and methods. Set `TIKI_MEDIA_PUBLIC_URL` in `.env` to the assigned HTTPS origin, then
run `docker compose up -d --no-deps api web`. Keep both gateway and tunnel processes running while Tiki downloads images.
Quick Tunnel hostnames change on restart; update this variable after each restart. Do not point this image tunnel at port 8080.

A resource-level 403 now triggers a seller identity read before any credential invalidation. If the seller read succeeds,
the endpoint returns `TIKI_PERMISSION_DENIED` and preserves the token/connection. Only a rejected identity/token clears it.
The optional document lookup instead reports `documents_status=permission_denied` with unknown requirements. The form keeps
category/attribute inputs available and retries only documents; draft submission and the worker remain blocked until requirements
are verified. This state never means that no documents are needed. Successful document lookups report `documents_status=verified`.
Creation/publishing controls remain visible with the concrete reason they are disabled; write flags are not changed by the UI.

Sources: [Create product request](https://open.tiki.vn/docs/docs/current/guides/products/create-new-product-request/),
[Product API](https://open.tiki.vn/docs/docs/current/api-references/product-api/),
[Seller API](https://open.tiki.vn/docs/docs/current/api-references/seller-api/).
These document contracts do not constitute live seller acceptance.

> Latest implementation (2026-12-02): [`tiki-phase-status.md`](../../tiki-phase-status.md) records the guarded single-SKU create/tracking/activation path, verified seller-warehouse scope and stock delivery through common allocation (migration 118), following the price-only worker (migration 117). Write operations remain separately gated and require seller-specific acceptance. Earlier Phase 1/6 entries below are historical evidence, not current rollout instructions.

> Phase 6 configuration/preflight follow-up (2026-11-30): see [`tiki-phase-status.md`](../../tiki-phase-status.md) for shared publications/workflow/wizard integration, local-only shared pricing, migration 116, checks and acceptance blockers. Remote create/tracking recovery, price/active writes and Phase 5 inventory participation remain gated; neither phase is complete end-to-end. Starting HEAD is `036e5d1`; this follow-up is uncommitted. The entries below describe the earlier Phase 1 implementation and rollout; they are not the latest status.

## Status: partial integration, not marketplace acceptance

- Branch: `feat/tiki-open-api-integration`.
- Base: `e42262cd86e8f2d3df0d9be78b4703ba9624a6ac` (`main` was clean before work).
- No production token request, shop connection, queue creation, product publication or inventory/order mutation was performed.
- HTTP fixtures in tests prove local contracts only. They are **not** evidence of a working Tiki seller connection.
- No existing migration was edited. No database reset, reseed, data deletion, commit or merge was performed.

| Ticket | Implemented in this change | Still outstanding |
|---|---|---|
| TIKI-01 | Config, Basic client credentials, encrypted access token, expiration-based renewal, DB lock, seller identity verification, status/connect/verify/disconnect, RBAC/CSRF, audit | Real seller acceptance; PostgreSQL execution of integration tests |
| TIKI-02 | Bounded v2.1 catalog, v2.1 detail, v2 findBy, exact SKU preview/ADMIN confirmation, duplicate/conflict/missing identity handling, shared `channel_listings`, new mappings excluded | Live catalog contract validation; durable operator issue ledger; product-detail UI for the detail endpoint |
| TIKI-03 | Not implemented | Controlled queue setup/reuse, durable pull/ACK/checkpoint, order normalization and `InboundService.Receive`, quarantine/replay, backfill/recovery and worker registration |
| TIKI-04 | Not implemented; writes blocked | Warehouse/model mapping, stock reader, `AdapterRouter` registration, allocation/outbox delivery integration, read-back, drift evidence and stale-job tests |
| TIKI-05 | Not implemented; writes blocked | Category/attribute/brand/document preflight, media checks, publication workflow, request submission/tracking/reconciliation and activation confirmation |
| UI | Channels connect control, Tiki settings/catalog/mapping, brand label, Sync connection card, order-source label, shared capability/settings/activity history | Queue/order receipts and remote-stock/allocation evidence require TIKI-03/04; publishing requires TIKI-05 |

**This branch does not meet the full end-to-end task acceptance criteria.** Connection and catalog code is present, but cannot yet be described as a fully operational multichannel Tiki connector.

## Official sources reviewed

All links below were fetched from the official documentation during implementation:

1. https://open.tiki.vn/docs/docs/current/
2. https://open.tiki.vn/docs/docs/current/getting-started/register-an-application/
3. https://open.tiki.vn/docs/docs/current/getting-started/obtain-access-token/
4. https://open.tiki.vn/docs/docs/current/oauth-2-0/auth-flows/client-credentials/
5. https://open.tiki.vn/docs/docs/current/oauth-2-0/auth-flows/token-endpoint-auth-method/
6. https://open.tiki.vn/docs/docs/current/api-references/seller-api/
7. https://open.tiki.vn/docs/docs/current/api-references/product-api/
8. https://open.tiki.vn/docs/docs/current/api-references/order-api-v2/
9. https://open.tiki.vn/docs/docs/current/guides/event-queues/event-queue-for-in-house-app/
10. https://open.tiki.vn/docs/docs/current/guides/operation-models/
11. https://open.tiki.vn/docs/docs/current/guides/products/create-new-product-request/
12. https://open.tiki.vn/docs/docs/current/guides/products/update-product-information/
13. https://open.tiki.vn/docs/docs/current/api-references/event-queue-api/

### Verified documentation decisions

- In-house App requires the seller to connect it in Seller Center. Client credentials do not use a callback or refresh token.
- This implementation supports **only `client_secret_basic`**. Configure the app with Basic Header in the Tiki console. Do not fall back to `client_secret_post`.
- Token endpoint: `POST https://api.tiki.vn/sc/oauth2/token`, Basic Authorization and form `grant_type=client_credentials`.
- Token fields are strictly parsed (`access_token`, `token_type`, integer `expires_in`); absent/invalid lifetime fails closed rather than guessing. The actual seller's response has not been captured.
- Identity: `GET /integration/v2/sellers/me`, matching configured seller ID, nonempty name and `active=1`. SID is recorded if supplied, but the Seller API marks SID deprecated; it is not a replacement for seller ID.
- Legacy Seller/Product reference tables mention `tiki-api`; the current OAuth guides specify Bearer. The implementation follows the OAuth flow and does not add an unverified legacy authentication fallback.
- The requested `GET /integration/v2/products` is marked deprecated in Product API. Catalog scanning deliberately uses its documented successor `GET /integration/v2.1/products?include=inventory&page=...&limit=50`; there is no silent fallback to v2.
- Detail uses `GET /integration/v2.1/products/{id}?includes=seller,inventory` (plural `includes` as documented). It validates detail ID and seller ID.
- SKU confirmation uses `GET /integration/v2/products/findBy?original_sku=...`. Tiki documents string examples despite listing the parameter as Integer; only exact returned SKU/ID matches are accepted.
- Catalog pagination checks metadata, stable total/page count, unique product IDs and exact final count. Maximum 200 pages/10,000 products; incomplete scans are never imported. A mutable upstream scan is not an atomic snapshot; SKU identity is checked again with findBy during confirmation.

### Inventory write blocker — do not guess the version or payload

The Update Product guide uses **PUT `/integration/v2/products/updateSku`** with `warehouse_quantities`.
The Product API reference labels v2.0 deprecated and describes **POST `/integration/v2/products/updateSku`** with scalar `quantity`.
It documents **PUT `/integration/v2.1/products/updateSku`** for multiple warehouses.
The batch v2.1 API explicitly warns omitted warehouses become quantity available = 0.

No approved production probe or verified warehouse mapping is available. No inventory writer is installed, and no ambiguous request is sent. Implementing a version-selected writer also needs every allocation/version/inbound-order/read-back guard from TIKI-04; choosing v2.1 alone is not sufficient.

### Known order/publication contracts — researched, not implemented

- Primary order updates are `ORDER_CREATED_SUCCESSFULLY` / `ORDER_STATUS_UPDATED` event queues. `updated_from_date` / `updated_to_date` on orders are deprecated.
- Pull has at most 100 events. `ack_id` acknowledges **the entire previous batch**, including when sent in the next pull. Persist the whole batch durably before acknowledging, not merely its successfully imported subset.
- Queue/subscription POSTs require an explicit ADMIN configuration operation and recovery after ambiguous responses. They must not be created at startup.
- Orders must be fetched from `GET /integration/v2/orders/{code}` before normalization. Timestamp strings use UTC+07:00.
- `processing` and pre-acceptance payment states are observations, not reservation events; `queueing` means accepted by Tiki. Operation-model and item/payment/return evidence is still required before applying a Core transition.
- Seller operation-model registration names differ from order `fulfillment_type` (for example `seller_backorder` versus `seller_delivery`, and ODF `backorder` versus `tiki_delivery`). Do not compare them as interchangeable enums.
- Product creation is `POST /integration/v2.1/requests`, tracked with `GET /integration/v2/tracking/{track_id}`. Queuing/processing/approval waiting are not published.
- Guides show `meta_data.is_auto_turn_on=false` for inactive-after-approval requests. Its live behavior, initial zero warehouse stock, required certificates and remote SKU/product identity must still be proven before enabling publication.
- Missing order and publication implementations are engineering work, **not claims that Tiki lacks those APIs**.

## Configuration and operating constraints

Use the server-only variables in `.env.example` / `compose.yaml`:

```dotenv
TIKI_ENABLED=false
TIKI_CLIENT_ID=
TIKI_CLIENT_SECRET=
TIKI_EXPECTED_SELLER_ID=
TIKI_TOKEN_ENCRYPTION_KEY=
TIKI_ORDER_IMPORT_ENABLED=false
TIKI_WRITE_ENABLED=false
TIKI_PRODUCT_WRITE_ENABLED=false
TIKI_INVENTORY_WRITE_ENABLED=false
TIKI_ORDER_WRITE_ENABLED=false
```

`TIKI_TOKEN_ENCRYPTION_KEY` uses the project's existing convention: 32 random bytes encoded as **unpadded base64url**. Supply secrets through the deployment's existing server environment mechanism; never `VITE_*`, API bodies or browser storage.

All import/write flags currently must remain false: config validation rejects unsupported opt-ins rather than implying that they work.

The existing login principal has no `shop_id` or tenant-membership model. Every Tiki repository operation therefore requires **exactly one Core shop** and serializes against concurrent shop insertion. A multi-shop deployment fails closed with `TIKI_SINGLE_SHOP_REQUIRED`; a caller-supplied `shop_id` does not bypass it. True per-user multi-tenant operation is not implemented and requires a separate shared-auth design.

One seller per Core shop, one Tiki channel, production environment only. There is no assumed sandbox. A configured seller change cannot silently repurpose an existing channel. Application credential rotation invalidates cached grants via a server-side fingerprint.

Tokens use AES-256-GCM with random nonce and authenticated context containing shop/channel/seller/application fingerprint. There is no serialized token/secret field in `Connection`. Tokens expire according to the response, are renewed one minute early, and renewal verifies the seller again. Locks cover renewal across API instances. HTTP 401/403 stop immediately; they do not trigger infinite reacquisition.

Tiki host is pinned to HTTPS, redirects refused, timeout 15 seconds/request, response ceiling 4 MiB. GET retries at most twice with bounded backoff/Retry-After; no token POST is blindly retried. Network and remote error bodies are not exposed or logged.

## Internal API

| Method | Route | Access |
|---|---|---|
| GET | `/api/v1/integrations/tiki/status?channel_id=...` | STAFF/ADMIN |
| POST | `/api/v1/integrations/tiki/connect` | ADMIN + CSRF |
| POST | `/api/v1/channels/{channelId}/tiki/verify` | ADMIN + CSRF |
| POST | `/api/v1/channels/{channelId}/tiki/disconnect` | ADMIN + CSRF |
| GET | `/api/v1/channels/{channelId}/tiki/products?page=1` | STAFF/ADMIN |
| GET | `/api/v1/channels/{channelId}/tiki/products/{productId}` | STAFF/ADMIN |
| POST | `/api/v1/channels/{channelId}/tiki/mappings/preview` | ADMIN + CSRF |
| POST | `/api/v1/channels/{channelId}/tiki/mappings/import` | ADMIN + CSRF; body `{"fingerprint":"<preview SHA-256>"}` |

Capability status is included in the status response. Connect proves identity only. Verify additionally probes the first catalog page; it does not claim complete pagination or inventory/order/write permission.

Mapping confirmation repeats the complete remote scan and Core mapping checks inside a transaction, compares the preview fingerprint, then independently checks each eligible original SKU via findBy. It persists no Core stock change, reservation or outbound inventory event. New listing allocation is explicitly `excluded`. Partial imports roll back, including a late seller/SKU mismatch; only the safe authentication failure state may be committed separately. Existing mapping conflicts and remote disappearances invalidate mapping verification on confirmed import; preview alone is read-only.

There is no automatic SKU renaming, reassignment by product name or allocation enablement. Scans/final confirmation have a 2-minute overall deadline. Large catalogs or slow findBy calls can exceed it; import then rolls back. A durable paged mapping job is future work if that ceiling is reached.

## Database and rollout

New migration: `apps/api/db/migrations/00113_tiki_connection.sql`.
It adds only connection, listing-metadata and audit tables/triggers/indexes. A channel is created by successful seller verification, not by migration. Existing Core catalog/order/inventory tables are reused.

No `db/queries` or sqlc query signature changed, so no generated SQL was hand-edited. Goose syntax validation passed. **Migration Up/Down has not been executed on PostgreSQL in this session.**

Run Up with the established deployment migration command only after reviewing this migration. Do not run reset/reseed.
Down refuses when Tiki connection evidence exists rather than silently dropping it.

For database acceptance use the existing isolated-schema test harness, with `APP_ENV=test` and an approved disposable-schema database:

```powershell
# From apps/api; DB_* supplied by the approved test environment, not echoed.
go test -tags integration ./internal/modules/tiki -count=1
```

Tests create only their fixture records in their own disposable schemas. They cover connect/verify, encrypted storage, exact mapping, excluded allocation, unchanged Core balance/outbox, preview rejection, concurrent renewal, disconnect, single-shop isolation and migration Up/Down. Compiling them is not equivalent to executing them.

## UI direction and verification

- Direction: preserve OctoFlow's existing utilitarian channel workspace. Primary action: verify a server-configured seller, then preview/confirm SKU mappings.
- Recognition anchor: existing six-tab channel navigation, existing cards/status badges and shared publication/allocation workspace, not a separate Tiki application.
- Fonts/colors/spacing: existing `font-display`, `font-body`, semantic Tailwind tokens, Card/Button/StatusBadge controls and 4/5/6 spacing conventions. No font/asset downloads, new color primitives or new animations.
- Keep the six tabs: overview, products, inventory, orders, history, settings. Generic inventory/order controls remain capability-gated; they do not gain a Tiki worker by being visible.
- Existing data-driven channel lists, order filters and report aggregation naturally include the registered `tiki` channel. No fake Tiki orders, sales totals or sync evidence were added.

Observed local checks:

| Check | Result |
|---|---|
| `go test ./...` | Pass, including new config/client/catalog/crypto/mapping and route security tests |
| `go test -tags integration -run '^$' ./internal/modules/tiki` | Pass: compilation only, no DB tests run |
| `goose -dir db/migrations validate` | Pass: migration parser validation only |
| `sqlc compile` | Pass: schema/query compilation, no database execution |
| `go vet ./...` | Pass |
| `npm test` | Pass: 13 files, 84 tests, including four Tiki component tests |
| `npm run build` | Pass; Vite reports the existing large-main-chunk warning |
| `npm run check:secrets` | Pass |
| `git diff --check` | Pass |
| `npm run validate:contracts` | Fails in unchanged eBay OpenAPI `confirm.const` schemas; reproduced against base commit `e42262cd` |

The existing OpenAPI contract validation failure was not repaired as part of this additive Tiki change. New Tiki routes currently follow Lazada's manually typed API-client convention; they are documented here but have not been added to the generated OpenAPI contract.

Component tests verify STAFF cannot manage the connection; ADMIN verification calls the proper API; mapping cannot import before preview; confirm carries the fingerprint; publishing is disabled; remote failure renders an alert without a mock fallback.

Not verified: browser keyboard traversal/focus appearance, rendered contrast, 390/768/1440px screenshots, loading under a real network, actual seller OAuth/catalog responses, DB execution, allocation/order/outbox regression under PostgreSQL, marketplace permission/read-back evidence. Docker Desktop's engine pipe was unavailable in this session. No production-readiness claim follows from these local checks.

## Subsequent local Docker rollout

After the initial checks above, Docker Desktop was started and the `api`, `web` and `migrate` images were rebuilt successfully. Migration Up was executed on the existing local database from version 109 through 113; migration Down and the isolated-schema integration tests remain unexecuted.

Before and after migration/startup, Core retained 26 products, 56 variants, 37 orders and 201 on-hand units. The inventory balance fingerprint was unchanged. No volume was deleted and no reseed was run.

The API is healthy, web and proxied readiness return HTTP 200, and anonymous access to Tiki status returns HTTP 401. Server-local credentials and an encryption key were supplied through ignored `.env`; `TIKI_ENABLED=true` was verified in the recreated API container. Order import and all Tiki write flags remain false. These rollout checks do not prove a live Tiki seller connection or completion of TIKI-03/04/05.
