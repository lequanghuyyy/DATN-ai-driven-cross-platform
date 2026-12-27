# Shopify Dev Store integration

## Scope and architecture

Shopify is a real Admin GraphQL API adapter attached to the existing OctoFlow `shopify` channel (`website`, `sandbox`). It does not replace simulated channels. On 2026-12-23 the SKU HM-634426-WHITE was changed from 12 to 7 on the Dev Store through an approved allocation plan, and both read-backs matched. Dispatch, polling, leases, ATS allocation, retries, version checks and reconciliation continue through the existing sync modules. The router selects an adapter by the persisted channel code and environment and fails closed if no exact adapter is configured.

The integration has six data paths:

1. Client Credentials Grant exchanges the local app credentials for a short lived access token. The token and secret stay in process memory and are never stored in PostgreSQL.
2. Product variant pages are read from Shopify. Mapping import joins a unique Shopify SKU to one active Core variant and records Shopify product, variant, inventory item and configured location GIDs in `channel_listings`. The import never creates products or changes a Core SKU.
3. Outbound inventory uses the channel's ATS target, `inventorySetQuantities`, `changeFromQuantity`, a stable idempotency key and a remote read-back. Shopify remains restricted to a Dev Store sandbox channel.
4. Order webhooks are HMAC checked from the raw request body, persisted before acknowledgement, deduplicated by Shopify delivery ID and merchant event ID, then normalized through Core's inbound order service. The normal order transaction records the Core change and transactional outbox event.
5. A bounded PostgreSQL-checkpointed order recovery poller reads `updated_at` pages with an overlap window and sends each order through that same Core inbound service. Webhook and polling sources share Shopify Order GID idempotency; recovery does not create a second order pipeline.
6. Product and variant writes enqueue versioned product jobs transactionally; Shopify product and inventory webhooks are independently read back into safe reconciliation evidence and never write external state into Core.

## Configuration

Set these values in the API process environment or an approved local secret injector. `.env.example` contains empty placeholders only.

| Variable | Required | Notes |
| --- | --- | --- |
| `SHOPIFY_ENABLED` | Yes to enable | Defaults to `false`. |
| `SHOPIFY_SHOP_DOMAIN` | When enabled | Exact `*.myshopify.com` Dev Store domain. |
| `SHOPIFY_CLIENT_ID` | When enabled | Shopify Dev Dashboard app client ID. |
| `SHOPIFY_CLIENT_SECRET` | When enabled | Keep in a local secret store or process environment. Never commit it. |
| `SHOPIFY_API_VERSION` | No | Defaults to `2026-10`. Must be a quarterly Admin API version. |
| `SHOPIFY_REQUESTED_SCOPES` | Recommended | Space/comma-separated scope inventory for capability reporting. It must match the scopes configured for the Dev Dashboard app; it does not grant scopes by itself. |
| `SHOPIFY_WRITE_ENABLED` | No | Defaults to `false`. Enables inventory, fulfillment-progress and fulfillment mutations. |
| `SHOPIFY_INVENTORY_WRITE_ENABLED` | No | Defaults to `false`. Enables inventory writes only, without fulfillment writes. Use this one when only stock synchronization is needed. |
| `SHOPIFY_PRODUCT_WRITE_ENABLED` | No | Defaults to `false`; separately enables the admin-only Core catalog export. It does not enable inventory or order writes. |
| `SHOPIFY_PUBLICATION_WRITE_ENABLED` | No | Defaults to `false`; enables publishing or hiding a product on the managed sales channel. Requires product writes. |
| `SHOPIFY_SANDBOX_ALLOW_WRITES` | No | Defaults to `false`; extra confirmation required by the test-SKU command and by the AI-03 stock handover on a Dev Store. Refused in production. |
| `SHOPIFY_INVENTORY_ACTIVATION_ENABLED` | No | Defaults to `false`; enables tracking and zero-quantity location activation for mapped variants. Requires `SHOPIFY_INVENTORY_WRITE_ENABLED` or `SHOPIFY_WRITE_ENABLED`, product writes, `write_inventory`, and a verified location. |
| `SHOPIFY_LOCATION_GID` | For mapping and writes | One exact `gid://shopify/Location/...` to map and publish inventory at. |
| `SHOPIFY_WEBHOOK_PUBLIC_URL` | Optional | Public HTTPS URL ending in `/api/v1/webhooks/shopify`. When omitted, subscriptions remain unconfigured and can be added from the Shopify app configuration. |

