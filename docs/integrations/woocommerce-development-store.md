# WooCommerce development store and REST connection (WOO-01 / WOO-02)

This is a self-managed WordPress + WooCommerce store for local development. It uses its own MariaDB database and Docker volumes; it does not use OctoFlow PostgreSQL or modify OctoFlow schema/data.

## Start on Windows 11 + Docker Desktop

From the repository root in PowerShell:

```powershell
node scripts/setup.mjs
docker compose config --quiet
docker compose up --build --detach --wait
docker compose ps
```

`setup.mjs` creates or fills in missing WooCommerce settings in the ignored root `.env`, generating local random database and WordPress administrator passwords. It preserves existing non-placeholder values. Never commit `.env` or paste its passwords into a report.

The first start downloads WordPress, WooCommerce's database server, and builds the existing OctoFlow services. Once WordPress is healthy, open:

- Store: <http://localhost:8090>
- Admin: <http://localhost:8090/wp-admin>

If port 8090 is occupied, set `WORDPRESS_PORT` to another free host port in `.env`, then rerun `docker compose up --detach --wait`.

After the first start, bootstrap WordPress and activate WooCommerce:

```powershell
./scripts/woocommerce-bootstrap.ps1
```

The script creates the local admin account, installs and activates WooCommerce, sets VND currency, and enables pretty permalinks. The generated admin username/password stay in the ignored root `.env`; use those local values at `/wp-admin`.

## Configure WordPress and WooCommerce

1. Run `./scripts/woocommerce-bootstrap.ps1` once. For a manual setup instead, use the WordPress first-run form, install and activate **WooCommerce** by Automattic in **Plugins → Add New Plugin**, set VND in **WooCommerce → Settings → General**, then select **Post name** in **Settings → Permalinks** and save. The REST API requires pretty permalinks.
2. In **WooCommerce → Settings → General**, set the local test store country/address. Keep currency at **Vietnamese đồng (₫ VND)**. Skip paid services/extensions.
3. Run the demo seed command below. It adds three simple products and one variable hoodie with Black/Navy × S/M variations. Stock is managed on each simple product and on each variation; backorders are disabled.
4. The bootstrap enables **Direct bank transfer (BACS)** and a zero-cost Vietnam test shipping rate. In **WooCommerce → Settings → Payments**, confirm BACS is enabled. Do not enter real bank details. BACS is an offline order method; no gateway or money movement is involved. For another shipping destination, add a local test method under **WooCommerce → Settings → Shipping**.

## Seed the demo catalogue

After WooCommerce is active, run:

```powershell
docker compose run --rm wordpress-cli eval-file /scripts/woocommerce-seed.php
```

The seed uses WooCommerce product CRUD APIs and SKU lookup. It creates these SKUs once and leaves existing products and quantities unchanged when run again:

| Product | SKU(s) | Type | Initial stock |
|---|---|---|---:|
| Áo thun cotton cơ bản | `OCF-TEE-CORE-01` | Simple | 20 |
| Nón lưỡi trai | `OCF-CAP-CORE-01` | Simple | 12 |
| Túi tote canvas | `OCF-TOTE-CORE-01` | Simple | 15 |
| Áo hoodie Core | `OCF-HOODIE-CORE-01` parent; `OCF-HOODIE-BLK-S`, `OCF-HOODIE-BLK-M`, `OCF-HOODIE-NAV-S`, `OCF-HOODIE-NAV-M` variations | Variable, Color × Size | 6 per variation |

All products are published with VND demo prices. Parent hoodie stock is not managed at the parent level; each variation has its own stock quantity and backorders set to **Do not allow**. If one of these SKUs already exists with an incompatible product type or variation mapping, the seed stops and reports the conflict instead of making a duplicate.

## Place an offline test order

1. Open the store, choose a simple product or select color and size for the hoodie, then add it to the cart.
2. Go to Checkout, enter a fake/local test name and address, select **Direct bank transfer (BACS)**, and place the order. Do not send a bank transfer.
3. In WordPress Admin, open **WooCommerce → Orders**. The new order should appear with an unpaid/on-hold status. No payment gateway is configured or needed.

## URLs and network checks

