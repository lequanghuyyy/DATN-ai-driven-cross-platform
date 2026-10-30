# WooCommerce development store (WOO-01)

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
| Backend Go container (`api`) | `http://wordpress` | Docker service DNS on the Compose default network; port 80. Do not use `localhost` from a container. |
| Webhook/other Compose container | `http://wordpress` | Attach it to this Compose project's default network. The service name resolves through Docker DNS. |
| WordPress → MariaDB | `woocommerce-db:3306` | Separate internal Docker network only; MariaDB has no published host port. |
| WooCommerce REST API | `http://wordpress/wp-json/wc/v3` internally; `http://localhost:8090/wp-json/wc/v3` in browser tools | Requires WooCommerce active and pretty permalinks. |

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

The REST connector is out of scope for WOO-01. If credentials are needed for a later phase, in Admin open **WooCommerce → Settings → Advanced → REST API → Add key**, select a dedicated user with only the needed permissions, then generate and save the Consumer Key and Consumer Secret securely. WooCommerce shows the secret only once. Do not add either key to `.env.example`, source control, URLs, logs, or reports.

WooCommerce documents HTTP Basic with the Consumer Secret for **HTTPS**. This stack's internal service URL is plain HTTP, so do not send the secret using Basic Auth across it. Use HTTPS for the internal connection, or use WooCommerce's documented one-legged **OAuth 1.0a** authentication over HTTP. OAuth support would need to be implemented/configured by a future connector; WOO-01 does not add one.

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
- No OctoFlow WooCommerce REST connector, webhook receiver, product/order synchronization, real payment gateway, or live transaction is included.
- The OctoFlow API and frontend, PostgreSQL, Shopify, eBay, and POS configurations are not coupled to WooCommerce.

## References

- [WooCommerce: Setting up your development environment](https://developer.woocommerce.com/docs/getting-started/development-environment/)
- [WooCommerce REST API](https://developer.woocommerce.com/docs/apis/rest-api/)
- [WooCommerce REST API authentication](https://developer.woocommerce.com/docs/apis/rest-api/authentication)
- [WP-CLI `eval-file`](https://developer.wordpress.org/cli/commands/eval-file/)