For the complete Dev Store workflow, configure and grant `read_orders`, `read_products`, `read_inventory`, `write_products`, `write_inventory`, `read_merchant_managed_fulfillment_orders`, and `write_merchant_managed_fulfillment_orders` in Shopify, and set the corresponding `SHOPIFY_REQUESTED_SCOPES`. Shopify no longer exposes a separate `write_webhooks` scope; webhook subscription management is authorized through the topic scopes (`read_orders`, `read_products`, `read_inventory`). Feature-specific writes remain independently gated by the product, publication, inventory and general write flags above. The acting Shopify staff user also needs `fulfill_and_ship_orders` for a fulfillment mutation; OAuth scope inventory cannot prove that user permission.

Order webhook topics (`ORDERS_CREATE`, `ORDERS_CANCELLED`, `ORDERS_UPDATED`) additionally require Shopify's Protected Customer Data (PCD) approval. Without it Shopify rejects the subscription with `This app is not approved to subscribe to webhook topics containing protected customer data`. The connection then records `webhook_status='pcd_required'` and an upward inventory write returns `ORDER_WEBHOOKS_PCD_REQUIRED` instead of a generic API error. Approve PCD in the Partner Dashboard under **Apps → app → API access requests → Protected customer data access**, or select **Custom distribution** for a Partner app; a merchant-created app follows the store plan's PCD eligibility. The connection is reported as configured only after all nine subscriptions exist.

The API validates config before enabling the adapter, requires HTTPS for webhook URLs, rejects redirects when calling Shopify, and uses bounded HTTP timeouts and retries. Client Credentials Grant is for eligible Dev Stores where the app and store belong to the same organization; `shop_not_permitted` is reported as a distinct connection error. No alternate OAuth flow is silently substituted.

Shop and Core currencies must both be `VND` for catalog export and inbound order processing. The catalog exporter checks the live Shopify currency immediately before a mutation, preserves the existing Shopify product status, creates new products as drafts, and sends no inventory quantities. Before `productSet`, it reads the product by its stable Core UUID metafield and blocks incomplete, oversized, duplicated, blank-SKU, or Shopify-only variant sets. The supplied variants are still authoritative to Shopify, so the export only proceeds after the complete current set is verified. A separate Shopify read-back must match the product identity, title, status, SKU set, options, prices and barcodes before export is reported successful. Shopify-only fields are not sent. Migration `00046` gives product edits an independent `shopify_sync_version`; product and variant create/update/delete transactions enqueue one durable per-product job for the connected Dev Store. The worker serializes writes by Core product, supersedes stale versions, retries safely through the Core UUID metafield, and reports success only after read-back. Product writes remain separately disabled unless `SHOPIFY_PRODUCT_WRITE_ENABLED` is enabled. The current Core order model rejects other currencies; the connector does not convert money. The status API exposes compatibility, and incompatible webhook events remain quarantined for operator review.

## Local setup on Windows 11

From PowerShell, in the repository root:

```powershell
$env:APP_ENV = 'development'
$env:SHOPIFY_ENABLED = 'true'
$env:SHOPIFY_SHOP_DOMAIN = 'your-dev-store.myshopify.com'
$env:SHOPIFY_CLIENT_ID = '<client-id-from-shopify-dev-dashboard>'
# Inject SHOPIFY_CLIENT_SECRET through your local secret store or process environment.
$env:SHOPIFY_API_VERSION = '2026-10'
$env:SHOPIFY_WRITE_ENABLED = 'false'
$env:SHOPIFY_PRODUCT_WRITE_ENABLED = 'false'
$env:SHOPIFY_LOCATION_GID = 'gid://shopify/Location/<location-id>'
$env:SHOPIFY_WEBHOOK_PUBLIC_URL = 'https://<your-public-host>/api/v1/webhooks/shopify'
```