| Caller | Address | Notes |
|---|---|---|
| Browser on this Windows machine | `http://localhost:8090` | Host port is bound to loopback; change `WORDPRESS_PORT` if needed. |
| Backend Go container (`api`) | Socket target `http://wordpress`; canonical store URL `http://localhost:8090` | Docker service DNS on the Compose default network; requests preserve the canonical `Host` header and OAuth signing URL. Do not use `localhost` as a container socket target. |
| Webhook/other Compose container | `http://wordpress` | Attach it to this Compose project's default network. The service name resolves through Docker DNS. |
| WordPress → MariaDB | `woocommerce-db:3306` | Separate internal Docker network only; MariaDB has no published host port. |
| WooCommerce REST API | Canonical `http://localhost:8090/wp-json/wc/v3`; backend socket routed through `http://wordpress` | Requires WooCommerce active and pretty permalinks. |

The Compose WordPress service mounts a local-only MU plugin that permits WordPress's SSRF-safe HTTP client to call only `http://api:8080/api/v1/webhooks/woocommerce/{channelId}`. WordPress blocks private Docker IPs by default, even when Docker DNS and ordinary HTTP work. The API acknowledges WooCommerce's unsigned webhook-creation ping only for the expected Hookshot handshake and an existing Woo channel; it stores no receipt for the ping. Actual event deliveries still require HMAC verification.

Check browser/host access and DNS/network from the actual Go container's network namespace:

```powershell
Invoke-WebRequest -Uri http://localhost:8090
$apiContainerId = (docker compose ps -q api).Trim()
docker run --rm --network "container:$apiContainerId" busybox:1.36 nslookup wordpress
docker run --rm --network "container:$apiContainerId" busybox:1.36 wget -qO- http://wordpress/wp-json/
```

The two `docker run` commands share the Go container's network namespace, so the lookup and HTTP request exercise the same Docker DNS/network path the backend can use. For a webhook container, attach it to the same Compose default network; `http://wordpress` then resolves there as well. From the Windows host, use `localhost`; Docker service names such as `wordpress` are not host DNS names.

Check service and database health with `docker compose ps`. To verify persistence, change stock or create a product, run `docker compose restart woocommerce-db`, wait until it is healthy, then `docker compose restart wordpress`. The product and stock remain in `woocommerce_db_data`; WordPress files and uploads are in `woocommerce_wp_data`.

## REST API credentials and transport

In WordPress Admin, open **WooCommerce → Settings → Advanced → REST API → Add key**. Use a dedicated administrator account and grant **Read** permission for product mapping and order reads. WooCommerce displays the Consumer Secret once. Save the Consumer Key and Consumer Secret only in the ignored root `.env` or a server secret manager; never put them in `.env.example`, request bodies, frontend variables, URLs, logs, or reports. Order lifecycle and stock writes require a key with **Read/Write** access. Keep the respective write flags disabled until that scope and the workflow have been reviewed.

Set the local server environment in `.env` (replace the blank values locally):

```dotenv
WOOCOMMERCE_ENABLED=true
WOOCOMMERCE_BASE_URL=http://localhost:8090
WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL=http://wordpress
WOOCOMMERCE_CONSUMER_KEY=
WOOCOMMERCE_CONSUMER_SECRET=
WOOCOMMERCE_WEBHOOK_SECRET=
WOOCOMMERCE_CALLBACK_URL=http://api:8080/api/v1/webhooks/woocommerce
WOOCOMMERCE_DEVELOPMENT_HOST_ALLOWLIST=wordpress
WOOCOMMERCE_PRODUCT_WRITE_ENABLED=false
WOOCOMMERCE_INVENTORY_WRITE_ENABLED=false
WOOCOMMERCE_ORDER_WRITE_ENABLED=false
WOOCOMMERCE_ORDER_IMPORT_ENABLED=false
```

Generate a long random `WOOCOMMERCE_WEBHOOK_SECRET` locally and keep it in server environment. The WooCommerce Webhooks screen will ask for the same secret; it is used only to verify signed webhook bodies. `WOOCOMMERCE_ORDER_WRITE_ENABLED` stays false by default. In a verified development store, it can be enabled to sync Core fulfillment progress: the worker may move a paid order to `processing` or a delivered order to `completed`, and writes OctoFlow metadata plus private order notes. It never writes payment fields, marks an order paid, changes line items, or adjusts stock. Production rejects this flag. Keep `WOOCOMMERCE_INVENTORY_WRITE_ENABLED=false` unless the REST API key grants Read/Write and the operator has reviewed the listing mappings and stock policy. `WOOCOMMERCE_ORDER_IMPORT_ENABLED=false` is the default and must be enabled only after order mappings and webhook delivery are ready.


