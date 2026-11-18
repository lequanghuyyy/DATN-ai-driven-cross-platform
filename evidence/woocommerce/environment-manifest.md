# WooCommerce WOO-04 environment manifest

Captured 2026-10-30. No secrets or buyer/order payloads recorded.

| Component | Observed |
|---|---|
| Host | Windows 11 + Docker Desktop |
| Docker / Compose | 27.5.1 / v2.32.4-desktop.1 |
| WordPress / WooCommerce | 7.1.4 / 11.2.1 |
| Containers | API, PostgreSQL 17, Seller web, WordPress and MariaDB 11.4 running; API, PostgreSQL, WordPress and MariaDB healthy. |
| Woo storage | Dedicated MariaDB/named volumes; no published DB host port. |
| Catalog | VND; 4 products, 7 SKU rows and 4 variations read live. |
| Network | Compose service DNS `wordpress`; callback host `api`; separate internal Woo DB network. |
| Browser URLs | `http://localhost:8090/shop/`; `http://localhost:8090/wp-admin/admin.php?page=wc-admin`. |
| Internal URLs | Woo `http://wordpress`; callback `http://api:8080/api/v1/webhooks/woocommerce/{channelId}`. |
| API image | Built/recreated from WOO-04 working tree; API `/health/ready` returned 200. |
| Safe runtime state | Woo connection/order import disabled; product/inventory/order writes disabled; webhook secret/topics absent. |
| Auth | Local HTTP connector uses OAuth 1.0a Authorization header; credentials excluded. |

Live smoke used an ephemeral container sharing the API network namespace and proved DNS plus read-only REST access. The store was not mutated. Migration 52 was applied to the persistent PostgreSQL volume as well as the disposable integration schemas; the migration is additive.

See [acceptance results](../../docs/integrations/woocommerce-acceptance.md).