Keep inventory writes off until the product mapping, allocation and webhook behavior have been reviewed. Enable product export separately only when an administrator is ready to send a VND-priced Core product to the Dev Store; the exporter leaves a new product as a draft. Since 2026-12-27 the first publication from the product page takes one confirmation: OctoFlow creates the draft, verifies the SKUs, publishes it and sends the available stock. For a first read-only connection, the location and public webhook URL may be left empty; the status panel will report them as unconfigured.

Run database migrations explicitly; API startup does not migrate the database:

```powershell
cd apps/api
go run ./cmd/dbtool up
go run ./cmd/dbtool seed
go run ./cmd/server
```

Create an admin with the repository's existing `dbtool create-user` flow. In the Seller UI, open **Kênh bán**, then use the Shopify Dev Store panel to connect and verify. The channel is created by this step, so no channel seed is needed. Connect performs real read-only authentication and checks shop identity and scopes before registering a sandbox channel. No Client Secret is sent by the browser.

If `INVENTORY_ALLOCATION_WEIGHTS` is set, include a positive `shopify` entry to allocate stock to Shopify, for example `shopee=3,shopify=2,pos=1`. With an empty map, the existing allocator shares ATS equally across mapped listings. Use the existing `INVENTORY_SYNC_MODE=eda` or `polling` and reconciliation settings to select the sync experiment; the Shopify adapter does not create a second inventory pipeline.

## Product reads and SKU mapping

`GET /api/v1/integrations/shopify/products?limit=100&after=...` reads a cursor-paginated page (maximum 250). Each item includes Product, ProductVariant, InventoryItem, tracking state, location IDs and available quantity where Shopify exposes it.

The admin action **Đọc và ghép SKU** reads the catalogue and creates only exact, unique mappings where:

- the Shopify SKU exists exactly once in the Shopify snapshot;
- the same SKU exists exactly once in Core and its variant and product are active;
- Shopify Product, ProductVariant and InventoryItem IDs are valid GIDs;
- inventory tracking is enabled and the configured Location has an available quantity.

Missing or conflicting rows are recorded in `shopify_mapping_issues`. A repeated import is idempotent. An existing mapping that points elsewhere is reported as a conflict and is not overwritten. Resolve conflicts in the existing channel listing data before importing again.

## Inventory synchronization and reconciliation

The adapter writes only the Shopify listing's current allocation target. It checks that the job version matches current Core inventory and the listing's latest target, checks for unresolved inbound receipts, reads the remote available quantity, then uses `changeFromQuantity` as compare-and-swap. Each logical write has a stable idempotency key and an audit `referenceDocumentUri`.

After a write or an uncertain response, it reads Shopify again. It records success only when the independent read-back confirms the expected quantity. A stale version becomes a terminal `superseded` result; a CAS conflict and a transient API failure remain distinct. If Shopify's available quantity fell and there is no matching processed Core order for that variant, the adapter defers upward repair. Reconciliation records the observation and only repairs through the same guarded adapter after it can associate the decrease with a processed order.

### Confirmed quantity sync and Shopify GraphQL cost control

The Core inventory fields keep their existing meanings: `on_hand` is physical stock, `reserved` and `safety_buffer` are Core holds, and `global_ATS = max(0, on_hand - reserved - safety_buffer)`. The existing quota policy allocates the channel target from global ATS; Shopify receives that listing allocation, not physical stock and not the full ATS number. For example, `20 - 3 - 2 = 15` global ATS can allocate `6` to Shopify and `9` to other channels. The adapter reads Shopify's `available`, `committed`, `reserved`, `damaged`, `quality_control`, `safety_stock`, `incoming`, and `on_hand` at the exact mapped location. Only `available` is mutated. Shopify states are not treated as aliases for Core fields.