`WOOCOMMERCE_BASE_URL` must match the store URL advertised by the WordPress REST index (the local store uses `http://localhost:8090`). The API container cannot reach its own `localhost`, so `WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL=http://wordpress` routes the socket through Docker DNS while preserving the advertised host for WooCommerce's OAuth signature and HTTP Host header. Set this internal override to an empty value when using an HTTPS store. The override is accepted only in non-production, only over HTTP, and only for an exact host in `WOOCOMMERCE_DEVELOPMENT_HOST_ALLOWLIST`. The client uses one-legged OAuth 1.0a with HMAC-SHA256 in the Authorization header; it never sends the Consumer Secret via HTTP Basic or puts it in a query string. If configured for HTTPS instead, Basic Auth is used only with normal certificate and hostname verification. Redirects are refused. Private addresses are accepted only for exact allowlisted development hosts, and loopback, link-local, multicast, metadata, and unsafe DNS answers are rejected.

After saving the environment, rebuild/recreate only the API service so it receives the local secrets and applies the additive OctoFlow migrations:

```powershell
docker compose up --build --detach --wait api
```

The API routes use the existing OctoFlow authentication. `GET /api/v1/integrations/woocommerce/status` returns persisted, redacted connection status; `GET /api/v1/integrations/woocommerce/diagnostics` makes read-only live requests. ADMIN-only `POST /api/v1/integrations/woocommerce/connect` verifies the store identity, reads products and orders, checks VND, and only then creates or reuses the one `woocommerce` website channel with `environment=development`. ADMIN-only `/verify` repeats the live check; `/disconnect` marks the channel disconnected while retaining non-secret identity history. These POST requests have an empty body and browser sessions require CSRF.

After connection, create Core product variants using the exact WooCommerce SKU, VND price, active status, and (for variations) matching Color and Size values. The connector deliberately does not create Core products or map by product name. Then use the ADMIN-only mapping routes (empty-body POSTs with CSRF):

- `POST /api/v1/integrations/woocommerce/mappings/preview` reads the catalog and reports what would map without writing.
- `POST /api/v1/integrations/woocommerce/mappings/import` creates safe, exact-SKU mappings transactionally and can be rerun.
- `POST /api/v1/integrations/woocommerce/mappings/refresh` rechecks mappings, records conflicts, and marks missing remote products stale without deleting listing history.
- `GET /api/v1/integrations/woocommerce/mappings/issues` lists mapping problems for ADMIN/STAFF.

WooCommerce collection reads include all product statuses and all variable-product variations. Simple IDs use `wc:p:{productId}`; variations use `wc:v:{productId}:{variationId}`. Mapping requires unique exact SKU, active product and variant, VND price, matching variation Color/Size, managed stock on the product or variation itself, a stock quantity, and disabled backorders. A variation using parent stock is not eligible for a variation-level mapping.

### Configure signed order webhooks

After `/connect` returns the channel ID, create two active webhooks under **WooCommerce → Settings → Advanced → Webhooks**:

1. Topic **Order created**, delivery URL `http://api:8080/api/v1/webhooks/woocommerce/{channelId}`.
2. Topic **Order updated**, using the same URL.

Replace `{channelId}` with the UUID returned by OctoFlow. Set the webhook Secret to exactly the value held in `WOOCOMMERCE_WEBHOOK_SECRET`, select the current WooCommerce REST API version, and save each webhook. The WordPress container can resolve `api` on the Compose network; the public browser URL `localhost` is not reachable from another container. Webhook requests are verified with WooCommerce's base64 HMAC-SHA256 signature and recorded durably before the API returns 202. Raw bodies and customer addresses are not stored.

Only after mapping is ready and the two webhooks are active, set `WOOCOMMERCE_ORDER_IMPORT_ENABLED=true` and recreate the API service. The recovery worker uses both durable webhooks and REST polling with a five-minute overlap. On its first poll it scans orders modified in the prior 30 days, so use a dedicated development store and review existing orders before enabling import. `pending` and `refunded` orders are observed without creating or cancelling a Core order. `on-hold`, `processing`, and `completed` create the Core order once; `cancelled` cancels an imported order once; `failed` cancels only an already imported Core order. Cancellation before Core creation remains quarantined for retry. Refunds are never executed automatically. Core order totals are calculated by the existing Core order service from current Core prices; the remote WooCommerce total is retained as minimized polling evidence.

