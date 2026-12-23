# WooCommerce connector in OctoFlow

Confirmed catalog sync can repair missing SKU mappings on an already published product.
The worker must still match the Core ownership marker and exact remote product; it preserves
publication status, creates missing variations with managed stock zero and no backorders,
and commits mappings only after complete read-back. An unconfirmed sync remains blocked
when a published product has incomplete mappings; draft creation retains its separate guard.

WooCommerce is one self-hosted `website` channel (`code=woocommerce`, `environment=development`) per OctoFlow shop. The connector reuses channel listings, inventory allocation, transactional outbox, order service, ledger and existing channel pages. On 2026-12-23 the SKU HM-634426-WHITE was changed from 12 to 3 on the development store through an approved allocation plan, and both read-backs matched.

## Flags

Every flag defaults to `false`. Set them in the root `.env`; credentials and callback setup are in the [development-store guide](woocommerce-development-store.md).

| Variable | Effect |
|---|---|
| `WOOCOMMERCE_ENABLED` | Enables the connector. Requires the store URL, REST keys, webhook secret and callback URL. |
| `WOOCOMMERCE_ORDER_IMPORT_ENABLED` | Imports orders from webhooks and polling. |
| `WOOCOMMERCE_INVENTORY_WRITE_ENABLED` | Allows stock writes from an allocation plan. Order import must also be on. |
| `WOOCOMMERCE_PRODUCT_WRITE_ENABLED` | Allows creating, updating, publishing and hiding products. |
| `WOOCOMMERCE_ORDER_WRITE_ENABLED` | Allows fulfillment status and payment confirmation writes. |

## Product import and SKU mapping

```mermaid
flowchart LR
  WC[WooCommerce REST v3<br/>products + variations] --> Reader[Paginated catalog reader]
  Reader --> Preview[Preview: read only]
  Core[OctoFlow variants] --> Match[Exact unique SKU match]
  Preview -->|ADMIN imports| Match
  Match --> Listings[channel_listings<br/>variant + external identity]
  Listings --> ATS[inventory_balances<br/>ATS allocation]
```

Simple identities are `wc:p:{productId}`; variations use `wc:v:{productId}:{variationId}`. Mapping uses exact SKU, never product name. Duplicate/missing SKU, inactive or missing remote record, changed SKU/identity, disabled stock management, parent-managed variation stock and conflicting listing are issues; conflicts are not overwritten. Refresh marks missing remote products stale. The demo has three simple products plus a hoodie with four separately stocked Color × Size variations; SKU list and initial quantities are in the [development-store guide](woocommerce-development-store.md).

## Orders: webhook, polling and idempotency

```mermaid
sequenceDiagram
  participant WC as WooCommerce
  participant API as OctoFlow API
  participant DB as Durable receipts
  participant W as Recovery worker
  participant Core as Core order + inventory ledger
  WC->>API: order.created / order.updated + HMAC
  API->>API: Verify signature over raw body and channel
  API->>DB: Commit minimized webhook receipt
  API-->>WC: 2xx after commit
  W->>DB: Lease receipt or poll receipt
  W->>WC: GET latest /orders/{id}
  WC-->>W: Current remote status and line items
  W->>Core: InboundService.Receive by channel + external order ID
  Core->>Core: One order, one inventory transition, transactional outbox
  W->>DB: Complete, quarantine, retry or dead-letter
```

Webhook and poll receipts are separate durable delivery records; both converge on `(channel_id, external_order_id)` so duplicates cannot create a second Core order or deduct twice. The worker fetches the latest order before applying a webhook snapshot. Polling uses UTC/GMT, pagination, persisted cursor and lease, five-minute overlap, and 30-day initial lookback. Receipt hashes permit reprocessing when status/currency/total/lines change even with the same modification timestamp.

```mermaid
stateDiagram-v2
  [*] --> Observed
  Observed --> Imported: on-hold / processing / completed
  Observed --> ObservedOnly: pending / refunded
  Imported --> Cancelled: cancelled / failed
  Observed --> Quarantined: missing mapping / cancel before import
  Quarantined --> Imported: fix mapping + retry
  Observed --> RetryWait: transient error
  RetryWait --> Observed: due; fetch latest order
  RetryWait --> Dead: permanent error or 12 attempts
  Dead --> RetryWait: confirmed ADMIN retry
```

Refunds are observed only; no automatic refund is issued. Core totals use Core prices. Cancellation only reverses an imported order once; a pre-import cancellation is quarantined. Receipt replay after worker crash is protected by Core order identity and idempotent inventory transitions. Automatic retry starts at 15s exponential backoff with ±20% jitter, capped at 2h; remote `Retry-After` is honored up to 24h; after 12 attempts or permanent errors receipts are dead-lettered. ADMIN retry requires confirmation and creates audit history; STAFF is read-only.