Every GraphQL call from the production Shopify adapter uses the PostgreSQL rate coordinator keyed by Shopify app client ID and shop domain. A session advisory lock serializes one bounded request across API processes sharing the database; it does not hold a transaction open across the network call. The first call for a static operation measures its cost. Shopify's returned `requestedQueryCost`, `actualQueryCost`, `maximumAvailable`, `currentlyAvailable`, and `restoreRate` update shared state. Later calls reserve the learned requested cost plus a small headroom and calculate admission from Shopify's observed restore rate. When another worker owns the permit or the measured budget is too low, the call returns a durable defer instead of sleeping under the listing lease. Unknown cost or budget is not replaced with a guessed plan limit.

HTTP 429 and GraphQL `THROTTLED` return a bounded retry time and are recorded as throttled/deferred attempts. They are rescheduled by the existing dispatcher, poller, or reconciler; they do not occupy a listing lease while waiting. Other retryable HTTP failures use bounded exponential backoff with jitter and context cancellation. A fresh read and stable idempotency key are retained when a mutation's outcome is uncertain.

`shopify_graphql_call_metrics` stores a static operation label, SHA-256 query hash, outcome, retry index, runtime requested/actual cost, observed budget, retry delay and API latency. Variables, query bodies, response bodies and access tokens are not stored. Inventory observations label `preflight`, `readback`, or `reconciliation` separately, so read-back latency can be summarized with `operation_name LIKE '%/readback'`. `shopify_graphql_query_costs` contains the latest learned costs per app/store/query hash; `shopify_graphql_rate_state` contains the most recent shared bucket observation. These tables are the current operational metrics surface; this service does not add a Prometheus endpoint.

`channel_sync_evidence` records each Shopify attempt by listing, SKU, Core and target version, requested available, remote before/after quantities and states, mutation acknowledgement, sanitized error code, event/job/correlation identifiers, and idempotency reference. Its statuses are `VERIFIED`, `MISMATCH`, `UNVERIFIED`, `DEFERRED`, `SUPERSEDED` and `BLOCKED`. A mutation acknowledgement alone is never success. The dispatcher commits `VERIFIED` evidence and `channel_listings`' pushed/reported quantities together only after the adapter independently reads the exact mapped item/location, confirms `available == target`, and rechecks the current mapping and version. A database failure after remote success is safe to replay: the next attempt reads Shopify first and will verify an already matching quantity without applying another change. The mapping ledger shows the latest status, remote result, versions and timestamps; an older row without verification evidence is not labeled synced.

An upward write is additionally guarded by an earlier verified remote baseline, `read_orders`, configured create/cancel order webhooks, no unresolved inbound order receipt, and Core order accounting for a remote decrease. If a remote decrease has no matching processed Core order, an upward publication is deferred. The Seller SKU panel now performs a read-only Shopify inventory audit before queuing the first manual increase. That audit records the observed `available` quantity as the local baseline only when the mapping and Core version remain current, order webhooks are configured, an order poll succeeded within five minutes without an error, and no inbound order is unresolved. It never changes Shopify inventory or Core stock. Failed prerequisites return a specific code and the panel explains the next action. The order poller has a bounded 30-day lookback; older unresolved orders still require operator review before relying on this baseline for a live store.

The API reports `shopify_integration_enabled`, `shopify_connection_verified`, and `shopify_delivery_available` separately. Delivery availability becomes true only after a Shopify operation is confirmed by read-back; configuration alone is not delivery evidence. `simulator_delivery_available` remains a separate capability.

## Order webhooks

The public endpoint is `POST /api/v1/webhooks/shopify`. Configure Shopify subscriptions for `orders/create`, `orders/cancelled`, `orders/updated`, `products/create`, `products/update`, `products/delete`, `inventory_levels/update`, `inventory_items/update` and `app/uninstalled`. If `SHOPIFY_WEBHOOK_PUBLIC_URL` is configured, verification checks existing app-specific subscriptions and creates only missing subscriptions when the app has `read_orders`, `read_products`, and `read_inventory` scopes. No separate `write_webhooks` scope is required; Shopify authorizes subscription management through the scope of each subscribed topic. Without a public URL, the handler remains available for a separately configured HTTPS endpoint and status says `unconfigured`.