WooCommerce usually reduces stock when an order reaches `processing` or `on-hold`; BACS is an offline method and places an order `on-hold` while awaiting manual payment confirmation. Pending-payment stock holds are governed by WooCommerce's Hold Stock setting. Configure the store's product inventory settings and test this behavior in Admin. OctoFlow does not confirm payments or issue refunds. See WooCommerce's current [order status](https://woocommerce.com/document/managing-orders/order-statuses/) and [inventory settings](https://woocommerce.com/document/configuring-woocommerce-settings/products/) documentation.

The connector never sends credentials through HTTP Basic over the local HTTP Compose network. It uses one-legged OAuth 1.0a with HMAC-SHA256 in the Authorization header; HTTPS uses verified TLS and Basic Auth. Redirects, arbitrary paths, unsafe DNS answers, private endpoints outside the development allowlist, loopback, link-local, and metadata addresses are refused.

### Inventory write controls

Inventory publication uses the existing transactional outbox, allocation target, listing lease, retry and reconciliation paths. It sends the existing per-channel ATS allocation (`PushRequest.Quantity`), then independently reads WooCommerce again. Only an exact read-back advances the listing to VERIFIED with before/after evidence. An unexplained WooCommerce stock decrease defers publication until an imported order accounts for it. To opt in, use a Read/Write WooCommerce key and set `WOOCOMMERCE_INVENTORY_WRITE_ENABLED=true`; product and inventory writes remain independently gated. WooCommerce REST does not offer a transaction or compare-and-swap shared with PostgreSQL, so a customer order can still race a remote PUT after preflight; REST read-back reduces uncertainty but cannot promise zero overselling.

The connection stores no Consumer Key, Consumer Secret, or Webhook Secret in PostgreSQL. The connector targets one self-hosted development store for one OctoFlow shop. Its operations are isolated from Shopify, eBay, POS, and simulator channels.

## Stop and reset

Stop containers while keeping data:

```powershell
docker compose stop
```

Start them again:

```powershell
docker compose up --build --detach --wait
```

To delete only the WordPress/WooCommerce store and keep OctoFlow PostgreSQL, run:

```powershell
./scripts/reset-woocommerce.ps1
```

The script requires the exact confirmation `RESET-WOOCOMMERCE`, removes only `datt_woocommerce_db_data` and `datt_woocommerce_wp_data`, restarts only the WooCommerce services, then bootstraps WordPress and recreates the demo catalogue. It reuses the local admin password in `.env`. Do **not** use `docker compose down --volumes` for a WooCommerce-only reset; that would delete OctoFlow's PostgreSQL volume too.

## Scope and practical limits

- This is a local development store, bound to `127.0.0.1`; it is not public hosting or a production deployment.
- The local bootstrap creates the WordPress admin and enables WooCommerce, VND, and pretty permalinks. Set the test store address and enable BACS in Admin.
- Admin and store data persist in Docker named volumes. Changing `.env` passwords later does not reconfigure an already initialized database volume.
- Product import means reading WooCommerce and mapping existing Core variants; it does not create or update Core catalog data.
- Webhook creation in WooCommerce Admin is manual. The local container endpoint is private to this Compose stack and is not a public production webhook URL.
- REST writes remain disabled by default. Read-back cannot provide a remote transaction/CAS guarantee; no integration can eliminate the race between WooCommerce customer checkout and an inventory PUT.
- The default order polling lookback is 30 days. Order import is opt-in and uses Core catalog prices to compute Core order totals; remote order totals are recorded separately as evidence.
- Real payment gateways, payments, and automatic refunds are not part of this integration.
- The OctoFlow API and frontend, PostgreSQL, Shopify, eBay, and POS configurations are not coupled to WooCommerce.

## References

- [WooCommerce: Setting up your development environment](https://developer.woocommerce.com/docs/getting-started/development-environment/)
- [WooCommerce REST API](https://developer.woocommerce.com/docs/apis/rest-api/)
- [WooCommerce REST API authentication](https://developer.woocommerce.com/docs/apis/rest-api/authentication)
- [WP-CLI `eval-file`](https://developer.wordpress.org/cli/commands/eval-file/)