The `modified_after` plus `dates_are_gmt=true` combination was checked against the live local store with the read-only test. See the [official Orders API v3](https://developer.woocommerce.com/docs/apis/rest-api/v3/orders/) and [acceptance results](woocommerce-acceptance.md).

## Order fulfillment status mapping

WooCommerce's standard order statuses are payment/order states (`pending`, `on-hold`, `processing`, `completed`, `cancelled`, `refunded`, `failed`, and `trash`). It has no standard `packed` or `shipped` state. OctoFlow therefore stores its fulfillment milestone in the OctoFlow-owned `octoflow_fulfillment_status` order metadata and adds an internal order note for each verified transition.

| OctoFlow milestone | WooCommerce native status | OctoFlow fulfillment metadata |
|---|---|---|
| Mới đặt | Keep the status received from WooCommerce. | No write. |
| Đã xác nhận | Set `processing` only when WooCommerce has a paid date; otherwise preserve `pending` or `on-hold`. | `confirmed` |
| Đã đóng gói | Preserve `processing`; set paid `pending`/`on-hold` to `processing`; preserve unpaid `pending`/`on-hold`. | `packed` |
| Đang giao | Preserve `processing`; set paid `pending`/`on-hold` to `processing`; preserve unpaid `pending`/`on-hold`. | `shipped` |
| Đã giao | Set `completed` from `processing`, or from `pending`/`on-hold` when a paid date exists; preserve an unpaid status. | `delivered` |

This keeps fulfillment independent from payment: an OctoFlow confirmation never marks an order paid. The lifecycle panel shows both the WooCommerce native status and the synced fulfillment milestone. Cancelled, refunded, failed, trashed, and unsupported WooCommerce states are not overwritten. The status list and meanings follow the [official Orders API v3](https://developer.woocommerce.com/docs/apis/rest-api/v3/orders/) and [WooCommerce order status reference](https://woocommerce.github.io/code-reference/files/woocommerce-src-enums-orderstatus.html).

## Manual payment confirmation

Staff can use **Ghi nhận đã nhận tiền** for an unpaid WooCommerce order regardless of payment method, including the local **Offline test order (no payment)** simulator. The confirmation records the staff member, a transaction/reference value, and an optional note, then calls WooCommerce's Orders API with `set_paid=true` and verifies the resulting `processing` status and paid date. In the project simulator, staff treat this action as the simulated payment receipt. The action does not advance the Core order lifecycle; `processing` is tagged as a payment-origin change so inbound polling/webhooks do not infer `Đã xác nhận` from it. WooCommerce's `set_paid` field runs its payment-complete path ([Orders API v3](https://github.com/woocommerce/woocommerce/blob/trunk/docs/apis/rest-api/v3/orders.mdx)).

## Inventory and reconciliation

```mermaid
sequenceDiagram
  participant Core as Existing allocation/outbox
  participant Worker as Sync dispatcher
  participant Woo as WooCommerce REST
  participant DB as Listing + evidence
  Core->>Worker: Versioned ATS/quota target
  Worker->>DB: Lease; verify channel, mapping, version, flags
  Worker->>Woo: GET remote stock
  Woo-->>Worker: Quantity + identity/revision
  Worker->>Worker: Defer on unresolved order or unexplained decrease
  Worker->>Woo: PUT stock_quantity, manage_stock, backorders=no
  Woo-->>Worker: Mutation response
  Worker->>Woo: Independent GET read-back
  Woo-->>Worker: Observed quantity + revision
  Worker->>DB: VERIFIED only if value and Core/mapping versions still match
```

`PushRequest.Quantity` is the existing listing ATS/quota allocation, not physical `on_hand` or the shared pool. Mutation requires verified exact-SKU mapping, own stock management, connected development channel, current versions and enabled write flag. HTTP success alone is not success. Before/after quantities, status, remote revision, Core version and verification outcome are retained.

Reconciliation uses the adapter capability and compares on-hand, reserved, ATS/target, pushed/reported values, mapping verification, Core and remote revisions. It records `in_sync`, drift, pending order, unaccounted remote decrease, retry exhausted, stale version, mapping conflict, remote missing, connection unavailable, unauthorized and webhook disabled states. It defers repair for unresolved/failed order receipts, unexplained decreases, unverified mapping, changed versions/revision, unavailable webhook evidence or disabled write rights; repair requires independent read-back.

WooCommerce has no compare-and-swap shared with PostgreSQL. A customer checkout can race a stock PUT; recovery/read-back reduce risk but cannot guarantee zero overselling during concurrent external writes.

## Seller UI, network and security

WooCommerce appears in the existing Sales Channels pages as **Website**, separate from Shopify, eBay and the simulator. Existing tabs show connection, mapping, inventory, receipts, webhook health, retry audit and reconciliation history. ADMIN connects/disconnects/retries; STAFF views. Secrets are not returned to the UI. Connection verification makes live reads and checks store identity, products, orders and VND rather than trusting configured variables.

- Browser store/Admin: `http://localhost:8090/shop/` and `http://localhost:8090/wp-admin/admin.php?page=wc-admin`.
- API/Seller on host: `http://localhost:8080` / `http://localhost:5173`.
- API container to Woo REST: `http://wordpress/wp-json/wc/v3/`.
- Woo webhook callback: `http://api:8080/api/v1/webhooks/woocommerce/{channelId}`.
- Woo database: `woocommerce-db:3306`, internal-only.

Host `localhost` differs from container `localhost`; Docker service DNS applies on the Compose network. Local HTTP uses OAuth 1.0a in the Authorization header; Consumer Secret is not sent via HTTP Basic or query strings. HTTPS Basic requires normal certificate verification. Redirects are refused; the development internal URL requires an exact allowlisted hostname and unsafe metadata targets are rejected. Webhooks use raw-body HMAC-SHA256. For Windows/Docker setup, seed, offline checkout and reset see the [development-store guide](woocommerce-development-store.md). Never commit `.env`, credentials, webhook secrets or buyer data.