The handler checks `X-Shopify-Hmac-Sha256` using the raw bytes and Client Secret with constant-time comparison, checks the configured shop domain and supported topic, and persists a bounded payload before returning `202`. A duplicate delivery with the same payload gets `200`; reusing its delivery ID with different bytes gets `409`. The receipt worker leases records, retries transient failures, and uses the existing inbound ledger's business identity for order idempotency. For `orders/updated`, it reads the current GraphQL Order snapshot because the REST webhook's `fulfillment_status` doesn't include all fulfillment display states. It applies only complete, exactly mapped `IN_PROGRESS` or `FULFILLED` line sets; other states become external evidence and a timestamp watermark. The separate poller reads the same GraphQL display status. Neither path creates a second Core order or moves stock on a status update. Explicit cancellation remains a supported Core transition. Product and inventory events trigger bounded remote read-back and reconciliation evidence. They never write product or inventory data into Core, and a detected external edit is recorded as `conflict` for operator review. `app/uninstalled` is durably recorded and atomically disconnects the Shopify channel. New outbound work is refused until an administrator reconnects the Dev Store. A failed worker can resume after restart. Quarantined/failed order receipts block inventory publication until reprocessed or resolved.

The order recovery poller uses `ORDER_POLL_INTERVAL` (default 10 seconds), starts with a 30-day `updated_at` lookback, uses a ten-minute overlap and a PostgreSQL cursor, and caps each channel step at 1,000 orders. Its `created_at` filter spans Shopify's default 60-day `read_orders` access window so orders created 30–60 days ago and updated inside the recovery window are still visible. It does not request or assume `read_all_orders`; orders older than Shopify's granted access window remain unavailable to polling. It requires `read_orders`, limits pagination, records per-order statuses, reclaims expired processing leases, retries transient/quarantined receipts with a bounded backoff, and never advances the checkpoint after incomplete pagination or a failed page walk. The admin endpoint `POST /api/v1/integrations/shopify/orders/reconcile` runs one bounded step. Its response count is the number of remote order records scanned, including already-seen orders.

Shopify can reduce available quantity before Core receives the order webhook. The receipt and inbound event gates prevent a concurrent stale publication. The worker never writes inventory from webhook data; Core's normal order transaction consumes stock once and records the outbox event. The next sync reads Shopify's current quantity and applies the newly calculated allocation if needed.

The Shopify order-recovery view is available to staff and administrators at `GET /api/v1/integrations/shopify/orders/receipts`, with page/limit and order, Core ID, channel, source, status, payment, fulfillment and safe-error filters. It returns no webhook payload or customer details. Administrators may requeue an eligible failed/quarantined webhook or polling receipt; this preserves the order GID idempotency key and uses the same Core inbound service.

`GET /api/v1/integrations/shopify/reconciliation-evidence?channel_id=...` shows safe, paginated product/inventory webhook read-back results, filterable by topic and state. It contains remote and expected fields only; raw delivery payloads remain worker-only. An inventory webhook observed while an order inbound receipt is pending is marked `observed` with `SHOPIFY_ORDER_EVENT_PENDING` until the normal order path resolves it.

## Fulfillment

Core `confirmed` maps to Shopify fulfillment `IN_PROGRESS`, not to a payment or top-level order status. Confirming in OctoFlow runs `fulfillmentOrderReportProgress` after the Core transition commits; it verifies the complete mapped line set before writing and reads Shopify back. Shopify's GraphQL `displayFulfillmentStatus=IN_PROGRESS` moves Core from `placed` to `confirmed`; `FULFILLED` advances Core to `shipped` only after all lines map and match. These transitions never sell or restore stock. Webhook and polling observations use the same inbound ledger; an update received before order creation stays quarantined until the create receipt arrives. Duplicate events replay the existing ledger result, and timestamps from both the inbound snapshot and Shopify's external-status ledger prevent older observations from moving the order forward. `ON_HOLD`, partial fulfillment, and other states with no Core equivalent remain Shopify evidence; OctoFlow doesn't release holds or infer delivery from fulfillment. A failed outbound status write is returned as `SHOPIFY_ORDER_PROGRESS_SYNC_PENDING`; retry with the same Core transition idempotency key or use the explicit sync action below.

Packing remains an OctoFlow-only operational step. Marking Core `shipped` does not create a Shopify fulfillment: an administrator enters tracking and separately confirms the exact full order. Delivery is a shipment event and is not inferred from Shopify `FULFILLED`. Core cancellation remains one-way inbound from Shopify because `orderCancel` has irreversible refund, restock and notification choices that OctoFlow does not currently collect.

`GET /api/v1/integrations/shopify/orders/{orderId}/fulfillment` reads bounded Shopify FulfillmentOrders and fulfillment state for a Core order. It checks the mapped Shopify Order GID and every variant/quantity against Core, requires all remaining lines at the configured location, and blocks cancelled, incomplete or already fulfilled orders. Core does not currently model partial shipments or tracking, so this endpoint only fulfills the exact complete shipped Core order and requires an administrator to enter carrier and tracking details. `POST` is admin-only with CSRF protection. Shopify requires `read_merchant_managed_fulfillment_orders` and `write_merchant_managed_fulfillment_orders` app scopes and the acting user permission `fulfill_and_ship_orders`; readiness says permission verified only after the mutation and independent read-back both succeed. Notifications are disabled for the mutation. Retries first search Shopify for matching tracking details to recover a lost acknowledgement instead of creating a duplicate. The durable fulfillment record retains the result and read-back timestamp. No refund mutation is implemented.

`POST /api/v1/integrations/shopify/orders/{orderId}/progress` lets an administrator retry the confirmed → `IN_PROGRESS` synchronization after a Core commit whose Shopify write was unavailable. It is read-before-write, guarded by a cross-process order lock, and independently read back. It refuses Shopify holds and incomplete/partial/mismatched line sets. It requires `SHOPIFY_WRITE_ENABLED=true`, `read_merchant_managed_fulfillment_orders`, `write_merchant_managed_fulfillment_orders`, and the Shopify user's `fulfill_and_ship_orders` permission.

Admin-only reprocessing route:

```http
POST /api/v1/integrations/shopify/webhook-receipts/{receiptId}/reprocess
```

## API endpoints

| Method and path | Access | Purpose |
| --- | --- | --- |
| `GET /api/v1/integrations/shopify/status` | Staff or admin | Connection, currency, mapping, webhook and reconciliation status. |
| `POST /api/v1/integrations/shopify/connect` | Admin + CSRF | Authenticate with Shopify and register the verified sandbox store. |
| `POST /api/v1/integrations/shopify/verify` | Admin + CSRF | Recheck credentials, scopes and subscription state. |
| `GET /api/v1/integrations/shopify/products` | Staff or admin | Read a Shopify product-variant page. |
| `POST /api/v1/integrations/shopify/mappings/import` | Admin + CSRF | Import exact SKU mappings and mapping issues. |
| `POST /api/v1/integrations/shopify/orders/reconcile` | Admin + CSRF | Run one bounded order recovery poll. |
| `GET /api/v1/integrations/shopify/orders/receipts` | Staff or admin | Filtered, paginated webhook and poll receipt ledger without raw payloads. |
| `POST /api/v1/integrations/shopify/orders/receipts/{receiptId}/reprocess` | Admin + CSRF | Requeue a failed or quarantined order receipt idempotently. |
| `GET /api/v1/integrations/shopify/reconciliation-evidence` | Staff or admin | Read safe product/inventory webhook read-back and drift evidence. |
| `GET /api/v1/integrations/shopify/orders/{orderId}/fulfillment` | Staff or admin | Read fulfillment eligibility, external state and verified evidence. |
| `POST /api/v1/integrations/shopify/orders/{orderId}/progress` | Admin + CSRF | Retry the verified Core-confirmed → Shopify-in-progress synchronization. |
| `POST /api/v1/integrations/shopify/orders/{orderId}/fulfillment` | Admin + CSRF | Create an eligible Shopify fulfillment with explicit tracking and read-back. |
| `POST /api/v1/integrations/shopify/webhook-receipts/{receiptId}/reprocess` | Admin + CSRF | Requeue a quarantined or failed receipt. |
| `POST /api/v1/webhooks/shopify` | Shopify HMAC | Public webhook receiver; no Seller session. |

## Failure handling and limits

- `SHOP_NOT_PERMITTED`, invalid credentials, missing scopes, rate limits, HTTP failures, GraphQL errors and quantity CAS conflicts are classified without returning raw Shopify bodies.
- Token requests are cached and serialized across goroutines. Tokens refresh before expiry; redirects are rejected and response bodies are size-limited.
- The configured Dev Store is the only Shopify store. WooCommerce, Lazada and Tiki are separate connectors with their own flags; on 2026-12-23 a stock write was read back on all four channels (see the [channel status table](../business-handover/04-danh-muc-chuc-nang.md#trạng-thái-từng-kênh)). Unconfigured channels fail closed and never fall back to the simulator.
- Shopify `IN_PROGRESS` maps to Core confirmation and complete `FULFILLED` maps to Core shipped after exact line mapping. Core confirmation is reported to Shopify through the progress route. Shopify `ON_HOLD` remains external evidence because Core has no equivalent hold state; the connector never releases it automatically. Fulfillment writes are available only for a complete shipped Core order after explicit admin tracking input, strict mapping/location/quantity checks, Shopify permission, and independent read-back. Refund APIs and money-moving return workflows are not implemented.
- Product and inventory update webhooks are read back and recorded as reconciliation evidence. External changes are conflicts for operator review; they do not overwrite Core or trigger a second stock pipeline.
- One Shopify store, one Core shop, one configured inventory location and VND currency are supported in this phase.
- Shopify's own automatic decrement behavior depends on store settings. Validate it in a Dev Store before enabling writes; the adapter will not silently force a quantity through a CAS conflict.
- Live mutation and order tests are opt-in operator actions. Do not create test orders or enable writes against a production shop.

## Verification commands

```powershell
cd apps/api
go test ./...
go test -tags=integration ./internal/modules/shopify
go test -tags=integration ./internal/modules/syncing ./internal/transport
cd ../../apps/seller
npm run typecheck
npm test -- --run
npm run api:check
```

Integration-tagged tests require `APP_ENV=test` and `DATABASE_URL`; they create a disposable PostgreSQL schema and never migrate the public schema. Unit and frontend tests do not call Shopify.

The opt-in live connection test makes read-only Admin API calls for the shop identity, one product-variant page and locations. It needs `SHOPIFY_SHOP_DOMAIN`, `SHOPIFY_CLIENT_ID`, and `SHOPIFY_CLIENT_SECRET` available in the process environment, and refuses to run if `SHOPIFY_WRITE_ENABLED=true`:

```powershell
$env:SHOPIFY_LIVE_TESTS = 'true'
go test -tags=live ./internal/modules/shopify -run '^TestShopifyLiveConnectionReadOnly$' -v
Remove-Item Env:SHOPIFY_LIVE_TESTS
```

An empty product page is a successful API connection check, but it does not satisfy SKU mapping acceptance.

Shopify references: [Client Credentials Grant](https://shopify.dev/docs/apps/build/authentication-authorization/client-credentials-grant), [Admin GraphQL API 2026-10](https://shopify.dev/docs/api/admin-graphql/2026-10), [GraphQL API cost and rate limits](https://shopify.dev/docs/apps/build/apis/graphql-admin/rate-limits), [inventorySetQuantities](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/inventorySetQuantities), [inventory quantity states](https://shopify.dev/docs/apps/build/inventory-management-apps/manage-quantities-states), [webhook verification](https://shopify.dev/docs/apps/build/webhooks/verify-deliveries), and [webhook subscriptions](https://shopify.dev/docs/apps/build/webhooks/subscribe).
